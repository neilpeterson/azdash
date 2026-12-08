package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/fake"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/history"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

func panel(t *testing.T, turns [][]fake.Step) (*Panel, *fake.Provider, string) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	os.WriteFile(path, examples.Sample, 0o644)
	e := &tools.Editor{Path: path, History: &history.Store{Dir: filepath.Join(dir, "h")}}
	fp := &fake.Provider{Turns: turns}
	p := New(fp, tools.Config(e))
	p.now = func() time.Time { return time.Unix(0, 0) }
	return p, fp, path
}

// run drives cmds until the panel stops asking for more.
func run(t *testing.T, p *Panel, cmd tea.Cmd) {
	for i := 0; cmd != nil; i++ {
		if i > 200 {
			t.Fatal("runaway")
		}
		msg := cmd()
		var ok bool
		cmd, ok = p.Update(msg)
		if !ok {
			t.Fatalf("not the chat's: %T", msg)
		}
	}
}

func typeText(p *Panel, s string) {
	p.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func frame(p *Panel) string {
	c := render.NewCanvas(50, 30)
	p.Draw(c, render.Rect{W: 50, H: 30}, theme.Default)
	return c.Plain()
}

func TestTurnStreamsToolsReplyAndDiff(t *testing.T) {
	p, fp, path := panel(t, [][]fake.Step{{
		{Tool: "get_dashboard"},
		{Tool: "set_range", Args: `{"range":"7d"}`},
		{Text: "Set the default range "},
		{Text: "to 7 days."},
	}})
	p.Open()
	if !strings.Contains(frame(p), "Describe a change") {
		t.Fatal("no empty state")
	}
	typeText(p, "a week please")
	cmd := p.Key(tea.KeyMsg{Type: tea.KeyEnter})
	if !p.Busy() || !p.Animating() {
		t.Fatal("not busy after send")
	}
	if !strings.Contains(frame(p), "thinking") {
		t.Fatal("no thinking line")
	}
	run(t, p, cmd)
	if p.Busy() {
		t.Fatal("still busy")
	}
	f := frame(p)
	for _, want := range []string{"a week please", "✓ reading the dashboard", "✓ setting the range", "applied", "+ range: 7d", "Set the default range to 7 days.", "u undoes it"} {
		if !strings.Contains(f, want) {
			t.Fatalf("missing %q in\n%s", want, f)
		}
	}
	if fp.Sent[0] != "a week please" {
		t.Fatal(fp.Sent)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "range: 7d") {
		t.Fatal("not saved")
	}
}

func TestEscStopsThenCloses(t *testing.T) {
	p, _, _ := panel(t, [][]fake.Step{{{Delay: time.Hour, Text: "slow"}}})
	p.Open()
	typeText(p, "go")
	cmd := p.Key(tea.KeyMsg{Type: tea.KeyEnter})
	cmd, _ = p.Update(cmd()) // started → first wait
	cmd, _ = p.Update(cmd()) // thinking event
	p.Key(tea.KeyMsg{Type: tea.KeyEsc})
	if p.Busy() || !p.IsOpen() {
		t.Fatal("first esc should stop, not close")
	}
	if !strings.Contains(frame(p), "■ stopped") {
		t.Fatal("no stopped note")
	}
	// the stopped turn's leftovers are ignored
	if cmd != nil {
		if _, ok := p.Update(cmd()); !ok {
			t.Fatal("leftover not consumed")
		}
	}
	p.Key(tea.KeyMsg{Type: tea.KeyEsc})
	if p.IsOpen() {
		t.Fatal("second esc should close")
	}
}

func TestTabCyclesExamples(t *testing.T) {
	p, _, _ := panel(t, nil)
	p.Open()
	p.Key(tea.KeyMsg{Type: tea.KeyTab})
	if string(p.input) != Examples[0] {
		t.Fatal(string(p.input))
	}
	p.Key(tea.KeyMsg{Type: tea.KeyTab})
	if string(p.input) != Examples[1] {
		t.Fatal(string(p.input))
	}
}

type badProvider struct{}

func (badProvider) Name() string { return "copilot" }
func (badProvider) Start(_ context.Context, ts []tools.Tool) (agent.Session, error) {
	return nil, errors.New("the GitHub Copilot CLI isn't installed")
}

func TestStartErrorShown(t *testing.T) {
	p := New(badProvider{}, nil)
	p.Open()
	typeText(p, "hi")
	run(t, p, p.Key(tea.KeyMsg{Type: tea.KeyEnter}))
	if p.Busy() || !strings.Contains(frame(p), "isn't installed") {
		t.Fatal(frame(p))
	}
}

func TestToolErrorAndTurnError(t *testing.T) {
	p, _, _ := panel(t, [][]fake.Step{{
		{Tool: "set_range", Args: `{"range":"2y"}`},
		{Err: fake.ErrScripted},
	}})
	p.Open()
	typeText(p, "x")
	run(t, p, p.Key(tea.KeyMsg{Type: tea.KeyEnter}))
	f := frame(p)
	if !strings.Contains(f, "✗ setting the range") || !strings.Contains(f, "scripted failure") {
		t.Fatal(f)
	}
}

func TestWrapBreaksLongWords(t *testing.T) {
	ls := Wrap("see /subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg", 20)
	for _, l := range ls {
		if render.Width(l) > 20 {
			t.Fatalf("%q too wide", l)
		}
	}
}

// TestExamplesNeutral: the example requests fit any architecture; none
// names an Azure service.
func TestExamplesNeutral(t *testing.T) {
	for _, e := range Examples {
		l := strings.ToLower(e)
		for _, svc := range []string{"apim", "api management", "front door", "app service", "aks", "sql", "cosmos", "service bus", "function"} {
			if strings.Contains(l, svc) {
				t.Errorf("example %q names %s", e, svc)
			}
		}
	}
}
