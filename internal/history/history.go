// Package history keeps every saved version of a dashboard file, so any
// change (in termetry or in an editor) can be undone, redone or restored.
// Versions live in the user state folder keyed by the file's absolute path,
// never next to the file.
package history

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neilpeterson/termetry/internal/config"
)

// Who made a version.
const (
	ByFile    = "file"    // edited by hand (or another tool)
	ByAgent   = "agent"   // the built-in agent, before v0.3.0 (#161): older versions still carry it
	ByRestore = "restore" // picked from the history list
	ByStart   = "start"   // first seen when termetry opened it
	ByEditor  = "editor"  // saved from the query editor (#181)
)

// Version is one saved state of the file.
type Version struct {
	ID      int       `json:"id"`
	Parent  int       `json:"parent"` // the version it was made from (0 = none)
	When    time.Time `json:"when"`
	Who     string    `json:"who"`
	Summary string    `json:"summary"`
	Hash    string    `json:"hash"`
}

type index struct {
	Path     string    `json:"path"`
	Versions []Version `json:"versions"`
	Cur      int       `json:"cur"`  // version ID on screen / in the file
	Redo     []int     `json:"redo"` // undone version IDs, last undone last

	// MissingSince is when the dashboard file was first seen to be gone
	// (RemoveMissing); zero while it's there.
	MissingSince time.Time `json:"missing_since,omitzero"`
}

// ErrNothing is returned when there is nothing to undo or redo.
var ErrNothing = errors.New("nothing to undo")

// ErrNothingRedo is returned when there is nothing to redo.
var ErrNothingRedo = errors.New("nothing to redo")

// Store keeps histories under Dir.
type Store struct {
	Dir string
	mu  sync.Mutex

	// mem holds every file in memory instead of on disk, the dashboard
	// file included (demo mode); nil = disk.
	mem   map[string][]byte
	memMu sync.Mutex
}

// Default is the store in the user state folder.
func Default() *Store { return &Store{Dir: filepath.Join(config.StateDir(), "history")} }

// Memory is a store that writes nothing to disk: its versions and the
// dashboard file it saves live in memory and are gone when termetry exits
// (demo mode). Seed the dashboard with WriteFile.
func Memory() *Store { return &Store{Dir: "history", mem: map[string][]byte{}} }

// ReadFile reads the dashboard file at path (from memory for a Memory store).
func (s *Store) ReadFile(path string) ([]byte, error) {
	if s.mem != nil {
		return s.memRead(abs(path))
	}
	return os.ReadFile(path)
}

// WriteFile writes the dashboard file at path (to memory for a Memory
// store), replacing it whole.
func (s *Store) WriteFile(path string, raw []byte) error {
	if s.mem != nil {
		s.memWrite(abs(path), raw)
		return nil
	}
	return writeFile(path, raw)
}

