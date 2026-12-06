package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/azure"
)

// RefreshEvery is the auto-refresh interval for preset ranges.
const RefreshEvery = 60 * time.Second

// Msg carries one fetch's outcome back to the app.
type Msg struct {
	Source string // Source.ID()
	Window Window
	Result Result // nil on error
	Err    error
	Cached bool // served from the cache, a fresh fetch follows
}

// Loader fetches sources, caches results and backs off when throttled.
type Loader struct {
	Dir     string // disk cache folder; "" = memory only
	Timeout time.Duration

	mu      sync.Mutex
	mem     map[string]Result
	backoff map[string]time.Time
}

// NewLoader caches on disk in dir ("" for memory only).
func NewLoader(dir string) *Loader {
	return &Loader{Dir: dir, Timeout: azure.Timeout, mem: map[string]Result{}, backoff: map[string]time.Time{}}
}

func key(src Source, w Window) string { return src.ID() + "\x00" + w.Key }

// Cached returns the last result for this source and window, from memory or
// disk, however old. The UI draws it at once (marked with its fetch time)
// while a fresh fetch runs.
func (l *Loader) Cached(src Source, w Window) (Result, bool) {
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
			return Msg{Source: id, Window: w, Err: &azure.Error{Kind: azure.KindThrottled, Msg: "refresh delayed", RetryAfter: time.Until(until)}}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), l.Timeout)
		defer cancel()
		r, err := src.Fetch(ctx, w)
		if err != nil {
			err = azure.Explain(err, "")
			var e *azure.Error
			if errors.As(err, &e) && e.Kind == azure.KindThrottled {
				l.mu.Lock()
				l.backoff[id] = time.Now().Add(e.RetryAfter)
				l.mu.Unlock()
			}
			return Msg{Source: id, Window: w, Err: err}
		}
		k := key(src, w)
		l.mu.Lock()
		l.mem[k] = r
		l.mu.Unlock()
		l.writeDisk(k, r)
		return Msg{Source: id, Window: w, Result: r}
	}
}

// ---------- disk ----------

type diskEntry struct {
	Kind   string  `json:"kind"`
	Series *Series `json:"series,omitempty"`
	Table  *Table  `json:"table,omitempty"`
}

func (l *Loader) path(k string) string {
	h := sha256.Sum256([]byte(k))
	return filepath.Join(l.Dir, hex.EncodeToString(h[:12])+".json")
}

func (l *Loader) writeDisk(k string, r Result) {
	if l.Dir == "" {
		return
	}
	var e diskEntry
	switch v := r.(type) {
	case Series:
		e = diskEntry{Kind: "series", Series: &v}
	case Table:
		e = diskEntry{Kind: "table", Table: &v}
	default:
		return
	}
	b, err := json.Marshal(e)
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

func (l *Loader) readDisk(k string) (Result, bool) {
	if l.Dir == "" {
		return nil, false
	}
	b, err := os.ReadFile(l.path(k))
	if err != nil {
		return nil, false
	}
	var e diskEntry
	if json.Unmarshal(b, &e) != nil {
		return nil, false
	}
	switch {
	case e.Kind == "series" && e.Series != nil:
		return *e.Series, true
	case e.Kind == "table" && e.Table != nil:
		return *e.Table, true
	}
	return nil, false
}
