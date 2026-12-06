// Throwaway visual mockup of azdash. Fake data only; no Azure calls.
// Delete the whole prototype/ folder when done: it has its own go.mod.
package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ---------- color + theme ----------

type rgb struct{ r, g, b uint8 }

func hex(s string) rgb {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return rgb{uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

func lerp(a, b rgb, t float64) rgb {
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

var (
	colBorder  = hex("#4a4a4a")
	colFocus   = hex("#9a9a9a")
	colTitle   = hex("#eeeeee")
	colText    = hex("#cfcfcf")
	colDim     = hex("#7c7c7c")
	colFaint   = hex("#333333")
	colLeader  = hex("#454545")
	colAccent  = hex("#e05a5a")
	gReq       = gradient{hex("#6fcf97"), hex("#d8c56a"), hex("#e8873a")}
	gErr       = gradient{hex("#7a2e2e"), hex("#c94a4a"), hex("#ff8080")}
	gLat       = gradient{hex("#4c6fbf"), hex("#7aa7e0"), hex("#c3a6ff")}
	gHealth    = gradient{hex("#e05555"), hex("#d8c56a"), hex("#6fcf97")}
	superDigit = []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")
)

// ---------- canvas: a grid of cells serialized to truecolor ANSI ----------

type cell struct {
	ch   rune
	fg   rgb
	bold bool
}

type canvas struct {
	w, h  int
	cells []cell
}

type rect struct{ x, y, w, h int }

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([]cell, w*h)}
	for i := range c.cells {
		c.cells[i] = cell{' ', colText, false}
	}
	return c
}

func (c *canvas) set(x, y int, ch rune, fg rgb, bold bool) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	c.cells[y*c.w+x] = cell{ch, fg, bold}
}

func (c *canvas) text(x, y int, s string, fg rgb, bold bool) int {
	for _, r := range s {
		c.set(x, y, r, fg, bold)
		x++
	}
	return x
}

func (c *canvas) String() string {
	var b strings.Builder
	var cur cell
	first := true
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			cl := c.cells[y*c.w+x]
			if first || cl.fg != cur.fg || cl.bold != cur.bold {
				bold := 22
				if cl.bold {
					bold = 1
				}
				fmt.Fprintf(&b, "\x1b[%d;38;2;%d;%d;%dm", bold, cl.fg.r, cl.fg.g, cl.fg.b)
				cur, first = cl, false
			}
			b.WriteRune(cl.ch)
		}
		if y < c.h-1 {
			b.WriteByte('\n')
		}
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

// box draws a btop-style rounded box with the title inset in the top border
// and returns the inner rect.
func (c *canvas) box(r rect, num int, title, right, footer string, focused bool) rect {
	bc := colBorder
	if focused {
		bc = colFocus
	}
	x1, y1 := r.x+r.w-1, r.y+r.h-1
	for x := r.x; x <= x1; x++ {
		c.set(x, r.y, '─', bc, false)
		c.set(x, y1, '─', bc, false)
	}
	for y := r.y; y <= y1; y++ {
		c.set(r.x, y, '│', bc, false)
		c.set(x1, y, '│', bc, false)
	}
	c.set(r.x, r.y, '╭', bc, false)
	c.set(x1, r.y, '╮', bc, false)
	c.set(r.x, y1, '╰', bc, false)
	c.set(x1, y1, '╯', bc, false)

	x := r.x + 2
	c.set(x, r.y, '┐', bc, false)
	c.set(x+1, r.y, superDigit[num], colAccent, true)
	x = c.text(x+2, r.y, title, colTitle, true)
	c.set(x, r.y, '┌', bc, false)

	if right != "" {
		rx := x1 - 2 - len([]rune(right)) - 1
		c.set(rx, r.y, '┐', bc, false)
		c.text(rx+1, r.y, right, colText, false)
		c.set(x1-2, r.y, '┌', bc, false)
	}
	if footer != "" {
		c.set(r.x+2, y1, '┘', bc, false)
		fx := c.text(r.x+3, y1, footer, colDim, false)
		c.set(fx, y1, '└', bc, false)
	}
	return rect{r.x + 1, r.y + 1, r.w - 2, r.h - 2}
}

// graph draws a filled-column braille graph. vals are 0..1. Two values per
// cell, four dot rows per cell. Color comes from the row's height, btop-style.
var (
	leftBits  = [4]rune{0x01, 0x02, 0x04, 0x40} // dot rows top -> bottom
	rightBits = [4]rune{0x08, 0x10, 0x20, 0x80}
)

