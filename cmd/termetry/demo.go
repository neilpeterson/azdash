package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/app"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	connazure "github.com/neilpeterson/termetry/internal/connect/azure"
	"github.com/neilpeterson/termetry/internal/connect/demo"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/history"
)

// demoMode is a dashboard opened on built-in data (`termetry demo`): the
// demo connection stands in for every connection, and the dashboard and
// its history live only in memory. Nothing touches Azure or disk: no
// sign-in, no audit entries, no disk cache, no history files.
type demoMode struct {
	path string // a name for the in-memory file; nothing is written there
	dash *config.Dashboard
	hist *history.Store
	conn *demo.Connection
}

// newDemo opens the embedded sample raw, called name, in demo mode.
func newDemo(name string, raw []byte) (*demoMode, error) {
	d, err := config.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	dm := &demoMode{path: name + ".yaml", dash: d, hist: history.Memory()}
	if err := dm.hist.WriteFile(dm.path, raw); err != nil {
		return nil, err
	}
	if _, _, err := dm.hist.SaveBytes(dm.path, raw, history.ByStart, "opened"); err != nil {
		return nil, err
	}
	// the agent keeps the azure lookups' names and schemas; each answers
	// "not in demo"
	dm.conn = demo.New(connazure.Offline().Lookups(connect.LookupOptions{}))
	return dm, nil
}

// conns are the connections the agent's lookups come from.
func (dm *demoMode) conns() map[string]connect.Connection {
	return map[string]connect.Connection{config.DefaultConnection: dm.conn}
}

// options are the app's options in demo mode: the demo connection, a
// memory-only cache and the in-memory history.
func (dm *demoMode) options(f flags) app.Options {
	return app.Options{
		Path:      dm.path,
		Dashboard: dm.dash,
		Demo:      dm.conn,
		Loader:    data.NewLoader(""),
		Style:     f.style,
		Range:     f.rng,
		History:   dm.hist,
	}
}

// findSample finds the sample called name; an unknown name lists the
// samples on stderr.
func findSample(name string, stderr io.Writer) (examples.Named, bool) {
	s, ok := examples.Find(name)
	if !ok {
		fmt.Fprintf(stderr, "no sample named %q; samples: %s\n", name, strings.Join(examples.Names(), ", "))
	}
	return s, ok
}

// openDemo runs `termetry demo [sample]`.
func openDemo(name string, f flags, stderr io.Writer) int {
	s, ok := findSample(name, stderr)
	if !ok {
		return 1
	}
	dm, err := newDemo(name, s.YAML)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	params, err := startParams(dm.dash, f.params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	settings, err := config.LoadSettings()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if f.model != "" {
		settings.Agent.Model = f.model
	}
	comp := compositor(f)
	live := &liveParams{vals: params}
	chatPanel, bindChat := newChat(dm.path, dm.hist, settings, dm.conns(), live)
	o := dm.options(f)
	o.Pixels, o.Chat, o.Params, o.OnParams = comp, chatPanel, params, live.set
	return runProgram(program(app.New(o), comp, bindChat), comp, stderr)
}
