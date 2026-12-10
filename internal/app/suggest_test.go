package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
)

// sugModel is the editor open on edFile's first pane, over a connection
// that suggests with fn.
func sugModel(t *testing.T, fn func(q connect.Query, key string) ([]connect.Choice, error)) (*Model, *connect.FakeSuggester) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "ed.yaml")
	os.WriteFile(path, []byte(edFile), 0o644)
	d, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	fs := &connect.FakeSuggester{Fake: conn(5), SuggestFn: fn}
	m := New(Options{Path: path, Dashboard: d, Connections: map[string]connect.Connection{config.DefaultConnection: fs}})
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 48})
	run(m, m.load())
	key(m, "]")
	key(m, "e")
	if !m.ed.open {
		t.Fatal("the editor didn't open")
	}
	return m, fs
}

// at puts the editor's cursor on the line starting with prefix (after its
// indent).
func at(t *testing.T, m *Model, prefix string) {
	t.Helper()
	for i, l := range m.ed.te.lines {
		if strings.HasPrefix(strings.TrimSpace(string(l)), prefix) {
			m.ed.te.row, m.ed.te.col = i, 0
			return
		}
	}
	t.Fatalf("no line %q", prefix)
}

func curLine(m *Model) string { return strings.TrimSpace(string(m.ed.te.lines[m.ed.te.row])) }

var metricChoices = []connect.Choice{
	{Value: "Requests", Detail: "count · sum"},
	{Value: "Http5xx", Detail: "count · sum"},
	{Value: "AverageResponseTime", Detail: "seconds · avg"},
}

// TestSuggestMetric (#182): ctrl+space after metric: lists the metrics with
// their detail; the value typed filters; enter writes the choice.
func TestSuggestMetric(t *testing.T) {
	var gotKey string
	var gotRes string
	m, fs := sugModel(t, func(q connect.Query, key string) ([]connect.Choice, error) {
		gotKey, gotRes = key, read(q).Resource
		return metricChoices, nil
	})
	at(t, m, "metric:")
	// nothing opens by itself while typing
	edType(m, "x")
	if m.ed.sug.open || fs.Suggests() != 0 {
		t.Fatal("a list opened without ctrl+space")
	}
	ctrl(m, tea.KeyBackspace)
	ctrl(m, tea.KeyCtrlAt)
	if !m.ed.sug.open || gotKey != "metric" || gotRes != edRes {
		t.Fatalf("ctrl+space opens the metric list: open %v key %q resource %q note %q", m.ed.sug.open, gotKey, gotRes, m.ed.sug.note)
	}
	out := plain(m)
	if !strings.Contains(out, "Requests") || strings.Contains(out, "Http5xx") {
		t.Errorf("the value already there (Requests) filters the list\n%s", out)
	}
	// clear the value: every metric shows, with its detail
	for range len("Requests") {
		ctrl(m, tea.KeyBackspace)
	}
	out = plain(m)
	for _, s := range []string{"Http5xx", "AverageResponseTime", "seconds · avg"} {
		if !strings.Contains(out, s) {
			t.Errorf("the list lacks %q\n%s", s, out)
		}
	}
	edType(m, "res")
	ctrl(m, tea.KeyDown) // Requests, AverageResponseTime
	ctrl(m, tea.KeyEnter)
	if m.ed.sug.open || curLine(m) != "metric: AverageResponseTime" || !m.ed.dirty {
		t.Fatalf("enter writes the choice: %q", curLine(m))
	}
	if m.ed.te.col != len([]rune(string(m.ed.te.lines[m.ed.te.row]))) {
		t.Error("the cursor goes after the choice")
	}
	// esc closes the list, not the editor
	ctrl(m, tea.KeyCtrlAt)
	if !m.ed.sug.open {
		t.Fatal("ctrl+space again")
	}
	key(m, "esc")
	if m.ed.sug.open || !m.ed.open {
		t.Fatal("esc closes only the list")
	}
	// backspace past the value's start closes it
	ctrl(m, tea.KeyCtrlAt)
	for range len("AverageResponseTime") + 1 {
		ctrl(m, tea.KeyBackspace)
	}
	if m.ed.sug.open {
		t.Error("backspace past the value's start closes the list")
	}
}