func (c *canvas) graph(r rect, vals []float64, g gradient, up bool) {
	if r.w <= 0 || r.h <= 0 {
		return
	}
	n := r.w * 2
	v := make([]float64, n)
	for i := range v {
		v[i] = -1
	}
	if len(vals) > n {
		vals = vals[len(vals)-n:]
	}
	copy(v[n-len(vals):], vals)

	dots := r.h * 4
	height := func(f float64) int {
		if f < 0 {
			return 0
		}
		h := int(math.Round(f * float64(dots)))
		if h < 1 {
			h = 1
		}
		return min(h, dots)
	}
	for cx := 0; cx < r.w; cx++ {
		hl, hr := height(v[cx*2]), height(v[cx*2+1])
		for row := 0; row < r.h; row++ { // row 0 = next to the baseline
			nl := max(0, min(4, hl-row*4))
			nr := max(0, min(4, hr-row*4))
			if nl == 0 && nr == 0 {
				continue
			}
			var bits rune
			for k := 0; k < nl; k++ {
				i := k
				if up {
					i = 3 - k
				}
				bits |= leftBits[i]
			}
			for k := 0; k < nr; k++ {
				i := k
				if up {
					i = 3 - k
				}
				bits |= rightBits[i]
			}
			y := r.y + row
			if up {
				y = r.y + r.h - 1 - row
			}
			c.set(r.x+cx, y, 0x2800+bits, g.at((float64(row)+0.5)/float64(r.h)), false)
		}
	}
}

// meter draws a gradient bar: each filled cell is colored by its position.
func (c *canvas) meter(x, y, w int, frac float64, g gradient) {
	filled := int(math.Round(frac * float64(w)))
	for i := 0; i < w; i++ {
		col := colFaint
		if i < filled {
			col = g.at(float64(i) / float64(max(1, w-1)))
		}
		c.set(x+i, y, '■', col, false)
	}
}

// stat draws "label ······· value" with a dim label and bright value.
func (c *canvas) stat(x, y, w int, label, value string, vc rgb) {
	lx := c.text(x, y, label, colDim, false)
	vx := x + w - len([]rune(value))
	for i := lx + 1; i < vx-1; i++ {
		c.set(i, y, '·', colLeader, false)
	}
	c.text(vx, y, value, vc, true)
}

func (c *canvas) rightText(x, y, w int, s string, fg rgb, bold bool) {
	c.text(x+w-len([]rune(s)), y, s, fg, bold)
}

// ---------- fake data ----------

type walker struct {
	base, amp, period, noise, spikeP, spikeMag, walk float64
}

func (g *walker) next(rng *rand.Rand, t int) float64 {
	g.walk = g.walk*0.85 + rng.NormFloat64()*g.noise
	v := g.base * (1 + g.amp*math.Sin(2*math.Pi*float64(t)/g.period)) * (1 + g.walk)
	if rng.Float64() < g.spikeP {
		v *= 1 + g.spikeMag*rng.Float64()
	}
	return math.Max(0, v)
}

type origin struct {
	name    string
	flaky   bool
	health  float64
	target  float64
	lat     []float64
	latBase float64
}

type rule struct {
	name  string
	count float64
	rate  float64
}

const histLen = 2000

func push(s []float64, v float64) []float64 {
	s = append(s, v)
	if len(s) > histLen {
		s = s[len(s)-histLen:]
	}
	return s
}

type model struct {
	w, h     int
	rng      *rand.Rand
	t        int
	rangeIdx int
	focus    int
	zoom     bool

	reqGen               *walker
	req, errs, lat, hits []float64
	origins              []*origin
	rules                []*rule
	blocked, allowed     float64
	egressTiB            float64
}

var ranges = []struct {
	label string
	axis  [5]string
}{
	{"1h", [5]string{"-60m", "-45m", "-30m", "-15m", "now"}},
	{"6h", [5]string{"-6h", "-4.5h", "-3h", "-1.5h", "now"}},
	{"24h", [5]string{"-24h", "-18h", "-12h", "-6h", "now"}},
	{"7d", [5]string{"-7d", "-5d", "-3.5d", "-1.75d", "now"}},
}

