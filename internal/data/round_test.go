package data

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

var t0 = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func ts(base time.Time, g time.Duration, n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = base.Add(time.Duration(i) * g)
	}
	return out
}

func series(times []any, fields ...frame.Field) frame.Frame {
	return frame.Frame{Name: "m", Meta: frame.Meta{Type: frame.Series, Grain: time.Minute},
		Fields: append([]frame.Field{{Name: "time", Type: frame.Time, Values: times}}, fields...)}
}

func num(name, split string, vals ...any) frame.Field {
	f := frame.Field{Name: name, Type: frame.Number, Values: vals}
	if split != "" {
		f.Labels = map[string]string{"code": split}
	}
	return f
}

// TestSplice: rows from the cut are replaced, rows before the start are
// trimmed, a new series is added and one left empty is dropped.
func TestSplice(t *testing.T) {
	cached := []frame.Frame{series(ts(t0, time.Minute, 5),
		num("r", "2xx", 1.0, 2.0, 3.0, 4.0, 5.0),
		num("r", "5xx", 9.0, nil, nil, nil, nil))}
	cached[0].Meta.Capped = 100
	cut := t0.Add(3 * time.Minute)   // one grain before the last bucket (10:04)
	start := t0.Add(1 * time.Minute) // the window moved on a minute
	fresh := []frame.Frame{series(ts(cut, time.Minute, 3),
		num("r", "2xx", 40.0, 50.0, 60.0),
		num("r", "4xx", 7.0, 8.0, nil))}
	fresh[0].Meta.Fetched = t0.Add(time.Hour)

	got := Splice(cached, fresh, cut, start)
	if len(got) != 1 {
		t.Fatalf("%d frames", len(got))
	}
	f := got[0]
	want := map[string][]any{
		"time": ts(start, time.Minute, 5),
		"2xx":  {2.0, 3.0, 40.0, 50.0, 60.0},
		"4xx":  {nil, nil, 7.0, 8.0, nil},
	}
	if len(f.Fields) != 3 { // the 5xx series had nothing left after 10:01
		t.Fatalf("fields %+v", f.Fields)
	}
	for _, fl := range f.Fields {
		k := fl.Name
		if fl.Labels != nil {
			k = fl.Labels["code"]
		}
		if !reflect.DeepEqual(fl.Values, want[k]) {
			t.Errorf("%s: %v, want %v", k, fl.Values, want[k])
		}
	}
	if !f.Meta.Fetched.Equal(t0.Add(time.Hour)) || f.Meta.Capped != 100 {
		t.Errorf("meta %+v", f.Meta)
	}
}

// TestSpliceLong: a long frame keeps its columns, and rows before the cut
// in the fresh answer are ignored.
func TestSpliceLong(t *testing.T) {
	long := func(times []any, codes []any, n []any) frame.Frame {
		return frame.Frame{Name: "", Meta: frame.Meta{Type: frame.SeriesLong}, Fields: []frame.Field{
			{Name: "TimeGenerated", Type: frame.Time, Values: times},
			{Name: "code", Type: frame.String, Values: codes},
			{Name: "count_", Type: frame.Number, Values: n}}}
	}
	at := func(m int) any { return t0.Add(time.Duration(m) * time.Minute) }
	cached := []frame.Frame{long([]any{at(0), at(0), at(1), at(2)}, []any{"200", "500", "200", "200"}, []any{1.0, 2.0, 3.0, 4.0})}
	fresh := []frame.Frame{long([]any{at(0), at(1), at(2), at(3)}, []any{"200", "200", "500", "200"}, []any{99.0, 30.0, 5.0, 6.0})}
	got := Splice(cached, fresh, t0.Add(time.Minute), t0)
	want := long([]any{at(0), at(0), at(1), at(2), at(3)}, []any{"200", "500", "200", "500", "200"}, []any{1.0, 2.0, 30.0, 5.0, 6.0})
	if len(got) != 1 || !reflect.DeepEqual(got[0].Fields, want.Fields) {
		t.Errorf("got %+v", got)
	}
}

// incSource is a source that can be fetched incrementally and records
// the windows it was asked for.
type incSource struct {
	inc     bool
	windows []Window
	err     error
	delay   time.Duration // how long each fetch takes on the loader's clock
	clock   *time.Time
}

func (s *incSource) ID() string        { return "inc" }
func (s *incSource) Incremental() bool { return s.inc }
func (s *incSource) Fetch(ctx context.Context, w Window) ([]frame.Frame, error) {
	s.windows = append(s.windows, w)
	if s.clock != nil {
		*s.clock = s.clock.Add(s.delay)
	}
	if s.err != nil {
		return nil, s.err
	}
	n := int((w.End.Sub(w.Start) + w.Grain - 1) / w.Grain)
	vals := make([]any, n)
	for i := range vals {
		vals[i] = 1.0
	}
	return []frame.Frame{series(ts(w.Start, w.Grain, n), num("r", "", vals...))}, nil
}

func newClockLoader() (*Loader, *time.Time) {
	now := t0
	l := NewLoader("")
	l.Now = func() time.Time { return now }
	return l, &now
}

