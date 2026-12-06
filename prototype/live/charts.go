package main

// Chart styles to compare side by side. Each pane gets one (s cycles
// "mixed" and each style on every pane). All styles share the data path
// (monotone interpolation, min/max envelope) and differ in how pixels
// become terminal cells:
//
//	braille  2×4 dots per cell, crisp 1-dot lines (the original)
//	glow     braille plus a soft neon halo painted in background colors
//	blocks   eighth-block area chart (▁▂▃▄▅▆▇█): 1/8-cell vertical precision
//	hd       half-block pixels (▀ with fg = top, bg = bottom) with 4×4
//	         supersampled anti-aliased lines, gradient fill and a glow
//	sextant  2×3 solid sub-cells (Unicode 13 legacy computing); solid, not dotted
//	pixels   a real anti-aliased image via the Kitty graphics protocol

import (
	"math"
	"time"
)

type chartStyle struct {
	name string
	draw func(c *canvas, gr rect, lines []line, top float64) [][]int
}

var styles = []chartStyle{
	{"pixels", (*canvas).chartHD}, // kitty graphics image; hd when unsupported (see pixels.go)
	{"hd", (*canvas).chartHD},
	{"glow", (*canvas).chartGlow},
	{"blocks", (*canvas).chartBlocks},
	{"sextant", (*canvas).chartSextant},
	{"braille", (*canvas).chart},
}

// styleFor returns the style for the pane at order position pos.
func (m *model) styleFor(pos int) chartStyle {
	if m.styleMode > 0 {
		return styles[m.styleMode-1]
	}
	return styles[pos%len(styles)]
}

func (m *model) styleLabel() string {
	if m.styleMode > 0 {
		return styles[m.styleMode-1].name
	}
	return "mixed"
}

func (m *model) cycleStyle() { m.styleMode = (m.styleMode + 1) % (len(styles) + 1) }

// ---------- shared ----------

// lineTops gives each line's top dot-row per braille dot column (0..h*4-1),
// which overlays and value tags use regardless of style.
func lineTops(gr rect, lines []line, top float64) [][]int {
	n, dots := gr.w*2, gr.h*4
	out := make([][]int, len(lines))
	for li, l := range lines {
		_, _, hi := toDots(l.vals, n)
		out[li] = make([]int, n)
		for x := range hi {
			out[li][x] = max(0, min(dots-1, int(math.Round(hi[x]/top*float64(dots-1)))))
		}
	}
	return out
}

// ---------- braille / sextant ----------

