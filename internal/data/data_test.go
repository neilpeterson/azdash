package data

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

func TestPresetWindow(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 17, 42, 0, time.UTC)
	want := map[string]time.Duration{"15m": time.Minute, "1h": time.Minute, "4h": 5 * time.Minute, "1d": 15 * time.Minute, "7d": time.Hour, "30d": 6 * time.Hour}
	for label, g := range want {
		w := PresetWindow(label, now)
		if w.Grain != g || !w.Live || w.Key != label || w.End != now.Truncate(time.Minute) {
			t.Errorf("%s: %+v", label, w)
		}
		// the start is the grain boundary at or before end - span (#112)
		span := Presets[PresetIndex(label)].Span
		if !w.Start.Equal(w.Start.Truncate(g)) || w.Start.After(w.End.Add(-span)) || w.End.Add(-span).Sub(w.Start) >= g {
			t.Errorf("%s start %v, end %v", label, w.Start, w.End)
		}
		if p := Previous(w); !p.End.Equal(w.Start) || !p.Start.Equal(p.Start.Truncate(g)) {
			t.Errorf("%s previous %v – %v", label, p.Start, p.End)
		}
	}
	if w := PresetWindow("4h", now); w.Start != time.Date(2026, 12, 5, 6, 15, 0, 0, time.UTC) {
		t.Errorf("4h start %v, want 06:15 (the 5m boundary before 06:17)", w.Start)
	}
}

func TestPresetIndexDefault(t *testing.T) {
	if Presets[PresetIndex("")].Label != DefaultRange || Presets[PresetIndex("2h")].Label != "4h" {
		t.Error("unknown or empty ranges fall back to 4h")
	}
	if Presets[0].Label != "15m" || Presets[0].Span != 15*time.Minute {
		t.Errorf("15m is the first preset: %+v", Presets[0])
	}
}

func TestZoomWindow(t *testing.T) {
	s := time.Date(2026, 12, 5, 10, 3, 20, 0, time.UTC)
	w := ZoomWindow(s, s.Add(2*time.Hour))
	if w.Grain != time.Minute || w.Live {
		t.Errorf("2h zoom: %+v", w)
	}
	w = ZoomWindow(s, s.Add(3*24*time.Hour))
	if w.Grain != 30*time.Minute || w.Start.Minute()%30 != 0 {
		t.Errorf("3d zoom: %+v", w)
	}
	if n := w.End.Sub(w.Start) / w.Grain; n > MaxPoints+1 {
		t.Errorf("too many points: %d", n)
	}
}

// fakeSource returns frames (or an error) and counts fetches.
type fakeSource struct {
	frames []frame.Frame
	err    error
	calls  int
}

func (f *fakeSource) ID() string { return "fake" }
func (f *fakeSource) Fetch(context.Context, Window) ([]frame.Frame, error) {
	f.calls++
	return f.frames, f.err
}

// throttled is a source error asking for a wait, as a connection's 429 does.
type throttled struct{}

func (throttled) Error() string        { return "429" }
func (throttled) Delay() time.Duration { return time.Minute }

func TestLoaderCacheAndBackoff(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	src := &fakeSource{frames: []frame.Frame{{
		Fields: []frame.Field{
			{Name: "time", Type: frame.Time, Values: []any{at, at.Add(time.Minute)}},
			{Name: "d", Type: frame.Number, Values: []any{12.0, nil}, Labels: map[string]string{"code": "2xx"}, Config: frame.FieldConfig{Unit: "Count"}},
		},
		Meta: frame.Meta{Type: frame.Series, Fetched: at, Grain: time.Minute, Capped: 200},
	}}}
	w := PresetWindow("1h", time.Now())
	l := NewLoader(dir)
	if _, ok := l.Cached(src, w); ok {
		t.Fatal("cache should start empty")
	}
	m := l.Fetch(src, w)().(Msg)
	if m.Err != nil || m.Frames == nil {
		t.Fatal(m.Err)
	}
	// a new loader (next launch) finds it on disk, typed as it was
	fs, ok := NewLoader(dir).Cached(src, w)
	if !ok || !reflect.DeepEqual(fs[0].Fields, src.frames[0].Fields) || fs[0].Meta.Grain != time.Minute || fs[0].Meta.Capped != 200 {
		t.Fatalf("disk cache: %+v", fs)
	}
	// throttled: back off without calling the source
	src.frames, src.err = nil, throttled{}
	if m := l.Fetch(src, w)().(Msg); m.Err == nil {
		t.Fatal("expected throttle")
	}
	n := src.calls
	m = l.Fetch(src, w)().(Msg)
	if src.calls != n || DelayOf(m.Err) <= 0 || m.Err.Error() != "refresh delayed" {
		t.Errorf("backoff did not hold: calls %d→%d, %v", n, src.calls, m.Err)
	}
}

// TestOldCacheIgnored: a cache file from before frames reads as a miss.
func TestOldCacheIgnored(t *testing.T) {
	dir := t.TempDir()
	src := &fakeSource{}
	w := PresetWindow("4h", time.Now())
	l := NewLoader(dir)
	old := `{"kind":"series","series":{"Start":"2026-12-05T10:00:00Z","Grain":60000000000,"Dims":{"total":[1,2]}}}`
	if err := os.WriteFile(l.path(src, w), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if fs, ok := l.Cached(src, w); ok {
		t.Fatalf("old cache was read: %+v", fs)
	}
}
