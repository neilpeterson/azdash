package data

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

// The disk cache: one file per source and window, bounded in age and total
// size (#225). An entry's last use is its modification time.

// CacheMaxAge is how long an entry may go unused before a prune deletes it.
const CacheMaxAge = 30 * 24 * time.Hour

// CacheMaxBytes is the most the entries may total after a prune.
const CacheMaxBytes int64 = 200 << 20

// PruneEvery is the least time between prunes while termetry stays open.
const PruneEvery = time.Hour

// tmpMaxAge is how old a leftover .tmp file must be to be deleted: younger
// ones may be another termetry's write in progress.
const tmpMaxAge = time.Hour

// Connected is a source that names the connection it reads through (its
// name and settings), so a connection's disk entries can be found and kept
// off disk.
type Connected interface{ ConnectionID() string }

// connectionID is src's connection; a source that doesn't say is its own.
func connectionID(src Source) string {
	if c, ok := src.(Connected); ok {
		return c.ConnectionID()
	}
	return src.ID()
}

func hash(s string, n int) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:n])
}

// connPrefix starts the file name of each of a connection's entries.
func connPrefix(id string) string { return hash(id, 8) + "-" }

var (
	entryName    = regexp.MustCompile(`^[0-9a-f]{16}-[0-9a-f]{24}\.json$`)
	oldEntryName = regexp.MustCompile(`^[0-9a-f]{24}\.json$`) // before #225
	tmpName      = regexp.MustCompile(`^([0-9a-f]{16}-)?[0-9a-f]{24}\.json\.tmp$`)
)

// path is the file holding src's entry for w.
func (l *Loader) path(src Source, w Window) string {
	return filepath.Join(l.Dir, connPrefix(connectionID(src))+hash(key(src, w), 12)+".json")
}

// SetMemoryOnly keeps the connections with these IDs (ConnectionID) off
// disk, in place of those set before: their results stay in memory, and
// the entries already on disk are deleted.
func (l *Loader) SetMemoryOnly(ids []string) {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	l.mu.Lock()
	l.memOnly = set
	l.mu.Unlock()
	if l.Dir == "" || len(ids) == 0 {
		return
	}
	// a write that began before the set changed lands before the delete
	l.disk.Lock()
	defer l.disk.Unlock()
	es, _ := os.ReadDir(l.Dir)
	for _, e := range es {
		for id := range set {
			if strings.HasPrefix(e.Name(), connPrefix(id)) {
				os.Remove(filepath.Join(l.Dir, e.Name()))
			}
		}
	}
}

// onDisk reports whether src's results may be read from and written to disk.
func (l *Loader) onDisk(src Source) bool {
	if l.Dir == "" {
		return false
	}
	id := connectionID(src)
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.memOnly[id]
}

func (l *Loader) writeDisk(src Source, w Window, fs []frame.Frame) {
	if !l.onDisk(src) {
		return
	}
	b, err := frame.Encode(fs)
	if err != nil {
		return
	}
	l.disk.Lock()
	defer l.disk.Unlock()
	if !l.onDisk(src) || os.MkdirAll(l.Dir, 0o700) != nil {
		return
	}
	p := l.path(src, w)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, p)
	}
	if l.pruneDue() {
		go l.Prune()
	}
}

// readDisk returns the cached frames, marking the entry used; a file from
// an older termetry (or a torn write) is ignored.
func (l *Loader) readDisk(src Source, w Window) ([]frame.Frame, bool) {
	if !l.onDisk(src) {
		return nil, false
	}
	p := l.path(src, w)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	fs, err := frame.Decode(b)
	if err != nil || frame.CheckAll(fs) != nil { // a frame that breaks the contract is never drawn (#266)
		return nil, false
	}
	now := l.now()
	os.Chtimes(p, now, now)
	return fs, true
}

// pruneDue reports whether the last prune was over PruneEvery ago.
func (l *Loader) pruneDue() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pruned.IsZero() || l.now().Sub(l.pruned) >= PruneEvery
}

// Prune deletes the disk entries that are too old, then the least recently
// used until the rest fit in CacheMaxBytes. Failures are silent.
func (l *Loader) Prune() {
	if l.Dir == "" {
		return
	}
	now := l.now()
	l.mu.Lock()
	l.pruned = now
	l.mu.Unlock()
	prune(l.Dir, now, CacheMaxBytes)
}

func prune(dir string, now time.Time, maxBytes int64) {
	type entry struct {
		path string
		size int64
		used time.Time
	}
	var keep []entry
	var total int64
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if !e.Type().IsRegular() {
			continue
		}
		p, n := filepath.Join(dir, e.Name()), e.Name()
		if oldEntryName.MatchString(n) {
			os.Remove(p)
			continue
		}
		isTmp := tmpName.MatchString(n)
		if !isTmp && !entryName.MatchString(n) {
			continue // not ours
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		age := now.Sub(fi.ModTime())
		switch {
		case isTmp:
			if age > tmpMaxAge {
				os.Remove(p)
			}
		case age >= CacheMaxAge:
			os.Remove(p)
		default:
			keep = append(keep, entry{p, fi.Size(), fi.ModTime()})
			total += fi.Size()
		}
	}
	sort.Slice(keep, func(i, j int) bool { return keep[i].used.Before(keep[j].used) })
	for _, e := range keep {
		if total <= maxBytes {
			return
		}
		if os.Remove(e.path) == nil {
			total -= e.size
		}
	}
}

// CacheUsage is how many entries the disk cache in dir holds and their
// total size; a folder that doesn't exist holds none.
func CacheUsage(dir string) (entries int, bytes int64, err error) {
	return eachEntry(dir, func(string) error { return nil })
}

// ClearCache deletes every entry of the disk cache in dir, and leftover
// .tmp files, and returns how many entries went and their total size. It
// goes on past a file it can't delete and reports it.
func ClearCache(dir string) (entries int, bytes int64, err error) {
	return eachEntry(dir, func(p string) error {
		if err := os.Remove(p); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil // a running termetry got there first
	})
}

// eachEntry calls fn on each cache file in dir and totals the entries (not
// the .tmp files) fn succeeds on.
func eachEntry(dir string, fn func(path string) error) (entries int, bytes int64, err error) {
	es, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	var errs []error
	for _, e := range es {
		n := e.Name()
		isTmp := tmpName.MatchString(n)
		if !e.Type().IsRegular() || !isTmp && !entryName.MatchString(n) && !oldEntryName.MatchString(n) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue // gone since
		}
		if err := fn(filepath.Join(dir, n)); err != nil {
			errs = append(errs, err)
			continue
		}
		if !isTmp {
			entries++
			bytes += fi.Size()
		}
	}
	return entries, bytes, errors.Join(errs...)
}
