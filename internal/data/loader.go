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

// RefreshEvery is how often the app checks what's due: the shortest
// refresh interval (Presets).
const RefreshEvery = 60 * time.Second

// Timeout bounds a fetch for a pane that has nothing to show yet.
const Timeout = 45 * time.Second

// BackgroundTimeout bounds a refresh while cached data is on screen
// (Log Analytics' own server default), so a slow query still lands in the
// cache.
const BackgroundTimeout = 3 * time.Minute

// FullEvery is the longest a source goes without a full fetch: incremental
// refreshes in between correct only their newest buckets.
const FullEvery = 15 * time.Minute

// PreviousEvery is how often a previous window (data.Previous) refreshes:
// it's history.
const PreviousEvery = 15 * time.Minute

// slack absorbs timer jitter, so a source due every 60s isn't skipped by a
// tick that fires a moment early.
const slack = 2 * time.Second

// Msg carries one fetch's outcome back to the app.
type Msg struct {
	Source string // Source.ID()
	Window Window
	Frames []frame.Frame // nil on error
	Err    error
	Cached bool // served from the cache, a fresh fetch follows
	// Full: the whole window was fetched (not an incremental refresh).
	Full bool
	// Took is how long the fetch ran.
	Took time.Duration
}

// Request is one source the app wants for a window in a round.
type Request struct {
	Src    Source
	Window Window
	// Force fetches now and in full: first load, a range change, a zoom,
	// r, a changed dashboard. A timer round leaves it false, so only due
	// sources are fetched, incrementally where they can be.
	Force bool
}

// Job is a request the loader decided to fetch, and the command that does.
type Job struct {
	Request
	Cmd tea.Cmd
}

// Loader fetches sources, caches results and backs off when throttled.
type Loader struct {
	Dir        string // disk cache folder; "" = memory only
	Timeout    time.Duration
	Background time.Duration
	// Every, when set, replaces the per-range refresh intervals (demo mode).
	Every time.Duration
	Now   func() time.Time

	mu      sync.Mutex
	mem     map[string][]frame.Frame
	backoff map[string]time.Time
	state   map[string]*fetchState
}

// fetchState is what the loader remembers about a source and window.
type fetchState struct {
	started  time.Time     // the last fetch's start
	full     time.Time     // the last full fetch's start
	took     time.Duration // the last fetch's duration
	inFlight bool
}

// NewLoader caches on disk in dir ("" for memory only).
func NewLoader(dir string) *Loader {
	return &Loader{Dir: dir, Timeout: Timeout, Background: BackgroundTimeout, Now: time.Now,
		mem: map[string][]frame.Frame{}, backoff: map[string]time.Time{}, state: map[string]*fetchState{}}
}

func key(src Source, w Window) string { return src.ID() + "\x00" + w.Key }

func (l *Loader) now() time.Time {
	if l.Now == nil {
		return time.Now()
	}
	return l.Now()
}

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

// Interval is how often w refreshes: its range's interval, a previous
// window's PreviousEvery, or Every when set.
func (l *Loader) Interval(w Window) time.Duration {
	if l.Every > 0 {
		return l.Every
	}
	k, prev := Compared(w)
	if prev {
		return PreviousEvery
	}
	for _, p := range Presets {
		if p.Label == k {
			return p.Refresh
		}
	}
	return RefreshEvery
}

// Round decides, for each request, whether to fetch it now, how much of
// its window and with which timeout, and returns a job per fetch it
// starts. Results come back as one Msg per source.
func (l *Loader) Round(reqs []Request) []Job {
	var jobs []Job
	for _, r := range reqs {
		if cmd := l.plan(r); cmd != nil {
			jobs = append(jobs, Job{r, cmd})
		}
	}
	return jobs
}

// Fetch fetches src for w now, in full (a one-request round).
func (l *Loader) Fetch(src Source, w Window) tea.Cmd {
	return l.plan(Request{Src: src, Window: w, Force: true})
}

// plan returns the command for one request, or nil when it isn't due.
func (l *Loader) plan(r Request) tea.Cmd {
	src, w := r.Src, r.Window
	id, k := src.ID(), key(src, w)
	now := l.now()
	l.mu.Lock()
	until := l.backoff[id]
	st := l.state[k]
	if st == nil {
		st = &fetchState{}
		l.state[k] = st
	}
	if !r.Force && (st.inFlight || !l.due(st, w, now)) {
		l.mu.Unlock()
		return nil
	}
	l.mu.Unlock()
	if now.Before(until) {
		return func() tea.Msg {
			return Msg{Source: id, Window: w, Err: &Delayed{Wait: until.Sub(now)}}
		}
	}
	cached, have := l.Cached(src, w)
	from, incremental := time.Time{}, false
	if !r.Force && have && now.Sub(st.full) < FullEvery {
		from, incremental = l.cut(src, cached, w)
	}
	timeout := l.Timeout
	if have {
		timeout = l.Background
	}
	l.mu.Lock()
	st.started, st.inFlight = now, true
	if !incremental {
		st.full = now
	}
	l.mu.Unlock()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		fw := w
		if incremental {
			fw.Start = from
		}
		r, err := src.Fetch(ctx, fw)
		took := l.now().Sub(now)
		l.mu.Lock()
		st.inFlight, st.took = false, took
		l.mu.Unlock()
		if err != nil {
			if d := DelayOf(err); d > 0 {
				l.mu.Lock()
				l.backoff[id] = l.now().Add(d)
				l.mu.Unlock()
			}
			return Msg{Source: id, Window: w, Err: err, Full: !incremental, Took: took}
		}
		if incremental {
			r = Splice(cached, r, from, w.Start)
		}
		l.mu.Lock()
		l.mem[k] = r
		l.mu.Unlock()
		l.writeDisk(k, r)
		return Msg{Source: id, Window: w, Frames: r, Full: !incremental, Took: took}
	}
}

// due reports whether a timer round should refetch: the window's interval
// has passed, and at least 3× the last fetch's duration (a slow query
// waits longer). Zooms never refresh; a source never fetched is due.
func (l *Loader) due(st *fetchState, w Window, now time.Time) bool {
	if !w.Live {
		return false
	}
	if st.started.IsZero() {
		return true
	}
	wait := max(l.Interval(w), 3*st.took)
	return now.Sub(st.started) >= wait-slack
}

// cut is where an incremental refresh of src starts: one grain before the
// cached frames' last bucket. ok is false when src can't be fetched
// incrementally (it says so, or the cache has no time series to splice).
func (l *Loader) cut(src Source, cached []frame.Frame, w Window) (time.Time, bool) {
	inc, ok := src.(Incrementaler)
	if !ok || !inc.Incremental() || w.Grain <= 0 || len(cached) == 0 {
		return time.Time{}, false
	}
	var last time.Time
	for _, f := range cached {
		if !f.IsSeries() {
			return time.Time{}, false
		}
		t, ok := f.Field(frame.Time)
		if !ok {
			return time.Time{}, false
		}
		for i := range t.Values {
			if v, ok := t.Time(i); ok && v.After(last) {
				last = v
			}
		}
	}
	if last.IsZero() {
		return time.Time{}, false
	}
	from := last.Add(-w.Grain)
	if !from.After(w.Start) {
		return time.Time{}, false // nothing to save: fetch it all
	}
	return from, true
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
