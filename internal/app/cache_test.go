package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
)

// TestCacheOptOut (#225): opening, reloading or switching to a dashboard
// deletes the disk entries of its cache: false connections and keeps them
// off disk; the others are cached.
func TestCacheOptOut(t *testing.T) {
	file := func(prod, azure string) *config.Dashboard {
		return parse(t, `name: x
connections:
  prod: {type: azure`+prod+`}
  azure: {type: azure`+azure+`}
panes:
  - {title: a, type: line, query: {connection: prod, kind: metrics, resource: `+res+`, metric: Requests}}
  - {title: b, type: line, query: {kind: metrics, resource: `+res+`, metric: Requests}}
`)
	}
	prod, def := conn(5), conn(5)
	prod.N, def.N, prod.K, def.K = "prod", "azure", "azure:1", "azure:2"
	dir := t.TempDir()
	start := func(d *config.Dashboard) *Model {
		// azure is opened up front, as cmd/termetry does: the file's
		// cache: false still counts
		k := &fakeConnector{conns: map[string]*connect.Fake{"prod": prod}}
		return open(t, Options{Dashboard: d, Connectors: []connect.Connector{k}, Connections: conns(def), Loader: data.NewLoader(dir)})
	}
	// cached says which connections have entries on disk.
	cached := func() string {
		es, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		pre := map[string]bool{}
		for _, e := range es {
			p, _, _ := strings.Cut(e.Name(), "-")
			pre[p] = true
		}
		l := data.NewLoader(t.TempDir())
		var out []string
		for _, c := range []*connect.Fake{prod, def} {
			src := connect.Source{Conn: c}
			l.Fetch(src, data.PresetWindow("1h", l.Now()))()
			fs, _ := os.ReadDir(l.Dir)
			for _, f := range fs {
				if p, _, _ := strings.Cut(f.Name(), "-"); pre[p] {
					out = append(out, c.Name())
				}
				os.Remove(l.Dir + "/" + f.Name())
			}
		}
		return strings.Join(out, " ")
	}
	const off = ", cache: false"
	m := start(file("", ""))
	if got := cached(); got != "prod azure" {
		t.Fatalf("both are cached: %q", got)
	}
	// reload
	run(m, m.apply(file(off, "")))
	if got := cached(); got != "azure" {
		t.Errorf("reload: %q", got)
	}
	// r fetches again; nothing is written
	run(m, m.load())
	if got := cached(); got != "azure" {
		t.Errorf("refetch: %q", got)
	}
	// and back on
	run(m, m.apply(file(", cache: true", "")))
	run(m, m.load())
	if got := cached(); got != "prod azure" {
		t.Errorf("back on: %q", got)
	}
	// switch
	run(m, m.switchTo("y.yaml", file("", off)))
	if got := cached(); got != "prod" {
		t.Errorf("switch: %q", got)
	}
	// launch
	start(file(off, off))
	if got := cached(); got != "" {
		t.Errorf("launch: %q", got)
	}
}

// TestLaunchPrunes (#225): opening a dashboard prunes the disk cache, in a
// command (the background), not while the model is built.
func TestLaunchPrunes(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, strings.Repeat("a", 24)+".json") // named the old way
	if err := os.WriteFile(stale, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dashboard: sample(t), Connections: conns(conn(5)), Loader: data.NewLoader(dir)})
	batch, ok := m.Init()().(tea.BatchMsg)
	if _, err := os.Stat(stale); !ok || err != nil {
		t.Fatalf("pruned before the background command ran (%v)", err)
	}
	for _, c := range batch {
		if c != nil {
			go c() // one is the 60s refresh timer
		}
	}
	for i := 0; ; i++ {
		if _, err := os.Stat(stale); os.IsNotExist(err) {
			return
		}
		if i > 200 {
			t.Fatal("launch didn't prune")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
