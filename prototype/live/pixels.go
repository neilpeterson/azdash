package main

// Pixel charts through the Kitty graphics protocol (Ghostty, Kitty, WezTerm).
//
// The chart body (grid, gradient fill, glow, anti-aliased line) is rasterized
// to a PNG at the terminal's real cell size and placed under the text layer
// (z=-1), so axes, labels, tags, the crosshair and the tooltip stay as text
// on top. Escapes ride on the header row of the frame Bubble Tea already
// writes: each image is transmitted when it changes, and every placement is
// positioned absolutely (cropped when partly scrolled away) right after. Images are only
// re-rendered when their data, size or colors change, never on hover.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"math"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"
)

const pixBase = 4200 // kitty image ids: pixBase + pane index

// kittySupported guesses from the environment; -pixels on/off overrides.
func kittySupported() bool {
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "", os.Getenv("TERM") == "xterm-kitty",
		os.Getenv("TERM_PROGRAM") == "ghostty", os.Getenv("TERM") == "xterm-ghostty",
		os.Getenv("TERM_PROGRAM") == "WezTerm", os.Getenv("TERM_PROGRAM") == "rex":
		return true
	}
	return false
}

// cellSize asks the tty for its pixel size; 0s if it won't say.
func cellSize() (w, h int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 {
		return 0, 0
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
}

type pixImage struct {
	key  uint64
	w, h int    // image size in pixels
	tx   string // transmit escapes
	at   time.Time
}

type pixReq struct {
	id   int
	gr   rect // graph rect in scroll space
	w, h int  // image pixels
}

// drawPixels blanks the graph cells, renders (or reuses) the pane's image and
// queues a placement. It returns line tops for overlays like the others.
func (m *model) drawPixels(c *canvas, gr rect, lines []line, top float64, pi int) [][]int {
	if !m.paneOnScreen { // scrolled away: no image work at all
		return lineTops(gr, lines, top)
	}
	for y := gr.y; y < gr.y+gr.h; y++ {
		for x := gr.x; x < gr.x+gr.w; x++ {
			c.set(x, y, ' ', colText, false)
			c.paint(x, y, colBg)
		}
	}
	cw, ch := m.cellW, m.cellH
	if cw == 0 {
		cw, ch = 10, 20 // unknown: kitty scales the image to the cells anyway
	}
	W, H := gr.w*cw, gr.h*ch

	h := fnv.New64a()
	fmt.Fprint(h, W, H, gr.h, top)
	for _, l := range lines {
		fmt.Fprint(h, l.key, l.fill, l.g)
		for _, v := range l.vals {
			fmt.Fprint(h, math.Float64bits(v))
		}
	}
	key := h.Sum64()
	id := pixBase + pi
	if m.pix == nil {
		m.pix, m.pixPending = map[int]*pixImage{}, map[int]uint64{}
	}
	p := m.pix[id]
	if (p == nil || p.key != key) && m.pixPending[id] != key {
		m.pixPending[id] = key
		job := func() pixReadyMsg {
			img := rasterize(lines, top, W, H, gr.h, float64(ch)/16)
			return pixReadyMsg{id: id, img: &pixImage{key: key, w: W, h: H, tx: transmit(id, img)}}
		}
		if program == nil { // tests: render inline
			m.onPixReady(job())
			p = m.pix[id]
		} else { // render off the UI loop; keys and hover never wait on it
			go func() { program.Send(job()) }()
		}
	}
	if p == nil { // first image still rendering: show the text version meanwhile
		return c.chartHD(gr, lines, top)
	}
	m.pixReqs = append(m.pixReqs, pixReq{id: id, gr: gr, w: p.w, h: p.h})
	return lineTops(gr, lines, top)
}

// program lets background renders deliver their images (nil in tests).
var program interface{ Send(msg tea.Msg) }

type pixReadyMsg struct {
	id  int
	img *pixImage
}

func (m *model) onPixReady(msg pixReadyMsg) {
	if m.pixPending[msg.id] != msg.img.key {
		return // superseded by a newer render
	}
	delete(m.pixPending, msg.id)
	msg.img.at = time.Now()
	m.pix[msg.id] = msg.img
}

// placePixels injects transmits and placements into the screen canvas after
// the scroll-space blit, and deletes placements that are no longer shown.
func (m *model) placePixels(c *canvas, top, scroll int) {
	view := rect{0, top, c.w, c.h - top}
	occ := []rect{m.helpRect, m.chatRect}
	for _, o := range m.occTall {
		occ = append(occ, rect{o.x, o.y + top - scroll, o.w, o.h})
	}
	shown := map[int]bool{}
	var tx, place strings.Builder
	for _, r := range m.pixReqs {
		p := m.pix[r.id]
		if p == nil {
			continue
		}
		origin := rect{r.gr.x, r.gr.y + top - scroll, r.gr.w, r.gr.h} // whole image on screen
		pieces := []rect{intersect(origin, view)}
		for _, o := range occ { // cut holes where text panels sit over the chart
			pieces = subtract(pieces, o)
		}
		if len(pieces) == 0 {
			continue
		}
		shown[r.id] = true
		if time.Since(p.at) < 250*time.Millisecond {
			// image data goes on the header row, which hover and scrolling
			// don't repaint, so it is written once rather than per mouse move;
			// it stays for 250ms in case a frame is dropped before it flushes
			tx.WriteString(p.tx)
		}
		// Placements ride on the header row too, each positioned absolutely
		// (save cursor, move, place, restore), as one or more pieces around
		// any holes. Replacing an image's data drops its placements, so
		// keeping them next to the transmits re-places everything in the same
		// write; when nothing changes the header line is identical and isn't
		// rewritten. Old pieces are cleared first.
		cw, ch := float64(r.w)/float64(r.gr.w), float64(r.h)/float64(r.gr.h)
		fmt.Fprintf(&place, "\x1b_Ga=d,d=i,i=%d,q=2\x1b\\", r.id)
		for k, pc := range pieces {
			fmt.Fprintf(&place, "\x1b7\x1b[%d;%dH\x1b_Ga=p,i=%d,p=%d,q=2,C=1,z=-1,c=%d,r=%d,x=%d,y=%d,w=%d,h=%d\x1b\\\x1b8",
				pc.y+1, pc.x+1, r.id, k+1, pc.w, pc.h,
				int(float64(pc.x-origin.x)*cw), int(float64(pc.y-origin.y)*ch), int(float64(pc.w)*cw), int(float64(pc.h)*ch))
		}
	}
	var del strings.Builder
	for i := range m.panes {
		if id := pixBase + i; !shown[id] {
			fmt.Fprintf(&del, "\x1b_Ga=d,d=i,i=%d,q=2\x1b\\", id)
		}
	}
	c.inject(0, 0, tx.String()+place.String()+del.String()) // data first, then where it goes
}

func intersect(a, b rect) rect {
	x0, y0 := max(a.x, b.x), max(a.y, b.y)
	x1, y1 := min(a.x+a.w, b.x+b.w), min(a.y+a.h, b.y+b.h)
	if x1 <= x0 || y1 <= y0 {
		return rect{}
	}
	return rect{x0, y0, x1 - x0, y1 - y0}
}

// subtract removes hole from each piece, splitting it into up to four
// rects (above, below, left, right of the hole).
func subtract(pieces []rect, hole rect) []rect {
	var out []rect
	for _, p := range pieces {
		if p.w <= 0 || p.h <= 0 {
			continue
		}
		in := intersect(p, hole)
		if in.w == 0 {
			out = append(out, p)
			continue
		}
		for _, q := range []rect{
			{p.x, p.y, p.w, in.y - p.y},                          // above
			{p.x, in.y + in.h, p.w, p.y + p.h - (in.y + in.h)},   // below
			{p.x, in.y, in.x - p.x, in.h},                        // left
			{in.x + in.w, in.y, p.x + p.w - (in.x + in.w), in.h}, // right
		} {
			if q.w > 0 && q.h > 0 {
				out = append(out, q)
			}
		}
	}
	return out
}

// transmit encodes img as PNG and splits it into kitty's 4096-byte chunks.
func transmit(id int, img image.Image) string {
	var buf bytes.Buffer
	(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	var b strings.Builder
	for i := 0; i < len(data); i += 4096 {
		chunk := data[i:min(len(data), i+4096)]
		more := 0
		if i+4096 < len(data) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=t,i=%d,f=100,q=2,m=%d;%s\x1b\\", id, more, chunk)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	return b.String()
}

// kittyCleanup removes every image when the program exits.
const kittyCleanup = "\x1b_Ga=d,d=A,q=2\x1b\\"

// ---------- rasterizer ----------

// rasterize draws the chart body at W×H pixels. rows is the graph height in
// cells: values map to pixel centers of cell rows so the pixel grid lines up
// with the text axis labels. s scales strokes (1 at 16px-tall cells).
func rasterize(lines []line, top float64, W, H, rows int, s float64) image.Image {
	cellH := float32(H) / float32(rows)
	yOf := func(v float64) float32 { // pixels up from the bottom edge
		return (0.5 + float32(math.Max(0, v)/top)*float32(rows-1)) * cellH
	}
	buf := make([]float32, W*H*3)
	for i := 0; i < W*H; i++ {
		buf[i*3], buf[i*3+1], buf[i*3+2] = float32(colBg.r), float32(colBg.g), float32(colBg.b)
	}
	blend := func(i int, c rgb, a float32) { // i = pixel index, y down from the top
		if a <= 0 {
			return
		}
		if a > 1 {
			a = 1
		}
		i *= 3
		buf[i] += (float32(c.r) - buf[i]) * a
		buf[i+1] += (float32(c.g) - buf[i+1]) * a
		buf[i+2] += (float32(c.b) - buf[i+2]) * a
	}
	// a height gradient lookup per pixel row, so blends don't recompute colors
	rowCol := func(g gradient) []rgb {
		out := make([]rgb, H)
		for y := range out {
			out[y] = g.at(float64(H-1-y) / float64(H))
		}
		return out
	}

	// grid: hairlines at the same levels as the text labels
	for k := 0; k <= 4; k++ {
		yc := float32(H) - (0.5+float32(math.Round(float64(k)/4*float64(rows-1))))*cellH
		col, a, gw := colGrid, float32(0.9), float32(math.Max(1, math.Round(0.75*s)))
		if k == 0 {
			col, a, gw = lerp(colGrid, colBorder, 0.7), 1, float32(math.Max(1, math.Round(1.25*s)))
		}
		for y := max(0, int(yc-gw/2)); y < min(H, int(yc+gw/2+0.5)); y++ {
			for x := 0; x < W; x++ {
				blend(y*W+x, col, a)
			}
		}
	}

	cov := make([]float32, W*H)
	glow := make([]float32, W*H)
	hw := float32(0.95 * s) // half stroke width
	gr := float32(5 * s)    // glow radius
	for _, l := range lines {
		ys := monotone(l.vals, W)
		if len(l.vals) > W {
			ys, _, _ = toDots(l.vals, W)
		}
		py := make([]float32, W) // line height per column, pixels from the bottom
		for x := range ys {
			py[x] = yOf(ys[x])
		}
		cols := rowCol(l.g)

		if l.fill { // gradient area, brighter toward the line, soft top edge
			for x := 0; x < W; x++ {
				top := py[x]
				for yb := 0; float32(yb) < top+1 && yb < H; yb++ {
					edge := top - float32(yb) // partial top pixel
					if edge <= 0 {
						continue
					}
					if edge > 1 {
						edge = 1
					}
					near := float32(yb) / max(1, top)
					y := H - 1 - yb
					blend(y*W+x, cols[y], edge*(0.03+0.32*near*near*near))
				}
			}
		}

		// distance field around the polyline: core coverage and a soft glow
		clear(cov)
		clear(glow)
		gr2, core2 := gr*gr, (hw+0.5)*(hw+0.5)
		for x := 0; x < W; x++ {
			ax, ay := float32(x)+0.5, float32(H)-py[x]
			bx, by := ax, ay
			if x+1 < W {
				bx, by = float32(x+1)+0.5, float32(H)-py[x+1]
			}
			x0, x1 := int(min(ax, bx)-gr), int(max(ax, bx)+gr)+1
			y0, y1 := int(min(ay, by)-gr), int(max(ay, by)+gr)+1
			dx, dy := bx-ax, by-ay
			ll := dx*dx + dy*dy
			for yy := max(0, y0); yy < min(H, y1); yy++ {
				qy := float32(yy) + 0.5
				for xx := max(0, x0); xx < min(W, x1); xx++ {
					qx := float32(xx) + 0.5
					var t float32
					if ll > 0 {
						t = ((qx-ax)*dx + (qy-ay)*dy) / ll
						t = max(0, min(1, t))
					}
					ex, ey := qx-(ax+t*dx), qy-(ay+t*dy)
					d2 := ex*ex + ey*ey
					if d2 >= gr2 {
						continue
					}
					i := yy*W + xx
					if f := 1 - d2/gr2; f*f > glow[i] { // smooth falloff, no exp
						glow[i] = f * f
					}
					if d2 < core2 {
						if c := hw + 0.5 - float32(math.Sqrt(float64(d2))); c > cov[i] {
							cov[i] = min(1, c)
						}
					}
				}
			}
		}
		strength := float32(0.16)
		if !l.fill {
			strength = 0.10
		}
		for i := range cov {
			if glow[i] > 0 {
				blend(i, cols[i/W], glow[i]*strength)
			}
			if cov[i] > 0 {
				blend(i, lerp(cols[i/W], colTitle, 0.12), cov[i])
			}
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, W, H))
	for i := 0; i < W*H; i++ {
		img.Pix[i*4] = uint8(buf[i*3] + 0.5)
		img.Pix[i*4+1] = uint8(buf[i*3+1] + 0.5)
		img.Pix[i*4+2] = uint8(buf[i*3+2] + 0.5)
		img.Pix[i*4+3] = 255
	}
	return img
}
