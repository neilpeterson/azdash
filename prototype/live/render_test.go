package main

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// TestRender draws both panes from fake data, with the hover overlay on, and
// prints the frame without colors so the layout can be eyeballed.
func TestRender(t *testing.T) {
	mk := func(n int, base, amp float64) []float64 {
		v := make([]float64, n)
		for i := range v {
			v[i] = base + amp*math.Sin(float64(i)/4) + amp*0.5*math.Sin(float64(i)*1.7)
		}
		return v
	}
	now := time.Now().UTC().Truncate(time.Minute)
	s0 := series{pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M", grainD: 5 * time.Minute,
		n: 48, fetched: time.Now(), dims: map[string][]float64{"total": mk(48, 150000, 20000)}}
	s1 := s0
	s1.pane = 1
	s1.dims = map[string][]float64{"2xx": mk(48, 145000, 20000), "4xx": mk(48, 5000, 4000), "5xx": mk(48, 1, 1), "other": mk(48, 40, 20)}
	m := &model{w: 160, h: 40, rangeIdx: 1, hover: 0.62,
		panes:   []pane{{title: "front door", name: "afd-test", metric: "RequestCount"}, {title: "apim", name: "apim-test", metric: "Requests", splitDim: "GatewayResponseCodeCategory"}},
		cache:   map[key]series{{0, 1}: s0, {1, 1}: s1},
		loading: map[key]bool{}}
	out := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(m.View(), "")
	if strings.Count(out, "\n") != 39 {
		t.Fatalf("expected 40 lines")
	}
	t.Log("\n" + out)
}

// TestDragZoom renders the synchronized selection, then the instant zoom preview.
func TestDragZoom(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	s0 := series{pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M", grainD: 5 * time.Minute,
		n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}
	s1 := s0
	s1.pane = 1
	s1.dims = map[string][]float64{"2xx": v, "4xx": v[:48]}
	m := &model{w: 140, h: 30, rangeIdx: 1, hover: -1,
		panes:   []pane{{title: "front door", name: "afd", metric: "RequestCount"}, {title: "apim", name: "apim", metric: "Requests", splitDim: "x"}},
		cache:   map[key]series{{0, 1}: s0, {1, 1}: s1},
		loading: map[key]bool{}}
	strip := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	m.View()
	m.drag = dragState{on: true, g: 0, a: 0.3, b: 0.6}
	t.Log("\n" + strip.ReplaceAllString(m.View(), ""))
	m.drag.on = false
	if m.zoomTo(0.3, 0.6) == nil {
		t.Fatal("expected a fetch command")
	}
	z := m.cache[key{0, m.viewKey()}]
	if z.n < 10 || z.n > 20 {
		t.Fatalf("preview has %d points, want ~15", z.n)
	}
	t.Log("\n" + strip.ReplaceAllString(m.View(), ""))
}

