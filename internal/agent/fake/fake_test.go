package fake

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/history"
)

func editor(t *testing.T) *tools.Editor {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	if err := os.WriteFile(path, examples.Sample, 0o644); err != nil {
		t.Fatal(err)
	}
	return &tools.Editor{Path: path, History: &history.Store{Dir: filepath.Join(dir, "h")}}
}

func drain(ch <-chan agent.Event) []agent.Event {
	var es []agent.Event
	for e := range ch {
		es = append(es, e)
	}
	return es
}

func TestScriptedTurn(t *testing.T) {
	e := editor(t)
	p := &Provider{Turns: [][]Step{{
		{Tool: "set_range", Args: `{"range":"7d"}`},
		{Text: "Set the range "},
		{Text: "to 7d."},
	}}}
	s, _ := p.Start(context.Background(), tools.Config(e))
	ch, err := s.Send(context.Background(), "make it a week")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	var text string
	var diff []string
	for _, ev := range drain(ch) {
		kinds = append(kinds, ev.Kind.String())
		text += ev.Text
		if ev.Kind == agent.Change {
			diff = ev.Diff
		}
	}
	want := "thinking,tool start,tool done,change,text,text,done"
	if strings.Join(kinds, ",") != want {
		t.Fatalf("kinds %v, want %s", kinds, want)
	}
	if text != "Set the range to 7d." || !strings.Contains(strings.Join(diff, "\n"), "7d") {
		t.Fatalf("text %q diff %v", text, diff)
	}
	raw, _ := os.ReadFile(e.Path)
	if !strings.Contains(string(raw), "range: 7d") {
		t.Fatal("file not changed")
	}
	if p.Sent[0] != "make it a week" {
		t.Fatal(p.Sent)
	}
}

func TestStopAndError(t *testing.T) {
	p := &Provider{Turns: [][]Step{
		{{Delay: time.Hour, Text: "never"}},
		{{Err: ErrScripted}},
	}}
	s, _ := p.Start(context.Background(), nil)
	ch, _ := s.Send(context.Background(), "slow")
	<-ch // thinking
	s.Stop()
	es := drain(ch)
	if len(es) != 1 || es[0].Kind != agent.Done || es[0].Text != "stopped" {
		t.Fatalf("%+v", es)
	}
	ch, _ = s.Send(context.Background(), "fail")
	es = drain(ch)
	if last := es[len(es)-1]; last.Kind != agent.Error || last.Err != ErrScripted {
		t.Fatalf("%+v", es)
	}
	ch, _ = s.Send(context.Background(), "more")
	es = drain(ch)
	if es[1].Text != "(no script)" {
		t.Fatalf("%+v", es)
	}
}

func TestInstructions(t *testing.T) {
	off := agent.Instructions(agent.Options{})
	on := agent.Instructions(agent.Options{SendData: true})
	if !strings.Contains(off, "do not see metric values") || strings.Contains(on, "do not see metric values") {
		t.Fatal("data opt-in not reflected")
	}
	if g := agent.Instructions(agent.Options{Guidance: "Kinds of pane: line"}); !strings.Contains(g, "\nKinds of pane: line") {
		t.Fatal("guidance missing")
	}
}
