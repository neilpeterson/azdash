package main

// Pane selection and full-screen drill-in.
//
//	click or [ ]   select a pane (its border lights up)
//	enter, f       full screen the selected pane; [ ] then flips between panes
//	double-click   full screen the clicked pane
//	esc            back to the dashboard

import "time"

type paneSel struct {
	on        bool
	pos       int  // index into model.order; len(order) = the table
	full      bool // drilled in
	lastClick time.Time
	lastPos   int
	tall      []rect // pane rects in scroll space, by order position (last frame)
	screen    []rect // pane rects on screen, by order position (last frame)
}

// nSel is how many panes [ ] cycles through: the charts, then the table.
func (m *model) nSel() int {
	if m.logs != nil {
		return len(m.order) + 1
	}
	return len(m.order)
}

// tableSel reports whether the table pane is the selected one.
func (m *model) tableSel() bool {
	return m.sel.on && m.logs != nil && m.sel.pos == len(m.order)
}

func (m *model) selectPane(pos int) {
	n := m.nSel()
	if n == 0 {
		return
	}
	m.sel.on = true
	m.sel.pos = (pos%n + n) % n
	if !m.sel.full {
		m.ensureVisible(m.sel.pos)
	}
}

func (m *model) moveSel(d int) {
	if !m.sel.on {
		m.selectPane(0) // first press just shows the selection
		return
	}
	m.selectPane(m.sel.pos + d)
}

func (m *model) toggleFull() {
	if !m.sel.on {
		m.selectPane(0)
	}
	m.sel.full = !m.sel.full
	m.hover = -1
	if !m.sel.full {
		m.ensureVisible(m.sel.pos)
	}
}

// ensureVisible scrolls so the pane at pos is on screen.
func (m *model) ensureVisible(pos int) {
	if pos >= len(m.sel.tall) {
		return
	}
	r, viewH := m.sel.tall[pos], m.h-1
	if r.y < m.scroll {
		m.scroll = r.y
	} else if r.y+r.h > m.scroll+viewH {
		m.scroll = r.y + r.h - viewH
	}
	m.scroll = max(0, m.scroll) // View clamps the bottom; maxScroll may be stale here
}

// clickPane selects the pane under (x, y); a second click within 400ms
// drills in (or back out). It reports whether that was a double-click.
func (m *model) clickPane(x, y int) bool {
	for pos, r := range m.sel.screen {
		if !r.contains(x, y) {
			continue
		}
		double := m.sel.on && pos == m.sel.lastPos && time.Since(m.sel.lastClick) < 400*time.Millisecond
		m.sel.lastClick, m.sel.lastPos = time.Now(), pos
		if m.sel.full {
			pos = m.sel.pos // only one pane on screen
		}
		m.sel.on, m.sel.pos = true, pos
		if double {
			m.sel.lastClick = time.Time{}
			m.toggleFull()
		}
		return double
	}
	return false
}

// selected reports whether pane index pi is the selected one.
func (m *model) selected(pi int) bool {
	return m.sel.on && m.sel.pos < len(m.order) && m.order[m.sel.pos] == pi
}

// posOf returns pane index pi's position in the layout order.
func (m *model) posOf(pi int) int {
	for i, p := range m.order {
		if p == pi {
			return i
		}
	}
	return pi
}
