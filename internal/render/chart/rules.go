package chart

import (
	"math"

	"github.com/neilpeterson/termetry/internal/render"
)

// Rule is a threshold: a dotted horizontal rule at Value, tagged Label in
// the right gutter.
type Rule struct {
	Value float64
	Label string
	Color render.RGB
}

// ruleRow is where v falls: the cell row in gr and the braille dot row in
// that cell (0 = top). on is false when v is off the axis; above says
// which side.
func ruleRow(gr render.Rect, sc Scale, v float64) (y, dot int, on, above bool) {
	f := sc.Frac(v)
	if sc.Top <= sc.Lo || f > 1 || f < 0 || math.IsNaN(f) {
		return 0, 0, false, f > 1
	}
	d := max(0, min(gr.H*4-1, int(math.Round(f*float64(gr.H*4-1)))))
	return gr.Y + gr.H - 1 - d/4, 3 - d%4, true, false
}

// Rules draws threshold rules over the graph: braille, every other dot, in
// each rule's color. They sit behind the series (cells a line's top passes
// through are left alone, and so are any cells holding a series glyph) and
// over the fill (a cell's background is kept), in every style: a blank or
// grid cell, a blocks area cell (█) and an hd pixel cell (▀) take the dots.
// A rule off the axis isn't drawn; the axis is never stretched for one.
func Rules(c *render.Canvas, gr render.Rect, sc Scale, rules []Rule, tops [][]int) {
	if gr.W <= 0 || gr.H <= 0 {
		return
	}
	mine := map[[2]int]bool{} // cells a rule drew, which another rule may share
	for _, r := range rules {
		y, dot, on, _ := ruleRow(gr, sc, r.Value)
		if !on {
			continue
		}
		row := gr.Y + gr.H - 1 - y
		for cx := 0; cx < gr.W; cx++ {
			if lineIn(tops, cx, row) {
				continue
			}
			x := gr.X + cx
			p := c.At(x, y)
			if p == nil {
				continue
			}
			bits := leftBits[dot]
			switch ch := p.Ch; {
			case mine[[2]int{x, y}]:
				bits |= ch - 0x2800
			case ch == ' ' || ch == '─' || ch == '━' || ch == '█':
			case ch == '▀': // hd: the cell's two pixels blend into its background
				p.BG = render.Lerp(p.FG, p.BG, 0.5)
			default:
				continue // a series glyph
			}
			mine[[2]int{x, y}] = true
			p.Ch, p.FG, p.Bold, p.Link = 0x2800+bits, r.Color, false, ""
		}
	}
}

// lineIn reports whether any line's top is in cell row row (from the
// bottom) of cell column cx.
func lineIn(tops [][]int, cx, row int) bool {
	for _, t := range tops {
		for _, i := range []int{cx * 2, cx*2 + 1} {
			if i < len(t) && t[i]/4 == row {
				return true
			}
		}
	}
	return false
}

// RuleTags writes each rule's dim value tag in the right gutter at x, level
// with its rule. A row already used (a last-value tag) wins: the rule's tag
// is left out. A rule above the axis has its tag at the top edge with ↑; one
// below the axis has none.
func RuleTags(c *render.Canvas, x int, gr render.Rect, sc Scale, rules []Rule, used map[int]bool) {
	for i := len(rules) - 1; i >= 0; i-- { // highest first, for the top edge
		r := rules[i]
		y, _, on, above := ruleRow(gr, sc, r.Value)
		mark := ' '
		switch {
		case above:
			y, mark = gr.Y, '↑'
		case !on:
			continue
		}
		if used[y] {
			continue
		}
		used[y] = true
		c.Set(x, y, mark, r.Color, false)
		c.Text(x+1, y, r.Label, r.Color, false)
	}
}
