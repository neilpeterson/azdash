// Package app is the Bubble Tea model: layout, header, keys, selection, full
// screen, scrolling, zoom, help, disco and style cycling. It owns the panes
// and wires data fetches, the pixels compositor, history and the chat.
package app

import (
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/history"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/render/chart"
	"github.com/neilpeterson/termetry/internal/render/pixels"
	"github.com/neilpeterson/termetry/internal/theme"
	"github.com/neilpeterson/termetry/internal/widgets"
)

// Options configure a Model.
type Options struct {
	Path      string // the dashboard file (history and reload)
	Dashboard *config.Dashboard
	// Connectors open the dashboard's connections (catalog.Connectors()).
	Connectors []connect.Connector
	// Connections, by name, stand in for the file's (tests, and a
	// connection opened up front).
	Connections map[string]connect.Connection
	Loader      *data.Loader
	Style       string // -style flag ("" = default)
	Range       string // -range flag ("" = the file's)
	Pixels      *pixels.Compositor
	// Chat is the agent panel; nil = no agent.
	Chat Chat
	// History keeps the dashboard file's versions; nil = no undo.
	History *history.Store
	Now     func() time.Time
	// Demo, when set, is demo mode: this connection stands in for every
	// connection, <placeholders> don't block fetching, data refreshes every
	// DemoRefresh and the header shows a demo badge.
	Demo connect.Connection
	// Params are starting parameter values (-param), already checked.
	Params map[string]string
	// OnParams, when set, hears the session's parameter selection each
	// time it changes (the agent's tools read it; they never set it).
	OnParams func(map[string]string)
}

// DemoRefresh is how often demo mode refreshes, so it looks alive.
const DemoRefresh = 5 * time.Second

// Model is the app state.
type Model struct {
	o    Options
	w, h int
	dash *config.Dashboard // as in the file: ${name} and defaults
	// res is dash with the parameters' current values substituted: what
	// the panes run (see params.go).
	res     *config.Dashboard
	pick    map[string]string // parameter selections (session only)
	params  []config.Resolved
	choices map[string]choiceList
	pp      paramState
	ps      []*pane
	// conns are the connections opened for the file, by name and settings.
	conns map[string]connect.Connection

	rangeIdx int
	zooms    []data.Window
	loading  map[string]bool
	updated  time.Time // last fresh data
	cachedAt time.Time // when shown cached data was fetched (0 = fresh)
	fileErr  error     // invalid file on reload: kept on screen in the header

	scroll, maxScroll int
	sel               selection
	drag              dragState
	hover             float64
	noInspect         bool
	showHints         bool // header shows its key hints; off by default, . toggles (#151)
	help              helpState

	styleMode int // 0 = as configured, 1 = mixed, 2+ = chart.Names[mode-2] everywhere
	themeIdx  int // -1 = as configured; else theme.Named[themeIdx] everywhere
	disco     bool
	discoGen  int
	discoBeat int
	discoAt   time.Time // when the ball appeared: its spin clock
	ball      bool      // the disco ball and its light (b), independent of disco (d)
	discoTh   []theme.Theme

	note    string // a short message in the header (undo, agent change)
	noteAt  time.Time
	hist    histState
	flash   map[int]time.Time // pane -> when it changed
	ticking bool

	// from the last frame, for mouse hit-testing
	top    int
	dw     int
	frame  frameInfo
	canvas *render.Canvas
}

type selection struct {
	on        bool
	pos       int
	full      bool
	lastClick time.Time
	lastPos   int
}

type dragState struct {
	on   bool
	pane int
	a, b float64
}

type helpState struct {
	open bool
	t    float64
	rect render.Rect
	// scroll is the first content row shown; max is the furthest it can go
	// (set each frame from the panel's height).
	scroll, max int
}

// scrollHelp moves the ? panel's content by d rows.
func (m *Model) scrollHelp(d int) {
	m.help.scroll = max(0, min(m.help.max, m.help.scroll+d))
}

// frameInfo is where things landed in the last frame.
type frameInfo struct {
	tall   []render.Rect // pane rects in scroll space (dashboard view)
	screen []render.Rect // pane rects on screen
	dy     int           // pane canvas row + dy = screen row
	view   render.Rect   // the pane area on screen
	occ    []render.Rect // text panels drawn over charts; pixel images are cut out under them
}

