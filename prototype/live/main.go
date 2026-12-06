// Throwaway live charts: Front Door RequestCount and APIM Requests by status, from Azure Monitor.
// Read-only: it only calls the Metrics List (GET) API with your az login.
//
//	go run ./live -afd <front door profile ID> -apim <APIM service ID>
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/monitor/armmonitor"
	tea "github.com/charmbracelet/bubbletea"
)

// ---------- color + theme ----------

type rgb struct{ r, g, b uint8 }

func hex(s string) rgb {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return rgb{uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

func lerp(a, b rgb, t float64) rgb {
	t = math.Max(0, math.Min(1, t))
	f := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return rgb{f(a.r, b.r), f(a.g, b.g), f(a.b, b.b)}
}

type gradient [3]rgb

func (g gradient) at(t float64) rgb {
	t = math.Max(0, math.Min(1, t))
	if t < 0.5 {
		return lerp(g[0], g[1], t*2)
	}
	return lerp(g[1], g[2], (t-0.5)*2)
}

func flat(c rgb) gradient { return gradient{c, c, c} }

var (
	colBg      = hex("#0c1019") // we own the background so fills fade predictably
	colTipBg   = hex("#161d2e")
	colBorder  = hex("#243049")
	colGrid    = hex("#182033")
	colCross   = hex("#3a4a70")
	colTitle   = hex("#f2f5ff")
	colText    = hex("#c9d1e6")
	colDim     = hex("#6c7894")
	colAccent  = hex("#ff2a4d")
	gTheme     = gradient{hex("#3d7eff"), hex("#b04dff"), hex("#ff2a4d")} // blue -> violet -> vibrant red
	col4xx     = hex("#e063ff")
	col5xx     = hex("#ff2a4d")
	col3xx     = hex("#22c3ee")
	colOther   = hex("#7a86a3")
	superDigit = []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")
)

// ---------- canvas: cells with fg + bg, serialized to truecolor ANSI ----------

type cell struct {
	ch     rune
	fg, bg rgb
	bold   bool
}

type canvas struct {
	w, h  int
	cells []cell
	pre   map[int]string // escapes written just before a cell (kitty images)
}

// inject queues an escape sequence to be written before cell (x, y).
func (c *canvas) inject(x, y int, s string) {
	if s == "" || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	if c.pre == nil {
		c.pre = map[int]string{}
	}
	c.pre[y*c.w+x] += s
}

type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([]cell, w*h)}
	for i := range c.cells {
		c.cells[i] = cell{' ', colText, colBg, false}
	}
	return c
}

func (c *canvas) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return nil
	}
	return &c.cells[y*c.w+x]
}

// set changes glyph and foreground, keeping the background.
func (c *canvas) set(x, y int, ch rune, fg rgb, bold bool) {
	if p := c.at(x, y); p != nil {
		p.ch, p.fg, p.bold = ch, fg, bold
	}
}

// paint changes only the background.
func (c *canvas) paint(x, y int, bg rgb) {
	if p := c.at(x, y); p != nil {
		p.bg = bg
	}
}

func (c *canvas) text(x, y int, s string, fg rgb, bold bool) int {
	for _, r := range s {
		c.set(x, y, r, fg, bold)
		x++
	}
	return x
}

func (c *canvas) rightText(xEnd, y int, s string, fg rgb, bold bool) {
	c.text(xEnd-len([]rune(s)), y, s, fg, bold)
}

func (c *canvas) String() string {
	var b strings.Builder
	var cur cell
	first := true
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			cl := c.cells[y*c.w+x]
			if first || cl.fg != cur.fg || cl.bg != cur.bg || cl.bold != cur.bold {
				bold := 22
				if cl.bold {
					bold = 1
				}
				fmt.Fprintf(&b, "\x1b[%d;38;2;%d;%d;%d;48;2;%d;%d;%dm", bold,
					cl.fg.r, cl.fg.g, cl.fg.b, cl.bg.r, cl.bg.g, cl.bg.b)
				cur, first = cl, false
			}
			if p, ok := c.pre[y*c.w+x]; ok {
				b.WriteString(p)
			}
			b.WriteRune(cl.ch)
		}
		if y < c.h-1 {
			b.WriteString("\x1b[0m\n")
			first = true
		}
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func (c *canvas) frame(r rect, col rgb) {
	x1, y1 := r.x+r.w-1, r.y+r.h-1
	for x := r.x; x <= x1; x++ {
		c.set(x, r.y, '─', col, false)
		c.set(x, y1, '─', col, false)
	}
	for y := r.y; y <= y1; y++ {
		c.set(r.x, y, '│', col, false)
		c.set(x1, y, '│', col, false)
	}
	c.set(r.x, r.y, '╭', col, false)
	c.set(x1, r.y, '╮', col, false)
	c.set(r.x, y1, '╰', col, false)
	c.set(x1, y1, '╯', col, false)
}

// box: rounded frame, title inset in the top border, caption in the bottom one.
func (c *canvas) box(r rect, num int, title, footer string) rect {
	c.frame(r, colBorder)
	y1 := r.y + r.h - 1
	clip := func(s string, n int) string {
		if rs := []rune(s); len(rs) > n && n > 1 {
			return string(rs[:n-1]) + "…"
		}
		return s
	}
	c.set(r.x+2, r.y, ' ', colBorder, false)
	nx := r.x + 3
	for _, d := range fmt.Sprint(num) {
		c.set(nx, r.y, superDigit[d-'0'], colAccent, true)
		nx++
	}
	tx := c.text(nx, r.y, clip(title, r.w-(nx-r.x)-3), colTitle, true)
	c.set(tx, r.y, ' ', colBorder, false)
	c.set(r.x+2, y1, ' ', colBorder, false)
	fx := c.text(r.x+3, y1, clip(footer, r.w-6), colDim, false)
	c.set(fx, y1, ' ', colBorder, false)
	return rect{r.x + 1, r.y + 1, r.w - 2, r.h - 2}
}

// ---------- line chart rendering ----------

var (
	leftBits  = [4]rune{0x01, 0x02, 0x04, 0x40} // braille dot rows, top -> bottom
	rightBits = [4]rune{0x08, 0x10, 0x20, 0x80}
)