func run(l *Loader, reqs ...Request) []Msg {
	var out []Msg
	for _, j := range l.Round(reqs) {
		out = append(out, j.Cmd().(Msg))
	}
	return out
}

// TestRoundIncremental: a timer round fetches only from one grain before
// the cached last bucket, splices, and goes back to full fetches every
// FullEvery; a forced round and a source that can't are always full.
func TestRoundIncremental(t *testing.T) {
	l, now := newClockLoader()
	src := &incSource{inc: true}
	w := PresetWindow("1h", *now)
	if ms := run(l, Request{Src: src, Window: w, Force: true}); len(ms) != 1 || !ms[0].Full {
		t.Fatalf("first load %+v", ms)
	}
	*now = now.Add(time.Minute)
	w = PresetWindow("1h", *now)
	ms := run(l, Request{Src: src, Window: w})
	last := src.windows[len(src.windows)-1]
	if len(ms) != 1 || ms[0].Full || !last.Start.Equal(t0.Add(-2*time.Minute)) || !last.End.Equal(w.End) {
		t.Fatalf("incremental window %v – %v, msgs %+v", last.Start, last.End, ms)
	}
	if f := ms[0].Frames[0]; f.Len() != 60 || !ms[0].Window.Start.Equal(w.Start) {
		t.Errorf("spliced %d rows, window %v", f.Len(), ms[0].Window.Start)
	}
	// forced: full
	if ms := run(l, Request{Src: src, Window: w, Force: true}); !ms[0].Full {
		t.Error("forced round was incremental")
	}
	// FullEvery after the last full fetch: full again
	*now = now.Add(FullEvery)
	if ms := run(l, Request{Src: src, Window: PresetWindow("1h", *now)}); len(ms) != 1 || !ms[0].Full {
		t.Errorf("after FullEvery: %+v", ms)
	}
	// a source that can't: always full
	off := &incSource{}
	run(l, Request{Src: off, Window: w, Force: true})
	*now = now.Add(time.Minute)
	if ms := run(l, Request{Src: off, Window: PresetWindow("1h", *now)}); len(ms) != 1 || !ms[0].Full {
		t.Errorf("non-incremental source: %+v", ms)
	}
}

// TestRoundDue: each range refreshes at its interval, a slow source waits
// 3× its last duration, a previous window every 15 minutes, zooms never.
func TestRoundDue(t *testing.T) {
	l, now := newClockLoader()
	for _, c := range []struct {
		w     func() Window
		every time.Duration
	}{
		{func() Window { return PresetWindow("4h", *now) }, time.Minute},
		{func() Window { return PresetWindow("1d", *now) }, 2 * time.Minute},
		{func() Window { return PresetWindow("7d", *now) }, 5 * time.Minute},
		{func() Window { return PresetWindow("30d", *now) }, 15 * time.Minute},
		{func() Window { return Previous(PresetWindow("4h", *now)) }, 15 * time.Minute},
	} {
		src := &incSource{}
		run(l, Request{Src: src, Window: c.w(), Force: true})
		start := *now
		*now = start.Add(c.every - time.Minute/2)
		if ms := run(l, Request{Src: src, Window: c.w()}); len(ms) != 0 {
			t.Errorf("%s fetched after %v", c.w().Key, now.Sub(start))
		}
		*now = start.Add(c.every)
		if ms := run(l, Request{Src: src, Window: c.w()}); len(ms) != 1 {
			t.Errorf("%s not fetched after %v", c.w().Key, c.every)
		}
	}
	// slow: a 40s fetch waits 2 minutes, not 1
	slow := &incSource{delay: 40 * time.Second, clock: now}
	run(l, Request{Src: slow, Window: PresetWindow("4h", *now), Force: true})
	start := now.Add(-40 * time.Second)
	*now = start.Add(90 * time.Second)
	if ms := run(l, Request{Src: slow, Window: PresetWindow("4h", *now)}); len(ms) != 0 {
		t.Error("slow source refreshed before 3× its duration")
	}
	*now = start.Add(2 * time.Minute)
	if ms := run(l, Request{Src: slow, Window: PresetWindow("4h", *now)}); len(ms) != 1 || ms[0].Took != 40*time.Second {
		t.Errorf("slow source after 2m: %+v", ms)
	}
	// zooms never refresh on the timer
	z := ZoomWindow(t0, t0.Add(time.Hour))
	src := &incSource{}
	run(l, Request{Src: src, Window: z, Force: true})
	*now = now.Add(time.Hour)
	if ms := run(l, Request{Src: src, Window: z}); len(ms) != 0 {
		t.Error("zoom refreshed")
	}
	// demo: one interval for everything
	l.Every = 5 * time.Second
	if got := l.Interval(PresetWindow("30d", *now)); got != 5*time.Second {
		t.Errorf("Every: %v", got)
	}
}

// deadlineSource reports how long its context gives it.
type deadlineSource struct{ left time.Duration }

