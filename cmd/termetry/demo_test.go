package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/app"
	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/data"
	"gopkg.in/yaml.v3"
)

var update = flag.Bool("update", false, "rewrite testdata/golden/demo.txt")

// demoNow is the demo's fixed time in tests; nothing ticks.
var demoNow = time.Date(2026, 3, 10, 14, 7, 30, 0, time.UTC)

// demoSize fits every demo pane on screen at once.
const demoW, demoH = 164, 180

// isolate points every termetry folder (state, cache, config) and the
// working folder at an empty temp folder, and returns it.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{"XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(k, dir)
	}
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// files lists every file under dir.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// demoModel opens the embedded demo dashboard in demo mode at the fixed
// time, size, style and range, with every pane's data loaded.
func demoModel(t *testing.T) (*demoMode, *app.Model) {
	t.Helper()
	return sampleModel(t, "demo", examples.Demo)
}

// sampleModel opens sample raw, called name, like demoModel.
func sampleModel(t *testing.T, name string, raw []byte) (*demoMode, *app.Model) {
	t.Helper()
	catalog.Use()
	dm, err := newDemo(name, raw)
	if err != nil {
		t.Fatal(err)
	}
	dm.conn.Now = func() time.Time { return demoNow }
	o := dm.options(flags{style: "blocks", rng: "4h"})
	o.Now = func() time.Time { return demoNow }
	m := app.New(o)
	m.Update(tea.WindowSizeMsg{Width: demoW, Height: demoH})
	press(m, "r") // load every pane (Init would also start the refresh timer)
	return dm, m
}

// press sends a key and runs what it starts, feeding data back in (timers
// are never run).
func press(m *app.Model, k string) {
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	runCmd(m, cmd)
}

func runCmd(m *app.Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runCmd(m, c)
		}
	case data.Msg, app.ApplyMsg:
		_, next := m.Update(msg)
		runCmd(m, next)
	}
}

// ansiRE matches the escape sequences a frame is drawn with.
var ansiRE = regexp.MustCompile(`\x1b\[[0-9;:?]*[A-Za-z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b_[^\x1b]*\x1b\\`)

// screen is the frame on screen as plain text.
func screen(m *app.Model) string {
	lines := strings.Split(ansiRE.ReplaceAllString(m.View(), ""), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \r")
	}
	return strings.Join(lines, "\n")
}

// TestDemoGolden renders the demo dashboard at a fixed time, size, style
// and range and compares the screen with testdata/golden/demo.txt
// (go test ./cmd/termetry -update rewrites it).
func TestDemoGolden(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", "golden", "demo.txt"))
	if err != nil {
		t.Fatal(err)
	}
	isolate(t)
	_, m := demoModel(t)
	got := screen(m)
	if *update {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./cmd/termetry -update)", err)
	}
	// A Windows checkout may have CRLF line endings.
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if got != want {
		gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
		for i := range max(len(gl), len(wl)) {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("screen differs from %s at line %d:\n got: %s\nwant: %s\n(run go test ./cmd/termetry -update if the change is intended)", path, i+1, g, w)
			}
		}
	}
}

// TestDemoCoverage: every widget type in the catalog but text is on the demo
// dashboard, and no demo pane shows an error, a placeholder, a loading or
// empty state, or data its widget can't show.
func TestDemoCoverage(t *testing.T) {
	catalog.Use()
	var file struct {
		Panes []struct{ Type string } `yaml:"panes"`
	}
	if err := yaml.Unmarshal(examples.Demo, &file); err != nil {
		t.Fatal(err)
	}
	types := map[string]int{}
	for _, p := range file.Panes {
		types[p.Type]++
	}
	for _, k := range catalog.Types() {
		if k.Name != "text" && types[k.Name] == 0 {
			t.Errorf("examples/demo.yaml has no %s pane: every widget type but text needs demo examples", k.Name)
		}
	}
	isolate(t)
	dm, m := demoModel(t)
	out := screen(m)
	checkSampleScreen(t, "demo", dm, out)
	if header := strings.SplitN(out, "\n", 2)[0]; !strings.Contains(header, "›  demo   demo ") {
		t.Errorf("the header has no demo badge: %q", header)
	}
	if !strings.Contains(out, "demo data") {
		t.Error("captions should say demo data")
	}
}

// checkSampleScreen fails if a pane of sample name shows an error, a
// placeholder, a loading or empty state, or data its widget can't show, or
// isn't on screen.
func checkSampleScreen(t *testing.T, name string, dm *demoMode, out string) {
	t.Helper()
	for _, bad := range []string{"error:", "refresh failed", "not found", "can't show this data", "fill in", "loading", "no data", "no rows", "<", "isn't available", "az login"} {
		if strings.Contains(out, bad) {
			t.Errorf("a %s pane shows %q:\n%s", name, bad, out)
		}
	}
	for _, p := range dm.dash.Panes {
		if !strings.Contains(out, p.Title) {
			t.Errorf("%s: pane %q isn't on screen at %dx%d", name, p.Title, demoW, demoH)
		}
	}
}

