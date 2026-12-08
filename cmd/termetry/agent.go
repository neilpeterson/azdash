package main

import (
	"context"
	"fmt"
	"io"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/copilot"
	"github.com/neilpeterson/termetry/internal/agent/mcp"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/app"
	"github.com/neilpeterson/termetry/internal/app/chat"
	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/history"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

// newChat builds the agent panel for the dashboard at path. bind gives it
// the program, so a saved change reaches the app as an ApplyMsg.
func newChat(path string, hist *history.Store, s config.Settings, conns map[string]connect.Connection, sel *liveParams) (c app.Chat, bind func(*tea.Program)) {
	var mu sync.Mutex
	var prog *tea.Program
	ed := editor(path, hist, func(msg app.ApplyMsg) {
		mu.Lock()
		p := prog
		mu.Unlock()
		if p != nil {
			p.Send(msg)
		}
	})
	ed.Selection = sel.get
	prov := &copilot.Provider{Options: agent.Options{Model: s.Agent.Model, SendData: s.Agent.SendData, Guidance: catalog.Guidance()}}
	return chat.New(prov, agentTools(ed, conns, s.Agent.SendData)), func(p *tea.Program) {
		mu.Lock()
		prog = p
		mu.Unlock()
	}
}

// editor is the agent's editor for the dashboard at path; each saved
// change reaches the app through send.
func editor(path string, hist *history.Store, send func(app.ApplyMsg)) *tools.Editor {
	return &tools.Editor{Path: path, History: hist, PaneSchema: catalog.PaneSchema(), OnChange: func(d *config.Dashboard, ch tools.Change) {
		send(app.ApplyMsg{Dashboard: d, Note: "agent: " + ch.Summary})
	}}
}

// agentTools are the config tools for ed's dashboard plus the connections'
// read-only lookups.
func agentTools(ed *tools.Editor, conns map[string]connect.Connection, sendData bool) []tools.Tool {
	lookups := tools.ResolveParams(tools.Lookups(sorted(conns), connect.LookupOptions{SendData: sendData}), ed.Values)
	return append(tools.Config(ed), lookups...)
}

// liveParams is the session's parameter selection, shared by the app
// (which sets it) and the agent's tools (which only read it).
type liveParams struct {
	mu   sync.Mutex
	vals map[string]string
}

func (l *liveParams) set(v map[string]string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.vals = v
}

func (l *liveParams) get() map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]string, len(l.vals))
	for k, v := range l.vals {
		out[k] = v
	}
	return out
}

// serveMCP serves the config and discovery tools for one dashboard over
// stdio, for an agent running outside termetry (bring your own agent).
func serveMCP(name string, stderr io.Writer) int {
	path, err := config.Find(name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if _, err := config.Load(path); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	settings, err := config.LoadSettings()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ed := &tools.Editor{Path: path, History: history.Default(), PaneSchema: catalog.PaneSchema()}
	if err := mcp.ServeStdio(context.Background(), version, agentTools(ed, openDefault(catalog.Connectors()), settings.Agent.SendData)); err != nil && err != io.EOF {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
