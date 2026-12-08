package app

import (
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/render/pixels"
	"github.com/neilpeterson/azdash/internal/widgets"
	"github.com/neilpeterson/azdash/internal/widgets/table"
)

// Update handles every message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.o.Chat != nil {
		if cmd, ok := m.o.Chat.Update(msg); ok {
			return m, tea.Batch(cmd, m.ensureTick())
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		if m.o.Pixels.Enabled {
			m.o.Pixels.Resize(pixels.CellSize())
		}
	case data.Msg:
		return m, m.onData(msg)
	case pixels.ReadyMsg:
		m.o.Pixels.OnReady(msg)
	case refreshMsg:
		if len(m.zooms) > 0 {
			return m, m.every() // a zoomed window is fixed
		}
		return m, tea.Batch(m.load(), m.every())
	case animMsg:
		return m, m.onAnim()
	case discoMsg:
		return m, m.onDisco(msg)
	case choicesMsg:
		m.onChoices(msg)
	case ReloadMsg:
		if msg.Err != nil {
			m.fileErr = msg.Err // keep the last good dashboard on screen
			return m, nil
		}
		m.fileErr = nil
		return m, m.apply(msg.Dashboard)
	case ApplyMsg:
		m.fileErr = nil
		m.setNote(msg.Note)
		return m, m.apply(msg.Dashboard)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *Model) setNote(s string) { m.note, m.noteAt = s, m.o.Now() }

// key handles keys. Order: ctrl+c, the chat when focused, the history list,
// the selected pane's own keys, then the dashboard.
func (m *Model) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.o.Chat != nil && m.o.Chat.IsOpen() && m.o.Chat.Focused() {
		return m, tea.Batch(m.o.Chat.Key(msg), m.ensureTick())
	}
	if m.hist.open {
		return m, m.histKey(k)
	}
	if m.pp.open {
		return m, m.paramKey(msg)
	}
	if m.help.open { // the panel's own scroll keys, before the page and panes
		switch k {
		case "up", "k":
			m.scrollHelp(-1)
			return m, nil
		case "down", "j":
			m.scrollHelp(1)
			return m, nil
		case "pgup":
			m.scrollHelp(-(m.help.rect.H - 5))
			return m, nil
		case "pgdown", " ":
			m.scrollHelp(m.help.rect.H - 5)
			return m, nil
		case "g", "home":
			m.help.scroll = 0
			return m, nil
		case "G", "end":
			m.help.scroll = m.help.max
			return m, nil
		}
	}
	if p := m.selectedPane(); p != nil && k != "esc" && p.Key(k) {
		if !m.sel.full {
			m.ensureVisible(m.sel.pos)
		}
		return m, nil
	}
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.help.open = !m.help.open
		m.help.scroll = 0
		return m, m.ensureTick()
	case "up", "k":
		m.scrollBy(-2)
	case "down", "j":
		m.scrollBy(2)
	case "pgup":
		m.scrollBy(-(m.viewH()))
	case "pgdown", " ":
		m.scrollBy(m.viewH())
	case "g", "home":
		m.scroll = 0
	case "G", "end":
		m.scroll = m.maxScroll
	case "/":
		if m.o.Chat != nil {
			m.o.Chat.Open()
			return m, m.ensureTick()
		}
	case "u":
		return m, m.undo()
	case "U":
		return m, m.redo()
	case "h":
		return m, m.openHistory()
	case "p":
		return m, m.openParams()
	case "c":
		m.cycleTheme()
	case "d":
		return m, m.toggleDisco(false)
	case "b": // hidden: not in the ? fly-out
		return m, m.toggleDisco(true)
	case "i":
		m.noInspect = !m.noInspect
	case ".":
		m.noHints = !m.noHints
	case "s":
		m.cycleStyle()
	case "shift+tab":
		m.moveSel(-1)
	case "tab":
		m.moveSel(1)
	case "enter":
		m.toggleFull()
	case "esc": // back out one step; esc never quits
		switch {
		case m.help.open:
			m.help.open = false
			return m, m.ensureTick()
		case m.drag.on:
			m.drag.on = false
		case m.paneBack():
		case m.sel.full:
			m.toggleFull()
		case len(m.zooms) > 0:
			m.zooms = m.zooms[:len(m.zooms)-1]
			m.updated = time.Time{}
			return m, m.load()
		case m.o.Chat != nil && m.o.Chat.IsOpen():
			m.o.Chat.Close()
			return m, m.ensureTick()
		case m.sel.on:
			m.sel.on = false
		}
	case "1", "2", "3", "4", "5", "6":
		return m, m.selectRange(int(k[0] - '1'))
	case "left":
		return m, m.selectRange(m.rangeIdx - 1)
	case "right":
		return m, m.selectRange(m.rangeIdx + 1)
	case "r":
		return m, m.load()
	}
	return m, nil
}

// paneBack undoes the selected pane's own view state (a line chart's
// isolated series, #94); false when there was none.
func (m *Model) paneBack() bool {
	p := m.selectedPane()
	if p == nil {
		return false
	}
	b, ok := p.Widget.(interface{ Back() bool })
	return ok && b.Back()
}

func (m *Model) viewH() int { return max(1, m.h-1) }

func (m *Model) scrollBy(d int) {
	if m.sel.full {
		return // one pane fills the screen; keep the dashboard's position
	}
	m.scroll = max(0, min(m.maxScroll, m.scroll+d))
}

// ---------- selection ----------

func (m *Model) selectedPane() *pane {
	if !m.sel.on || m.sel.pos >= len(m.ps) {
		return nil
	}
	return m.ps[m.sel.pos]
}

func (m *Model) selectPane(pos int) {
	n := len(m.ps)
	if n == 0 {
		return
	}
	m.sel.on = true
	m.sel.pos = (pos%n + n) % n
	if !m.sel.full {
		m.ensureVisible(m.sel.pos)
	}
}

