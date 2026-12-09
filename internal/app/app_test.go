package app

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/agent/fake"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/app/chat"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/history"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/widgets"
	"github.com/neilpeterson/termetry/internal/widgets/line"
	"github.com/neilpeterson/termetry/internal/widgets/table"
)

const res = "/subscriptions/s/resourceGroups/g/providers/Microsoft.ApiManagement/service/apim"

// azq is an azure query's fields.
type azq struct{ Kind, Resource, Metric, Aggregation, Split, KQL string }

func read(q connect.Query) azq {
	var v azq
	json.Unmarshal(q.Fields, &v)
	return v
}

// kind reads a query's kind (metrics or logs).
func kind(q connect.Query) string { return read(q).Kind }

// describe says what the azure connection would about q.
func describe(q connect.Query) connect.Description {
	v := read(q)
	name := v.Resource[strings.LastIndex(v.Resource, "/")+1:]
	if v.Kind == "logs" {
		return connect.Description{Name: name, Caption: "logs · " + strings.Fields(v.KQL)[0], From: "Log Analytics"}
	}
	agg := v.Aggregation
	if agg == "" {
		agg = "sum"
	}
	c := v.Metric + " (" + agg + ")"
	if v.Split != "" {
		c += " by " + v.Split
	}
	return connect.Description{Name: name, Caption: c, From: "Azure Monitor"}
}

// conn is the default connection: a 2xx/4xx split (or one total) for
// metrics, n rows for logs.
func conn(n int) *connect.Fake {
	return &connect.Fake{Desc: describe, Fn: func(q connect.Query, w data.Window) ([]frame.Frame, error) {
		if kind(q) == "logs" {
			return logRows(n), nil
		}
		mq := read(q)
		var times, two, four []any
		for t, i := w.Start, 0; t.Before(w.End); t, i = t.Add(w.Grain), i+1 {
			times = append(times, t)
			two = append(two, 1000+300*math.Sin(float64(i)/4))
			four = append(four, 90+60*math.Sin(float64(i)/2))
		}
		f := frame.Frame{Meta: frame.Meta{Type: frame.Series, Fetched: time.Now(), Grain: w.Grain}, Fields: []frame.Field{{Name: "time", Type: frame.Time, Values: times}}}
		unit := frame.FieldConfig{Unit: "Count", Aggregation: "sum"} // metrics: wide, not long rows
		if mq.Split == "" {
			f.Fields = append(f.Fields, frame.Field{Name: mq.Metric, Type: frame.Number, Values: two, Config: unit})
		} else {
			f.Fields = append(f.Fields,
				frame.Field{Name: mq.Metric, Type: frame.Number, Values: two, Config: unit, Labels: map[string]string{mq.Split: "2xx"}},
				frame.Field{Name: mq.Metric, Type: frame.Number, Values: four, Config: unit, Labels: map[string]string{mq.Split: "4xx"}})
		}
		return []frame.Frame{f}, nil
	}}
}

func logRows(n int) []frame.Frame {
	now := time.Now().UTC()
	var ts, urls, codes, durs []any
	for i := range n {
		ts = append(ts, now.Add(-time.Duration(i)*time.Second))
		urls = append(urls, "https://x.azure-api.net/orders/"+string(rune('a'+i%26)))
		codes = append(codes, float64([]int{200, 404, 500}[i%3]))
		durs = append(durs, float64(10+i))
	}
	return []frame.Frame{{Meta: frame.Meta{Type: frame.Table, Fetched: now}, Fields: []frame.Field{
		{Name: "TimeGenerated", Type: frame.Time, Values: ts},
		{Name: "url_s", Type: frame.String, Values: urls},
		{Name: "responseCode_d", Type: frame.Number, Values: codes},
		{Name: "DurationMs", Type: frame.Number, Values: durs},
	}}}
}

// conns is the connection set for the app.
func conns(c *connect.Fake) map[string]connect.Connection {
	return map[string]connect.Connection{config.DefaultConnection: c}
}

func sample(t *testing.T) *config.Dashboard {
	d, err := config.Load(filepath.Join("..", "..", "examples", "sample.yaml"))
	if err != nil && d == nil {
		t.Fatal(err)
	}
	for i := range d.Panes { // fill the placeholders
		d.Panes[i].Query.Set("resource", res)
	}
	return d
}

