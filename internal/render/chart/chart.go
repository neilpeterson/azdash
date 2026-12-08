// Package chart draws line charts into a render.Canvas in several styles.
// All styles share the data path (monotone interpolation, a min/max
// envelope when points are dense) and differ in how pixels become cells.
package chart

import (
	"math"

	"github.com/neilpeterson/termetry/internal/render"
)

// Line is one series to draw, back to front.
type Line struct {
	Key   string // series key (total, 2xx, 4xx…)
	Label string // legend and tooltip label
	Vals  []float64
	G     render.Gradient // color by height
	Fill  bool            // gradient area fill under the line
}

// Scale maps values onto the graph height: Lo at the bottom, Top at the top.
type Scale struct{ Lo, Top float64 }

// Frac returns v's height as 0..1.
func (s Scale) Frac(v float64) float64 {
	if s.Top <= s.Lo {
		return 0
	}
	return (v - s.Lo) / (s.Top - s.Lo)
}

// Style draws lines into the graph area gr. It returns each line's top dot
// row (0..gr.H*4-1, braille resolution) per dot column (gr.W*2), which the
// hover markers and value tags use whatever the style.
type Style interface {
	Name() string
	Draw(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int
}

type style struct {
	name string
	draw func(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int
}

func (s style) Name() string { return s.name }
func (s style) Draw(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int {
	if gr.W <= 0 || gr.H <= 0 || len(lines) == 0 {
		return make([][]int, len(lines))
	}
	return s.draw(c, gr, lines, sc)
}

// The text styles. Pixels (Kitty graphics) lives in render/pixels and falls
// back to Blocks where the terminal can't show images.
var (
	Blocks  Style = style{"blocks", drawBlocks}
	HD      Style = style{"hd", drawHD}
	Glow    Style = style{"glow", drawGlow}
	Braille Style = style{"braille", drawBraille}
	Sextant Style = style{"sextant", drawSextant}
)

// Names lists every style in the order the s key cycles them.
var Names = []string{"pixels", "blocks", "hd", "glow", "braille", "sextant"}

// ByName returns a text style; "pixels" and unknown names give Blocks.
func ByName(name string) Style {
	switch name {
	case "hd":
		return HD
	case "glow":
		return Glow
	case "braille":
		return Braille
	case "sextant":
		return Sextant
	}
	return Blocks
}

// Valid reports whether name is a known style.
func Valid(name string) bool {
	for _, n := range Names {
		if n == name {
			return true
		}
	}
	return false
}

// ---------- shared data path ----------

// Monotone resamples y to n points with monotone cubic (Fritsch-Carlson)
// interpolation: smooth curves that never overshoot the data.
func Monotone(y []float64, n int) []float64 {
	k := len(y)
	out := make([]float64, n)
	if k == 0 || n == 0 {
		return out
	}
	if k == 1 || n == 1 {
		for i := range out {
			out[i] = y[0]
		}
		return out
	}
	d := make([]float64, k-1)
	for i := range d {
		d[i] = y[i+1] - y[i]
	}
	m := make([]float64, k)
	m[0], m[k-1] = d[0], d[k-2]
	for i := 1; i < k-1; i++ {
		if d[i-1]*d[i] > 0 {
			m[i] = (d[i-1] + d[i]) / 2
		}
	}
	for i := range d {
		if d[i] == 0 {
			m[i], m[i+1] = 0, 0
			continue
		}
		a, b := m[i]/d[i], m[i+1]/d[i]
		if s := a*a + b*b; s > 9 {
			t := 3 / math.Sqrt(s)
			m[i], m[i+1] = t*a*d[i], t*b*d[i]
		}
	}
	for x := range out {
		pos := float64(x) * float64(k-1) / float64(n-1)
		i := min(int(pos), k-2)
		t := pos - float64(i)
		t2, t3 := t*t, t*t*t
		out[x] = (2*t3-3*t2+1)*y[i] + (t3-2*t2+t)*m[i] + (-2*t3+3*t2)*y[i+1] + (t3-t2)*m[i+1]
	}
	return out
}

// ToDots maps a series onto n dot columns: smooth interpolation when
// sparse, and a min/max envelope when dense, so spikes never disappear.
func ToDots(v []float64, n int) (mid, lo, hi []float64) {
	if len(v) <= n {
		mid = Monotone(v, n)
		return mid, mid, mid
	}
	mid, lo, hi = make([]float64, n), make([]float64, n), make([]float64, n)
	k := len(v)
	for i := 0; i < n; i++ {
		a, b := i*k/n, max(i*k/n+1, (i+1)*k/n)
		lo[i], hi[i] = math.Inf(1), math.Inf(-1)
		s := 0.0
		for _, x := range v[a:b] {
			s += x
			lo[i], hi[i] = math.Min(lo[i], x), math.Max(hi[i], x)
		}
		mid[i] = s / float64(b-a)
	}
	return
}

// LineTops gives each line's top dot row per braille dot column.
func LineTops(gr render.Rect, lines []Line, sc Scale) [][]int {
	n, dots := gr.W*2, gr.H*4
	out := make([][]int, len(lines))
	for li, l := range lines {
		_, _, hi := ToDots(l.Vals, n)
		out[li] = make([]int, n)
		for x := range hi {
			out[li][x] = max(0, min(dots-1, int(math.Round(sc.Frac(hi[x])*float64(dots-1)))))
		}
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// ---------- braille / sextant ----------

var (
	leftBits  = [4]rune{0x01, 0x02, 0x04, 0x40} // braille dot rows, top → bottom
	rightBits = [4]rune{0x08, 0x10, 0x20, 0x80}
)

func drawBraille(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int {
	return drawSub(c, gr, lines, sc, 4, func(on [2][4]bool) rune {
		var bits rune
		for r := 0; r < 4; r++ {
			if on[0][r] {
				bits |= leftBits[r]
			}
			if on[1][r] {
				bits |= rightBits[r]
			}
		}
		return 0x2800 + bits
	})
}

func drawSextant(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int {
	return drawSub(c, gr, lines, sc, 3, func(on [2][4]bool) rune {
		n := 0
		for r := 0; r < 3; r++ {
			if on[0][r] {
				n |= 1 << (r * 2)
			}
			if on[1][r] {
				n |= 1 << (r*2 + 1)
			}
		}
		switch n {
		case 0:
			return ' '
		case 21:
			return '▌'
		case 42:
			return '▐'
		case 63:
			return '█'
		}
		i := n - 1
		if n > 21 {
			i--
		}
		if n > 42 {
			i--
		}
		return rune(0x1FB00 + i)
	})
}

// drawSub is the dot-grid renderer: 2 dot columns and sub dot rows per
// cell; glyph turns a cell's dots (rows top to bottom) into a rune.
func drawSub(c *render.Canvas, gr render.Rect, lines []Line, sc Scale, sub int, glyph func([2][4]bool) rune) [][]int {
	n, dots := gr.W*2, gr.H*sub
	owner := make([][]int8, n)
	for x := range owner {
		owner[x] = make([]int8, dots)
		for d := range owner[x] {
			owner[x][d] = -1
		}
	}
	toY := func(v float64) int {
		return max(0, min(dots-1, int(math.Round(sc.Frac(v)*float64(dots-1)))))
	}
	tops := make([][]int, len(lines))
	for li, l := range lines {
		mid, lo, hi := ToDots(l.Vals, n)
		tops[li] = make([]int, n)
		px, py := -1, 0
		for x := 0; x < n; x++ {
			y := toY(mid[x])
			tops[li][x] = toY(hi[x])
			for d := toY(lo[x]); d <= toY(hi[x]); d++ {
				owner[x][d] = int8(li)
			}
			if px >= 0 { // Bresenham from the previous point
				x0, y0, x1, y1 := px, py, x, y
				dx, dy := x1-x0, -abs(y1-y0)
				sy := 1
				if y0 > y1 {
					sy = -1
				}
				e := dx + dy
				for {
					owner[x0][y0] = int8(li)
					if x0 == x1 && y0 == y1 {
						break
					}
					if e2 := 2 * e; e2 >= dy {
						e += dy
						x0++
					} else {
						e += dx
						y0 += sy
					}
				}
			}
			px, py = x, y
		}
	}

	// gradient area fill: background fades from the line down to the axis
	for li, l := range lines {
		if !l.Fill {
			continue
		}
		for cx := 0; cx < gr.W; cx++ {
			ld := max(tops[li][cx*2], tops[li][cx*2+1])
			lineRow, part := ld/sub, float64(ld%sub+1)/float64(sub+1)
			for row := 0; row <= lineRow && row < gr.H; row++ {
				near := float64(row+1) / float64(lineRow+1)
				col := l.G.At((float64(row) + 0.5) / float64(gr.H))
				a := 0.04 + 0.26*near*near
				if row == lineRow {
					a *= part // the line's cell is only partly under it
				}
				c.Paint(gr.X+cx, gr.Y+gr.H-1-row, render.Lerp(render.Bg, col, a))
			}
		}
	}

	// glyphs: the front-most line owning most dots colors the cell
	for cx := 0; cx < gr.W; cx++ {
		for row := 0; row < gr.H; row++ {
			var on [2][4]bool
			any := false
			votes := make([]int, len(lines))
			for k := 0; k < sub; k++ {
				d := row*sub + k
				for i := 0; i < 2; i++ {
					if o := owner[cx*2+i][d]; o >= 0 {
						on[i][sub-1-k] = true
						votes[o]++
						any = true
					}
				}
			}
			if !any {
				continue
			}
			best := -1
			for li, v := range votes {
				if v > 0 && (best < 0 || v >= votes[best]) {
					best = li
				}
			}
			c.Set(gr.X+cx, gr.Y+gr.H-1-row, glyph(on), lines[best].G.At((float64(row)+0.5)/float64(gr.H)), false)
		}
	}
	for li := range tops { // overlays work in braille dot rows
		for x := range tops[li] {
			tops[li][x] = tops[li][x] * 4 / sub
		}
	}
	return tops
}

// ---------- glow ----------

// drawGlow is braille with a soft halo whose strength falls off with the
// distance from each cell to the line (a Gaussian).
func drawGlow(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int {
	tops := drawBraille(c, gr, lines, sc)
	for li, l := range lines {
		strength := 0.10
		if l.Fill || li == 0 {
			strength = 0.20
		}
		mid, _, _ := ToDots(l.Vals, gr.W*2)
		for cx := 0; cx < gr.W; cx++ {
			ly := sc.Frac((mid[cx*2]+mid[cx*2+1])/2) * float64(gr.H*4-1)
			for row := 0; row < gr.H; row++ {
				d := math.Abs(float64(row*4)+1.5-ly) / 4
				a := strength * math.Exp(-d*d/0.9)
				if a < 0.01 {
					continue
				}
				if p := c.At(gr.X+cx, gr.Y+gr.H-1-row); p != nil {
					p.BG = render.Lerp(p.BG, l.G.At(ly/float64(gr.H*4)), a)
				}
			}
		}
	}
	return tops
}

// ---------- blocks ----------

var eighths = []rune(" ▁▂▃▄▅▆▇█")

// drawBlocks draws filled series as an eighth-block area (bright at the top
// edge, fading toward the axis); other series as braille lines on top.
func drawBlocks(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int {
	var rest []Line
	for _, l := range lines {
		if !l.Fill {
			rest = append(rest, l)
			continue
		}
		vals := Monotone(l.Vals, gr.W)
		if len(l.Vals) > gr.W {
			vals, _, _ = ToDots(l.Vals, gr.W)
		}
		for cx, v := range vals {
			h := int(math.Round(math.Max(0, sc.Frac(v)) * float64(gr.H*8)))
			full, frac := h/8, h%8
			for row := 0; row <= min(full, gr.H-1); row++ {
				ch := '█'
				if row == full {
					if frac == 0 {
						break
					}
					ch = eighths[frac]
				}
				t := (float64(row) + 0.5) / float64(gr.H)
				near := float64(row+1) / float64(full+1)
				col := render.Lerp(render.Bg, l.G.At(t), 0.25+0.75*near*near)
				y := gr.Y + gr.H - 1 - row
				c.Set(gr.X+cx, y, ch, col, false)
				if ch == '█' {
					c.Paint(gr.X+cx, y, col) // lines drawn over it keep the area behind them
				}
			}
		}
	}
	if len(rest) > 0 {
		drawBraille(c, gr, rest, sc)
	}
	return LineTops(gr, lines, sc)
}

// ---------- hd: anti-aliased half-block pixels ----------

// drawHD rasterizes at 4×4 supersampling into one column by two rows of
// pixels per cell, then emits ▀ cells (fg = top pixel, bg = bottom pixel).
func drawHD(c *render.Canvas, gr render.Rect, lines []Line, sc Scale) [][]int {
	const S = 4
	pw, ph := gr.W, gr.H*2
	hw, hh := pw*S, ph*S
	px := make([]render.RGB, pw*ph) // row 0 = bottom
	for i := range px {
		px[i] = render.Bg
	}
	for k := 0; k <= 4; k++ { // hairline grid on pixel rows
		y := int(math.Round(float64(k) / 4 * float64(ph-1)))
		col := render.Lerp(render.Bg, render.Grid, 0.55)
		if k == 0 {
			col = render.Lerp(render.Grid, render.Border, 0.5)
		}
		for x := 0; x < pw; x++ {
			px[y*pw+x] = col
		}
	}
	cov := make([]float64, pw*ph)
	accum := func(x, y int, a float64) {
		if x >= 0 && y >= 0 && x < hw && y < hh {
			cov[(y/S)*pw+x/S] += a / (S * S)
		}
	}
	for _, l := range lines {
		ys := Monotone(l.Vals, hw)
		if len(l.Vals) > hw/S {
			mid, _, _ := ToDots(l.Vals, hw/S)
			ys = Monotone(mid, hw)
		}
		for i := range ys {
			ys[i] = math.Max(0, sc.Frac(ys[i])) * float64(hh-1)
		}
		lineAt := make([]float64, pw)
		for x := 0; x < pw; x++ {
			lineAt[x] = ys[x*S+S/2] / S
		}
		if l.Fill {
			for x := 0; x < hw; x++ {
				for y := 0; y <= int(ys[x]); y++ {
					accum(x, y, 1)
				}
			}
			for i, a := range cov {
				if a > 0 {
					y, x := i/pw, i%pw
					near := (float64(y) + 0.5) / math.Max(1, lineAt[x])
					col := l.G.At(float64(y) / float64(ph))
					px[i] = render.Lerp(px[i], col, math.Min(1, a)*(0.05+0.30*near*near))
				}
				cov[i] = 0
			}
		}
		for _, pass := range []struct{ r, a float64 }{{2.2 * S, 0.22}, {0.55 * S, 1}} {
			for x := 0; x < hw; x++ {
				a, b := ys[x], ys[max(0, x-1)]
				lo, hi := math.Min(a, b)-pass.r, math.Max(a, b)+pass.r
				for y := int(math.Floor(lo)); y <= int(math.Ceil(hi)); y++ {
					w := 1.0
					if fy := float64(y); fy < lo {
						w = 1 - (lo - fy)
					} else if fy > hi {
						w = 1 - (fy - hi)
					}
					if pass.r > S {
						d := math.Max(0, math.Max(lo+pass.r-float64(y), float64(y)-(hi-pass.r)))
						w *= 1 - d/pass.r
					}
					if w > 0 {
						accum(x, y, w)
					}
				}
			}
			for i, a := range cov {
				if a > 0 {
					px[i] = render.Lerp(px[i], l.G.At(float64(i/pw)/float64(ph)), math.Min(1, a)*pass.a)
				}
				cov[i] = 0
			}
		}
	}
	for row := 0; row < gr.H; row++ {
		for x := 0; x < pw; x++ {
			lo, hi := px[(row*2)*pw+x], px[(row*2+1)*pw+x]
			y := gr.Y + gr.H - 1 - row
			c.Set(gr.X+x, y, '▀', hi, false)
			c.Paint(gr.X+x, y, lo)
		}
	}
	return LineTops(gr, lines, sc)
}