func newModel(seed int64, rangeIdx int) *model {
	m := &model{
		rng:      rand.New(rand.NewSource(seed)),
		rangeIdx: rangeIdx,
		reqGen:   &walker{base: 12000, amp: 0.35, period: 260, noise: 0.05, spikeP: 0.03, spikeMag: 0.35},
		origins: []*origin{
			{name: "app-eastus-01", latBase: 120, health: 100, target: 100},
			{name: "app-eastus-02", latBase: 128, health: 100, target: 100},
			{name: "app-westus-01", latBase: 165, health: 100, target: 100, flaky: true},
			{name: "app-northeu-01", latBase: 190, health: 100, target: 100},
		},
		rules: []*rule{
			{name: "SQLi-942100", rate: 0.9},
			{name: "XSS-941100", rate: 0.55},
			{name: "BotMgr-Bad", rate: 0.45},
			{name: "LFI-930100", rate: 0.25},
			{name: "RCE-932100", rate: 0.12},
			{name: "RateLimit-01", rate: 0.35},
		},
		egressTiB: 1.2,
	}
	for i := 0; i < 1200; i++ {
		m.step()
	}
	return m
}

func (m *model) step() {
	m.t++
	rng := m.rng
	r := m.reqGen.next(rng, m.t)
	e := r * (0.004 + 0.004*math.Abs(rng.NormFloat64()))
	if rng.Float64() < 0.025 {
		e *= 4 + 6*rng.Float64()
	}
	lat := 150 + 60*(r/m.reqGen.base-1) + 18*rng.NormFloat64()
	if rng.Float64() < 0.02 {
		lat += 120 * rng.Float64()
	}
	hit := 0.91 + 0.03*math.Sin(float64(m.t)/90) + 0.01*rng.NormFloat64()

	m.req = push(m.req, r)
	m.errs = push(m.errs, e)
	m.lat = push(m.lat, math.Max(40, lat))
	m.hits = push(m.hits, math.Max(0, math.Min(1, hit)))

	for _, o := range m.origins {
		if o.flaky && rng.Float64() < 0.012 {
			o.target = 55 + 30*rng.Float64()
		} else if rng.Float64() < 0.04 {
			o.target = 100
		}
		o.health += (o.target - o.health) * 0.15
		o.health = math.Min(100, o.health+rng.NormFloat64()*0.6)
		ol := o.latBase + 20*rng.NormFloat64() + (100-o.health)*3
		o.lat = push(o.lat, math.Max(20, ol))
	}

	for _, ru := range m.rules {
		ru.count += ru.rate * rng.Float64() * 4
	}
	m.blocked = 0
	for _, ru := range m.rules {
		m.blocked += ru.count
	}
	m.allowed += r / 60
	m.egressTiB += r * 0.0000004
}

func last(s []float64) float64 { return s[len(s)-1] }

