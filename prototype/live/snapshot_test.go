package main

// Renders a canvas to a PNG (approximating terminal glyphs) so chart styles
// can be compared visually: AZDASH_SNAP=/path/out.png go test -run TestSnapshot

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"
	"time"
)

func snapshot(c *canvas, path string) error {
	const cw, ch = 8, 16
	img := image.NewRGBA(image.Rect(0, 0, c.w*cw, c.h*ch))
	rgba := func(c rgb) color.RGBA { return color.RGBA{c.r, c.g, c.b, 255} }
	fill := func(x0, y0, x1, y1 int, col rgb) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, rgba(col))
			}
		}
	}
	for cy := 0; cy < c.h; cy++ {
		for cx := 0; cx < c.w; cx++ {
			cl := c.cells[cy*c.w+cx]
			X, Y := cx*cw, cy*ch
			fill(X, Y, X+cw, Y+ch, cl.bg)
			r := cl.ch
			switch {
			case r == '▀':
				fill(X, Y, X+cw, Y+ch/2, cl.fg)
			case r == '█':
				fill(X, Y, X+cw, Y+ch, cl.fg)
			case r >= '▁' && r <= '▇':
				h := int(r-'▁'+1) * ch / 8
				fill(X, Y+ch-h, X+cw, Y+ch, cl.fg)
			case r == '▌':
				fill(X, Y, X+cw/2, Y+ch, cl.fg)
			case r == '▐':
				fill(X+cw/2, Y, X+cw, Y+ch, cl.fg)
			case r >= 0x1FB00 && r <= 0x1FB3B:
				i := int(r - 0x1FB00)
				n := i + 1
				if n >= 21 {
					n++
				}
				if n >= 42 {
					n++
				}
				for b := 0; b < 6; b++ {
					if n&(1<<b) != 0 {
						col, row := b%2, b/2
						fill(X+col*cw/2, Y+row*ch/3, X+(col+1)*cw/2, Y+(row+1)*ch/3+boolInt(row == 2), cl.fg)
					}
				}
			case r >= 0x2800 && r <= 0x28FF:
				bits := r - 0x2800
				for k := 0; k < 4; k++ {
					for i, b := range []rune{leftBits[k], rightBits[k]} {
						if bits&b != 0 {
							dx, dy := float64(X)+2+float64(i)*4, float64(Y)+2+float64(k)*4
							for y := int(dy) - 2; y <= int(dy)+2; y++ {
								for x := int(dx) - 2; x <= int(dx)+2; x++ {
									if math.Hypot(float64(x)-dx, float64(y)-dy) <= 1.4 {
										img.SetRGBA(x, y, rgba(cl.fg))
									}
								}
							}
						}
					}
				}
			case r == '─' || r == '━' || r == '╭' || r == '╮' || r == '╰' || r == '╯':
				t := 1
				if r == '━' {
					t = 2
				}
				fill(X, Y+ch/2, X+cw, Y+ch/2+t, cl.fg)
			case r == '│' || r == '┃':
				fill(X+cw/2, Y, X+cw/2+1, Y+ch, cl.fg)
			case r != ' ':
				fill(X+2, Y+5, X+cw-2, Y+ch-4, lerp(cl.bg, cl.fg, 0.55)) // text as a soft block
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestSnapshot(t *testing.T) {
	path := os.Getenv("AZDASH_SNAP")
	if path == "" {
		t.Skip("set AZDASH_SNAP to write a PNG")
	}
	now := time.Now().UTC().Truncate(time.Minute)
	v, e := make([]float64, 48), make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 30000*math.Sin(float64(i)/4) + 12000*math.Sin(float64(i)*1.3)
		e[i] = 9000 + 6000*math.Sin(float64(i)/2)
	}
	cache := map[key]series{}
	var panes []pane
	for i := range styles {
		cache[key{i, 1}] = series{pane: i, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M",
			grainD: 5 * time.Minute, n: 48, fetched: time.Now(), dims: map[string][]float64{"2xx": v, "4xx": e}}
		panes = append(panes, pane{title: "apim", name: "apim", metric: "Requests", splitDim: "x"})
	}
	m := &model{w: 150, h: 66, rangeIdx: 1, hover: -1, panes: panes, cache: cache, loading: map[key]bool{}}
	m.View()
	if err := snapshot(m.lastCanvas, path); err != nil {
		t.Fatal(err)
	}
}

// TestPixelSnapshot writes the pixels style's raw image:
// AZDASH_PIX=/path/out.png go test -run TestPixelSnapshot
func TestPixelSnapshot(t *testing.T) {
	path := os.Getenv("AZDASH_PIX")
	if path == "" {
		t.Skip("set AZDASH_PIX to write a PNG")
	}
	v, e := make([]float64, 48), make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 30000*math.Sin(float64(i)/4) + 12000*math.Sin(float64(i)*1.3)
		e[i] = 9000 + 6000*math.Sin(float64(i)/2)
	}
	lines := []line{{key: "2xx", vals: v, g: gTheme, fill: true}, {key: "4xx", vals: e, g: flat(col4xx)}}
	top, _ := niceZero(200000)
	img := rasterize(lines, top, 70*16, 24*32, 24, 2) // retina-sized cells
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Now()
	png.Encode(f, img)
	t.Logf("tx size %d bytes, encode %v", len(transmit(1, img)), time.Since(start))
}