// TestChat walks the mock agent through an "errors only" request: empty state,
// mid-stream, the proposal card, then apply and undo.
func TestChat(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	s0 := series{pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M", grainD: 5 * time.Minute,
		n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}
	s1 := s0
	s1.pane = 1
	e := make([]float64, 48)
	for i := range e {
		e[i] = 3000 + 2000*math.Sin(float64(i)/2)
	}
	s1.dims = map[string][]float64{"2xx": v, "4xx": e, "5xx": e[:48], "other": e}
	m := &model{w: 170, h: 40, rangeIdx: 1, hover: -1,
		panes:   []pane{{title: "front door", name: "afd", metric: "RequestCount"}, {title: "apim", name: "apim", metric: "Requests", splitDim: "x"}},
		cache:   map[key]series{{0, 1}: s0, {1, 1}: s1},
		loading: map[key]bool{}, flash: map[int]time.Time{}, hidden: map[int]map[string]bool{}, order: []int{0, 1}}
	strip := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	show := func(label string) { t.Log(label + "\n" + strip.ReplaceAllString(m.View(), "")) }

	m.Update(keyRunes("/"))
	show("empty chat")
	for _, r := range "show only errors on apim" {
		m.Update(keyRunes(string(r)))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for i := 0; i < 60; i++ {
		m.onChatTick()
	}
	show("mid-turn")
	for i := 0; i < 400 && m.busy(); i++ {
		m.onChatTick()
	}
	if m.pendingProposal() == nil {
		t.Fatal("expected a proposal")
	}
	show("proposal")
	m.Update(keyRunes("y"))
	if !m.hidden[1]["2xx"] {
		t.Fatal("apply should hide 2xx")
	}
	show("applied")
	m.Update(keyRunes("u"))
	if m.hidden[1]["2xx"] {
		t.Fatal("undo should restore 2xx")
	}
}

func keyRunes(s string) tea.KeyMsg {
	if s == " " {
		return tea.KeyMsg{Type: tea.KeySpace}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// TestGrid renders ten themed panes as a 2x5 grid.
func TestGrid(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	s0 := series{pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M", grainD: 5 * time.Minute,
		n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}
	cache := map[key]series{}
	for i := 0; i < 10; i++ {
		s := s0
		s.pane = i
		cache[key{i, 1}] = s
	}
	var panes []pane
	for i := 0; i < 10; i++ {
		panes = append(panes, pane{title: "front door", name: "afd", metric: "RequestCount", theme: i})
	}
	m := &model{w: 160, h: 56, rangeIdx: 1, hover: -1, panes: panes, themes: curated, cache: cache, loading: map[key]bool{}}
	out := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(m.View(), "")
	if len(m.graphs) != 10 || m.graphs[0].y != m.graphs[1].y || m.graphs[2].y <= m.graphs[0].y {
		t.Fatalf("expected a 2x5 grid, got %v", m.graphs)
	}
	if m.maxScroll == 0 {
		t.Fatal("ten panes in 56 rows should scroll")
	}
	t.Log("\n" + out)
	m.scrollBy(40)
	m.help = helpState{open: true, t: 1}
	t.Log("\n" + regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(m.View(), ""))
}

// TestDisco checks that disco rerolls themes each beat and stops cleanly.
func TestDisco(t *testing.T) {
	m := &model{panes: make([]pane, 4), themes: curated}
	if m.toggleDisco() == nil || !m.disco {
		t.Fatal("disco should start ticking")
	}
	before := m.themes[0].name
	if m.onDisco(discoMsg{m.discoGen}) == nil || m.themes[0].name == before {
		t.Fatal("a beat should reroll themes and keep ticking")
	}
	gen := m.discoGen
	m.toggleDisco()
	if m.disco || m.onDisco(discoMsg{gen}) != nil {
		t.Fatal("stopping should end the ticks")
	}
}

// TestInspectToggle checks that i hides and restores the hover tooltip.
func TestInspectToggle(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	s0 := series{pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M", grainD: 5 * time.Minute,
		n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}
	m := &model{w: 140, h: 30, rangeIdx: 1, hover: 0.5, panes: []pane{{title: "fd", name: "afd", metric: "RequestCount"}},
		cache: map[key]series{{0, 1}: s0}, loading: map[key]bool{}}
	if !strings.Contains(m.View(), "per 5m") {
		t.Fatal("tooltip should show while inspecting")
	}
	m.Update(keyRunes("i"))
	if out := m.View(); strings.Contains(out, "per 5m") || !strings.Contains(out, "inspect off") {
		t.Fatal("i should hide the tooltip and show the hint")
	}
	m.Update(keyRunes("i"))
	if !strings.Contains(m.View(), "per 5m") {
		t.Fatal("i again should bring it back")
	}
}

// TestDrillIn selects a pane, goes full screen, flips panes and comes back
// to the same scroll position.
func TestDrillIn(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	cache := map[key]series{}
	var panes []pane
	for i := 0; i < 10; i++ {
		cache[key{i, 1}] = series{pane: i, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M",
			grainD: 5 * time.Minute, n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}
		panes = append(panes, pane{title: "front door", name: fmt.Sprintf("afd-%d", i), metric: "RequestCount", theme: i})
	}
	m := &model{w: 160, h: 50, rangeIdx: 1, hover: -1, panes: panes, themes: curated, cache: cache, loading: map[key]bool{}}
	strip := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	m.View()
	for i := 0; i < 7; i++ { // select down to pane 7 (position 6): scrolls it into view
		m.Update(keyRunes("]"))
		m.View()
	}
	if m.sel.pos != 6 || m.scroll == 0 {
		t.Fatalf("pos %d scroll %d: selection should scroll into view", m.sel.pos, m.scroll)
	}
	saved := m.scroll
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	out := strip.ReplaceAllString(m.View(), "")
	if len(m.graphs) != 1 || !strings.Contains(out, "requests  ›  front door · afd-6") {
		t.Fatalf("expected one full-screen pane with a breadcrumb")
	}
	t.Log("\n" + out)
	m.Update(keyRunes("]"))
	if m.View(); !strings.Contains(strip.ReplaceAllString(m.View(), ""), "afd-7") {
		t.Fatal("] in full screen should flip to the next pane")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.View()
	if m.sel.full || len(m.graphs) != 10 || m.scroll < saved-20 {
		t.Fatalf("esc should return to the dashboard near the same place (scroll %d, was %d)", m.scroll, saved)
	}
}

// TestStyles renders every chart style on the same APIM-like data.
func TestStyles(t *testing.T) {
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
	m := &model{w: 130, h: 90, rangeIdx: 1, hover: -1, panes: panes, cache: cache, loading: map[key]bool{}}
	out := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(m.View(), "")
	for _, st := range styles {
		if !strings.Contains(out, st.name) {
			t.Fatalf("missing style %s", st.name)
		}
	}
	t.Log("\n" + out)
}

// TestKittyPlacement checks the pixels style emits a transmit and a placement
// for visible panes, crops a pane cut off by scrolling, and deletes the rest.
func TestKittyPlacement(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	cache := map[key]series{}
	var panes []pane
	for i := 0; i < 6; i++ {
		cache[key{i, 1}] = series{pane: i, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M",
			grainD: 5 * time.Minute, n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}
		panes = append(panes, pane{title: "fd", name: "afd", metric: "RequestCount"})
	}
	m := &model{w: 160, h: 40, rangeIdx: 1, hover: -1, panes: panes, cache: cache, loading: map[key]bool{},
		kitty: true, cellW: 8, cellH: 16, styleMode: 1} // styles[0] = pixels on every pane
	out := m.View()
	if n := strings.Count(out, "\x1b_Ga=t,"); n != 4 {
		t.Fatalf("want 4 visible images transmitted, got %d", n)
	}
	if !strings.Contains(out, "\x1b_Ga=p,i=4200,") || !strings.Contains(out, "\x1b_Ga=d,d=i,i=4205") {
		t.Fatal("expected a placement for pane 0 and a delete for off-screen pane 5")
	}
	m.scrollBy(10)
	out = m.View()
	if !regexp.MustCompile(`a=p,i=4200,p=1,q=2,C=1,z=-1,c=\d+,r=\d+,x=0,y=[1-9]`).MatchString(out) {
		t.Fatal("pane 0 is partly scrolled off: its placement should be cropped from the top")
	}
}

// TestKittyReplace checks that when an image is re-sent (new colors, new data)
// its placement is sent in the same frame: replacing image data drops the old
// placement, and the graph rows themselves may not change.
func TestKittyReplace(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	cache := map[key]series{{0, 1}: {pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M",
		grainD: 5 * time.Minute, n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}}
	m := &model{w: 120, h: 30, rangeIdx: 1, hover: -1, panes: []pane{{title: "fd", name: "afd", metric: "RequestCount"}},
		cache: cache, loading: map[key]bool{}, kitty: true, cellW: 8, cellH: 16, styleMode: 1}
	header := func() string { return strings.SplitN(m.View(), "\n", 2)[0] }
	header()
	m.themes = randomThemes(1) // what a disco beat does
	h := header()
	tx, pl := strings.Index(h, "\x1b_Ga=t,i=4200"), strings.Index(h, "\x1b_Ga=p,i=4200")
	if tx < 0 || pl < tx {
		t.Fatalf("re-sent image must be followed by its placement in the same line (tx %d, place %d)", tx, pl)
	}
	m.pix[4200].at = time.Time{} // later frames: no data, placement stays put
	if a, b := header(), header(); a != b || !strings.Contains(a, "a=p,i=4200") {
		t.Fatal("a steady frame should keep an identical header with the placement")
	}
}

// TestKittyHoles checks the ? panel and the tooltip are cut out of pixel
// images, so the chart doesn't show through their backgrounds.
func TestKittyHoles(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	v := make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 20000*math.Sin(float64(i)/3)
	}
	cache := map[key]series{{0, 1}: {pane: 0, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M",
		grainD: 5 * time.Minute, n: 48, fetched: time.Now(), dims: map[string][]float64{"total": v}}}
	m := &model{w: 120, h: 30, rangeIdx: 1, hover: -1, panes: []pane{{title: "fd", name: "afd", metric: "RequestCount"}},
		cache: cache, loading: map[key]bool{}, kitty: true, cellW: 8, cellH: 16, styleMode: 1}
	pieces := func() int { return strings.Count(strings.SplitN(m.View(), "\n", 2)[0], "a=p,i=4200,") }
	if n := pieces(); n != 1 {
		t.Fatalf("no panels: want 1 placement, got %d", n)
	}
	m.help = helpState{open: true, t: 1}
	if n := pieces(); n != 1 || m.helpRect.w == 0 {
		t.Fatalf("? panel at the right edge: want the image cropped to 1 piece, got %d", n)
	}
	m.help = helpState{}
	m.hover = 0.3
	if n := pieces(); n < 3 {
		t.Fatalf("tooltip inside the chart: want the image split around it, got %d pieces", n)
	}
	if got := subtract([]rect{{0, 0, 10, 10}}, rect{3, 3, 2, 2}); len(got) != 4 {
		t.Fatalf("a hole in the middle should leave 4 pieces, got %v", got)
	}
}

// TestChatPanel: the chat flies in, ctrl+f toggles full screen, and a drag
// over the transcript selects text and copies it.
func TestChatPanel(t *testing.T) {
	copied := make(chan string, 1)
	nativeCopy = func(s string) { copied <- s }
	m := &model{w: 160, h: 40, rangeIdx: 1, hover: -1,
		panes:   []pane{{title: "front door", name: "afd", metric: "RequestCount"}},
		cache:   map[key]series{},
		loading: map[key]bool{}, flash: map[int]time.Time{}, hidden: map[int]map[string]bool{}, order: []int{0}}
	strip := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	settle := func() {
		for i := 0; i < 10; i++ {
			m.stepChat()
		}
		m.View()
	}

	m.Update(keyRunes("/"))
	m.View()
	if m.chatRect.w != 0 {
		t.Fatal("panel should start off screen and fly in")
	}
	m.stepChat()
	m.View()
	mid := m.chatRect
	settle()
	if mid.w == 0 || mid.x <= m.chatRect.x || m.chatRect.x+m.chatRect.w != 160 || m.chatRect.w != 48 {
		t.Fatalf("fly-in: mid %+v settled %+v", mid, m.chatRect)
	}

	m.Update(tea.KeyMsg{Type: tea.KeyCtrlF})
	settle()
	if m.chatRect.x != 0 || m.chatRect.w != 160 {
		t.Fatalf("full screen: %+v", m.chatRect)
	}
	if !strings.Contains(strip.ReplaceAllString(m.View(), ""), "ctrl+f side panel") {
		t.Fatal("no full-screen note")
	}

	m.add(&chatMsg{role: roleUser, text: "why is apim slow"})
	reply := "The APIM pane plots every status category, and 2xx sets the scale, so the errors sit flat on the axis. " +
		"Hiding 2xx gives 4xx and 5xx the full height, and the y-axis rescales to the error volume so a spike of a few hundred " +
		"failed calls stands out instead of disappearing under millions of successful ones. Undo brings 2xx back."
	m.add(&chatMsg{role: roleAgent, text: reply, shown: len([]rune(reply))})
	m.View()
	v := m.chat.view
	first, last := -1, -1
	for i, l := range v.lines {
		if strings.HasPrefix(l.text, "The APIM") {
			first = i
		}
		if strings.Contains(l.text, "brings 2xx back.") {
			last = i
		}
	}
	if first < 0 || last <= first {
		t.Fatalf("reply not wrapped over several lines: %d %d", first, last)
	}
	sx := func(line int) int { return m.chatRect.y + v.hist.y + line - v.start }
	// drag from the start of the reply's first line to the end of its last
	m.Update(tea.MouseMsg{X: m.chat.x + v.hist.x, Y: sx(first), Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m.Update(tea.MouseMsg{X: m.chat.x + v.hist.x + v.hist.w - 1, Y: sx(last), Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	m.View()
	m.Update(tea.MouseMsg{X: m.chat.x + v.hist.x + v.hist.w - 1, Y: sx(last), Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	if got := <-copied; got != reply {
		t.Fatalf("copied %q\nwant   %q", got, reply)
	}
	if out := m.View(); !strings.Contains(out, "\x1b]52;c;") {
		t.Fatal("no OSC 52 clipboard write")
	}
	if !strings.Contains(strip.ReplaceAllString(m.View(), ""), "copied") {
		t.Fatal("no copied note")
	}

	// ctrl+y copies the last reply whole
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	if got := <-copied; got != reply {
		t.Fatalf("ctrl+y copied %q", got)
	}

	// esc drops the selection, then closes; the next open is a side panel again
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.chat.sel.on || !m.chat.open {
		t.Fatal("first esc should only drop the selection")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	settle()
	if m.chat.open || m.chat.full || m.chatRect.w != 0 {
		t.Fatalf("esc should close: %+v", m.chatRect)
	}
	t.Log("\n" + strip.ReplaceAllString(m.View(), ""))
}