func (s *Store) memRead(name string) ([]byte, error) {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	b, ok := s.mem[name]
	if !ok {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	return append([]byte(nil), b...), nil
}

func (s *Store) memWrite(name string, b []byte) {
	s.memMu.Lock()
	s.mem[name] = append([]byte(nil), b...)
	s.memMu.Unlock()
}

// readState and putState read and write a file in a history folder.
func (s *Store) readState(name string) ([]byte, error) {
	if s.mem != nil {
		return s.memRead(name)
	}
	return os.ReadFile(name)
}

func (s *Store) putState(name string, b []byte) error {
	if s.mem != nil {
		s.memWrite(name, b)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	return replaceFile(name, b, 0o600)
}

func (s *Store) removeState(name string) {
	if s.mem != nil {
		s.memMu.Lock()
		delete(s.mem, name)
		s.memMu.Unlock()
		return
	}
	os.Remove(name)
}

func abs(path string) string {
	a, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return a
}

func (s *Store) folder(path string) string {
	h := sha256.Sum256([]byte(abs(path)))
	return filepath.Join(s.Dir, hex.EncodeToString(h[:10]))
}

func (s *Store) versionFile(path string, id int) string {
	return filepath.Join(s.folder(path), fmt.Sprintf("v%d.yaml", id))
}

func (s *Store) load(path string) (*index, error) {
	b, err := s.readState(filepath.Join(s.folder(path), "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return &index{Path: abs(path)}, nil
	}
	if err != nil {
		return nil, err
	}
	var ix index
	if err := json.Unmarshal(b, &ix); err != nil {
		return nil, err
	}
	return &ix, nil
}

func (s *Store) store(path string, ix *index) error {
	b, _ := json.MarshalIndent(ix, "", "  ")
	return s.putState(filepath.Join(s.folder(path), "index.json"), b)
}

func (s *Store) content(path string, id int) ([]byte, error) {
	return s.readState(s.versionFile(path, id))
}

func hash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

func (ix *index) get(id int) (Version, bool) {
	for _, v := range ix.Versions {
		if v.ID == id {
			return v, true
		}
	}
	return Version{}, false
}

// nextID numbers a new version: one past the highest, so a number isn't
// reused once old versions are deleted.
func (ix *index) nextID() int {
	id := 0
	for _, v := range ix.Versions {
		id = max(id, v.ID)
	}
	return id + 1
}

// SaveBytes records raw file content as a new version. Saving the content
// already current is a no-op (so writing the file back on undo, then seeing
// it reload, doesn't add a version). It reports whether a version was added.
func (s *Store) SaveBytes(path string, raw []byte, who, summary string) (Version, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, err := s.load(path)
	if err != nil {
		return Version{}, false, err
	}
	h := hash(raw)
	if cur, ok := ix.get(ix.Cur); ok && cur.Hash == h {
		return cur, false, nil
	}
	v := Version{ID: ix.nextID(), Parent: ix.Cur, When: time.Now(), Who: who, Summary: summary, Hash: h}
	if err := s.putState(s.versionFile(path, v.ID), raw); err != nil {
		return v, false, err
	}
	ix.Versions = append(ix.Versions, v)
	ix.Cur, ix.Redo = v.ID, nil
	old := ix.prune(maxVersions)
	if err := s.store(path, ix); err != nil {
		return v, true, err
	}
	for _, id := range old {
		s.removeState(s.versionFile(path, id)) // one left behind is never listed
	}
	return v, true, nil
}

// Save writes d to the file and records it as a version.
func (s *Store) Save(path string, d *config.Dashboard, who, summary string) (Version, error) {
	raw, err := config.Marshal(d)
	if err != nil {
		return Version{}, err
	}
	if err := s.WriteFile(path, raw); err != nil {
		return Version{}, err
	}
	v, _, err := s.SaveBytes(path, raw, who, summary)
	return v, err
}

// writeFile replaces the dashboard at path with raw, atomically and keeping
// its mode. A symlinked dashboard is written through the link: the file it
// points to changes and the link stays (#263).
func writeFile(path string, raw []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	return replaceFile(path, raw, mode)
}

// replaceFile writes b to a new temp file beside path (os.CreateTemp: a
// fresh name, created exclusively, so it never follows a link planted
// there) with mode, then renames it over path (#263).
func replaceFile(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, mode)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// upgraded parses a stored version. A version in the old file format comes
// back in the new form (the same dashboard, written as a save would write
// it); any other version keeps its bytes, comments and all.
func upgraded(raw []byte) (*config.Dashboard, []byte, error) {
	d, err := config.Parse(raw)
	if err != nil {
		return nil, nil, err
	}
	if !config.IsOld(raw) {
		return d, raw, nil
	}
	out, err := config.Marshal(d)
	if err != nil {
		return nil, nil, err
	}
	return d, out, nil
}

// switchTo makes version id current and writes it to the file. A version
// in the old format is upgraded, both in the file and in history, so the
// file reloading doesn't look like a new change.
func (s *Store) switchTo(path string, ix *index, id int) (*config.Dashboard, error) {
	raw, err := s.content(path, id)
	if err != nil {
		return nil, err
	}
	d, out, err := upgraded(raw)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(out, raw) {
		if err := s.putState(s.versionFile(path, id), out); err != nil {
			return nil, err
		}
		for i := range ix.Versions {
			if ix.Versions[i].ID == id {
				ix.Versions[i].Hash = hash(out)
			}
		}
	}
	if err := s.WriteFile(path, out); err != nil {
		return nil, err
	}
	ix.Cur = id
	return d, s.store(path, ix)
}

// Undo steps back to the version the current one was made from, writes it
// to the file and returns it. Repeat to go further back.
func (s *Store) Undo(path string) (*config.Dashboard, Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, err := s.load(path)
	if err != nil {
		return nil, Version{}, err
	}
	cur, ok := ix.get(ix.Cur)
	if !ok {
		return nil, Version{}, ErrNothing
	}
	if _, ok := ix.get(cur.Parent); !ok { // the first version, or made from one since deleted
		return nil, Version{}, ErrNothing
	}
	ix.Redo = append(ix.Redo, cur.ID)
	d, err := s.switchTo(path, ix, cur.Parent)
	return d, cur, err
}

// Redo re-applies the last undone version.
func (s *Store) Redo(path string) (*config.Dashboard, Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, err := s.load(path)
	if err != nil {
		return nil, Version{}, err
	}
	if len(ix.Redo) == 0 {
		return nil, Version{}, ErrNothingRedo
	}
	id := ix.Redo[len(ix.Redo)-1]
	ix.Redo = ix.Redo[:len(ix.Redo)-1]
	v, _ := ix.get(id)
	d, err := s.switchTo(path, ix, id)
	return d, v, err
}

// List returns every version, newest first, and the current version's ID.
func (s *Store) List(path string) ([]Version, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, err := s.load(path)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Version, len(ix.Versions))
	for i, v := range ix.Versions {
		out[len(out)-1-i] = v
	}
	return out, ix.Cur, nil
}

// Restore goes back to version v by saving its content as a new version, so
// nothing is lost. A version in the old format is saved in the new form.
func (s *Store) Restore(path string, v Version) (*config.Dashboard, error) {
	s.mu.Lock()
	raw, err := s.content(path, v.ID)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	d, out, err := upgraded(raw)
	if err != nil {
		return nil, err
	}
	if err := s.WriteFile(path, out); err != nil {
		return nil, err
	}
	if _, _, err := s.SaveBytes(path, out, ByRestore, fmt.Sprintf("back to #%d (%s)", v.ID, v.Summary)); err != nil {
		return nil, err
	}
	return d, nil
}

// ---------- diffs and summaries ----------

// Diff returns a line diff of two dashboards as YAML: "- old", "+ new" and
// "  context" lines around each change.
func Diff(a, b *config.Dashboard) []string {
	var x, y []byte
	if a != nil {
		x, _ = config.Marshal(a)
	}
	if b != nil {
		y, _ = config.Marshal(b)
	}
	return DiffLines(strings.Split(strings.TrimRight(string(x), "\n"), "\n"), strings.Split(strings.TrimRight(string(y), "\n"), "\n"))
}

// maxDiffLines caps the lines the LCS compares on each side, after the
// common start and end are trimmed: its table is n×m. Past it, the changed
// middle shows as all removed, then all added.
const maxDiffLines = 2000

// diffOp is one line of a diff: ' ' kept, '-' removed, '+' added.
type diffOp struct {
	k byte
	s string
}

// DiffLines diffs two line lists (LCS), keeping one line of context.
func DiffLines(a, b []string) []string {
	// Trim the common start and end: an edit usually touches a few lines.
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	q := 0
	for q < len(a)-p && q < len(b)-p && a[len(a)-1-q] == b[len(b)-1-q] {
		q++
	}
	var ops []diffOp
	for _, l := range a[:p] {
		ops = append(ops, diffOp{' ', l})
	}
	ops = append(ops, diffMiddle(a[p:len(a)-q], b[p:len(b)-q])...)
	for _, l := range a[len(a)-q:] {
		ops = append(ops, diffOp{' ', l})
	}
	return withContext(ops)
}

// diffMiddle diffs the changed middle by LCS, or, past maxDiffLines,
// shows it all removed and then all added.
func diffMiddle(a, b []string) []diffOp {
	// Each length is checked on its own, so each is bounded before the
	// n×m allocation below.
	if len(a) > maxDiffLines {
		return replaced(a, b)
	}
	if len(b) > maxDiffLines {
		return replaced(a, b)
	}
	n, m := len(a), len(b)
	var ops []diffOp
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case j < m && (i == n || lcs[i][j+1] >= lcs[i+1][j]):
			ops = append(ops, diffOp{'+', b[j]})
			j++
		default:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		}
	}
	return ops
}