func window(s []float64, n int) []float64 {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func maxOf(s []float64) float64 {
	m := 0.0
	for _, v := range s {
		m = math.Max(m, v)
	}
	return m
}

func scaled(s []float64, top float64) []float64 {
	out := make([]float64, len(s))
	for i, v := range s {
		out[i] = v / top
	}
	return out
}

// fit maps values into 0..1 over [min*floor, max*head] so variation is visible.
func fit(s []float64, floor, head float64) []float64 {
	lo, hi := math.Inf(1), 0.0
	for _, v := range s {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	lo, hi = lo*floor, hi*head
	out := make([]float64, len(s))
	for i, v := range s {
		out[i] = (v - lo) / math.Max(1e-9, hi-lo)
	}
	return out
}

func fmtNum(v float64) string {
	switch {
	case v >= 1e6:
		return fmt.Sprintf("%.2fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

// ---------- panels ----------

func (m *model) axis(c *canvas, x, y, w int) {
	labels := ranges[m.rangeIdx].axis
	for i, l := range labels {
		lw := len([]rune(l))
		px := x + i*(w-1)/4 - lw/2
		if i == 0 {
			px = x
		} else if i == 4 {
			px = x + w - lw
		}
		c.text(px, y, l, colDim, false)
	}
}

func (m *model) drawRequests(c *canvas, r rect, f bool) {
	in := c.box(r, 1, "requests", ranges[m.rangeIdx].label, "afd-prod · 3 endpoints · Standard", f)
	if in.w < 20 || in.h < 5 {
		return
	}
	n := in.w * 2
	req, errs := window(m.req, n), window(m.errs, n)
	cur := last(m.req)

	x := c.text(in.x+1, in.y, "▲ ", gReq[2], false)
	x = c.text(x, in.y, "requests ", colDim, false)
	x = c.text(x, in.y, fmtNum(cur)+"/min", colTitle, true)
	c.text(x+2, in.y, "peak "+fmtNum(maxOf(req)), colDim, false)

	pct := fmt.Sprintf("%.2f%%", 100*last(m.errs)/cur)
	rx := in.x + in.w - 1 - len([]rune("▼ 4xx+5xx "+pct))
	x = c.text(rx, in.y, "▼ ", gErr[2], false)
	x = c.text(x, in.y, "4xx+5xx ", colDim, false)
	c.text(x, in.y, pct, colTitle, true)

	gh := in.h - 2
	up := gh * 2 / 3
	c.graph(rect{in.x, in.y + 1, in.w, up}, fit(req, 0.8, 1.04), gReq, true)
	ev := scaled(errs, maxOf(errs))
	for i, v := range ev {
		ev[i] = math.Sqrt(v) * 0.9
	}
	c.graph(rect{in.x, in.y + 1 + up, in.w, gh - up}, ev, gErr, false)
	m.axis(c, in.x+1, in.y+in.h-1, in.w-2)
}

func (m *model) drawLatency(c *canvas, r rect, f bool) {
	in := c.box(r, 2, "latency", "ms", "", f)
	if in.w < 16 || in.h < 4 {
		return
	}
	cur := last(m.lat)
	w := in.w - 2
	c.stat(in.x+1, in.y, w, "Total p95", fmt.Sprintf("%.0f ms", cur), colTitle)
	c.stat(in.x+1, in.y+1, w, "Origin p95", fmt.Sprintf("%.0f ms", cur*0.78), colTitle)
	c.stat(in.x+1, in.y+2, w, "Total p50", fmt.Sprintf("%.0f ms", cur*0.52), colText)
	lat := window(m.lat, in.w*2)
	c.graph(rect{in.x, in.y + 4, in.w, in.h - 4}, fit(lat, 0.7, 1.05), gLat, true)
}

func (m *model) drawOrigins(c *canvas, r rect, f bool) {
	in := c.box(r, 3, "origins", "health", "og-default", f)
	if in.w < 30 {
		return
	}
	for i, o := range m.origins {
		y := in.y + i*3
		if y+1 >= in.y+in.h {
			break
		}
		dot := gHealth.at((o.health - 50) / 50)
		x := c.text(in.x+1, y, "● ", dot, false)
		c.text(x, y, o.name, colTitle, true)

		ms := fmt.Sprintf("%4.0fms", last(o.lat))
		sw := min(16, in.w/3)
		c.rightText(in.x, y, in.w-1, ms, colText, false)
		lat := window(o.lat, sw*2)
		c.graph(rect{in.x + in.w - 1 - len(ms) - 1 - sw, y, sw, 1}, fit(lat, 0.7, 1.0), gLat, true)

		pct := fmt.Sprintf("%3.0f%%", o.health)
		lx := c.text(in.x+3, y+1, "health ", colDim, false)
		mw := in.x + in.w - 1 - len(pct) - 1 - lx
		c.meter(lx, y+1, mw, o.health/100, gHealth)
		c.rightText(in.x, y+1, in.w-1, pct, colTitle, true)
	}
}

func (m *model) drawWAF(c *canvas, r rect, f bool) {
	in := c.box(r, 4, "waf", "blocks", "", f)
	if in.w < 24 || in.h < 4 {
		return
	}
	w := in.w - 2
	c.stat(in.x+1, in.y, w, "Blocked", fmtNum(m.blocked), gErr[2])
	c.stat(in.x+1, in.y+1, w, "Allowed", fmtNum(m.allowed), colTitle)
	c.stat(in.x+1, in.y+2, w, "Block rate", fmt.Sprintf("%.2f%%", 100*m.blocked/(m.blocked+m.allowed)), colText)
	c.text(in.x+1, in.y+4, "top rules", colDim, false)
	top := 0.0
	for _, ru := range m.rules {
		top = math.Max(top, ru.count)
	}
	for i, ru := range m.rules {
		y := in.y + 5 + i
		if y >= in.y+in.h {
			break
		}
		c.text(in.x+1, y, ru.name, colText, false)
		cnt := fmtNum(ru.count)
		bx := in.x + 15
		bw := in.x + in.w - 1 - len(cnt) - 1 - bx
		filled := int(math.Round(ru.count / top * float64(bw)))
		for k := 0; k < filled; k++ {
			c.set(bx+k, y, '■', gErr.at(0.35+0.65*float64(k)/float64(max(1, bw))), false)
		}
		c.rightText(in.x, y, in.w-1, cnt, colTitle, true)
	}
}

func (m *model) drawCache(c *canvas, r rect, f bool) {
	in := c.box(r, 5, "cache", "", "", f)
	if in.w < 24 || in.h < 4 {
		return
	}
	w := in.w - 2
	row := func(y int, label string, v float64) {
		pct := fmt.Sprintf("%3.0f%%", v*100)
		c.text(in.x+1, y, label, colDim, false)
		mx := in.x + 13
		c.meter(mx, y, in.x+in.w-1-len(pct)-1-mx, v, gHealth)
		c.rightText(in.x, y, in.w-1, pct, colTitle, true)
	}
	h := last(m.hits)
	row(in.y, "byte hit", h)
	row(in.y+1, "request hit", math.Min(1, h*1.03))
	c.stat(in.x+1, in.y+3, w, "Egress", fmt.Sprintf("%.2f TiB", m.egressTiB), colTitle)
	c.stat(in.x+1, in.y+4, w, "Origin egress", fmt.Sprintf("%.2f TiB", m.egressTiB*(1-h)), colText)
	hits := window(m.hits, in.w*2)
	lo := 0.8
	norm := make([]float64, len(hits))
	for i, v := range hits {
		norm[i] = (v - lo) / (1 - lo)
	}
	c.graph(rect{in.x, in.y + 6, in.w, in.h - 6}, norm, gReq, true)
}

// ---------- layout + view ----------

func (m *model) render(w, h int) string {
	c := newCanvas(w, h)
	if w < 90 || h < 26 {
		c.text(1, 1, fmt.Sprintf("terminal too small (%dx%d), need 90x26", w, h), colAccent, true)
		return c.String()
	}

	// header
	x := c.text(1, 0, "azdash", colTitle, true)
	x = c.text(x, 0, " › ", colDim, false)
	c.text(x, 0, "frontdoor-prod", colText, false)
	hdr := "mock data · " + time.Now().Format("15:04:05")
	c.rightText(0, 0, w-1, hdr, colDim, false)

	// footer: hotkeys
	fx := 1
	for _, k := range [][2]string{{"1-5", " focus"}, {"↵", " zoom"}, {"t", " range"}, {"q", " quit"}} {
		fx = c.text(fx, h-1, k[0], colAccent, true)
		fx = c.text(fx, h-1, k[1]+"   ", colDim, false)
	}

	panels := []func(*canvas, rect, bool){m.drawRequests, m.drawLatency, m.drawOrigins, m.drawWAF, m.drawCache}
	area := rect{0, 1, w, h - 2}
	if m.zoom {
		panels[m.focus](c, area, true)
		return c.String()
	}
	th := max(12, area.h*55/100)
	bh := area.h - th
	lw := w * 68 / 100
	ow, ww := w*38/100, w*31/100
	rects := []rect{
		{0, area.y, lw, th},
		{lw, area.y, w - lw, th},
		{0, area.y + th, ow, bh},
		{ow, area.y + th, ww, bh},
		{ow + ww, area.y + th, w - ow - ww, bh},
	}
	for i, p := range panels {
		p(c, rects[i], i == m.focus)
	}
	return c.String()
}

type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(300*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *model) Init() tea.Cmd { return tick() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		m.step()
		return m, tick()
	case tea.KeyMsg:
		switch k := msg.String(); k {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc":
			if !m.zoom {
				return m, tea.Quit
			}
			m.zoom = false
		case "enter":
			m.zoom = !m.zoom
		case "tab":
			m.focus = (m.focus + 1) % 5
		case "1", "2", "3", "4", "5":
			m.focus = int(k[0] - '1')
		case "t":
			nm := newModel(time.Now().UnixNano(), (m.rangeIdx+1)%len(ranges))
			nm.w, nm.h, nm.focus, nm.zoom = m.w, m.h, m.focus, m.zoom
			return nm, nil
		}
	}
	return m, nil
}

func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	return m.render(m.w, m.h)
}

func main() {
	// --once WxH prints a single frame (for screenshots / checks) and exits.
	if len(os.Args) == 3 && os.Args[1] == "--once" {
		var w, h int
		fmt.Sscanf(os.Args[2], "%dx%d", &w, &h)
		fmt.Println(newModel(42, 2).render(w, h))
		return
	}
	p := tea.NewProgram(newModel(time.Now().UnixNano(), 2), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