func (m *Model) moveSel(d int) {
	if !m.sel.on {
		m.selectPane(0) // the first press just shows the selection
		return
	}
	m.selectPane(m.sel.pos + d)
}

func (m *Model) toggleFull() {
	if !m.sel.on {
		m.selectPane(0)
	}
	if len(m.ps) == 0 {
		return
	}
	m.sel.full = !m.sel.full
	m.hover = -1
	if !m.sel.full {
		m.ensureVisible(m.sel.pos)
	}
}

// ensureVisible scrolls so the pane at pos is on screen.
func (m *Model) ensureVisible(pos int) {
	if pos >= len(m.frame.tall) {
		return
	}
	r, vh := m.frame.tall[pos], m.viewH()
	if r.Y < m.scroll {
		m.scroll = r.Y
	} else if r.Y+r.H > m.scroll+vh {
		m.scroll = r.Y + r.H - vh
	}
	m.scroll = max(0, m.scroll)
}

// ---------- mouse ----------

// toPane converts screen coordinates to the pane canvas's coordinates.
func (m *Model) toPane(msg tea.MouseMsg) tea.MouseMsg {
	msg.Y -= m.frame.dy
	return msg
}

func (m *Model) paneAt(x, y int) int {
	for i, r := range m.frame.screen {
		if r.Contains(x, y) {
			return i
		}
	}
	return -1
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	chatOn := m.o.Chat != nil && m.o.Chat.IsOpen()
	if m.o.Chat != nil {
		if cmd, ok := m.o.Chat.Mouse(msg); ok {
			return tea.Batch(cmd, m.ensureTick())
		}
	}
	if msg.Action == tea.MouseActionPress && (msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown) {
		d := 3
		if msg.Button == tea.MouseButtonWheelUp {
			d = -3
		}
		if m.help.open && m.help.rect.Contains(msg.X, msg.Y) {
			m.scrollHelp(d)
			return nil
		}
		// over a pane that scrolls itself (the table): its rows, then the page
		if pi := m.paneAt(msg.X, msg.Y); pi >= 0 && m.ps[pi].Mouse(m.toPane(msg)) {
			return nil
		}
		m.scrollBy(d)
		return nil
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		if chatOn {
			m.o.Chat.Focus(false) // a click on the dashboard
		}
		if pi := m.paneAt(msg.X, msg.Y); pi >= 0 {
			pm := m.toPane(msg)
			if t, ok := m.ps[pi].Widget.(*table.Pane); ok && t.OverHeader(pm.X, pm.Y) {
				// sort; never a double-click to full screen
				m.sel.on, m.sel.pos = true, pi
				m.sel.lastClick = time.Time{}
				t.Mouse(pm)
				return nil
			}
			if l, ok := m.ps[pi].Widget.(interface{ OverLegend(x, y int) bool }); ok && l.OverLegend(pm.X, pm.Y) {
				// isolate a series (#94); never a drag or a double-click
				m.sel.on, m.sel.pos = true, pi
				m.sel.lastClick = time.Time{}
				m.ps[pi].Mouse(pm)
				return nil
			}
			if m.clickPane(pi) {
				return nil // drilled in or out; don't start a drag
			}
		}
	}
	gi, frac := m.graphAt(msg.X, msg.Y)
	switch {
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && gi >= 0:
		m.drag = dragState{on: true, pane: gi, a: frac, b: frac}
	case m.drag.on && msg.Action == tea.MouseActionMotion:
		m.drag.b = m.fracIn(m.drag.pane, msg.X)
	case m.drag.on && msg.Action == tea.MouseActionRelease:
		m.drag.b = m.fracIn(m.drag.pane, msg.X)
		d := m.drag
		m.drag.on, m.hover = false, -1
		return m.zoomTo(d.pane, math.Min(d.a, d.b), math.Max(d.a, d.b))
	}
	if msg.Action == tea.MouseActionMotion {
		// every pane learns where the pointer is (in its own coordinates), so
		// widgets without a time axis (bar) can show a hover of their own
		pm := m.toPane(msg)
		for _, p := range m.ps {
			p.Mouse(pm)
		}
	}
	m.hover = -1
	if gi >= 0 && !m.drag.on {
		m.hover = frac
	}
	return nil
}

// graphAt finds the chart plot under a screen point and the position across it.
func (m *Model) graphAt(x, y int) (int, float64) {
	for i, p := range m.ps {
		c, ok := p.Widget.(widgets.Chart)
		if !ok || i >= len(m.frame.screen) || m.frame.screen[i].Empty() {
			continue
		}
		g := c.Graph()
		if g.Empty() {
			continue
		}
		if g.Contains(x, y-m.frame.dy) {
			return i, m.fracIn(i, x)
		}
	}
	return -1, 0
}

func (m *Model) fracIn(pi, x int) float64 {
	c, ok := m.ps[pi].Widget.(widgets.Chart)
	if !ok {
		return 0
	}
	g := c.Graph()
	if g.W <= 0 {
		return 0
	}
	return math.Max(0, math.Min(1, (float64(x-g.X)+0.5)/float64(g.W)))
}

// clickPane selects pane pi; a second click within 400ms drills in or out.
func (m *Model) clickPane(pi int) bool {
	now := m.o.Now()
	double := m.sel.on && pi == m.sel.lastPos && now.Sub(m.sel.lastClick) < 400*time.Millisecond
	m.sel.lastClick, m.sel.lastPos = now, pi
	if m.sel.full {
		pi = m.sel.pos
	}
	m.sel.on, m.sel.pos = true, pi
	if double {
		m.sel.lastClick = time.Time{}
		m.toggleFull()
	}
	return double
}