// TestSuggestAggregationSplit: aggregation: and split: get the chosen
// metric's aggregations and dimensions; tab writes one too.
func TestSuggestAggregationSplit(t *testing.T) {
	m, _ := sugModel(t, func(q connect.Query, key string) ([]connect.Choice, error) {
		if read(q).Metric != "Requests" {
			return nil, connect.NeedKeyError{Key: "metric"}
		}
		switch key {
		case "aggregation":
			return []connect.Choice{{Value: "sum"}, {Value: "avg"}}, nil
		case "split":
			return []connect.Choice{{Value: "Instance"}}, nil
		}
		return nil, connect.ErrNoSuggestions
	})
	at(t, m, "metric:")
	ctrl(m, tea.KeyEnd)
	edType(m, "\naggregation: ")
	ctrl(m, tea.KeyCtrlAt)
	ctrl(m, tea.KeyDown)
	ctrl(m, tea.KeyTab)
	if curLine(m) != "aggregation: avg" {
		t.Fatalf("aggregation: %q", curLine(m))
	}
	edType(m, "\nsplit:")
	ctrl(m, tea.KeyCtrlAt)
	ctrl(m, tea.KeyEnter)
	if curLine(m) != "split: Instance" {
		t.Fatalf("split: %q", curLine(m))
	}
}

// TestSuggestProblems: each problem shows in the status line, and no list
// opens.
func TestSuggestProblems(t *testing.T) {
	cases := []struct {
		err  error
		cs   []connect.Choice
		line string
		want string
	}{
		{connect.NeedKeyError{Key: "resource"}, nil, "metric:", "no suggestions: set resource first"},
		{connect.NeedKeyError{Key: "metric"}, nil, "metric:", "no suggestions: set metric first"},
		{connect.ErrNoSuggestions, nil, "kind:", "no suggestions for kind"},
		{nil, nil, "metric:", "no suggestions for metric"},
		{errors.New("no read access to app"), nil, "metric:", "no read access to app"},
		{nil, metricChoices, "title:", "no suggestions for title"}, // not in a query
	}
	for _, c := range cases {
		m, _ := sugModel(t, func(connect.Query, string) ([]connect.Choice, error) { return c.cs, c.err })
		at(t, m, c.line)
		ctrl(m, tea.KeyCtrlAt)
		if m.ed.sug.open || !strings.Contains(plain(m), c.want) {
			t.Errorf("%s: want %q\n%s", c.line, c.want, plain(m))
		}
		ctrl(m, tea.KeyRight)
		if strings.Contains(plain(m), c.want) {
			t.Errorf("%s: the message stays after the next key", c.line)
		}
	}
}

// TestSuggestNone: a connection without connect.Suggester offers nothing;
// the loading message shows until the answer lands, and an answer for a
// line the cursor left opens nothing.
func TestSuggestNone(t *testing.T) {
	m, _, _ := edModel(t)
	key(m, "]")
	key(m, "e")
	at(t, m, "metric:")
	ctrl(m, tea.KeyCtrlAt)
	if m.ed.sug.open || !strings.Contains(plain(m), "no suggestions for metric") {
		t.Errorf("no Suggester: %q", m.ed.sug.note)
	}

	m2, _ := sugModel(t, func(connect.Query, string) ([]connect.Choice, error) { return metricChoices, nil })
	at(t, m2, "metric:")
	_, cmd := m2.Update(tea.KeyMsg{Type: tea.KeyCtrlAt})
	if !strings.Contains(plain(m2), "loading suggestions…") {
		t.Error("loading shows while the read runs")
	}
	ctrl(m2, tea.KeyUp) // the cursor leaves the line
	run(m2, cmd)
	if m2.ed.sug.open || strings.Contains(plain(m2), "loading") {
		t.Error("an answer for a line the cursor left opens nothing")
	}
}