// New builds the model.
func New(o Options) *Model {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Loader == nil {
		o.Loader = data.NewLoader("")
	}
	if o.Pixels == nil {
		o.Pixels = pixels.New(false, 0, 0)
	}
	m := &Model{o: o, loading: map[string]bool{}, hover: -1, themeIdx: -1, flash: map[int]time.Time{}, conns: map[string]connect.Connection{}}
	m.dash = o.Dashboard
	m.pick = map[string]string{}
	for k, v := range o.Params {
		m.pick[k] = v
	}
	m.resolve(m.dash)
	r := o.Range
	if r == "" {
		r = m.dash.Range
	}
	m.rangeIdx = data.PresetIndex(r)
	m.ps = m.build(m.res, nil)
	return m
}

// build makes panes for d, reusing old panes whose spec and connections
// are unchanged (they keep their data and state).
func (m *Model) build(d *config.Dashboard, old []*pane) []*pane {
	out := make([]*pane, len(d.Panes))
	used := map[int]bool{}
	for i, spec := range d.Panes {
		for j, op := range old {
			if !used[j] && op.same(m, d, spec) {
				out[i], used[j] = op, true
				break
			}
		}
		if out[i] == nil {
			out[i] = m.newPane(d, spec)
		}
	}
	return out
}

// Dashboard is the dashboard on screen.
func (m *Model) Dashboard() *config.Dashboard { return m.dash }

// ---------- messages ----------

type refreshMsg struct{}
type animMsg struct{}
type discoMsg struct{ gen int }

// ReloadMsg delivers a reloaded (or invalid) dashboard file.
type ReloadMsg struct {
	Dashboard *config.Dashboard
	Err       error
}

// ApplyMsg replaces the dashboard (agent change, undo, history restore);
// the file has already been saved. Note is shown briefly in the header.
type ApplyMsg struct {
	Dashboard *config.Dashboard
	Note      string
}

// RefreshEvery is how often live ranges refresh: every 60s, or
// DemoRefresh in demo mode.
func (m *Model) RefreshEvery() time.Duration {
	if m.o.Demo != nil {
		return DemoRefresh
	}
	return data.RefreshEvery
}

// every schedules the next auto-refresh.
func (m *Model) every() tea.Cmd {
	return tea.Tick(m.RefreshEvery(), func(time.Time) tea.Msg { return refreshMsg{} })
}

// Init starts the refresh timer and the first load.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.every(), m.load(), m.listChoices()}
	if m.o.Chat != nil {
		cmds = append(cmds, m.o.Chat.Init())
	}
	return tea.Batch(cmds...)
}

// ---------- windows and loading ----------

// Window is what's on screen: the top zoom or the preset range.
func (m *Model) Window() data.Window {
	if n := len(m.zooms); n > 0 {
		return m.zooms[n-1]
	}
	return data.PresetWindow(data.Presets[m.rangeIdx].Label, m.o.Now())
}

func (m *Model) parent() *data.Window {
	switch n := len(m.zooms); {
	case n == 0:
		return nil
	case n == 1:
		w := data.PresetWindow(data.Presets[m.rangeIdx].Label, m.o.Now())
		return &w
	default:
		w := m.zooms[n-2]
		return &w
	}
}

func lkey(src data.Source, w data.Window) string { return src.ID() + "\x00" + w.Key }

// load fetches every pane's sources for the window on screen, showing cached
// data at once where the pane has none yet.
func (m *Model) load() tea.Cmd {
	w := m.Window()
	var cmds []tea.Cmd
	seen := map[string]bool{}
	prev := data.Previous(w)
	for _, p := range m.ps {
		for _, src := range p.sources() {
			cmds = append(cmds, m.fetch(src, w, seen))
			if p.compare { // only widgets that compare read the previous window
				cmds = append(cmds, m.fetch(src, prev, seen))
			}
		}
	}
	return tea.Batch(cmds...)
}

// fetch shows src's cached frames for w where a pane has none yet, and
// returns the command that fetches them fresh (nil when that fetch is
// already running or was asked for in this load).
func (m *Model) fetch(src data.Source, w data.Window, seen map[string]bool) tea.Cmd {
	k := lkey(src, w)
	if fs, ok := m.o.Loader.Cached(src, w); ok {
		m.deliver(data.Msg{Source: src.ID(), Window: w, Frames: fs, Cached: true}, true)
	}
	if seen[k] || m.loading[k] {
		return nil
	}
	seen[k], m.loading[k] = true, true
	return m.o.Loader.Fetch(src, w)
}