// line is one series to draw, back to front.
type line struct {
	key  string
	vals []float64
	g    gradient // color by height
	fill bool     // gradient area fill under the line (background colors)
}

// monotone resamples to n points with monotone cubic (Fritsch-Carlson)
// interpolation: smooth curves that never overshoot the data.
func monotone(y []float64, n int) []float64 {
	k := len(y)
	out := make([]float64, n)
	if k == 0 {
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

// toDots maps a series onto n dot columns: smooth interpolation when sparse,
// and a min/max envelope when dense, so spikes never disappear.
func toDots(v []float64, n int) (mid, lo, hi []float64) {
	if len(v) <= n {
		mid = monotone(v, n)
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

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// ---------- Azure ----------

type timeRange struct {
	label string
	d     time.Duration
}

var ranges = []timeRange{
	{"1h", time.Hour}, {"4h", 4 * time.Hour}, {"1d", 24 * time.Hour},
	{"7d", 7 * 24 * time.Hour}, {"30d", 30 * 24 * time.Hour},
}

// pickGrain uses a fixed grain per range, matching Azure Monitor's automatic
// grain, so each point means the same thing regardless of terminal width.
func pickGrain(ri int) (string, time.Duration) {
	switch ranges[ri].label {
	case "1h":
		return "PT1M", time.Minute
	case "4h":
		return "PT5M", 5 * time.Minute
	case "1d":
		return "PT15M", 15 * time.Minute
	case "7d":
		return "PT1H", time.Hour
	default:
		return "PT6H", 6 * time.Hour
	}
}

type pane struct {
	title    string
	resource string
	name     string
	client   *armmonitor.MetricsClient
	metric   string
	splitDim string // e.g. GatewayResponseCodeCategory; "" = single series
	theme    int    // index into model.themes
}

type series struct {
	pane, rangeIdx int
	start, end     time.Time
	grain          string
	grainD         time.Duration
	dims           map[string][]float64 // "total" when not split
	n              int
	fetched        time.Time
	err            error
}

func statusKey(v string) string {
	switch v {
	case "1xx", "2xx", "3xx", "4xx", "5xx":
		return v
	}
	return "other"
}

// fetch loads one pane for an explicit window and grain.
func fetch(p pane, k key, start, end time.Time, iso string, gd time.Duration) tea.Cmd {
	return func() tea.Msg {
		s := series{pane: k.pane, rangeIdx: k.rng, start: start, end: end, grain: iso, grainD: gd,
			dims: map[string][]float64{}, fetched: time.Now()}

		opts := &armmonitor.MetricsClientListOptions{
			Metricnames: ptr(p.metric),
			Aggregation: ptr("Total"),
			Interval:    ptr(iso),
			Timespan:    ptr(start.Format(time.RFC3339) + "/" + end.Format(time.RFC3339)),
		}
		if p.splitDim != "" {
			opts.Filter = ptr(p.splitDim + " eq '*'")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		resp, err := p.client.List(ctx, p.resource, opts)
		if err != nil {
			s.err = err
			return s
		}
		size := max(1, int(math.Ceil(float64(end.Sub(start))/float64(gd))))
		last := -1
		for _, m := range resp.Value {
			for _, ts := range m.Timeseries {
				key := "total"
				if p.splitDim != "" {
					key = "other"
					if len(ts.Metadatavalues) > 0 && ts.Metadatavalues[0].Value != nil {
						key = statusKey(*ts.Metadatavalues[0].Value)
					}
				}
				vals := s.dims[key]
				if vals == nil {
					vals = make([]float64, size)
				}
				for _, d := range ts.Data {
					if d.Total == nil || d.TimeStamp == nil {
						continue
					}
					idx := max(0, min(size-1, int(d.TimeStamp.Sub(start)/gd)))
					vals[idx] += *d.Total
					last = max(last, idx)
				}
				s.dims[key] = vals
			}
		}
		// drop trailing buckets with no data yet, so lines don't dive to 0
		s.n = last + 1
		for k, v := range s.dims {
			s.dims[k] = v[:s.n]
		}
		return s
	}
}

// span is the time covered from the first to the last point.
func (s series) span() time.Duration {
	if s.n < 2 {
		return s.end.Sub(s.start)
	}
	return time.Duration(s.n-1) * s.grainD
}

// timeAt maps a 0..1 position across the chart to a time.
func (s series) timeAt(f float64) time.Time {
	return s.start.Add(time.Duration(f * float64(s.span())))
}

// slice cuts a loaded series down to [start, end] for an instant zoom preview.
func (s series) slice(start, end time.Time, rk int) series {
	i0 := max(0, min(s.n-1, int(math.Floor(float64(start.Sub(s.start))/float64(s.grainD)))))
	i1 := max(i0+1, min(s.n-1, int(math.Ceil(float64(end.Sub(s.start))/float64(s.grainD)))))
	out := s
	out.rangeIdx, out.err, out.fetched = rk, nil, time.Time{}
	out.start = s.start.Add(time.Duration(i0) * s.grainD)
	out.end = end
	out.n = i1 - i0 + 1
	out.dims = map[string][]float64{}
	for k, v := range s.dims {
		out.dims[k] = append([]float64(nil), v[i0:i1+1]...)
	}
	return out
}

// zoomGrain picks the finest Azure grain giving at most ~240 points.
func zoomGrain(span time.Duration) (string, time.Duration) {
	for _, g := range []struct {
		iso string
		d   time.Duration
	}{{"PT1M", time.Minute}, {"PT5M", 5 * time.Minute}, {"PT15M", 15 * time.Minute},
		{"PT30M", 30 * time.Minute}, {"PT1H", time.Hour}, {"PT6H", 6 * time.Hour},
		{"PT12H", 12 * time.Hour}} {
		if span/g.d <= 240 {
			return g.iso, g.d
		}
	}
	return "P1D", 24 * time.Hour
}

func ptr[T any](v T) *T { return &v }

// ---------- model ----------

type key struct{ pane, rng int }

// view is a zoomed time window; rk is its cache key.
type view struct {
	start, end time.Time
	rk         int
}

type dragState struct {
	on   bool
	g    int     // graph the drag started in
	a, b float64 // 0..1 positions
}

type model struct {
	w, h         int
	panes        []pane
	rangeIdx     int
	zooms        []view // zoom stack; empty = preset range
	zoomSeq      int
	drag         dragState
	cache        map[key]series
	loading      map[key]bool
	graphs       []rect // graph areas from the last frame, for mouse hit-testing
	scroll       int    // rows scrolled down in the pane area
	maxScroll    int
	help         helpState
	kitty        bool // draw the pixels style as real images
	cellW, cellH int  // terminal cell size in pixels (0 = unknown)
	pix          map[int]*pixImage
	pixReqs      []pixReq
	occTall      []rect            // text boxes over pixel charts this frame (scroll space)
	helpRect     rect              // the ? panel on screen this frame
	pixPending   map[int]uint64    // image id -> key being rendered in the background
	paneOnScreen bool              // set per pane while drawing
	lastCanvas   *canvas           // last frame, for snapshots
	styleMode    int               // 0 = mixed, else styles[styleMode-1] on every pane
	born         map[key]time.Time // when a pane's data first arrived, for the draw-in
	sel          paneSel
	noInspect    bool // i hides the hover crosshair and tooltip
	disco        bool
	discoGen     int
	discoBeat    int
	hover        float64           // 0..1 across the graph width; <0 = none
	cand         int               // theme candidate shown (index into candidates)
	logs         *logSource        // the table pane's query; nil = no table
	tables       map[int]tableData // table results per view key
	tableRect    rect              // the table pane in scroll space, this frame
	tableScreen  rect              // the table pane on screen, this frame
	tableScroll  int               // first row shown in the table
	tableMax     int               // largest tableScroll for the rows loaded
	tablePage    int               // rows the table shows at once
	tableHeads   []rect            // column headers on screen, for click-to-sort
	sortCol      int               // table sort column + 1; 0 = the query's order
	sortDesc     bool

	// mock agent chat (chat.go)
	chat     chatState
	chatRect rect                    // the chat panel on screen this frame
	flash    map[int]time.Time       // pane -> when the agent changed it
	ticking  bool                    // chat animation tick running
	undo     []undoEntry             // applied agent changes
	hidden   map[int]map[string]bool // pane -> series keys hidden
	order    []int                   // visible panes, left to right
	themes   []theme                 // color themes being compared
}

// viewKey is the cache key of what is on screen: a preset or the top zoom.
func (m *model) viewKey() int {
	if len(m.zooms) > 0 {
		return m.zooms[len(m.zooms)-1].rk
	}
	return m.rangeIdx
}

// viewLabel describes what is on screen.
func (m *model) viewLabel() string {
	if len(m.zooms) == 0 {
		return ranges[m.rangeIdx].label
	}
	v := m.zooms[len(m.zooms)-1]
	return fmtWindow(v.start, v.end)
}

func fmtWindow(a, b time.Time) string {
	a, b = a.Local(), b.Local()
	l := "3:04 PM"
	if b.Sub(a) > 20*time.Hour {
		l = "Jan 2 3:04 PM"
	}
	return a.Format(l) + " → " + b.Format(l) + "  (" + fmtDur(b.Sub(a)) + ")"
}

func fmtDur(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%.1fd", d.Hours()/24)
	case d >= 2*time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

type refreshMsg struct{}

func every() tea.Cmd {
	return tea.Tick(60*time.Second, func(time.Time) tea.Msg { return refreshMsg{} })
}

// load fetches what is on screen for every pane.
func (m *model) load() tea.Cmd {
	rk := m.viewKey()
	var start, end time.Time
	var iso string
	var gd time.Duration
	if len(m.zooms) > 0 {
		v := m.zooms[len(m.zooms)-1]
		iso, gd = zoomGrain(v.end.Sub(v.start))
		start, end = v.start.Truncate(gd), v.end
	} else {
		end = time.Now().UTC().Truncate(time.Minute)
		start = end.Add(-ranges[m.rangeIdx].d)
		iso, gd = pickGrain(m.rangeIdx)
	}
	var cmds []tea.Cmd
	for pi, p := range m.panes {
		k := key{pi, rk}
		if m.loading[k] {
			continue
		}
		m.loading[k] = true
		cmds = append(cmds, fetch(p, k, start, end, iso, gd))
	}
	if m.logs != nil && !m.loading[key{-1, rk}] {
		m.loading[key{-1, rk}] = true
		cmds = append(cmds, fetchTable(m.logs, rk, start, end))
	}
	return tea.Batch(cmds...)
}

// zoomTo zooms every pane to the [a, b] slice of the current view.
func (m *model) zoomTo(a, b float64) tea.Cmd {
	old := m.viewKey()
	s, ok := m.cache[key{0, old}]
	if !ok || s.n < 3 || b-a < 0.015 {
		return nil // nothing loaded, or a click rather than a drag
	}
	start, end := s.timeAt(a), s.timeAt(b)
	if end.Sub(start) < 3*time.Minute {
		end = start.Add(3 * time.Minute)
	}
	m.zoomSeq++
	v := view{start: start, end: end, rk: 1000 + m.zoomSeq}
	m.zooms = append(m.zooms, v)
	for pi := range m.panes { // instant preview from what is already loaded
		if ps, ok := m.cache[key{pi, old}]; ok && ps.n > 2 {
			m.cache[key{pi, v.rk}] = ps.slice(start, end, v.rk)
		}
	}
	return m.load() // then refine with a finer grain
}

// theme returns a pane's theme (the default when none are set, e.g. in tests).
func (m *model) theme(p pane) theme {
	if len(m.themes) == 0 {
		return curated[0]
	}
	return m.themes[p.theme%len(m.themes)]
}

func (m *model) Init() tea.Cmd { return tea.Batch(every(), m.load()) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		if m.kitty {
			m.cellW, m.cellH = cellSize()
		}
	case series:
		k := key{msg.pane, msg.rangeIdx}
		m.loading[k] = false
		if msg.err != nil {
			if old, ok := m.cache[k]; ok && old.err == nil {
				old.err = msg.err
				m.cache[k] = old
				return m, nil
			}
		}
		if old, ok := m.cache[k]; (!ok || old.n == 0) && msg.n > 0 {
			if m.born == nil {
				m.born = map[key]time.Time{}
			}
			m.born[k] = time.Now()
			m.cache[k] = msg
			return m, m.ensureTick()
		}
		m.cache[k] = msg
	case tableData:
		return m, m.onTable(msg)
	case pixReadyMsg:
		m.onPixReady(msg)
	case discoMsg:
		return m, m.onDisco(msg)
	case chatTickMsg:
		return m, m.onChatTick()
	case refreshMsg:
		if len(m.zooms) > 0 {
			return m, every() // a zoomed window is fixed; nothing to refresh
		}
		return m, tea.Batch(m.load(), every())
	case tea.MouseMsg:
		if handled, cmd := m.chatMouse(msg); handled {
			return m, cmd
		}
		if msg.Action == tea.MouseActionPress && (msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown) {
			if !m.chatRect.contains(msg.X, msg.Y) {
				d := 3
				if msg.Button == tea.MouseButtonWheelUp {
					d = -3
				}
				// over the table, scroll its rows; at either end, scroll the page
				if !m.tableScreen.contains(msg.X, msg.Y) || !m.tableScrollBy(d) {
					m.scrollBy(d)
				}
			}
			return m, nil
		}
		gi := -1
		for i, g := range m.graphs {
			if g.contains(msg.X, msg.Y) {
				gi = i
			}
		}
		frac := func(g rect) float64 {
			return math.Max(0, math.Min(1, (float64(msg.X-g.x)+0.5)/float64(g.w)))
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			m.chat.focus = m.chat.open && m.chatRect.contains(msg.X, msg.Y)
			if m.clickHeader(msg.X, msg.Y) {
				return m, nil // sorted; not a pane click (a quick second click reverses, not full screen)
			}
			if m.clickPane(msg.X, msg.Y) {
				return m, nil // double-click drilled in or out; don't start a drag
			}
		}
		switch {
		case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && gi >= 0:
			f := frac(m.graphs[gi])
			m.drag = dragState{on: true, g: gi, a: f, b: f}
		case m.drag.on && msg.Action == tea.MouseActionMotion && m.drag.g < len(m.graphs):
			m.drag.b = frac(m.graphs[m.drag.g])
		case m.drag.on && msg.Action == tea.MouseActionRelease:
			if m.drag.g < len(m.graphs) {
				m.drag.b = frac(m.graphs[m.drag.g])
			}
			d := m.drag
			m.drag.on = false
			m.hover = -1
			return m, m.zoomTo(math.Min(d.a, d.b), math.Max(d.a, d.b))
		}
		m.hover = -1
		if gi >= 0 && !m.drag.on {
			m.hover = frac(m.graphs[gi])
		}
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.chat.open && m.chat.focus {
			return m, m.chatKey(msg)
		}
		switch k := msg.String(); k {
		case "q":
			return m, tea.Quit
		case "?":
			m.toggleHelp()
			return m, m.ensureTick()
		case "up", "k", "down", "j", "pgup", "pgdown", " ", "g", "home", "G", "end":
			m.scrollKey(k)
		case "/":
			m.openChat()
			return m, m.ensureTick()
		case "y", "n":
			return m, m.decide(k == "y")
		case "u":
			return m, m.undoLast()
		case "c":
			m.disco = false
			m.themes = randomThemes(len(m.panes))
		case "C":
			m.cycleCandidate()
		case "d":
			return m, m.toggleDisco()
		case "i":
			m.noInspect = !m.noInspect
		case "s":
			m.cycleStyle()
		case "o":
			if m.tableSel() {
				m.cycleSort()
			}
		case "O":
			if m.tableSel() && m.sortCol > 0 {
				m.sortBy(m.sortCol - 1) // same column: flip
			}
		case "[":
			m.moveSel(-1)
		case "]":
			m.moveSel(1)
		case "enter", "f":
			m.toggleFull()
		case "esc", "backspace", "z":
			switch {
			case k == "esc" && m.help.open:
				m.toggleHelp()
				return m, m.ensureTick()
			case m.drag.on:
				m.drag.on = false
			case m.sel.full && k != "z":
				m.toggleFull() // back to the dashboard
			case len(m.zooms) > 0:
				m.zooms = m.zooms[:len(m.zooms)-1] // back one zoom level
			case k == "esc" && m.chat.open:
				m.closeChat()
				return m, m.ensureTick()
			case k == "esc":
				return m, tea.Quit
			}
		case "1", "2", "3", "4", "5":
			return m, m.selectRange(int(k[0] - '1'))
		case "left", "h":
			return m, m.selectRange((m.rangeIdx + len(ranges) - 1) % len(ranges))
		case "right", "l", "t", "tab":
			return m, m.selectRange((m.rangeIdx + 1) % len(ranges))
		case "r":
			return m, m.load()
		}
	}
	return m, nil
}

func (m *model) scrollBy(d int) {
	if m.sel.full {
		return // one pane fills the screen; keep the dashboard's position
	}
	m.scroll = max(0, min(m.maxScroll, m.scroll+d))
}

func (m *model) selectRange(i int) tea.Cmd {
	m.rangeIdx, m.zooms = i, nil
	if s, ok := m.cache[key{0, i}]; ok && time.Since(s.fetched) < 60*time.Second {
		return nil
	}
	return m.load()
}

// ---------- formatting ----------

func fmtNum(v float64) string {
	switch {
	case v >= 1e9:
		return fmt.Sprintf("%.2fB", v/1e9)
	case v >= 1e6:
		return fmt.Sprintf("%.2fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

// fmtAxis is fmtNum without a trailing ".0" (200k, 1.5M).
func fmtAxis(v float64) string {
	s := fmtNum(v)
	for _, suf := range []string{"k", "M", "B"} {
		s = strings.Replace(s, ".0"+suf, suf, 1)
		s = strings.Replace(s, ".00"+suf, suf, 1)
	}
	return s
}

func fmtGrain(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

func sum(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

func trim(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if n > 3 && len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

// niceZero returns a 0-based axis with 4 round steps covering max, like Azure.
func niceZero(mx float64) (top, step float64) {
	if mx <= 0 {
		return 4, 1
	}
	mag := math.Pow(10, math.Floor(math.Log10(mx/4)))
	for _, mul := range []float64{1, 2, 2.5, 5, 10} {
		step = mul * mag
		if 4*step >= mx*1.02 {
			break
		}
	}
	return 4 * step, step
}

// ---------- chart chrome ----------

func (c *canvas) grid(gr rect, lblX int, step float64) {
	for k := 0; k <= 4; k++ {
		y := gr.y + gr.h - 1 - int(math.Round(float64(k)/4*float64(gr.h-1)))
		c.rightText(lblX, y, fmtAxis(float64(k)*step), colDim, false)
		ch := '─'
		if k == 0 {
			ch = '━'
		}
		for x := gr.x; x < gr.x+gr.w; x++ {
			c.set(x, y, ch, colGrid, false)
		}
	}
}

func (c *canvas) timeAxis(gr rect, y int, s series) {
	span := s.span()
	_, off := time.Now().Zone()
	tz := fmt.Sprintf("UTC%+03d:%02d", off/3600, abs(off%3600)/60)
	if span <= 0 {
		return
	}
	steps := []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
		15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour,
		12 * time.Hour, 24 * time.Hour, 48 * time.Hour, 7 * 24 * time.Hour}
	maxTicks := max(2, gr.w/10)
	step := steps[len(steps)-1]
	for _, st := range steps {
		if int(span/st) <= maxTicks {
			step = st
			break
		}
	}
	layout := "3:04 PM"
	switch {
	case step >= 7*24*time.Hour:
		layout = "Jan 2"
	case step >= 24*time.Hour:
		layout = "Mon 2"
	case step >= time.Hour:
		layout = "3 PM"
	}
	start := s.start.Local()
	base := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.Local)
	t := base.Add(time.Duration(math.Ceil(float64(start.Sub(base))/float64(step))) * step)
	last := gr.x - 2
	for ; !t.After(s.start.Add(span)); t = t.Add(step) {
		x := gr.x + int(float64(t.Sub(s.start))/float64(span)*float64(gr.w-1))
		l := t.Format(layout)
		lx := x - len(l)/2
		if lx <= last+1 || lx < gr.x || lx+len(l) > gr.x+gr.w {
			continue
		}
		c.text(lx, y, l, colDim, false)
		last = lx + len(l)
	}
	if tzx := gr.x + gr.w + gutter - len(tz); tzx > last+2 { // timezone only if it fits
		c.text(tzx, y, tz, colDim, false)
	}
}

// tag prints the last value at the right edge, level with where the line ends.
func (c *canvas) tag(x int, gr rect, dotY int, v float64, col rgb, used map[int]bool) {
	y := gr.y + gr.h - 1 - dotY/4
	for used[y] {
		y--
	}
	used[y] = true
	c.set(x, y, '◂', col, false)
	c.text(x+1, y, fmtAxis(v), col, true)
}

// overlay draws the hover crosshair, point markers and a tooltip.
func (c *canvas) overlay(gr rect, frac float64, s series, lines []line, tops [][]int, labels map[string]string) rect {
	cx := gr.x + min(gr.w-1, int(frac*float64(gr.w)))
	for y := gr.y; y < gr.y+gr.h; y++ {
		if p := c.at(cx, y); p != nil && (p.ch == ' ' || p.ch == '─' || p.ch == '━' || p.ch == '▀') {
			p.ch, p.fg = '│', colCross
		}
	}
	idx := min(s.n-1, int(math.Round(frac*float64(s.n-1))))
	dotX := min(gr.w*2-1, int(frac*float64(gr.w*2)))
	for li, l := range lines {
		if tops[li] == nil {
			continue
		}
		dotY := tops[li][dotX]
		y := gr.y + gr.h - 1 - dotY/4
		c.set(cx, y, '●', l.g.at(float64(dotY)/float64(gr.h*4)), true)
	}

	// tooltip
	when := s.start.Add(time.Duration(idx) * s.grainD).Local().Format("Mon Jan 2  3:04 PM")
	rows := [][2]string{}
	for _, l := range lines {
		rows = append(rows, [2]string{labels[l.key], fmtNum(l.vals[idx])})
	}
	w := len(when) + 4
	for _, r := range rows {
		w = max(w, len(r[0])+len(r[1])+8)
	}
	h := len(rows) + 4
	tx := cx + 3
	if tx+w > gr.x+gr.w {
		tx = cx - 3 - w
	}
	ty := gr.y + 1
	box := rect{tx, ty, w, h}
	for y := box.y; y < box.y+box.h; y++ {
		for x := box.x; x < box.x+box.w; x++ {
			c.set(x, y, ' ', colText, false)
			c.paint(x, y, colTipBg)
		}
	}
	c.frame(box, colBorder)
	c.text(tx+2, ty+1, when, colTitle, true)
	for i, r := range rows {
		y := ty + 2 + i
		c.set(tx+2, y, '■', lines[i].g.at(0.15), false)
		c.text(tx+4, y, r[0], colDim, false)
		c.rightText(tx+w-2, y, r[1], colTitle, true)
	}
	c.rightText(tx+w-2, ty+h-2, "per "+fmtGrain(s.grainD), colDim, false)
	return box
}

// selection shades the dragged range in every pane, with its time span.
func (c *canvas) selection(gr rect, a, b float64, s series) {
	if a > b {
		a, b = b, a
	}
	x0 := gr.x + int(a*float64(gr.w))
	x1 := gr.x + min(gr.w-1, int(b*float64(gr.w)))
	hl := lerp(colBg, gTheme[0], 0.22)
	for x := x0; x <= x1; x++ {
		for y := gr.y; y < gr.y+gr.h; y++ {
			c.paint(x, y, hl)
		}
	}
	for _, x := range []int{x0, x1} {
		for y := gr.y; y < gr.y+gr.h; y++ {
			if p := c.at(x, y); p != nil && (p.ch == ' ' || p.ch == '─' || p.ch == '━' || p.ch == '▀') {
				p.ch, p.fg = '│', gTheme[0]
			}
		}
	}
	if s.n < 2 {
		return
	}
	lbl := " " + fmtWindow(s.timeAt(a), s.timeAt(b)) + " "
	lx := max(gr.x, min(gr.x+gr.w-len([]rune(lbl)), (x0+x1)/2-len([]rune(lbl))/2))
	for i := range []rune(lbl) {
		c.paint(lx+i, gr.y-1, lerp(colBg, gTheme[0], 0.55))
	}
	c.text(lx, gr.y-1, lbl, colTitle, true)
}

// ---------- panes ----------

const (
	minPaneH = 16 // below this a chart is too short to read; scroll instead
	yw       = 6  // y-axis label width
	gutter   = 8  // right-side space for last-value tags
)

func (m *model) body(c *canvas, in rect, k key) (series, bool) {
	s, have := m.cache[k]
	if !have || (s.n == 0 && s.err == nil) {
		msg := "loading " + m.viewLabel() + " from Azure Monitor…"
		if have {
			msg = "no data for this range"
		}
		c.text(in.x+max(1, (in.w-len([]rune(msg)))/2), in.y+in.h/2, msg, colDim, false)
		return s, false
	}
	if s.n == 0 {
		c.text(in.x+2, in.y+in.h/2, "error: "+trim(s.err.Error(), in.w-12), colAccent, false)
		return s, false
	}
	if s.err != nil {
		c.text(in.x+2, in.y+1, "refresh failed: "+trim(s.err.Error(), in.w-22), colAccent, false)
	}
	return s, true
}

// drawPane renders one pane's legend, chart, tags, axis and hover overlay.
func (m *model) drawPane(c *canvas, r rect, pi int) {
	p := m.panes[pi]
	foot := p.title + " · " + p.metric + " (Sum)"
	if p.splitDim != "" {
		foot += " by status"
	}
	var hid []string
	for _, k := range []string{"2xx", "3xx", "4xx", "5xx", "other", "1xx"} {
		if m.hidden[pi][k] {
			if k == "other" {
				k = "None"
			}
			hid = append(hid, k)
		}
	}
	if len(hid) > 0 {
		foot += " · hiding " + strings.Join(hid, ", ")
	}
	t := m.theme(p)
	st := m.styleFor(m.posOf(pi))
	pixels := st.name == "pixels" && m.kitty
	stName := st.name
	if st.name == "pixels" && !m.kitty {
		stName = "pixels (no kitty graphics → hd)"
	}
	in := c.box(r, pi+1, stName+" · "+p.name, foot)
	if m.selected(pi) && !m.sel.full {
		c.recolor(r, t.g[1])
	}
	if t, ok := m.flash[pi]; ok {
		if e := time.Since(t); e < 1500*time.Millisecond {
			c.recolor(r, lerp(gTheme[1], colBorder, float64(e)/float64(1500*time.Millisecond)))
		}
	}
	gr := rect{in.x + yw + 2, in.y + 2, in.w - yw - 3 - gutter, in.h - 4}
	axisY := gr.y + gr.h + 1
	if in.h < 12 { // compact: no spacer rows
		gr.y, gr.h = in.y+1, in.h-2
		axisY = gr.y + gr.h
	}
	m.graphs = append(m.graphs, gr)
	s, ok := m.body(c, in, key{pi, m.viewKey()})
	if !ok {
		return
	}

	var lines []line
	labels := map[string]string{"total": p.metric, "other": "None"}
	if p.splitDim == "" {
		lines = []line{{key: "total", vals: s.dims["total"], g: t.g, fill: true}}
	} else {
		order := []struct {
			k string
			g gradient
		}{{"2xx", t.g}, {"3xx", flat(col3xx)}, {"1xx", flat(colOther)},
			{"other", flat(colOther)}, {"4xx", flat(t.c4)}, {"5xx", flat(t.c5)}}
		for _, o := range order {
			if v, ok := s.dims[o.k]; ok && !m.hidden[pi][o.k] {
				lines = append(lines, line{key: o.k, vals: v, g: o.g, fill: o.k == "2xx"})
			}
			if _, ok := labels[o.k]; !ok {
				labels[o.k] = o.k
			}
		}
	}
	if len(lines) == 0 {
		c.text(in.x+2, in.y+in.h/2, "no data for this range", colDim, false)
		return
	}

	// legend: swatch, name, total
	lx := in.x + 2
	peak := 0.0
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		for _, v := range l.vals {
			peak = math.Max(peak, v)
		}
	}
	peakTxt := "peak " + fmtAxis(peak) + "/" + fmtGrain(s.grainD)
	rank := map[string]int{"total": 0, "2xx": 0, "4xx": 1, "5xx": 2, "3xx": 3, "other": 4, "1xx": 5}
	legend := append([]line(nil), lines...)
	sort.SliceStable(legend, func(i, j int) bool { return rank[legend[i].key] < rank[legend[j].key] })
	for _, l := range legend {
		name, tot := labels[l.key], fmtNum(sum(l.vals))
		if lx+len(name)+len(tot)+4 > in.x+in.w-len(peakTxt)-4 {
			break
		}
		c.set(lx, in.y, '━', l.g.at(0.15), true)
		c.set(lx+1, in.y, '━', l.g.at(0.15), true)
		lx = c.text(lx+3, in.y, name+" ", colDim, false)
		lx = c.text(lx, in.y, tot, colTitle, true) + 3
	}
	c.rightText(in.x+in.w-2, in.y, peakTxt, colDim, false)

	top, step := niceZero(peak)
	c.grid(gr, gr.x-2, step)
	var tops [][]int
	if pixels { // no draw-in: each frame would be a new image
		tops = m.drawPixels(c, gr, lines, top, pi)
	} else {
		k := key{pi, m.viewKey()}
		for i := range lines {
			lines[i].vals = m.grow(k, lines[i].vals)
		}
		tops = st.draw(c, gr, lines, top)
	}
	c.timeAxis(gr, axisY, s)

	used := map[int]bool{}
	for li := len(lines) - 1; li >= 0; li-- {
		l := lines[li]
		if sum(l.vals) == 0 || (li != 0 && l.key != "4xx") {
			continue // tag the main series and 4xx only, to stay uncluttered
		}
		last := tops[li][len(tops[li])-1]
		c.tag(gr.x+gr.w+1, gr, last, l.vals[len(l.vals)-1], l.g.at(float64(last)/float64(gr.h*4)), used)
	}
	if m.drag.on {
		c.selection(gr, m.drag.a, m.drag.b, s)
	} else if m.hover >= 0 && !m.noInspect {
		box := c.overlay(gr, m.hover, s, lines, tops, labels)
		if pixels {
			m.occTall = append(m.occTall, box) // the image must not show through the tooltip
		}
	}
}

// ---------- view ----------

func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	w, h := m.w, m.h
	c := newCanvas(w, h)
	m.pixReqs, m.occTall, m.helpRect = m.pixReqs[:0], m.occTall[:0], rect{}
	m.graphs = m.graphs[:0]
	if w < 100 || h < 18 {
		c.text(1, 1, "terminal too small (need 100x18)", colAccent, true)
		return c.String()
	}

	x := c.text(2, 0, "azdash", colTitle, true)
	x = c.text(x, 0, "  ›  ", colDim, false)
	x = c.text(x, 0, "requests", colText, false)
	if m.sel.full && m.sel.pos < len(m.order) {
		p := m.panes[m.order[m.sel.pos]]
		x = c.text(x, 0, "  ›  ", colDim, false)
		x = c.text(x, 0, p.title+" · "+p.name, colTitle, true)
	} else if m.sel.full && m.tableSel() {
		x = c.text(x, 0, "  ›  ", colDim, false)
		x = c.text(x, 0, m.logs.title+" · "+m.logs.name, colTitle, true)
	}

	tabsW := 0
	for _, r := range ranges {
		tabsW += len(r.label) + 3
	}
	tx := w - 1 - tabsW
	for i, r := range ranges {
		if i == m.rangeIdx && len(m.zooms) == 0 {
			for k := 0; k < len(r.label)+2; k++ {
				c.paint(tx+k, 0, lerp(colBg, colAccent, 0.85))
			}
			c.text(tx+1, 0, r.label, colTitle, true)
		} else {
			c.text(tx+1, 0, r.label, colDim, false)
		}
		tx += len(r.label) + 3
	}
	status := ""
	for k, l := range m.loading {
		if l && k.rng == m.viewKey() {
			status = "● loading   "
		}
	}
	if s, ok := m.cache[key{0, m.viewKey()}]; ok && status == "" && !s.fetched.IsZero() {
		status = "updated " + s.fetched.Format("3:04:05 PM") + "   "
	}
	if len(m.zooms) > 0 {
		z := " ⌕ " + m.viewLabel() + " "
		zx := w - 1 - tabsW - 2 - len([]rune(status)) - len([]rune(z))
		for i := range []rune(z) {
			c.paint(zx+i, 0, lerp(colBg, gTheme[0], 0.55))
		}
		c.text(zx, 0, z, colTitle, true)
	}
	c.rightText(w-1-tabsW-1, 0, status, colDim, false)

	// header hints: just the essentials; ? opens the full list
	hints := [][2]string{{"?", "commands"}}
	switch {
	case m.chat.open && m.chat.focus:
		full := "full screen"
		if m.chat.full {
			full = "side panel"
		}
		hints = [][2]string{{"enter", "send"}, {"ctrl+f", full}, {"drag", "copy"}, {"ctrl+y", "copy reply"}, {"esc", "leave chat"}}
	case m.pendingProposal() != nil:
		hints = append(hints, [2]string{"y/n", "apply/discard"})
	case m.sel.full:
		hints = append(hints, [2]string{"esc", "back to dashboard"}, [2]string{"[ ]", "next pane"})
	case len(m.zooms) > 0:
		hints = append(hints, [2]string{"esc", "zoom out"})
	case len(m.undo) > 0:
		hints = append(hints, [2]string{"u", "undo"})
	}
	if m.sel.on && !m.sel.full && !(m.chat.open && m.chat.focus) {
		hints = append(hints, [2]string{"enter", "full screen"})
	}
	if m.tableSel() && !(m.chat.open && m.chat.focus) {
		if m.tableMax > 0 {
			hints = append(hints, [2]string{"↑↓", "rows"})
		}
		hints = append(hints, [2]string{"o", "sort"})
	}
	if m.maxScroll > 0 && !m.sel.full && !m.tableSel() {
		hints = append(hints, [2]string{"↑↓", "scroll"})
	}
	hints = append(hints, [2]string{"s", "style: " + m.styleLabel()})
	if len(m.themes) == 1 && !m.disco {
		hints = append(hints, [2]string{"C", fmt.Sprintf("theme: %s %d/%d", m.themes[0].name, m.cand+1, len(candidates))})
	}
	if m.disco {
		hints = append(hints, [2]string{"d", "stop disco"})
	}
	if m.noInspect {
		hints = append(hints, [2]string{"i", "inspect off"})
	}
	kx := x + 5
	limit := w - 1 - tabsW - 2 - len([]rune(status)) // keep clear of the status and range tabs
	if len(m.zooms) > 0 {
		limit -= len([]rune(m.viewLabel())) + 4
	}
	for _, k := range hints {
		if kx+len([]rune(k[0]))+len([]rune(k[1]))+1 > limit {
			break
		}
		kx = c.text(kx, 0, k[0], colAccent, true)
		kx = c.text(kx+1, 0, k[1], colDim, false) + 3
	}
	if m.disco { // rainbow badge, hue shifts each beat
		for i, r := range []rune("✦ DISCO ✦") {
			c.set(kx+i, 0, r, hsl(float64(m.discoBeat*67+i*40), 1, 0.65), true)
		}
	}

	const top = 1
	viewH := h - top
	dw := w
	m.chatRect = rect{}
	cw := max(40, min(60, w*30/100))
	if m.chat.open { // the dashboard narrows at once; the panel flies in over the gap
		dw = w - cw
	}
	if m.order == nil {
		for i := range m.panes {
			m.order = append(m.order, i)
		}
	}
	if m.sel.pos >= m.nSel() {
		m.sel.pos = max(0, m.nSel()-1)
	}
	if m.nSel() == 0 {
		m.sel.on, m.sel.full = false, false
	}
	// what to draw, as positions in m.order: everything, or the drilled-in pane
	vis := make([]int, len(m.order))
	for i := range vis {
		vis[i] = i
	}
	if m.sel.full {
		vis = []int{m.sel.pos}
		if m.tableSel() {
			vis = nil // the table alone
		}
	}
	// grid: two columns when there is room, otherwise one; a short last row spans the width
	n := len(vis)
	cols := 1
	if n > 1 && dw >= 100 {
		cols = 2
	}
	if n == 2 && dw < 120 {
		cols = 1
	}
	rows := (n + cols - 1) / max(1, cols)
	chartRows := rows
	table := m.logs != nil && (!m.sel.full || m.tableSel()) // the table is its own full-width row
	if table {
		rows++
	}
	// rows fill the screen when they fit at a usable height; otherwise they keep
	// a fixed height (two per screen, at least minPaneH) and the area scrolls
	rowY := func(r int) int { return viewH * r / max(1, rows) }
	total := viewH
	if rows > 0 && viewH/rows < minPaneH {
		ph := max(minPaneH, viewH/2)
		rowY = func(r int) int { return ph * r }
		total = ph * rows
	}
	m.maxScroll = max(0, total-viewH)
	scroll := 0 // full screen keeps the dashboard's scroll position for later
	if !m.sel.full {
		m.scroll = max(0, min(m.scroll, m.maxScroll))
		scroll = m.scroll
	}

	tall := newCanvas(dw, total)
	toScreen := func(r rect) rect { // scroll space -> screen, clipped to the view
		y0, y1 := max(top, r.y+top-scroll), min(h, r.y+r.h+top-scroll)
		return rect{r.x, y0, r.w, max(0, y1-y0)}
	}
	if !m.sel.full {
		m.sel.tall = make([]rect, m.nSel())
	}
	m.sel.screen = make([]rect, m.nSel())
	m.tableRect, m.tableScreen = rect{}, rect{}
	if table {
		m.tableRect = rect{0, rowY(chartRows), dw, rowY(chartRows+1) - rowY(chartRows)}
		m.drawTable(tall, m.tableRect, len(m.panes)+1)
		m.tableScreen = toScreen(m.tableRect)
		for i, hr := range m.tableHeads {
			m.tableHeads[i] = toScreen(hr)
		}
		if !m.sel.full {
			m.sel.tall[len(m.order)] = m.tableRect
		}
		m.sel.screen[len(m.order)] = m.tableScreen
	}
	for i, pos := range vis {
		row, col := i/cols, i%cols
		inRow := min(cols, n-row*cols)
		x0, x1 := dw*col/inRow, dw*(col+1)/inRow
		r := rect{x0, rowY(row), x1 - x0, rowY(row+1) - rowY(row)}
		m.paneOnScreen = toScreen(r).h > 0
		m.drawPane(tall, r, m.order[pos])
		if !m.sel.full {
			m.sel.tall[pos] = r
		}
		m.sel.screen[pos] = toScreen(r)
	}
	for y := 0; y < viewH; y++ { // blit the visible slice
		copy(c.cells[(top+y)*w:(top+y)*w+dw], tall.cells[(y+scroll)*dw:(y+scroll+1)*dw])
	}
	for i, g := range m.graphs {
		m.graphs[i] = toScreen(g)
	}

	if m.maxScroll > 0 { // scrollbar on the right edge of the pane area
		th := max(1, viewH*viewH/total)
		ty := top + (viewH-th)*m.scroll/m.maxScroll
		for y := top; y < h; y++ {
			ch, col := '│', colBorder
			if y >= ty && y < ty+th {
				ch, col = '┃', gTheme[0]
			}
			c.set(dw-1, y, ch, col, false)
		}
	}
	m.drawChatPanel(c, top, viewH, cw)
	if m.chat.copyOSC != "" { // clipboard write (OSC 52) rides on the header row
		c.inject(0, 0, m.chat.copyOSC)
		m.chat.copyOSC = ""
	}
	m.drawHelp(c, top)
	if m.kitty {
		m.placePixels(c, top, scroll)
	}
	m.lastCanvas = c
	return c.String()
}

// ---------- main ----------

func newPane(resource, title, metric, splitDim string) (pane, error) {
	parts := strings.Split(strings.Trim(resource, "/"), "/")
	if len(parts) < 8 || !strings.EqualFold(parts[0], "subscriptions") {
		return pane{}, fmt.Errorf("bad resource ID: %q", resource)
	}
	cred, err := azidentity.NewAzureCLICredential(nil)
	if err != nil {
		return pane{}, err
	}
	client, err := armmonitor.NewMetricsClient(parts[1], cred, nil)
	if err != nil {
		return pane{}, err
	}
	return pane{title: title, resource: resource, name: parts[len(parts)-1],
		client: client, metric: metric, splitDim: splitDim}, nil
}

// apimLogQuery feeds the table pane; the view's time range is applied by the
// API, and a row cap is appended (see tableRows).
const apimLogQuery = `AzureDiagnostics
| project TimeGenerated, url_s, responseCode_d, DurationMs
| sort by TimeGenerated desc`

func main() {
	afd := flag.String("afd", os.Getenv("AZDASH_AFD"), "Front Door profile resource ID")
	apim := flag.String("apim", os.Getenv("AZDASH_APIM"), "API Management service resource ID")
	pixels := flag.String("pixels", "auto", "kitty graphics for the pixels style: auto, on or off")
	style := flag.String("style", "mixed", "chart style on every pane: mixed, pixels, hd, glow, blocks, sextant, braille")
	flag.Parse()
	if *afd == "" || *apim == "" {
		fmt.Fprintln(os.Stderr, "usage: go run ./live -afd <front door profile ID> -apim <APIM service ID>")
		os.Exit(2)
	}
	p1, err := newPane(*afd, "front door", "RequestCount", "")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	p2, err := newPane(*apim, "apim", "Requests", "GatewayResponseCodeCategory")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	// a 2x2 grid of charts alternating front door / apim, then a log table
	var panes []pane
	for i := range 4 {
		p := p1
		if i%2 == 1 {
			p = p2
		}
		p.theme = i
		panes = append(panes, p)
	}
	logs, err := newLogSource(*apim, "apim requests", apimLogQuery)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	m := &model{
		logs:     logs,
		panes:    panes,
		themes:   []theme{curated[0]}, // ember everywhere; c / C / d to vary
		rangeIdx: 1,                   // 4h default
		cache:    map[key]series{},
		loading:  map[key]bool{},
		hover:    -1,
		flash:    map[int]time.Time{},
		hidden:   map[int]map[string]bool{},
	}
	for i, st := range styles {
		if st.name == *style {
			m.styleMode = i + 1
		}
	}
	m.kitty = *pixels == "on" || (*pixels == "auto" && kittySupported())
	if m.kitty {
		m.cellW, m.cellH = cellSize()
		defer fmt.Print(kittyCleanup)
	}
	prog := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	program = prog
	if _, err := prog.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
