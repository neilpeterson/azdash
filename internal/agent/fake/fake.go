// Package fake is a scripted agent provider for tests: each turn plays a list
// of steps (reply text, tool calls run against the real tools) with no model.
package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/tools"
)

// Step is one scripted action. Exactly one of Text, Tool or Err is set.
type Step struct {
	Text  string
	Tool  string
	Args  string // JSON
	Err   error
	Delay time.Duration // wait before this step
}

// Provider plays Turns in order, one per Send; a Send past the end replies
// "(no script)".
type Provider struct {
	Turns [][]Step

	mu   sync.Mutex
	Sent []string // the prompts received
}

func (p *Provider) Name() string { return "fake" }

func (p *Provider) Start(ctx context.Context, ts []tools.Tool) (agent.Session, error) {
	byName := map[string]tools.Tool{}
	for _, t := range ts {
		byName[t.Name] = t
	}
	return &session{p: p, tools: byName}, nil
}

type session struct {
	p     *Provider
	tools map[string]tools.Tool

	mu     sync.Mutex
	turn   int
	cancel context.CancelFunc
}

func (s *session) Send(ctx context.Context, text string) (<-chan agent.Event, error) {
	s.p.mu.Lock()
	s.p.Sent = append(s.p.Sent, text)
	s.p.mu.Unlock()

	s.mu.Lock()
	var steps []Step
	if s.turn < len(s.p.Turns) {
		steps = s.p.Turns[s.turn]
	} else {
		steps = []Step{{Text: "(no script)"}}
	}
	s.turn++
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.mu.Unlock()

	out := make(chan agent.Event, 64)
	go func() {
		defer close(out)
		defer cancel()
		send := func(e agent.Event) bool {
			select {
			case out <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}
		if !send(agent.Event{Kind: agent.Thinking}) {
			out <- agent.Event{Kind: agent.Done, Text: "stopped"}
			return
		}
		for _, st := range steps {
			if st.Delay > 0 {
				select {
				case <-time.After(st.Delay):
				case <-ctx.Done():
				}
			}
			if ctx.Err() != nil {
				out <- agent.Event{Kind: agent.Done, Text: "stopped"}
				return
			}
			switch {
			case st.Err != nil:
				send(agent.Event{Kind: agent.Error, Err: st.Err})
				return
			case st.Tool != "":
				send(agent.Event{Kind: agent.ToolStart, Tool: st.Tool})
				t, ok := s.tools[st.Tool]
				if !ok {
					send(agent.Event{Kind: agent.ToolDone, Tool: st.Tool, Err: fmt.Errorf("no tool %q", st.Tool)})
					continue
				}
				res, err := t.Run(ctx, json.RawMessage(st.Args))
				send(agent.Event{Kind: agent.ToolDone, Tool: st.Tool, Err: err})
				if diff, ok := agent.IsChange(res); ok {
					send(agent.Event{Kind: agent.Change, Tool: st.Tool, Diff: diff})
				}
			default:
				send(agent.Event{Kind: agent.Text, Text: st.Text})
			}
		}
		send(agent.Event{Kind: agent.Done})
	}()
	return out, nil
}

func (s *session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *session) Close() error { s.Stop(); return nil }

// ErrScripted is a ready-made error for scripts.
var ErrScripted = errors.New("scripted failure")