// deliver hands a result to every pane reading that source. onlyEmpty keeps
// cached data from replacing data a pane already has.
func (m *Model) deliver(msg data.Msg, onlyEmpty bool) {
	_, prev := data.Compared(msg.Window)
	for _, p := range m.ps {
		if prev && !p.compare {
			continue
		}
		for i, src := range p.srcs {
			if src.ID() != msg.Source {
				continue
			}
			if onlyEmpty && p.has(msg.Window.Key, i) {
				continue
			}
			p.set(msg.Window, i, msg.Frames, msg.Err)
		}
	}
	if msg.Cached && msg.Window.Key == m.Window().Key && m.updated.IsZero() {
		m.cachedAt = frame.Fetched(msg.Frames)
	}
}

func (m *Model) onData(msg data.Msg) tea.Cmd {
	m.loading[msg.Source+"\x00"+msg.Window.Key] = false
	m.deliver(msg, false)
	if msg.Err == nil && msg.Window.Key == m.Window().Key {
		m.updated, m.cachedAt = m.o.Now(), time.Time{}
	}
	return m.ensureTick()
}

func (m *Model) selectRange(i int) tea.Cmd {
	m.rangeIdx, m.zooms = (i+len(data.Presets))%len(data.Presets), nil
	m.updated = time.Time{}
	return m.load()
}

// zoomTo zooms every pane to [a, b] of chart pane pi's time axis.
func (m *Model) zoomTo(pi int, a, b float64) tea.Cmd {
	c, ok := m.ps[pi].Widget.(widgets.Chart)
	if !ok || b-a < 0.015 {
		return nil // a click, not a drag
	}
	start, ok1 := c.TimeAt(a)
	end, ok2 := c.TimeAt(b)
	if !ok1 || !ok2 {
		return nil
	}
	if end.Sub(start) < 3*time.Minute {
		end = start.Add(3 * time.Minute)
	}
	m.zooms = append(m.zooms, data.ZoomWindow(start, end))
	m.updated = time.Time{}
	return m.load()
}

// ---------- themes and styles ----------

// themeFor resolves pane i's theme: disco, then `C`, then the pane's, the
// dashboard's, then the default.
func (m *Model) themeFor(i int) theme.Theme {
	switch {
	case m.disco && len(m.discoTh) > 0:
		return m.discoTh[i%len(m.discoTh)]
	case m.themeIdx >= 0:
		return theme.Named[m.themeIdx]
	}
	if i < len(m.dash.Panes) && m.dash.Panes[i].Theme != "" {
		return theme.ByName(m.dash.Panes[i].Theme)
	}
	return theme.ByName(m.dash.Theme)
}

// baseTheme is the dashboard-wide theme (selection, header accents).
func (m *Model) baseTheme() theme.Theme {
	if m.themeIdx >= 0 {
		return theme.Named[m.themeIdx]
	}
	return theme.ByName(m.dash.Theme)
}

func (m *Model) cycleTheme() {
	m.disco, m.ball = false, false
	m.discoGen++ // stop the beat
	if m.themeIdx < 0 {
		m.themeIdx = theme.Index(m.dash.Theme)
	}
	m.themeIdx = (m.themeIdx + 1) % len(theme.Named)
}

// DefaultStyle is pixels where the terminal shows images, else blocks.
func (m *Model) DefaultStyle() string {
	if m.o.Pixels.Enabled {
		return "pixels"
	}
	return "blocks"
}

// styleFor resolves pane i's style: `s` cycling, then the pane's, the
// dashboard's, the -style flag, then the default.
func (m *Model) styleFor(i int) string {
	switch {
	case m.styleMode == 1:
		return chart.Names[i%len(chart.Names)]
	case m.styleMode >= 2:
		return chart.Names[m.styleMode-2]
	}
	if i < len(m.dash.Panes) && m.dash.Panes[i].Style != "" {
		return m.dash.Panes[i].Style
	}
	if m.dash.Style != "" {
		return m.dash.Style
	}
	if m.o.Style != "" {
		return m.o.Style
	}
	return m.DefaultStyle()
}

func (m *Model) styleLabel() string {
	switch {
	case m.styleMode == 1:
		return "mixed"
	case m.styleMode >= 2:
		return chart.Names[m.styleMode-2]
	}
	return "as set"
}