// replaced shows a all removed, then b all added.
func replaced(a, b []string) []diffOp {
	var ops []diffOp
	for _, l := range a {
		ops = append(ops, diffOp{'-', l})
	}
	for _, l := range b {
		ops = append(ops, diffOp{'+', l})
	}
	return ops
}

// withContext keeps the changed lines and one line around each, with "…" for
// a gap.
func withContext(ops []diffOp) []string {
	keep := make([]bool, len(ops))
	for k, o := range ops {
		if o.k != ' ' {
			for d := -1; d <= 1; d++ {
				if k+d >= 0 && k+d < len(ops) {
					keep[k+d] = true
				}
			}
		}
	}
	var out []string
	gap := false
	for k, o := range ops {
		if !keep[k] {
			gap = true
			continue
		}
		if gap && len(out) > 0 {
			out = append(out, "  …")
		}
		gap = false
		out = append(out, string(o.k)+" "+o.s)
	}
	return out
}

// Summarize describes a change in a few words for the history list.
func Summarize(a, b *config.Dashboard) string {
	if a == nil {
		return "first version"
	}
	var parts []string
	if a.Name != b.Name {
		parts = append(parts, "renamed to "+b.Name)
	}
	if a.Range != b.Range {
		parts = append(parts, "range "+b.Range)
	}
	if a.Theme != b.Theme {
		parts = append(parts, "theme "+b.Theme)
	}
	var conns []string
	for n := range a.Connections {
		conns = append(conns, n)
	}
	for n := range b.Connections {
		if _, ok := a.Connections[n]; !ok {
			conns = append(conns, n)
		}
	}
	sort.Strings(conns)
	for _, n := range conns {
		ca, inA := a.Connections[n]
		cb, inB := b.Connections[n]
		switch {
		case !inA:
			parts = append(parts, "added connection "+n)
		case !inB:
			parts = append(parts, "removed connection "+n)
		case !reflect.DeepEqual(ca, cb):
			parts = append(parts, "changed connection "+n)
		}
	}
	titles := func(d *config.Dashboard) map[string]config.Pane {
		m := map[string]config.Pane{}
		for _, p := range d.Panes {
			m[p.Title] = p
		}
		return m
	}
	ta, tb := titles(a), titles(b)
	for _, p := range b.Panes {
		old, ok := ta[p.Title]
		if !ok {
			parts = append(parts, "added "+p.Title)
		} else if raw(old) != raw(p) {
			parts = append(parts, "changed "+p.Title)
		}
	}
	for _, p := range a.Panes {
		if _, ok := tb[p.Title]; !ok {
			parts = append(parts, "removed "+p.Title)
		}
	}
	if len(parts) == 0 && len(a.Panes) == len(b.Panes) {
		for i := range a.Panes {
			if a.Panes[i].Title != b.Panes[i].Title {
				parts = append(parts, "reordered panes")
				break
			}
		}
	}
	if len(parts) == 0 {
		return "formatting"
	}
	return strings.Join(parts, ", ")
}

func raw(p config.Pane) string {
	b, _ := json.Marshal(p)
	return string(bytes.TrimSpace(b))
}