// run executes a command tree synchronously, feeding results back in (ticks
// are skipped).
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(m, c)
		}
	case data.Msg, ReloadMsg, ApplyMsg, choicesMsg:
		_, next := m.Update(msg)
		run(m, next)
	}
}

// settle runs animation ticks until the slides finish (at most 30).
func settle(m *Model) {
	for i := 0; i < 30; i++ {
		m.Update(animMsg{})
	}
}

func newModel(t *testing.T, w, h, rows int) *Model {
	m := New(Options{Dashboard: sample(t), Connections: conns(conn(rows))})
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	run(m, m.load())
	return m
}

func key(m *Model, k string) {
	var msg tea.KeyMsg
	switch k {
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	_, cmd := m.Update(msg)
	run(m, cmd)
}

func plain(m *Model) string {
	m.View()
	return m.canvas.Plain()
}

func TestSampleDashboard(t *testing.T) {
	m := newModel(t, 160, 50, 40)
	out := plain(m)
	for _, want := range []string{"termetry  ›  sample", "front door", "apim requests", "RequestCount (sum)", "Requests (sum) by GatewayResponseCodeCategory",
		"logs · AzureDiagnostics · 40 rows", "1h", "30d", "updated", "blocks · front door"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	// two charts side by side, the table a full-width row below; a blank row
	// under the header, one-column screen margins, gaps between panes
	f := m.frame.screen
	if f[0].Y != 2 || f[0].Y != f[1].Y || f[0].X != 1 || f[1].X != f[0].X+f[0].W+2 ||
		f[1].X+f[1].W != 159 || f[2].X != 1 || f[2].W != 158 || f[2].Y != f[0].Y+f[0].H+1 {
		t.Errorf("layout %+v", f)
	}
	if testing.Verbose() {
		t.Log("\n" + out)
	}
}

// TestHintsToggle: the header starts with only "? commands"; . shows the
// hints and hides them again (#151).
func TestHintsToggle(t *testing.T) {
	m := newModel(t, 160, 50, 10)
	header := func() string { return strings.SplitN(plain(m), "\n", 2)[0] }
	if h := header(); strings.Contains(h, "style:") || !strings.Contains(h, "? commands") {
		t.Fatalf("hidden by default: %q", h)
	}
	key(m, ".")
	if !strings.Contains(header(), "style:") {
		t.Errorf("shown: %q", header())
	}
	key(m, ".")
	if h := header(); strings.Contains(h, "style:") || !strings.Contains(h, "? commands") {
		t.Errorf("hidden again: %q", h)
	}
}

// TestHelpSpacing: in the ? fly-out a blank row sits between each group title
// and its keys, and another separates groups.
func TestHelpSpacing(t *testing.T) {
	m := newModel(t, 160, 60, 10)
	m.help.open, m.help.t = true, 1
	var panel []string // the fly-out's 52 columns, inside its border
	for _, l := range strings.Split(plain(m), "\n") {
		r := []rune(l)
		if len(r) < 52 {
			panel = append(panel, "")
			continue
		}
		panel = append(panel, strings.TrimSpace(string(r[len(r)-51:len(r)-1])))
	}
	for i, l := range panel[:len(panel)-2] {
		if l == "time" {
			if panel[i+1] != "" || !strings.HasPrefix(panel[i+2], "1-6") {
				t.Errorf("want a blank row, then 1-6, under the title: %q %q %q", l, panel[i+1], panel[i+2])
			}
			for j := i + 1; j < len(panel); j++ {
				if panel[j] == "panes" {
					if panel[j-1] != "" {
						t.Errorf("want a blank row before panes: %q", panel[j-1])
					}
					return
				}
			}
			t.Error("panes group not found")
			return
		}
	}
	t.Errorf("time group not found: %q", panel)
}

func TestTooSmall(t *testing.T) {
	m := newModel(t, 80, 20, 5)
	if !strings.Contains(plain(m), "terminal too small") {
		t.Error("expected too-small message")
	}
}

func TestSelectionAndFullScreen(t *testing.T) {
	m := newModel(t, 160, 50, 120)
	plain(m)
	key(m, "]")
	if !m.sel.on || m.sel.pos != 0 {
		t.Fatal("first ] selects pane 1")
	}
	key(m, "[")
	if m.sel.pos != len(m.ps)-1 {
		t.Fatalf("[ wraps to the last pane, pos %d", m.sel.pos)
	}
	key(m, "]")
	key(m, "]")
	key(m, "]")
	if m.sel.pos != 2 {
		t.Fatalf("table should be third, pos %d", m.sel.pos)
	}
	plain(m)
	key(m, "down") // the table takes the scroll keys
	tp := m.ps[2].Widget.(*table.Pane)
	if tp.Scroll() != 1 {
		t.Errorf("table rows: %d", tp.Scroll())
	}
	key(m, "o")
	if c, _ := tp.SortCol(); c != 1 {
		t.Error("o should sort the selected table")
	}
	key(m, "enter")
	out := plain(m)
	if !m.sel.full || !strings.Contains(out, "›  apim requests · apim") || strings.Contains(out, "RequestCount (sum)") {
		t.Errorf("full screen should show only the table with a breadcrumb\n%s", out)
	}
	key(m, "]") // flips panes while full screen
	if out = plain(m); !strings.Contains(out, "RequestCount (sum)") {
		t.Error("] in full screen should wrap to the first chart")
	}
	key(m, "esc")
	if m.sel.full || !m.sel.on {
		t.Error("esc leaves full screen, keeping the selection")
	}
	key(m, "esc")
	if m.sel.on {
		t.Error("esc again clears the selection")
	}
}

func TestRangesStylesThemes(t *testing.T) {
	m := newModel(t, 160, 50, 10)
	key(m, ".") // show the header hints
	f := m.o.Connections[config.DefaultConnection].(*connect.Fake)
	n := f.Count()
	key(m, "1")
	if w := m.Window(); w.Key != "15m" || w.End.Sub(w.Start) != 15*time.Minute || w.Grain != time.Minute || f.Count() <= n {
		t.Errorf("1 should switch to 15m at 1 min and fetch: %+v", w)
	}
	key(m, "6")
	if m.Window().Key != "30d" {
		t.Errorf("6 = 30d: %s", m.Window().Key)
	}
	key(m, "2")
	if m.Window().Key != "1h" {
		t.Errorf("2 = 1h: %s", m.Window().Key)
	}
	key(m, "right")
	if m.Window().Key != "4h" {
		t.Error("→ = next range")
	}
	for _, k := range []string{"l", "t", "tab"} { // no longer range keys
		key(m, k)
		if m.Window().Key != "4h" {
			t.Errorf("%s should not change the range", k)
		}
	}
	key(m, "esc") // tab selected a pane; clear it
	key(m, "left")
	key(m, "left")
	if m.Window().Key != "15m" {
		t.Errorf("15m is first: %s", m.Window().Key)
	}
	key(m, "left")
	if m.Window().Key != "30d" {
		t.Errorf("← wraps: %s", m.Window().Key)
	}
	if got := m.styleFor(0); got != "blocks" {
		t.Errorf("default style without pixels: %s", got)
	}
	key(m, "s")
	if m.styleLabel() != "mixed" || m.styleFor(1) != "blocks" || m.styleFor(0) != "pixels" {
		t.Errorf("mixed: %s %s", m.styleFor(0), m.styleFor(1))
	}
	key(m, "s")
	if m.styleFor(2) != "pixels" {
		t.Error("then each style everywhere")
	}
	key(m, "c")
	if m.baseTheme().Name != "tide" || !strings.Contains(plain(m), "c theme: tide 2/9") {
		t.Errorf("c: %s", m.baseTheme().Name)
	}
	key(m, "d")
	if !m.disco || !strings.Contains(plain(m), "DISCO") {
		t.Error("disco badge")
	}
	key(m, "d")
	key(m, "i")
	if out := plain(m); !strings.Contains(out, "inspect off") {
		t.Errorf("inspect hint\n%s", strings.SplitN(out, "\n", 2)[0])
	}
}

func TestDragZoom(t *testing.T) {
	m := newModel(t, 160, 50, 10)
	plain(m)
	gr := m.ps[0].Widget.(widgets.Chart).Graph()
	y := gr.Y + m.frame.dy + gr.H/2
	m.Update(tea.MouseMsg{X: gr.X + gr.W/2, Y: y, Action: tea.MouseActionMotion})
	if m.hover < 0.4 || m.hover > 0.6 {
		t.Errorf("hover %v", m.hover)
	}
	if out := plain(m); !strings.Contains(out, "per 5m") {
		t.Error("tooltip")
	}
	m.Update(tea.MouseMsg{X: gr.X + gr.W/4, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m.Update(tea.MouseMsg{X: gr.X + gr.W*3/4, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	plain(m)
	_, cmd := m.Update(tea.MouseMsg{X: gr.X + gr.W*3/4, Y: y, Action: tea.MouseActionRelease})
	if len(m.zooms) != 1 || m.Window().Live || m.Window().Grain != time.Minute {
		t.Fatalf("zoom: %+v", m.zooms)
	}
	out := plain(m) // instant preview from the parent's data
	if strings.Contains(out, "loading") && !strings.Contains(out, "Log Analytics") {
		t.Errorf("chart should preview the zoom\n%s", out)
	}
	run(m, cmd)
	if !strings.Contains(plain(m), "⌕") {
		t.Error("zoom badge")
	}
	key(m, "esc")
	if len(m.zooms) != 0 {
		t.Error("esc pops the zoom")
	}
}

func TestScrollAndWheel(t *testing.T) {
	m := newModel(t, 160, 30, 120) // 3 rows of 16 > 29: scrolls
	plain(m)
	if m.maxScroll == 0 {
		t.Fatal("expected scrolling")
	}
	key(m, "G")
	plain(m)
	if m.scroll != m.maxScroll {
		t.Error("G")
	}
	// wheel over the table scrolls its rows, not the page
	tr := m.frame.screen[2]
	before := m.scroll
	m.Update(tea.MouseMsg{X: tr.X + 5, Y: tr.Y + tr.H - 3, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.ps[2].Widget.(*table.Pane).Scroll() != 3 || m.scroll != before {
		t.Errorf("wheel: table %d page %d→%d", m.ps[2].Widget.(*table.Pane).Scroll(), before, m.scroll)
	}
	// wheel elsewhere scrolls the page
	m.Update(tea.MouseMsg{X: 5, Y: 3, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if m.scroll != before-3 {
		t.Errorf("page wheel %d", m.scroll)
	}
}

// TestEscNeverQuits: esc only backs out; on the plain dashboard it does
// nothing, and q quits.
func TestEscNeverQuits(t *testing.T) {
	m := newModel(t, 160, 50, 10)
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Fatal("esc on the plain dashboard must not quit")
		}
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("q quits")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("expected quit")
	}
}

func TestReloadAndErrors(t *testing.T) {
	m := newModel(t, 160, 50, 10)
	plain(m)
	d := m.dash.Clone()
	d.Panes[0].Title = "edge"
	_, cmd := m.Update(ReloadMsg{Dashboard: d})
	run(m, cmd)
	out := plain(m)
	if !strings.Contains(out, "edge") || m.flash[0].IsZero() {
		t.Error("reload should show and flash the changed pane")
	}
	if m.ps[1] == nil || m.ps[2].Widget.(*table.Pane).Has(m.Window().Key) == false {
		t.Error("unchanged panes keep their data")
	}
	m.Update(ReloadMsg{Err: errors.New("line 4: bad key")})
	if out = plain(m); !strings.Contains(out, "file error") || !strings.Contains(out, "edge") {
		t.Errorf("an invalid file keeps the last good dashboard\n%s", out)
	}
	// a failed refresh keeps data
	f := m.o.Connections[config.DefaultConnection].(*connect.Fake)
	f.SetFn(func(q connect.Query, w data.Window) ([]frame.Frame, error) {
		if kind(q) == "logs" {
			return logRows(5), nil
		}
		return nil, errors.New("no read access to apim")
	})
	key(m, "r")
	if out = plain(m); !strings.Contains(out, "refresh failed: no read access") {
		t.Error("refresh failure should show above kept data")
	}
}

func TestUndoHistory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	d := sample(t)
	raw, _ := config.Marshal(d)
	os.WriteFile(path, raw, 0o644)
	st := &history.Store{Dir: filepath.Join(dir, "state")}
	st.SaveBytes(path, raw, history.ByStart, "opened")
	m := New(Options{Path: path, Dashboard: d, Connections: conns(conn(5)), History: st})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	d2 := d.Clone()
	d2.Range = "1d"
	st.Save(path, d2, history.ByAgent, "range 1d")
	_, cmd := m.Update(ApplyMsg{Dashboard: d2, Note: "agent: range 1d"})
	run(m, cmd)
	if m.Window().Key != "1d" {
		t.Error("a range change in the file switches the view")
	}
	key(m, "u")
	if m.dash.Range != "4h" || m.Window().Key != "4h" || !strings.Contains(plain(m), "undid: range 1d") {
		t.Errorf("undo: %s", m.dash.Range)
	}
	key(m, "U")
	if m.dash.Range != "1d" {
		t.Error("redo")
	}
	key(m, "h")
	out := plain(m)
	if !m.hist.open || !strings.Contains(out, "history") || !strings.Contains(out, "range 1d") || !strings.Contains(out, "agent") {
		t.Errorf("history list\n%s", out)
	}
	key(m, "j") // the older version
	key(m, "enter")
	if m.dash.Range != "4h" || m.hist.open {
		t.Error("restoring goes back")
	}
	if vs, _, _ := st.List(path); len(vs) != 3 {
		t.Errorf("restore saves a new version: %d", len(vs))
	}
}

// runAll feeds every message back in except animation ticks.
func runAll(t *testing.T, m *Model, cmd tea.Cmd) {
	for i := 0; cmd != nil && i < 500; i++ {
		msg := cmd()
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				runAll(t, m, c)
			}
			return
		case animMsg, nil:
			return
		default:
			_, cmd = m.Update(msg)
		}
	}
}

func TestChatAppliesAgentChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	os.WriteFile(path, examples.Sample, 0o644)
	var applied []ApplyMsg
	ed := &tools.Editor{Path: path, History: &history.Store{Dir: filepath.Join(dir, "h")},
		OnChange: func(d *config.Dashboard, c tools.Change) {
			applied = append(applied, ApplyMsg{Dashboard: d, Note: c.Summary})
		}}
	prov := &fake.Provider{Turns: [][]fake.Step{{
		{Tool: "set_theme", Args: `{"theme":"lagoon","pane":"apim requests"}`},
		{Text: "Done."},
	}}}
	panel := chat.New(prov, tools.Config(ed))
	d, _ := config.Load(path)
	m := New(Options{Path: path, Dashboard: d, Connections: conns(conn(5)), Chat: panel})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	run(m, m.load())

	key(m, "/")
	if !panel.IsOpen() || !panel.Focused() {
		t.Fatal("/ did not open the chat")
	}
	settle(m)
	out := plain(m)
	if !strings.Contains(out, "Describe a change") || m.frame.screen[0].X+m.frame.screen[0].W > 120 {
		t.Fatalf("chat not drawn beside a narrowed dashboard: %+v", m.frame.screen)
	}
	for _, r := range "theme the apim pane" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runAll(t, m, cmd)
	if len(applied) != 1 {
		t.Fatalf("applied %d", len(applied))
	}
	_, cmd = m.Update(applied[0])
	runAll(t, m, cmd)
	if m.dash.Panes[2].Theme != "lagoon" {
		t.Fatal("change not on screen")
	}
	if _, ok := m.flash[2]; !ok {
		t.Fatal("changed pane not flashed")
	}
	if _, ok := m.flash[0]; ok || len(m.flash) != 1 {
		t.Fatal("unchanged pane flashed")
	}
	if out := plain(m); !strings.Contains(out, "Done.") || !strings.Contains(out, "lagoon") {
		t.Fatal("reply or diff missing")
	}
	// full screen covers the dashboard, which keeps its narrowed layout, and
	// pixel charts are cut out under it
	narrowed := m.frame.screen[0]
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlF})
	settle(m)
	out = plain(m)
	if !strings.Contains(out, "full screen · ctrl+f side panel") || m.frame.screen[0] != narrowed {
		t.Fatalf("full screen: %+v", m.frame.screen[0])
	}
	if occ := m.frame.occ; len(occ) == 0 || occ[len(occ)-1] != (render.Rect{X: 0, Y: 2, W: 160, H: 48}) {
		t.Fatalf("chat not an occluder: %+v", occ)
	}
	if !strings.Contains(strings.SplitN(out, "\n", 2)[0], "ctrl+f side panel") {
		t.Fatal("header hint should offer the side panel")
	}
	key(m, "esc")
	if panel.IsOpen() || panel.Full() {
		t.Fatal("esc did not close the chat")
	}
}

// TestDiscoBall: b (the ball) and d (disco) are independent: each key
// toggles only its own mode, both can run at once, C turns both off, and b
// is not in the ? fly-out.
func TestDiscoBall(t *testing.T) {
	m := newModel(t, 140, 44, 10)
	before := m.themeFor(0)
	key(m, "b")
	if m.disco || m.ballPane() < 0 || !m.animating() {
		t.Fatalf("b alone shows the ball without disco: disco %v ball %d", m.disco, m.ballPane())
	}
	beat := m.discoBeat
	m.Update(discoMsg{gen: m.discoGen})
	if m.discoBeat != beat+1 {
		t.Error("the ball's beat should keep ticking")
	}
	if m.themeFor(0) != before || strings.Contains(plain(m), "DISCO") {
		t.Error("b alone must not reroll themes or show the DISCO badge")
	}
	gen := m.discoGen
	key(m, "d")
	if !m.disco || m.ballPane() < 0 || m.discoGen != gen {
		t.Fatalf("d during b adds disco and keeps the ball: disco %v ball %d", m.disco, m.ballPane())
	}
	if !strings.Contains(plain(m), "DISCO") {
		t.Error("disco badge with both on")
	}
	key(m, "b")
	if !m.disco || m.ballPane() != -1 {
		t.Error("b again drops the ball and keeps disco")
	}
	m.Update(discoMsg{gen: m.discoGen})
	if !m.disco {
		t.Error("disco keeps ticking without the ball")
	}
	key(m, "b")
	key(m, "d")
	if m.disco || m.ballPane() < 0 {
		t.Error("d again turns disco off and keeps the ball")
	}
	key(m, "d")
	key(m, "c")
	if m.disco || m.ball {
		t.Error("c turns both off")
	}
	if cmd := m.onDisco(discoMsg{gen: m.discoGen}); cmd != nil {
		t.Error("the beat stops when both are off")
	}
	for _, s := range helpSections {
		for _, k := range s.keys {
			if k[0] == "b" || strings.Contains(k[1], "ball") {
				t.Errorf("b is a secret, but ? lists %v", k)
			}
		}
	}
}

// TestDiscoBallPinned: the ball stays on the first chart, whatever is
// selected, and skips a table at the top.
func TestDiscoBallPinned(t *testing.T) {
	m := newModel(t, 140, 44, 10)
	key(m, "b")
	first := m.ballPane()
	if first < 0 || m.ps[first].spec.Type != "line" {
		t.Fatalf("ball pane %d", first)
	}
	key(m, "]")
	key(m, "]")
	key(m, "enter")
	if m.ballPane() != first {
		t.Errorf("ball moved to %d with the selection", m.ballPane())
	}
	d := *m.dash
	d.Panes = append([]config.Pane(nil), d.Panes...)
	last := d.Panes[len(d.Panes)-1]
	if last.Type == "line" {
		t.Fatal("sample's last pane should be the table")
	}
	d.Panes = append([]config.Pane{last}, d.Panes[:len(d.Panes)-1]...)
	run(m, m.apply(&d))
	if i := m.ballPane(); i != 1 || m.ps[i].spec.Type != "line" {
		t.Errorf("with a table first, the ball should hang in pane 1, got %d", i)
	}
}

// TestHelpScrollsAtMinimum: at the minimum size every key in the ? panel is
// reachable by scrolling, markers say what's hidden, and nothing draws over
// the footer.
func TestHelpScrollsAtMinimum(t *testing.T) {
	m := newModel(t, MinW, MinH, 10)
	key(m, "?")
	m.help.t = 1
	panel := func() []string {
		var out []string
		for _, l := range strings.Split(plain(m), "\n") {
			r := []rune(l)
			if len(r) >= 52 {
				out = append(out, strings.TrimSpace(string(r[len(r)-51:len(r)-1])))
			}
		}
		return out
	}
	seen := map[string]bool{}
	for step := 0; step < 200; step++ {
		p := panel()
		foot := p[len(p)-2]
		if !strings.HasSuffix(foot, "? or esc to close") || !strings.HasPrefix(foot, "↑↓ scroll") {
			t.Fatalf("step %d: footer overdrawn: %q", step, foot)
		}
		if step == 0 && !strings.Contains(strings.Join(p, "\n"), "↓") {
			t.Error("a ↓ more marker at the top of a long list")
		}
		for _, l := range p {
			seen[l] = true
		}
		if m.help.scroll == m.help.max {
			break
		}
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	p := panel()
	ti := 0
	for i, l := range p {
		if strings.Contains(l, "? commands") {
			ti = i
		}
	}
	if m.help.max == 0 || !strings.Contains(p[ti+1], "↑") { // the row under the panel title
		t.Errorf("scrolled to the end with an ↑ marker (max %d)", m.help.max)
	}
	all := strings.Join(mapKeys(seen), "\n")
	for _, s := range helpSections {
		for _, k := range s.keys {
			if !strings.Contains(all, k[1]) {
				t.Errorf("%s %q never shown", s.title, k[1])
			}
		}
	}
	for _, s := range helpSections {
		for _, k := range s.keys {
			if n := render.Width(k[1]); n > 52-23 {
				t.Errorf("%q is %d wide; the panel fits %d", k[1], n, 52-23)
			}
		}
	}
	before := m.scroll
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.help.scroll != m.help.max-1 || m.scroll != before {
		t.Error("↑ scrolls the panel, not the page")
	}
	key(m, "?")
	key(m, "?")
	if m.help.scroll != 0 {
		t.Error("reopening starts at the top")
	}
}

func mapKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestDiscoBallLinePane: the ball hangs only in the first line pane, never a
// stat, heatmap (also a chart) or table above it; with no line pane there is no ball, but the light
// still shows.
func TestDiscoBallLinePane(t *testing.T) {
	m := newModel(t, 140, 44, 10)
	d := *m.dash
	var line, table config.Pane
	for _, p := range d.Panes {
		switch p.Type {
		case "line":
			line = p
		case "table":
			table = p
		}
	}
	stat, heat := line, line
	stat.Type, stat.Title = "stat", "tile"
	heat.Type, heat.Title = "heatmap", "heat"
	d.Panes = []config.Pane{stat, heat, table, line, line}
	run(m, m.apply(&d))
	key(m, "b")
	if i := m.ballPane(); i != 3 {
		t.Fatalf("the ball should hang in the first line pane (3), got %d", i)
	}

	d.Panes = []config.Pane{stat, heat, table}
	run(m, m.apply(&d))
	if i := m.ballPane(); i != -1 {
		t.Fatalf("no line pane, no ball; got %d", i)
	}
	sparkles := func() int {
		return strings.Count(plain(m), "✦") + strings.Count(plain(m), "+") + strings.Count(plain(m), "·")
	}
	lit := sparkles()
	key(m, "b") // ball off: no light
	if dark := sparkles(); lit <= dark {
		t.Errorf("with no line pane the light should still show: %d sparkles lit, %d without", lit, dark)
	}
}

// TestLegendIsolate (#94): a click on a line chart's legend selects the pane
// and isolates the series (never a drag), f cycles, and esc shows all before
// it clears the selection.
func TestLegendIsolate(t *testing.T) {
	m := newModel(t, 160, 50, 10)
	key(m, ".") // show the header hints
	plain(m)
	pi := -1
	for i, p := range m.ps {
		if lp, ok := p.Widget.(*line.Pane); ok && len(lp.Hints()) > 0 {
			pi = i
			break
		}
	}
	if pi < 0 {
		t.Fatal("no line pane with two series")
	}
	lp := m.ps[pi].Widget.(*line.Pane)
	var x, y int
	found := false
	for yy := 0; yy < 50 && !found; yy++ {
		for xx := 0; xx < 160; xx++ {
			if lp.Hit(xx, yy) {
				x, y, found = xx+1, yy, true
				break
			}
		}
	}
	if !found {
		t.Fatal("legend not found")
	}
	m.Update(tea.MouseMsg{X: x, Y: y + m.frame.dy, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if !m.sel.on || m.sel.pos != pi || m.drag.on || !lp.Isolated() {
		t.Fatalf("legend click: sel %v/%d drag %v isolated %v", m.sel.on, m.sel.pos, m.drag.on, lp.Isolated())
	}
	if !strings.Contains(plain(m), "esc all series") {
		t.Error("isolated hint")
	}
	key(m, "esc")
	if lp.Isolated() || !m.sel.on {
		t.Error("esc shows all series first, keeping the selection")
	}
	key(m, "f")
	if !lp.Isolated() {
		t.Error("f isolates a series on the selected line pane")
	}
}
