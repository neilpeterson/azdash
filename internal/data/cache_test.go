package data

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

// connSource is a source on a connection.
type connSource struct{ conn, q string }

func (s connSource) ID() string           { return s.conn + "|" + s.q }
func (s connSource) ConnectionID() string { return s.conn }
func (s connSource) Fetch(context.Context, Window) ([]frame.Frame, error) {
	return []frame.Frame{{Meta: frame.Meta{Type: frame.Table}, Fields: []frame.Field{{Name: "n", Type: frame.Number, Values: []any{1.0}}}}}, nil
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// put writes a file of size bytes last used at.
func put(t *testing.T, dir, name string, size int, at time.Time) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func entry(c string) string { return strings.Repeat(c, 16) + "-" + strings.Repeat(c, 24) + ".json" }

// TestEntryName: an entry's name starts with a hash of its connection.
func TestEntryName(t *testing.T) {
	l := NewLoader(t.TempDir())
	w := PresetWindow("1h", time.Now())
	for _, s := range []connSource{{"a", "1"}, {"a", "2"}, {"b", "1"}} {
		l.Fetch(s, w)()
	}
	got := names(t, l.Dir)
	if len(got) != 3 {
		t.Fatalf("%v", got)
	}
	n := 0
	for _, f := range got {
		if !regexp.MustCompile(`^[0-9a-f]{16}-[0-9a-f]{24}\.json$`).MatchString(f) {
			t.Errorf("name %s", f)
		}
		if strings.HasPrefix(f, connPrefix("a")) {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d entries of a in %v", n, got)
	}
}

// TestPruneAge: entries unused for 30 days, files named the old way and
// stale .tmp files go; anything else stays.
func TestPruneAge(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	day := 24 * time.Hour
	gone := []string{
		put(t, dir, entry("a"), 1, now.Add(-30*day)),
		put(t, dir, strings.Repeat("b", 24)+".json", 1, now),
		put(t, dir, entry("c")+".tmp", 1, now.Add(-2*time.Hour)),
	}
	kept := []string{
		put(t, dir, entry("d"), 1, now.Add(-30*day+time.Minute)),
		put(t, dir, entry("e")+".tmp", 1, now.Add(-time.Minute)),
		put(t, dir, "regions.json", 1, now.Add(-90*day)),
		put(t, dir, "notes.txt", 1, now.Add(-90*day)),
	}
	l := NewLoader(dir)
	l.Now = func() time.Time { return now }
	l.Prune()
	for _, p := range gone {
		if exists(p) {
			t.Errorf("%s should be gone", filepath.Base(p))
		}
	}
	for _, p := range kept {
		if !exists(p) {
			t.Errorf("%s should stay", filepath.Base(p))
		}
	}
	NewLoader("").Prune()                            // memory only: nothing to do
	NewLoader(filepath.Join(dir, "missing")).Prune() // silent
}

// TestPruneSize: over the limit, the least recently used go first, and
// only until the rest fit.
func TestPruneSize(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	oldest := put(t, dir, entry("f"), 40, now.Add(-3*time.Hour))
	middle := put(t, dir, entry("0"), 40, now.Add(-2*time.Hour))
	newest := put(t, dir, entry("a"), 40, now.Add(-time.Hour))
	prune(dir, now, 120)
	if !exists(oldest) {
		t.Error("at the limit nothing goes")
	}
	prune(dir, now, 100)
	if exists(oldest) || !exists(middle) || !exists(newest) {
		t.Errorf("left %v", names(t, dir))
	}
}

// TestReadIsUse: reading an entry from disk sets its last use to now.
func TestReadIsUse(t *testing.T) {
	dir := t.TempDir()
	src, w := connSource{"a", "1"}, PresetWindow("1h", time.Now())
	l := NewLoader(dir)
	l.Fetch(src, w)()
	old := time.Now().Add(-29 * 24 * time.Hour)
	if err := os.Chtimes(l.path(src, w), old, old); err != nil {
		t.Fatal(err)
	}
	l = NewLoader(dir)
	if _, ok := l.Cached(src, w); !ok {
		t.Fatal("not cached")
	}
	fi, err := os.Stat(l.path(src, w))
	if err != nil || time.Since(fi.ModTime()) > time.Minute {
		t.Errorf("last use %v, %v", fi.ModTime(), err)
	}
}

// TestPruneHourly: a write prunes, at most once an hour.
func TestPruneHourly(t *testing.T) {
	now := time.Now()
	l := NewLoader(t.TempDir())
	l.Now = func() time.Time { return now }
	l.Prune()
	if l.pruneDue() {
		t.Error("due right after a prune")
	}
	now = now.Add(59 * time.Minute)
	if l.pruneDue() {
		t.Error("due after 59 minutes")
	}
	now = now.Add(time.Minute)
	old := put(t, l.Dir, strings.Repeat("b", 24)+".json", 1, now)
	l.Fetch(connSource{"a", "1"}, PresetWindow("1h", now))()
	for i := 0; exists(old); i++ {
		if i > 200 {
			t.Fatal("a write an hour later didn't prune")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if l.pruneDue() {
		t.Error("due again")
	}
}

// TestMemoryOnly: an opted-out connection's entries are deleted, and its
// results are neither read from nor written to disk.
func TestMemoryOnly(t *testing.T) {
	dir := t.TempDir()
	a, b, w := connSource{"a", "1"}, connSource{"b", "1"}, PresetWindow("1h", time.Now())
	l := NewLoader(dir)
	l.Fetch(a, w)()
	l.Fetch(b, w)()

	l = NewLoader(dir)
	l.SetMemoryOnly([]string{"a"})
	if exists(l.path(a, w)) || !exists(l.path(b, w)) {
		t.Fatalf("left %v", names(t, dir))
	}
	l.Fetch(a, w)()
	if _, ok := l.Cached(a, w); !ok {
		t.Error("its results stay in memory")
	}
	if exists(l.path(a, w)) {
		t.Error("written to disk")
	}
	// an entry another termetry wrote isn't read
	NewLoader(dir).Fetch(a, w)()
	l2 := NewLoader(dir)
	l2.SetMemoryOnly([]string{"a"})
	NewLoader(dir).Fetch(a, w)()
	if _, ok := l2.Cached(a, w); ok {
		t.Error("read from disk")
	}

	// a fetch that started while opted out stays off disk after a switch
	f := l2.Fetch(a, w)
	l2.SetMemoryOnly([]string{"b"})
	os.Remove(l2.path(a, w))
	f()
	if exists(l2.path(a, w)) {
		t.Error("a fetch started while opted out reached disk")
	}
	// and one that started before the opt-out doesn't reach it either
	l3 := NewLoader(dir)
	f = l3.Fetch(b, w)
	l3.SetMemoryOnly([]string{"b"})
	f()
	if exists(l3.path(b, w)) {
		t.Error("a fetch finished after the opt-out reached disk")
	}
}

// TestCacheUsageAndClear: entries (old names too) are counted and cleared;
// other files are left alone.
func TestCacheUsageAndClear(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	if n, size, err := CacheUsage(filepath.Join(dir, "missing")); n != 0 || size != 0 || err != nil {
		t.Errorf("missing folder: %d %d %v", n, size, err)
	}
	put(t, dir, entry("a"), 10, now)
	put(t, dir, strings.Repeat("b", 24)+".json", 5, now)
	put(t, dir, entry("c")+".tmp", 100, now)
	put(t, dir, "notes.txt", 100, now)
	if n, size, err := CacheUsage(dir); n != 2 || size != 15 || err != nil {
		t.Errorf("usage: %d %d %v", n, size, err)
	}
	if n, size, err := ClearCache(dir); n != 2 || size != 15 || err != nil {
		t.Errorf("clear: %d %d %v", n, size, err)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != "notes.txt" {
		t.Errorf("left %v", got)
	}
}

// TestCacheChecked (#266): a cache file whose frames break the contract (a
// ragged frame) is ignored, never drawn.
func TestCacheChecked(t *testing.T) {
	dir := t.TempDir()
	src, w := connSource{"a", "1"}, PresetWindow("1h", time.Now())
	l := NewLoader(dir)
	l.Fetch(src, w)()
	bad := []frame.Frame{{Meta: frame.Meta{Type: frame.Series}, Fields: []frame.Field{
		{Name: "time", Type: frame.Time, Values: []any{time.Now(), time.Now()}},
		{Name: "n", Type: frame.Number, Values: []any{1.0}},
	}}}
	b, err := frame.Encode(bad)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.path(src, w), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if fs, ok := NewLoader(dir).Cached(src, w); ok {
		t.Errorf("a ragged cached frame was read: %+v", fs)
	}
}
