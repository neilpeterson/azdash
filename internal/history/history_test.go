package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neilpeterson/azdash/internal/config"
)

const src = `name: h
range: 4h
panes:
  - title: a
    type: table
    query:
      resource: /subscriptions/s/resourceGroups/g/providers/P.X/y/z
      kql: T
`

func setup(t *testing.T) (*Store, string, *config.Dashboard) {
	dir := t.TempDir()
	s := &Store{Dir: filepath.Join(dir, "state")}
	path := filepath.Join(dir, "h.yaml")
	os.WriteFile(path, []byte(src), 0o644)
	if _, added, err := s.SaveBytes(path, []byte(src), ByStart, "opened"); err != nil || !added {
		t.Fatal(err)
	}
	d, err := config.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return s, path, d
}

func TestUndoRedoRestore(t *testing.T) {
	s, path, d := setup(t)
	// no-op save of the same content
	if _, added, _ := s.SaveBytes(path, []byte(src), ByFile, "x"); added {
		t.Error("same content should not add a version")
	}
	d2 := d.Clone()
	d2.Range = "1d"
	s.Save(path, d2, ByAgent, Summarize(d, d2))
	d3 := d2.Clone()
	d3.Theme = "tide"
	s.Save(path, d3, ByAgent, Summarize(d2, d3))

	got, _, err := s.Undo(path)
	if err != nil || got.Theme != "" || got.Range != "1d" {
		t.Fatalf("undo 1: %+v %v", got, err)
	}
	got, _, _ = s.Undo(path)
	if got.Range != "4h" {
		t.Fatalf("undo 2: %+v", got)
	}
	if b, _ := os.ReadFile(path); string(b) != src {
		t.Error("undo should restore the original bytes (comments and all)")
	}
	if _, _, err := s.Undo(path); err != ErrNothing {
		t.Errorf("undo past the start: %v", err)
	}
	got, _, _ = s.Redo(path)
	if got.Range != "1d" {
		t.Errorf("redo: %+v", got)
	}
	vs, cur, _ := s.List(path)
	if len(vs) != 3 || vs[0].ID != 3 || cur != 2 || vs[0].Summary != "theme tide" {
		t.Fatalf("list: %+v cur %d", vs, cur)
	}
	// restore the first version: saved as a new one, nothing lost
	got, err = s.Restore(path, vs[2])
	if err != nil || got.Range != "4h" {
		t.Fatal(err)
	}
	vs, cur, _ = s.List(path)
	if len(vs) != 4 || cur != 4 || vs[0].Who != ByRestore {
		t.Errorf("after restore: %+v", vs)
	}
	// a new change clears redo
	if _, _, err := s.Redo(path); err != ErrNothingRedo {
		t.Errorf("redo after a new version: %v", err)
	}
}

func TestDiffAndSummary(t *testing.T) {
	a, _ := config.Parse([]byte(src))
	b := a.Clone()
	b.Panes[0].Query.Set("kql", "T | take 5")
	b.Panes = append(b.Panes, config.Pane{Title: "b", Type: "table", Query: &config.Query{Kind: "logs", Params: []config.Param{{Key: "resource", Value: "/subscriptions/s/resourceGroups/g/providers/P.X/y/z"}, {Key: "kql", Value: "U"}}}})
	diff := strings.Join(Diff(a, b), "\n")
	if !strings.Contains(diff, "- ") || !strings.Contains(diff, "+       kql: T | take 5") || !strings.Contains(diff, "+   - title: b") {
		t.Errorf("diff:\n%s", diff)
	}
	if s := Summarize(a, b); s != "changed a, added b" {
		t.Errorf("summary %q", s)
	}
	if s := Summarize(b, a); s != "changed a, removed b" {
		t.Errorf("summary %q", s)
	}
}

func TestKeyedOutsideRepo(t *testing.T) {
	s, path, _ := setup(t)
	if strings.HasPrefix(s.folder(path), filepath.Dir(path)+string(filepath.Separator)+"h") {
		t.Error("history must not live next to the file")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

// TestSummarizeConnections: connection changes are named in the summary.
func TestSummarizeConnections(t *testing.T) {
	a, _ := config.Parse([]byte(src))
	b := a.Clone()
	b.Connections = map[string]config.Connection{"prod": {Type: "azure"}}
	if s := Summarize(a, b); s != "added connection prod" {
		t.Errorf("summary %q", s)
	}
	if s := Summarize(b, a); s != "removed connection prod" {
		t.Errorf("summary %q", s)
	}
}

// TestMemory: a memory store keeps the file and its versions in memory:
// save, undo, redo and restore work, and nothing reaches the disk.
func TestMemory(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	s := Memory()
	path := "demo.yaml"
	if err := s.WriteFile(path, []byte(src)); err != nil {
		t.Fatal(err)
	}
	s.SaveBytes(path, []byte(src), ByStart, "opened")
	d, _ := config.Parse([]byte(src))
	d.Range = "1d"
	if _, err := s.Save(path, d, ByAgent, "range 1d"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := s.ReadFile(path); !strings.Contains(string(raw), "range: 1d") {
		t.Errorf("file after save:\n%s", raw)
	}
	if u, _, err := s.Undo(path); err != nil || u.Range != "4h" {
		t.Errorf("undo: %v %v", u, err)
	}
	if r, _, err := s.Redo(path); err != nil || r.Range != "1d" {
		t.Errorf("redo: %v %v", r, err)
	}
	vs, _, _ := s.List(path)
	if len(vs) != 2 {
		t.Errorf("%d versions", len(vs))
	}
	if _, err := s.Restore(path, vs[1]); err != nil {
		t.Error(err)
	}
	if raw, _ := s.ReadFile(path); !strings.Contains(string(raw), "range: 4h") {
		t.Errorf("file after restore:\n%s", raw)
	}
	if es, _ := os.ReadDir(dir); len(es) > 0 {
		t.Errorf("a memory store wrote %v", es)
	}
	if _, err := Memory().ReadFile(path); !os.IsNotExist(err) {
		t.Errorf("a new store starts empty: %v", err)
	}
}
