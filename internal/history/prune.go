package history

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// The history's fixed limits (#203).
const (
	maxVersions = 200                 // versions kept per dashboard
	keepMissing = 30 * 24 * time.Hour // how long a missing file's history is kept
)

// prune drops the versions before the newest n, except the current one and
// any on the redo list, and returns the IDs it dropped.
func (ix *index) prune(n int) []int {
	var dropped []int
	var kept []Version
	for i, v := range ix.Versions {
		if i >= len(ix.Versions)-n || v.ID == ix.Cur || slices.Contains(ix.Redo, v.ID) {
			kept = append(kept, v)
		} else {
			dropped = append(dropped, v.ID)
		}
	}
	ix.Versions = kept
	return dropped
}

// RemoveMissing deletes the history of every dashboard whose file has been
// gone for 30 days. A file first seen to be gone is noted in its index, and
// one that's back is cleared. It may be slow (a file on a network drive),
// so run it in the background; failures are silent and left for next time.
func (s *Store) RemoveMissing(now time.Time) {
	if s.mem != nil {
		return
	}
	es, _ := os.ReadDir(s.Dir)
	for _, e := range es {
		if e.IsDir() {
			s.checkMissing(filepath.Join(s.Dir, e.Name()), now)
		}
	}
}

// checkMissing is RemoveMissing for one history folder.
func (s *Store) checkMissing(dir string, now time.Time) {
	s.mu.Lock()
	ix := s.readIndex(dir)
	s.mu.Unlock()
	if ix == nil {
		return
	}
	// Looked up without the lock, as it can be slow and undo waits for the
	// lock on the UI's goroutine.
	gone, known := missing(ix.Path)
	noted := !ix.MissingSince.IsZero()
	expired := noted && now.Sub(ix.MissingSince) >= keepMissing
	if !known || gone == noted && !(gone && expired) {
		return
	}

	// There's something to change. Read both again: a save, or the file
	// coming back, may have happened meanwhile.
	s.mu.Lock()
	defer s.mu.Unlock()
	if ix = s.readIndex(dir); ix == nil {
		return
	}
	if gone, known = missing(ix.Path); !known {
		return
	}
	switch {
	case !gone:
		ix.MissingSince = time.Time{}
	case ix.MissingSince.IsZero():
		ix.MissingSince = now
	case now.Sub(ix.MissingSince) >= keepMissing:
		os.RemoveAll(dir)
		return
	default:
		return
	}
	s.store(ix.Path, ix)
}

// readIndex reads a history folder's index. It's nil when it can't be read
// or isn't the index of the dashboard this folder is for, so a folder that
// isn't understood is never deleted.
func (s *Store) readIndex(dir string) *index {
	b, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return nil
	}
	var ix index
	if json.Unmarshal(b, &ix) != nil || !filepath.IsAbs(ix.Path) || s.folder(ix.Path) != dir {
		return nil
	}
	return &ix
}

// missing reports whether the file at path doesn't exist; known is false
// when that can't be told (no permission, say).
func missing(path string) (gone, known bool) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, true
	}
	return false, err == nil
}
