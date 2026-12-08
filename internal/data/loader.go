package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/frame"
)

// RefreshEvery is the auto-refresh interval for preset ranges.
const RefreshEvery = 60 * time.Second

// Timeout bounds each fetch.
const Timeout = 45 * time.Second

// Msg carries one fetch's outcome back to the app.
type Msg struct {
	Source string // Source.ID()
	Window Window
	Frames []frame.Frame // nil on error
	Err    error
	Cached bool // served from the cache, a fresh fetch follows
}

// Loader fetches sources, caches results and backs off when throttled.
type Loader struct {
	Dir     string // disk cache folder; "" = memory only
	Timeout time.Duration

	mu      sync.Mutex
	mem     map[string][]frame.Frame
	backoff map[string]time.Time
}

// NewLoader caches on disk in dir ("" for memory only).
func NewLoader(dir string) *Loader {
	return &Loader{Dir: dir, Timeout: Timeout, mem: map[string][]frame.Frame{}, backoff: map[string]time.Time{}}
}

func key(src Source, w Window) string { return src.ID() + "\x00" + w.Key }

// Cached returns the last result for this source and window, from memory or
// disk, however old. The UI draws it at once (marked with its fetch time)
// while a fresh fetch runs.
func (l *Loader) Cached(src Source, w Window) ([]frame.Frame, bool) {
	k := key(src, w)
	l.mu.Lock()
	r, ok := l.mem[k]
	l.mu.Unlock()
	if ok {
		return r, true
	}
	if r, ok = l.readDisk(k); ok {
		l.mu.Lock()
		l.mem[k] = r
		l.mu.Unlock()
	}
	return r, ok
}

// Fetch returns a command that fetches src for w. While a throttled source is
// backing off it returns a command reporting the delay instead.
func (l *Loader) Fetch(src Source, w Window) tea.Cmd {
	id := src.ID()
	l.mu.Lock()
	until := l.backoff[id]
	l.mu.Unlock()
	if time.Now().Before(until) {
		return func() tea.Msg {
			return Msg{Source: id, Window: w, Err: &Delayed{Wait: time.Until(until)}}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), l.Timeout)
		defer cancel()
		r, err := src.Fetch(ctx, w)
		if err != nil {
			if d := DelayOf(err); d > 0 {
				l.mu.Lock()
				l.backoff[id] = time.Now().Add(d)
				l.mu.Unlock()
			}
			return Msg{Source: id, Window: w, Err: err}
		}
		k := key(src, w)
		l.mu.Lock()
		l.mem[k] = r
		l.mu.Unlock()
		l.writeDisk(k, r)
		return Msg{Source: id, Window: w, Frames: r}
	}
}

// ---------- disk ----------

func (l *Loader) path(k string) string {
	h := sha256.Sum256([]byte(k))
	return filepath.Join(l.Dir, hex.EncodeToString(h[:12])+".json")
}

func (l *Loader) writeDisk(k string, fs []frame.Frame) {
	if l.Dir == "" {
		return
	}
	b, err := frame.Encode(fs)
	if err != nil {
		return
	}
	if os.MkdirAll(l.Dir, 0o700) != nil {
		return
	}
	tmp := l.path(k) + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, l.path(k))
	}
}

// readDisk returns the cached frames; a file from an older termetry (or a
// torn write) is ignored.
func (l *Loader) readDisk(k string) ([]frame.Frame, bool) {
	if l.Dir == "" {
		return nil, false
	}
	b, err := os.ReadFile(l.path(k))
	if err != nil {
		return nil, false
	}
	fs, err := frame.Decode(b)
	return fs, err == nil
}