func (s *deadlineSource) ID() string { return "deadline" }
func (s *deadlineSource) Fetch(ctx context.Context, w Window) ([]frame.Frame, error) {
	d, _ := ctx.Deadline()
	s.left = time.Until(d)
	return []frame.Frame{series(ts(w.Start, w.Grain, 1), num("r", "", 1.0))}, nil
}

// TestTimeouts: a first load has Timeout; a refresh of cached data has
// BackgroundTimeout.
func TestTimeouts(t *testing.T) {
	l := NewLoader("")
	src := &deadlineSource{}
	w := PresetWindow("4h", time.Now())
	l.Fetch(src, w)()
	if src.left > Timeout || src.left < Timeout-5*time.Second {
		t.Errorf("first load deadline %v, want %v", src.left, Timeout)
	}
	l.Fetch(src, w)()
	if src.left > BackgroundTimeout || src.left < BackgroundTimeout-5*time.Second {
		t.Errorf("background deadline %v, want %v", src.left, BackgroundTimeout)
	}
}

// batchSource is a source that batches under key; every FetchMany call is
// recorded on the shared log.
type batchSource struct {
	id, key string
	log     *[][]string
}

func (s batchSource) ID() string       { return s.id }
func (s batchSource) BatchKey() string { return s.key }
func (s batchSource) Fetch(ctx context.Context, w Window) ([]frame.Frame, error) {
	*s.log = append(*s.log, []string{s.id})
	return []frame.Frame{series(ts(w.Start, w.Grain, 1), num(s.id, "", 1.0))}, nil
}
func (s batchSource) FetchMany(ctx context.Context, srcs []Source, w Window) []Result {
	var ids []string
	var out []Result
	for _, x := range srcs {
		ids = append(ids, x.ID())
		out = append(out, Result{Frames: []frame.Frame{series(ts(w.Start, w.Grain, 1), num(x.ID(), "", 1.0))}})
	}
	*s.log = append(*s.log, ids)
	return out
}

// TestRoundBatches: due sources with the same batch key and fetch window
// share one FetchMany; a lone one, an empty key or another window is
// fetched alone; each source still gets its own message.
func TestRoundBatches(t *testing.T) {
	l, now := newClockLoader()
	var log [][]string
	src := func(id, key string) batchSource { return batchSource{id, key, &log} }
	w := PresetWindow("1h", *now)
	reqs := []Request{
		{Src: src("a", "azure"), Window: w, Force: true},
		{Src: src("b", "azure"), Window: w, Force: true},
		{Src: src("c", "other"), Window: w, Force: true},
		{Src: src("d", ""), Window: w, Force: true},
		{Src: src("e", "azure"), Window: Previous(w), Force: true},
	}
	ms := run(l, reqs...)
	if len(ms) != 5 {
		t.Fatalf("%d messages", len(ms))
	}
	for i, m := range ms {
		if m.Source != reqs[i].Src.ID() || m.Err != nil || m.Frames[0].Fields[1].Name != m.Source {
			t.Errorf("message %d: %+v", i, m)
		}
	}
	want := [][]string{{"a", "b"}, {"c"}, {"d"}, {"e"}}
	got := map[string]bool{}
	for _, c := range log {
		got[strings.Join(c, ",")] = true
	}
	for _, c := range want {
		if !got[strings.Join(c, ",")] {
			t.Errorf("calls %v, want %v", log, want)
			break
		}
	}
	if len(log) != len(want) {
		t.Errorf("calls %v, want %v", log, want)
	}
}

// shortBatch returns the wrong number of results.
type shortBatch struct{ batchSource }

func (s shortBatch) FetchMany(context.Context, []Source, Window) []Result { return nil }

func TestRoundBatchMismatch(t *testing.T) {
	l, now := newClockLoader()
	var log [][]string
	w := PresetWindow("1h", *now)
	ms := run(l, Request{Src: shortBatch{batchSource{"a", "k", &log}}, Window: w, Force: true}, Request{Src: shortBatch{batchSource{"b", "k", &log}}, Window: w, Force: true})
	for _, m := range ms {
		if m.Err == nil || !strings.Contains(m.Err.Error(), "returned 0 results for 2 queries") {
			t.Errorf("%s: %v", m.Source, m.Err)
		}
	}
}

// slowSource waits out its context and returns the driver's raw error.
type slowSource struct{}

func (slowSource) ID() string { return "slow" }
func (slowSource) Fetch(ctx context.Context, w Window) ([]frame.Frame, error) {
	<-ctx.Done()
	return nil, fmt.Errorf("mssql: %w", ctx.Err())
}

// TestTimedOutMessage: a fetch its own limit ended reads "timed out after
// 45s", not "context deadline exceeded", and still is a deadline error.
func TestTimedOutMessage(t *testing.T) {
	l := NewLoader("")
	l.Timeout = 20 * time.Millisecond
	msg := l.Fetch(slowSource{}, PresetWindow("4h", time.Now()))().(Msg)
	if msg.Err == nil || msg.Err.Error() != "timed out after 20ms" || !errors.Is(msg.Err, context.DeadlineExceeded) {
		t.Errorf("err %v", msg.Err)
	}
}