// chart draws gradient fills and crisp braille lines into gr, on a 0..top
// scale. It returns each line's dot-row per dot column for overlays.
func (c *canvas) chart(gr rect, lines []line, top float64) [][]int {
	return c.chartSub(gr, lines, top, 4, func(on [2][4]bool) rune {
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

// chartSextant uses 2×3 solid sub-cells.
func (c *canvas) chartSextant(gr rect, lines []line, top float64) [][]int {
	return c.chartSub(gr, lines, top, 3, func(on [2][4]bool) rune {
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

// chartSub is the dot-grid renderer: 2 dot columns and sub dot rows per
// cell; glyph turns a cell's dots (rows top to bottom) into a rune.
func (c *canvas) chartSub(gr rect, lines []line, top float64, sub int, glyph func([2][4]bool) rune) [][]int {
	n, dots := gr.w*2, gr.h*sub
	owner := make([][]int8, n)
	for x := range owner {
		owner[x] = make([]int8, dots)
		for d := range owner[x] {
			owner[x][d] = -1
		}
	}
	toY := func(v float64) int {
		return max(0, min(dots-1, int(math.Round(v/top*float64(dots-1)))))
	}
	tops := make([][]int, len(lines))
	for li, l := range lines {
		mid, lo, hi := toDots(l.vals, n)
		tops[li] = make([]int, n)
		px, py := -1, 0
		for x := 0; x < n; x++ {
			y := toY(mid[x])
			tops[li][x] = toY(hi[x])
			for d := toY(lo[x]); d <= toY(hi[x]); d++ { // envelope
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

	// gradient area fill: background color fades from the line down to the axis
	for li, l := range lines {
		if !l.fill {
			continue
		}
		for cx := 0; cx < gr.w; cx++ {
			ld := max(tops[li][cx*2], tops[li][cx*2+1])
			lineRow, part := ld/sub, float64(ld%sub+1)/float64(sub+1)
			for row := 0; row <= lineRow && row < gr.h; row++ {
				near := float64(row+1) / float64(lineRow+1) // 1 just under the line
				col := l.g.at((float64(row) + 0.5) / float64(gr.h))
				a := 0.04 + 0.26*near*near
				if row == lineRow {
					a *= part // the line's cell is only partly under it
				}
				c.paint(gr.x+cx, gr.y+gr.h-1-row, lerp(colBg, col, a))
			}
		}
	}

	// glyphs: the front-most line owning most dots colors the cell
	for cx := 0; cx < gr.w; cx++ {
		for row := 0; row < gr.h; row++ {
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
			c.set(gr.x+cx, gr.y+gr.h-1-row, glyph(on), lines[best].g.at((float64(row)+0.5)/float64(gr.h)), false)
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

// chartGlow is braille with a soft halo: background tint around each line
// cell fading over two rows, brighter for the main series.
func (c *canvas) chartGlow(gr rect, lines []line, top float64) [][]int {
	tops := c.chart(gr, lines, top)
	for li, l := range lines {
		strength := 0.10
		if l.fill || li == 0 {
			strength = 0.20
		}
		mid, _, _ := toDots(l.vals, gr.w*2)
		for cx := 0; cx < gr.w; cx++ {
			ly := (mid[cx*2] + mid[cx*2+1]) / 2 / top * float64(gr.h*4-1) // line height in dots
			for row := 0; row < gr.h; row++ {
				d := math.Abs(float64(row*4)+1.5-ly) / 4 // distance in cells
				a := strength * math.Exp(-d*d/0.9)
				if a < 0.01 {
					continue
				}
				if p := c.at(gr.x+cx, gr.y+gr.h-1-row); p != nil {
					p.bg = lerp(p.bg, l.g.at(ly/float64(gr.h*4)), a)
				}
			}
		}
	}
	return tops
}

// ---------- blocks ----------

var eighths = []rune(" ▁▂▃▄▅▆▇█")

// chartBlocks draws filled series as an eighth-block area (bright at the
// top edge, fading toward the axis); other series as braille lines on top.
func (c *canvas) chartBlocks(gr rect, lines []line, top float64) [][]int {
	var rest []line
	for _, l := range lines {
		if !l.fill {
			rest = append(rest, l)
			continue
		}
		vals := monotone(l.vals, gr.w)
		if len(l.vals) > gr.w {
			vals, _, _ = toDots(l.vals, gr.w)
		}
		for cx, v := range vals {
			h := int(math.Round(math.Max(0, v) / top * float64(gr.h*8)))
			full, frac := h/8, h%8
			for row := 0; row <= min(full, gr.h-1); row++ {
				ch := '█'
				if row == full {
					if frac == 0 {
						break
					}
					ch = eighths[frac]
				}
				t := (float64(row) + 0.5) / float64(gr.h)
				near := float64(row+1) / float64(full+1)
				col := lerp(colBg, l.g.at(t), 0.25+0.75*near*near)
				y := gr.y + gr.h - 1 - row
				c.set(gr.x+cx, y, ch, col, false)
				if ch == '█' {
					c.paint(gr.x+cx, y, col) // so lines drawn over it keep the area behind them
				}
			}
		}
	}
	if len(rest) > 0 {
		c.chart(gr, rest, top)
	}
	return lineTops(gr, lines, top)
}

// ---------- hd: anti-aliased half-block pixels ----------

// chartHD rasterizes at 4×4 supersampling into a pixel grid of one column by
// two rows per cell (pixels come out roughly square), then emits ▀ cells
// with the top pixel as foreground and the bottom pixel as background.
func (c *canvas) chartHD(gr rect, lines []line, top float64) [][]int {
	const S = 4
	pw, ph := gr.w, gr.h*2
	hw, hh := pw*S, ph*S
	px := make([]rgb, pw*ph) // row 0 = bottom
	for i := range px {
		px[i] = colBg
	}
	// hairline grid on pixel rows
	for k := 0; k <= 4; k++ {
		y := int(math.Round(float64(k) / 4 * float64(ph-1)))
		col := lerp(colBg, colGrid, 0.55)
		if k == 0 {
			col = lerp(colGrid, colBorder, 0.5)
		}
		for x := 0; x < pw; x++ {
			px[y*pw+x] = col
		}
	}
	cov := make([]float64, pw*ph)
	accum := func(x, y int, a float64) { // hi-res sample -> pixel coverage
		if x >= 0 && y >= 0 && x < hw && y < hh {
			cov[(y/S)*pw+x/S] += a / (S * S)
		}
	}
	for _, l := range lines {
		ys := monotone(l.vals, hw)
		if len(l.vals) > hw/S {
			mid, _, _ := toDots(l.vals, hw/S)
			ys = monotone(mid, hw)
		}
		for i := range ys {
			ys[i] = math.Max(0, ys[i]) / top * float64(hh-1)
		}
		lineAt := make([]float64, pw) // line height per pixel column, in pixels
		for x := 0; x < pw; x++ {
			lineAt[x] = ys[x*S+S/2] / S
		}
		if l.fill { // gradient area, brighter toward the line
			for x := 0; x < hw; x++ {
				for y := 0; y <= int(ys[x]); y++ {
					accum(x, y, 1)
				}
			}
			for i, a := range cov {
				if a > 0 {
					y, x := i/pw, i%pw
					near := (float64(y) + 0.5) / math.Max(1, lineAt[x])
					col := l.g.at(float64(y) / float64(ph))
					px[i] = lerp(px[i], col, math.Min(1, a)*(0.05+0.30*near*near))
				}
				cov[i] = 0
			}
		}
		// glow, then the line itself: spans between neighbouring samples,
		// thickened by r sub-pixels, so steep parts stay connected
		for _, pass := range []struct {
			r float64
			a float64
		}{{2.2 * S, 0.22}, {0.55 * S, 1}} {
			for x := 0; x < hw; x++ {
				a, b := ys[x], ys[max(0, x-1)]
				lo, hi := math.Min(a, b)-pass.r, math.Max(a, b)+pass.r
				for y := int(math.Floor(lo)); y <= int(math.Ceil(hi)); y++ {
					w := 1.0
					if fy := float64(y); fy < lo { // soft edges
						w = 1 - (lo - fy)
					} else if fy > hi {
						w = 1 - (fy - hi)
					}
					if pass.r > S { // glow falls off with distance
						d := math.Max(0, math.Max(lo+pass.r-float64(y), float64(y)-(hi-pass.r)))
						w *= 1 - d/pass.r
					}
					if w > 0 {
						accum(x, y, w)
					}
				}
			}
			alpha := pass.a
			for i, a := range cov { // color by height, like the other styles
				if a > 0 {
					px[i] = lerp(px[i], l.g.at(float64(i/pw)/float64(ph)), math.Min(1, a)*alpha)
				}
				cov[i] = 0
			}
		}
	}
	for row := 0; row < gr.h; row++ {
		for x := 0; x < pw; x++ {
			lo, hi := px[(row*2)*pw+x], px[(row*2+1)*pw+x]
			y := gr.y + gr.h - 1 - row
			c.set(gr.x+x, y, '▀', hi, false)
			c.paint(gr.x+x, y, lo)
		}
	}
	return lineTops(gr, lines, top)
}

// ---------- draw-in animation ----------

const animDur = 650 * time.Millisecond

// grow scales values up from the axis for a pane whose data just arrived.
func (m *model) grow(k key, vals []float64) []float64 {
	t0, ok := m.born[k]
	if !ok {
		return vals
	}
	f := float64(time.Since(t0)) / float64(animDur)
	if f >= 1 {
		return vals
	}
	e := 1 - math.Pow(1-f, 3)
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = v * e
	}
	return out
}

func (m *model) animating() bool {
	for _, t := range m.born {
		if time.Since(t) < animDur {
			return true
		}
	}
	return false
}