// TestSamplesInDemo: every sample opens in demo mode and every pane of it
// shows data.
func TestSamplesInDemo(t *testing.T) {
	isolate(t)
	for _, s := range examples.Samples {
		t.Run(s.Name, func(t *testing.T) {
			dm, m := sampleModel(t, s.Name, s.YAML)
			checkSampleScreen(t, s.Name, dm, screen(m))
		})
	}
}

// TestDemoWritesNothing: opening the demo, loading every pane, an agent
// edit and its undo touch no file: no history, no cache, no audit log,
// no dashboard file. Everything lives in memory.
func TestDemoWritesNothing(t *testing.T) {
	dir := isolate(t)
	dm, m := demoModel(t)
	if m.RefreshEvery() != 5*time.Second {
		t.Errorf("demo refreshes every %v, want 5s", m.RefreshEvery())
	}
	var applied []app.ApplyMsg
	ed := editor(dm.path, dm.hist, func(msg app.ApplyMsg) { applied = append(applied, msg) })
	ts := agentTools(ed, dm.conns(), false)
	run := func(name, args string) (any, error) {
		for _, tl := range ts {
			if tl.Name == name {
				return tl.Run(context.Background(), json.RawMessage(args))
			}
		}
		t.Fatalf("no tool %s", name)
		return nil, nil
	}
	if _, err := run("set_theme", `{"theme":"neon"}`); err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 {
		t.Fatalf("the edit didn't reach the app: %d", len(applied))
	}
	_, cmd := m.Update(applied[0])
	runCmd(m, cmd)
	if m.Dashboard().Theme != "neon" {
		t.Errorf("edit not applied: theme %q", m.Dashboard().Theme)
	}
	if raw, _ := dm.hist.ReadFile(dm.path); !bytes.Contains(raw, []byte("theme: neon")) {
		t.Errorf("the in-memory copy wasn't edited:\n%s", raw)
	}
	got, err := run("get_dashboard", `{}`)
	if err != nil || !strings.Contains(toJSON(got), "neon") {
		t.Errorf("get_dashboard reads the in-memory copy: %v %s", err, toJSON(got))
	}
	press(m, "u")
	if m.Dashboard().Theme != "ember" {
		t.Errorf("undo: theme %q", m.Dashboard().Theme)
	}
	press(m, "U")
	if m.Dashboard().Theme != "neon" {
		t.Errorf("redo: theme %q", m.Dashboard().Theme)
	}
	press(m, "r")
	screen(m)
	if fs := files(t, dir); len(fs) > 0 {
		t.Errorf("demo wrote files: %v", fs)
	}
	// a second demo starts from the embedded file again: nothing was kept
	dm2, _ := demoModel(t)
	if dm2.dash.Theme != "ember" {
		t.Errorf("a new demo starts with theme %q", dm2.dash.Theme)
	}
	if _, err := os.Stat(dm.path); err == nil {
		t.Error("the demo dashboard was written to the working folder")
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestDemoLookups: the agent's Azure lookups answer "not in demo".
func TestDemoLookups(t *testing.T) {
	isolate(t)
	catalog.Use()
	dm, err := newDemo("demo", examples.Demo)
	if err != nil {
		t.Fatal(err)
	}
	ts := agentTools(editor(dm.path, dm.hist, func(app.ApplyMsg) {}), dm.conns(), false)
	seen := 0
	for _, tl := range ts {
		switch tl.Name {
		case "find_resources", "list_metrics", "list_tables", "test_query":
			seen++
			if _, err := tl.Run(context.Background(), json.RawMessage(`{}`)); err == nil || err.Error() != "not in demo" {
				t.Errorf("%s: %v", tl.Name, err)
			}
		}
	}
	if seen != 4 {
		t.Errorf("%d lookup tools, want 4", seen)
	}
}

// TestDemoCommand: unknown samples list what exists; extra arguments and
// bad flags are usage errors.
func TestDemoCommand(t *testing.T) {
	isolate(t)
	var out, errb bytes.Buffer
	if code := run([]string{"demo", "nope"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), `no sample named "nope"; samples: edge, webapp-sql, aks, functions-servicebus, demo`) {
		t.Errorf("unknown sample: %d %s", code, errb.String())
	}
	if code := run([]string{"demo", "a", "b"}, &out, &errb); code != 2 {
		t.Errorf("extra arguments: %d", code)
	}
	if code := run([]string{"-range", "2h", "demo"}, &out, &errb); code != 2 {
		t.Errorf("bad range: %d", code)
	}
	for _, s := range examples.Samples {
		d, err := config.Parse(s.YAML)
		if err != nil {
			t.Errorf("sample %s: %v", s.Name, err)
			continue
		}
		if len(config.Placeholders(d)) == 0 {
			t.Errorf("sample %s should use <placeholder> IDs", s.Name)
		}
	}
}
