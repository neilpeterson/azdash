package app

import (
	"fmt"
	"math"
	"time"

	"github.com/neilpeterson/azdash/internal/catalog"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/theme"
	"github.com/neilpeterson/azdash/internal/widgets"
)

// Spacing around panes: a blank column at each screen edge (the right one
// holds the scrollbar), a gap between side-by-side panes and a blank row
// between pane rows.
const edgeMargin, colGap, rowGap = 1, 2, 1

// MinW and MinH are the smallest usable terminal.
const MinW, MinH = 100, 18

// layout flows the panes into rows (two columns when wide enough; `width:
// full` panes get their own row; a short last row spans the width) and
// sizes rows: fixed `height:` rows keep it, the rest share the screen, or
// keep MinHeight and scroll when they'd be shorter.
func (m *Model) layout(dw, vh int) ([]render.Rect, int) {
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
	for i, p := range m.dash.Panes {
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
			rows[ri].fixed = max(rows[ri].fixed, m.dash.Panes[i].Height)
		}
		if rows[ri].fixed == 0 {
			rows[ri].fixed = m.fitted(rows[ri].idx, dw, vh)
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
	rects := make([]render.Rect, len(m.dash.Panes))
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

// fitted is the height of a row whose panes all fit their content (text):
// the most any of them needs at its width, at most half the pane area vh.
// 0 when a pane in the row doesn't fit its content (the row shares the
// screen).
func (m *Model) fitted(idx []int, dw, vh int) int {
	n := len(idx)
	w := (dw - 2*edgeMargin - colGap*(n-1)) / n
	h := 0
	for _, i := range idx {
		k, ok := catalog.Kind(m.dash.Panes[i].Type)
		if !ok || k.Fit == nil {
			return 0
		}
		h = max(h, k.Fit(m.dash.Panes[i], w))
	}
	return max(1, min(h, vh/2))
}

// View draws the frame.
func (m *Model) View() string {
	if m.w == 0 {
		return ""
	}
	w, h := m.w, m.h
	c := render.NewCanvas(w, h)
	m.canvas = c
	m.o.Pixels.BeginFrame()
	if w < MinW || h < MinH {
		c.Text(1, 1, fmt.Sprintf("terminal too small (need %dx%d)", MinW, MinH), render.Accent, true)
		m.frame = frameInfo{}
		m.o.Pixels.Place(c, 0, render.Rect{}, nil)
		return c.String()
	}
	const top = 2 // the header row, then a blank row
	m.top = top
	vh := h - top
	dw := w
	cw := max(40, min(60, w*30/100))
	if m.o.Chat != nil && m.o.Chat.IsOpen() {
		dw = w - cw // the dashboard narrows at once; the panel slides in over the gap
	}
	m.dw = dw
	if len(m.ps) > 0 && m.sel.pos >= len(m.ps) {
		m.sel.pos = len(m.ps) - 1
	}

	rects, total := m.layout(dw, vh)
	if !m.sel.full {
		m.frame.tall = rects
	}
	scroll := 0
	if m.sel.full {
		total = vh
	} else {
		m.maxScroll = max(0, total-vh)
		m.scroll = max(0, min(m.scroll, m.maxScroll))
		scroll = m.scroll
	}
	dy := top - scroll
	view := render.Rect{X: 0, Y: top, W: dw, H: vh}
	toScreen := func(r render.Rect) render.Rect {
		y0, y1 := max(top, r.Y+dy), min(h, r.Y+r.H+dy)
		return render.Rect{X: r.X, Y: y0, W: r.W, H: max(0, y1-y0)}
	}

	tall := render.NewCanvas(dw, total)
	var occluders []render.Rect
	now := m.o.Now()
	w0 := m.Window()
	var drag *[2]float64
	if m.drag.on {
		drag = &[2]float64{m.drag.a, m.drag.b}
	}
	m.frame.screen = make([]render.Rect, len(m.ps))
	ball := m.ballPane()
	var ballR render.Rect // the disco ball on screen
	for i, p := range m.ps {
		r := rects[i]
		if m.sel.full {
			if i != m.sel.pos {
				continue
			}
			r = render.Rect{X: 0, Y: 0, W: dw, H: vh}
		}
		sr := toScreen(r)
		m.frame.screen[i] = sr
		flash := 0.0
		if t, ok := m.flash[i]; ok {
			if e := now.Sub(t); e < flashFor {
				flash = 1 - float64(e)/float64(flashFor)
			} else {
				delete(m.flash, i)
			}
		}
		p.Draw(tall, r, p.context(widgets.DrawContext{
			Window:   w0,
			Parent:   m.parent(),
			Theme:    m.themeFor(i),
			Style:    m.styleFor(i),
			Pixels:   m.o.Pixels,
			OnScreen: sr.H > 0,
			Occlude: func(o render.Rect) {
				occluders = append(occluders, render.Rect{X: o.X, Y: o.Y + dy, W: o.W, H: o.H})
			},
			Selected: m.sel.on && m.sel.pos == i,
			Full:     m.sel.full,
			Hover:    m.hover,
			Inspect:  !m.noInspect,
			Drag:     drag,
			Hotkey:   i + 1,
			ID:       i,
			Now:      now,
			Flash:    flash,
		}))
		if i == ball {
			if b := render.DiscoBall(tall, r, now.Sub(m.discoAt).Seconds(), float64(m.discoBeat*67)); !b.Empty() {
				ballR = render.Rect{X: b.X, Y: b.Y + dy, W: b.W, H: b.H}
				occluders = append(occluders, ballR)
			}
		}
	}
	c.Blit(tall, 0, top, scroll, vh)
	if !ballR.Empty() { // reflections over every pane, under the panels drawn next
		render.DiscoLight(c, view, ballR, now.Sub(m.discoAt).Seconds(), float64(m.discoBeat*67))
	}
	m.frame.dy, m.frame.view = dy, view

	if m.maxScroll > 0 && !m.sel.full { // scrollbar on the pane area's right edge
		th := max(1, vh*vh/total)
		ty := top + (vh-th)*m.scroll/m.maxScroll
		for y := top; y < h; y++ {
			ch, col := '│', render.Border
			if y >= ty && y < ty+th {
				ch, col = '┃', m.baseTheme().G[0]
			}
			c.Set(dw-1, y, ch, col, false)
		}
	}
	m.header(c, dw)
	if hr := m.drawHelp(c, top); !hr.Empty() {
		occluders = append(occluders, hr)
	}
	if hr := m.drawHistory(c, view); !hr.Empty() {
		occluders = append(occluders, hr)
	}
	if m.o.Chat != nil && m.o.Chat.Visible() { // over the panes, so full screen covers them
		occluders = append(occluders, m.o.Chat.Place(c, render.Rect{X: w - cw, Y: top, W: cw, H: vh}, m.baseTheme()))
	}
	m.frame.occ = occluders
	m.o.Pixels.Place(c, dy, view, occluders)
	if m.o.Chat != nil {
		c.Inject(0, 0, m.o.Chat.TakeOSC()) // clipboard write rides on the header row
	}
	return c.String()
}

// ---------- header ----------

func (m *Model) header(c *render.Canvas, dw int) {
	w := m.w
	x := c.Text(2, 0, "azdash", render.Title, true)
	x = c.Text(x, 0, "  ›  ", render.Dim, false)
	x = c.Text(x, 0, m.dash.Name, render.Text, false)
	if m.o.Demo != nil { // demo mode: built-in data, nothing saved
		x += 2
		for i := range len(" demo ") {
			c.Paint(x+i, 0, render.Lerp(render.Bg, m.baseTheme().G[1], 0.55))
		}
		x = c.Text(x, 0, " demo ", render.Title, true)
	}
	if p := m.selectedPane(); m.sel.full && p != nil {
		x = c.Text(x, 0, "  ›  ", render.Dim, false)
		x = c.Text(x, 0, p.name(), render.Title, true)
	}

	// range tabs on the right
	tabsW := 0
	for _, r := range data.Presets {
		tabsW += len(r.Label) + 3
	}
	tx := w - 1 - tabsW
	for i, r := range data.Presets {
		if i == m.rangeIdx && len(m.zooms) == 0 {
			for k := 0; k < len(r.Label)+2; k++ {
				c.Paint(tx+k, 0, render.Lerp(render.Bg, render.Accent, 0.85))
			}
			c.Text(tx+1, 0, r.Label, render.Title, true)
		} else {
			c.Text(tx+1, 0, r.Label, render.Dim, false)
		}
		tx += len(r.Label) + 3
	}

	status := ""
	switch {
	case m.note != "" && m.o.Now().Sub(m.noteAt) < 4*time.Second:
		status = m.note + "   "
	case m.anyLoading():
		status = "● loading   "
	case !m.cachedAt.IsZero():
		status = "cached " + m.cachedAt.Local().Format("3:04 PM") + "   "
	case !m.updated.IsZero():
		status = "updated " + m.updated.Local().Format("3:04:05 PM") + "   "
	}
	limit := w - 1 - tabsW - 2 - render.Width(status)
	if len(m.zooms) > 0 {
		z := " ⌕ " + render.Window(m.Window().Start, m.Window().End) + " "
		zx := limit - render.Width(z)
		for i := range []rune(z) {
			c.Paint(zx+i, 0, render.Lerp(render.Bg, m.baseTheme().G[0], 0.55))
		}
		c.Text(zx, 0, z, render.Title, true)
		limit = zx - 2
	}
	c.RightText(w-1-tabsW-1, 0, status, render.Dim, false)

	kx := x + 5
	if m.fileErr != nil {
		kx = c.Text(kx, 0, "?", render.Accent, true)
		kx = c.Text(kx+1, 0, "commands", render.Dim, false) + 3
		c.Text(kx, 0, render.Clip("file error, showing the last good version: "+m.fileErr.Error(), max(0, limit-kx)), render.Accent, true)
		return
	}
	for _, k := range m.hints() {
		if kx+render.Width(k.Key)+render.Width(k.Desc)+1 > limit {
			break
		}
		kx = c.Text(kx, 0, k.Key, render.Accent, true)
		kx = c.Text(kx+1, 0, k.Desc, render.Dim, false) + 3
	}
	if m.disco && kx+9 <= limit { // rainbow badge, the hue shifts each beat
		for i, r := range []rune("✦ DISCO ✦") {
			c.Set(kx+i, 0, r, render.HSL(float64(m.discoBeat*67+i*40), 1, 0.65), true)
		}
	}
}

func (m *Model) anyLoading() bool {
	wk := "\x00" + m.Window().Key
	for k, l := range m.loading {
		if l && len(k) >= len(wk) && k[len(k)-len(wk):] == wk {
			return true
		}
	}
	return false
}

// hints are the keys that apply right now; ? lists the rest.
func (m *Model) hints() []widgets.Hint {
	hs := []widgets.Hint{{Key: "?", Desc: "commands"}}
	if m.o.Chat != nil && m.o.Chat.IsOpen() && m.o.Chat.Focused() {
		full := "full screen"
		if f, ok := m.o.Chat.(interface{ Full() bool }); ok && f.Full() {
			full = "side panel"
		}
		return append(hs, widgets.Hint{Key: "enter", Desc: "send"}, widgets.Hint{Key: "ctrl+f", Desc: full}, widgets.Hint{Key: "drag", Desc: "copy"},
			widgets.Hint{Key: "ctrl+y", Desc: "copy reply"}, widgets.Hint{Key: "esc", Desc: "leave chat"})
	}
	if m.hist.open {
		return append(hs, widgets.Hint{Key: "enter", Desc: "go back to it"}, widgets.Hint{Key: "esc", Desc: "close"})
	}
	if m.noHints {
		return hs
	}
	switch {
	case m.sel.full:
		hs = append(hs, widgets.Hint{Key: "esc", Desc: "back to dashboard"}, widgets.Hint{Key: "[ ]", Desc: "next pane"})
	case len(m.zooms) > 0:
		hs = append(hs, widgets.Hint{Key: "esc", Desc: "zoom out"})
	}
	if m.note != "" && m.o.History != nil {
		hs = append(hs, widgets.Hint{Key: "u", Desc: "undo"})
	}
	p := m.selectedPane()
	if p != nil && !m.sel.full {
		hs = append(hs, widgets.Hint{Key: "enter", Desc: "full screen"})
	}
	if p != nil {
		hs = append(hs, p.Hints()...)
	}
	scrollsItself := false
	if p != nil {
		for _, h := range p.Hints() {
			scrollsItself = scrollsItself || h.Key == "↑↓"
		}
	}
	if m.maxScroll > 0 && !m.sel.full && !scrollsItself {
		hs = append(hs, widgets.Hint{Key: "↑↓", Desc: "scroll"})
	}
	hs = append(hs, widgets.Hint{Key: "s", Desc: "style: " + m.styleLabel()})
	if !m.disco {
		t := m.baseTheme()
		hs = append(hs, widgets.Hint{Key: "C", Desc: fmt.Sprintf("theme: %s %d/%d", t.Name, theme.Index(t.Name)+1, len(theme.Named))})
	} else {
		hs = append(hs, widgets.Hint{Key: "d", Desc: "stop disco"})
	}
	if m.noInspect {
		hs = append(hs, widgets.Hint{Key: "i", Desc: "inspect off"})
	}
	return hs
}

// ---------- help fly-out ----------

var helpSections = []struct {
	title string
	keys  [][2]string
}{
	{"time", [][2]string{{"1-6", "15m 1h 4h 1d 7d 30d"}, {"← → h l", "previous / next range"}, {"drag", "zoom all panes"}, {"esc z", "back out one zoom"}, {"r", "refresh now"}}},
	{"move", [][2]string{{"↑ ↓ j k", "scroll"}, {"wheel", "scroll"}, {"pgup pgdn", "page"}, {"g G", "top / bottom"}}},
	{"panes", [][2]string{{"click [ ]", "select a pane"}, {"enter f", "full screen"}, {"2× click", "full screen"}, {"esc", "back to dashboard"}}},
	{"table", [][2]string{{"↑ ↓ wheel", "rows (selected)"}, {"o", "sort by next column"}, {"O", "reverse the sort"}, {"click header", "sort / reverse"}}},
	{"inspect", [][2]string{{"hover", "crosshair and values"}, {"i", "inspect on / off"}}},
	{"agent", [][2]string{{"/", "open chat"}, {"ctrl+f", "chat full screen"}, {"drag", "select and copy"}, {"ctrl+y", "copy last reply"}, {"u U", "undo / redo a change"}, {"H", "history"}, {"esc", "stop agent, leave chat"}}},
	{"colors", [][2]string{{"s", "cycle chart styles"}, {"C", "next theme"}, {"d", "disco"}}},
	{"app", [][2]string{{"?", "this panel"}, {".", "key hints on / off"}, {"q ctrl+c", "quit"}}},
}

// drawHelp renders the fly-out at its slide position.
func (m *Model) drawHelp(c *render.Canvas, top int) render.Rect {
	if m.help.t <= 0 {
		m.help.rect = render.Rect{}
		return m.help.rect
	}
	hw := 44
	e := 1 - math.Pow(1-m.help.t, 3)
	x0 := m.w - int(math.Round(e*float64(hw)))
	r := render.Rect{X: x0, Y: top, W: hw, H: m.h - top}
	m.help.rect = r
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c.Set(x, y, ' ', render.Text, false)
			c.Paint(x, y, render.TipBg)
		}
	}
	g := m.baseTheme().G
	c.Frame(r, render.Lerp(render.Border, g[1], 0.7))
	tx := c.Text(r.X+2, r.Y, " ", render.Title, false)
	tx = c.Text(tx, r.Y, "?", render.Accent, true)
	c.Text(tx, r.Y, " commands ", render.Title, true)
	// The content is a list of rows: a group title, a blank row, its keys,
	// a blank row before the next group. It scrolls when it doesn't fit; the
	// blank rows under the title and above the footer hold the ↑ / ↓ markers.
	type row struct {
		title string
		key   [2]string
	}
	var rows []row
	for i, s := range helpSections {
		if i > 0 {
			rows = append(rows, row{})
		}
		rows = append(rows, row{title: s.title}, row{})
		for _, k := range s.keys {
			rows = append(rows, row{key: k})
		}
	}
	y0, y1 := r.Y+2, r.Y+r.H-3 // content rows [y0, y1); the footer is at r.H-2
	n := max(0, y1-y0)
	m.help.max = max(0, len(rows)-n)
	m.help.scroll = max(0, min(m.help.max, m.help.scroll))
	keysIn := func(rs []row) int {
		c := 0
		for _, rw := range rs {
			if rw.key[0] != "" {
				c++
			}
		}
		return c
	}
	for i := 0; i < n && m.help.scroll+i < len(rows); i++ {
		rw, y := rows[m.help.scroll+i], y0+i
		switch {
		case rw.title != "":
			c.Text(r.X+3, y, rw.title, g[1], true)
		case rw.key[0] != "":
			c.Text(r.X+5, y, rw.key[0], render.Accent, true)
			c.Text(r.X+19, y, render.Clip(rw.key[1], r.W-21), render.Text, false)
		}
	}
	if up := keysIn(rows[:m.help.scroll]); m.help.scroll > 0 && up > 0 {
		c.RightText(r.X+r.W-3, r.Y+1, fmt.Sprintf("↑ %d more", up), render.Dim, false)
	}
	if end := min(len(rows), m.help.scroll+n); end < len(rows) {
		c.RightText(r.X+r.W-3, y1, fmt.Sprintf("↓ %d more", keysIn(rows[end:])), g[1], false)
	}
	footer := "? or esc to close"
	if m.help.max > 0 {
		footer = "↑↓ scroll · " + footer
	}
	c.Text(r.X+3, r.Y+r.H-2, footer, render.Dim, false)
	return r
}