func (m *Model) cycleStyle() { m.styleMode = (m.styleMode + 1) % (len(chart.Names) + 2) }

// ---------- disco ----------

func discoTick(gen int) tea.Cmd {
	return tea.Tick(625*time.Millisecond, func(time.Time) tea.Msg { return discoMsg{gen} })
}

// toggleDisco handles d (ball false): theme rerolls and the DISCO badge, and
// b (ball true): the ball and its light. Each key toggles only its own mode,
// so both can run at once. One beat drives both while either is on.
func (m *Model) toggleDisco(ball bool) tea.Cmd {
	wasOn := m.disco || m.ball
	if ball {
		m.ball = !m.ball
		if m.ball {
			m.discoAt = m.o.Now()
		}
	} else {
		m.disco = !m.disco
		if m.disco {
			m.discoTh = theme.Random(max(1, len(m.ps)), nil)
		}
	}
	switch on := m.disco || m.ball; {
	case !on:
		m.discoGen++ // stop the beat
		return nil
	case !wasOn:
		m.discoGen++
		m.discoBeat++
		return tea.Batch(discoTick(m.discoGen), m.ensureTick())
	}
	return m.ensureTick()
}

// ballPane is the pane the disco ball hangs in: always the first line pane
// in the file (every other pane type is skipped), so it never moves with
// the selection; -1 when the ball is off or there is no line pane.
func (m *Model) ballPane() int {
	if !m.ball {
		return -1
	}
	for i, p := range m.ps {
		if p.spec.Type == "line" {
			return i
		}
	}
	return -1
}

func (m *Model) onDisco(msg discoMsg) tea.Cmd {
	if !(m.disco || m.ball) || msg.gen != m.discoGen {
		return nil
	}
	if m.disco {
		m.discoTh = theme.Random(max(1, len(m.ps)), nil)
	}
	m.discoBeat++
	return discoTick(m.discoGen)
}

// ---------- animation ----------

const flashFor = 1500 * time.Millisecond

func (m *Model) animating() bool {
	now := m.o.Now()
	if m.ball {
		return true // the disco ball spins
	}
	if (m.help.open && m.help.t < 1) || (!m.help.open && m.help.t > 0) {
		return true
	}
	for _, t := range m.flash {
		if now.Sub(t) < flashFor {
			return true
		}
	}
	w := m.Window()
	for _, p := range m.ps {
		if a, ok := p.Widget.(widgets.Animator); ok {
			if t := a.Arrived(w); !t.IsZero() && now.Sub(t) < chart.AnimDur {
				return true
			}
		}
	}
	return m.o.Chat != nil && m.o.Chat.Animating()
}

func (m *Model) ensureTick() tea.Cmd {
	if m.ticking || !m.animating() {
		return nil
	}
	m.ticking = true
	return tea.Tick(33*time.Millisecond, func(time.Time) tea.Msg { return animMsg{} })
}

func (m *Model) onAnim() tea.Cmd {
	m.ticking = false
	if m.help.open {
		m.help.t = math.Min(1, m.help.t+0.2)
	} else {
		m.help.t = math.Max(0, m.help.t-0.25)
	}
	if m.o.Chat != nil {
		m.o.Chat.Step()
	}
	return m.ensureTick()
}

// ---------- applying dashboards ----------

// apply puts a new dashboard on screen, keeping unchanged panes and
// flashing the changed ones.
func (m *Model) apply(d *config.Dashboard) tea.Cmd {
	old := m.ps
	rangeChanged := d.Range != m.dash.Range && d.Range != ""
	m.dash = d
	m.resolve(d)
	m.ps = m.build(m.res, old)
	now := m.o.Now()
	for i, p := range m.ps {
		reused := false
		for _, op := range old {
			if op == p {
				reused = true
			}
		}
		if !reused {
			m.flash[i] = now
		}
	}
	if m.sel.pos >= len(m.ps) {
		m.sel.pos = max(0, len(m.ps)-1)
	}
	if len(m.ps) == 0 {
		m.sel = selection{}
	}
	if rangeChanged {
		return tea.Batch(m.selectRange(data.PresetIndex(d.Range)), m.ensureTick())
	}
	return tea.Batch(m.load(), m.listChoices(), m.ensureTick())
}
