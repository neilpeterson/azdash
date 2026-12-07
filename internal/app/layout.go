package app

import (
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/widgets"
)

// layout flows the panes into rows (two columns when wide enough; `width:
// full` panes get their own row; a short last row spans the width) and
// sizes rows: fixed `height:` rows keep it, the rest share the screen, or
// keep MinHeight and scroll when they'd be shorter.
func layoutPanes(panes []config.Pane, kind func(string) (widgets.Kind, bool), dw, vh int) ([]render.Rect, int) {
	type row struct {
		idx   []int
		fixed int
	}
	cols := 1
	if dw >= 100 {
		cols = 2
	}
	var rows []row
	var cur []int
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, row{idx: cur})
			cur = nil
		}
	}
	for i, p := range panes {
		if p.Width == "full" || cols == 1 {
			flush()
			rows = append(rows, row{idx: []int{i}})
			continue
		}
		cur = append(cur, i)
		if len(cur) == cols {
			flush()
		}
	}
	flush()
	nFlex, sumFixed := 0, 0
	for ri := range rows {
		for _, i := range rows[ri].idx {
			rows[ri].fixed = max(rows[ri].fixed, panes[i].Height)
		}
		if rows[ri].fixed > 0 {
			sumFixed += rows[ri].fixed
		} else {
			nFlex++
		}
	}
	vh -= rowGap * max(0, len(rows)-1)
	flexH, extra := 0, 0
	if nFlex > 0 {
		flexH = (vh - sumFixed) / nFlex
		if flexH < config.MinHeight {
			flexH = max(config.MinHeight, vh/2)
		} else {
			extra = vh - sumFixed - flexH*nFlex
		}
	}
	rects := make([]render.Rect, len(panes))
	y := 0
	for _, r := range rows {
		h := r.fixed
		if h == 0 {
			h = flexH
			if extra > 0 { // spread the remainder so rows fill the screen
				h++
				extra--
			}
		}
		n := len(r.idx)
		avail := dw - 2*edgeMargin - colGap*(n-1)
		for k, i := range r.idx {
			x0, x1 := edgeMargin+avail*k/n+colGap*k, edgeMargin+avail*(k+1)/n+colGap*k
			rects[i] = render.Rect{X: x0, Y: y, W: x1 - x0, H: h}
		}
		y += h + rowGap
	}
	y -= rowGap
	return rects, max(y, vh+rowGap*max(0, len(rows)-1))
}

