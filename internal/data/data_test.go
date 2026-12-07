package data

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/config"
)

func TestPresetWindow(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 17, 42, 0, time.UTC)
	want := map[string]time.Duration{"15m": time.Minute, "1h": time.Minute, "4h": 5 * time.Minute, "1d": 15 * time.Minute, "7d": time.Hour, "30d": 6 * time.Hour}
	for label, g := range want {
		w := PresetWindow(label, now)
		if w.Grain != g || !w.Live || w.Key != label || w.End != now.Truncate(time.Minute) {
			t.Errorf("%s: %+v", label, w)
		}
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

func TestMetricBucketsAndTrims(t *testing.T) {
	now := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	w := PresetWindow("1h", now)
	f := &azure.FakeMetrics{Resp: azure.MetricResponse{Unit: "Count", Series: []azure.MetricSeries{
		{Dim: "2xx", Points: []azure.Point{pt(w.Start, 5), pt(w.Start.Add(10*time.Minute), 7)}},
		{Dim: "None", Points: []azure.Point{pt(w.Start.Add(2*time.Minute), 1)}},
		{Dim: "4XX", Points: []azure.Point{pt(w.Start.Add(time.Minute), 2)}},
	}}}
	src := &MetricSource{Spec: config.MetricSpec{Resource: "/subscriptions/s/resourceGroups/g/providers/P/x/y", Name: "Requests", Aggregation: "avg", Split: "GatewayResponseCodeCategory"}, API: f}
	r, err := src.Fetch(nil, w)
	if err != nil {
		t.Fatal(err)
	}
	s := r.(Series)
	if s.N() != 11 || s.Dims["2xx"][10] != 7 || s.Dims["other"][2] != 1 || s.Dims["4xx"][1] != 2 {
		t.Fatalf("%+v", s)
	}
	if f.Calls[0].Aggregation != "Average" || f.Calls[0].Grain != time.Minute {
		t.Errorf("query %+v", f.Calls[0])
	}
	sl := s.Slice(w.Start.Add(2*time.Minute), w.Start.Add(5*time.Minute))
	if sl.N() != 4 || sl.Dims["other"][0] != 1 {
		t.Errorf("slice %+v", sl)
	}
}

func TestLogSourceCaps(t *testing.T) {
	f := &azure.FakeLogs{Resp: azure.LogResponse{Cols: []azure.Column{{Name: "a", Type: "string"}}, Rows: make([][]any, RowCap)}}
	src := &LogSource{Spec: config.QuerySpec{Resource: "r", KQL: "T | sort by x\n"}, API: f}
	r, _ := src.Fetch(nil, PresetWindow("4h", time.Now()))
	if !r.(Table).Capped || !strings.HasSuffix(f.Calls[0], "| sort by x\n| take 200") {
		t.Errorf("%q", f.Calls[0])
	}
}

func TestLoaderCacheAndBackoff(t *testing.T) {
	dir := t.TempDir()
	f := &azure.FakeMetrics{Resp: azure.MetricResponse{Series: []azure.MetricSeries{{Points: []azure.Point{pt(time.Now().Add(-30*time.Minute), 3)}}}}}
	src := &MetricSource{Spec: config.MetricSpec{Resource: "r", Name: "M"}, API: f}
	w := PresetWindow("1h", time.Now())
	l := NewLoader(dir)
	if _, ok := l.Cached(src, w); ok {
		t.Fatal("cache should start empty")
	}
	m := l.Fetch(src, w)().(Msg)
	if m.Err != nil || m.Result == nil {
		t.Fatal(m.Err)
	}
	// a new loader (next launch) finds it on disk
	r, ok := NewLoader(dir).Cached(src, w)
	if !ok || r.(Series).N() != m.Result.(Series).N() {
		t.Fatal("disk cache miss")
	}
	// throttled: back off without calling Azure
	f.Resp, f.Err = azure.MetricResponse{}, &azure.Error{Kind: azure.KindThrottled, Msg: "refresh delayed", RetryAfter: time.Minute}
	if m := l.Fetch(src, w)().(Msg); m.Err == nil {
		t.Fatal("expected throttle")
	}
	n := f.Count()
	m = l.Fetch(src, w)().(Msg)
	var e *azure.Error
	if f.Count() != n || !errors.As(m.Err, &e) || e.Kind != azure.KindThrottled {
		t.Errorf("backoff did not hold: calls %d→%d, %v", n, f.Count(), m.Err)
	}
}

func TestTableCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	f := &azure.FakeLogs{Resp: azure.LogResponse{Cols: []azure.Column{{Name: "t", Type: "datetime"}, {Name: "d", Type: "long"}}, Rows: [][]any{{"2026-12-05T10:00:00Z", 12.0}, {"2026-12-05T10:01:00Z", nil}}}}
	src := &LogSource{Spec: config.QuerySpec{Resource: "r", KQL: "T"}, API: f}
	w := PresetWindow("4h", time.Now())
	NewLoader(dir).Fetch(src, w)()
	r, ok := NewLoader(dir).Cached(src, w)
	if !ok || len(r.(Table).Rows) != 2 || r.(Table).Rows[1][1] != nil {
		t.Fatalf("%+v", r)
	}
}

func pt(t time.Time, v float64) azure.Point { return azure.Point{Time: t, Value: v} }

// TestValueSplit: a split whose values aren't status classes keeps one
// series per value; "" becomes "none"; Slice keeps the mode.
func TestValueSplit(t *testing.T) {
	now := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	w := PresetWindow("1h", now)
	f := &azure.FakeMetrics{Resp: azure.MetricResponse{Unit: "Count", Series: []azure.MetricSeries{
		{Dim: "Pass", Points: []azure.Point{pt(w.Start, 5)}},
		{Dim: "Fail", Points: []azure.Point{pt(w.Start, 2)}},
		{Dim: "", Points: []azure.Point{pt(w.Start.Add(time.Minute), 1)}},
	}}}
	src := &MetricSource{Spec: config.MetricSpec{Resource: "/subscriptions/s/resourceGroups/g/providers/P/x/y", Name: "availabilityResults/availabilityPercentage", Split: "availabilityResult/name"}, API: f}
	r, _ := src.Fetch(nil, w)
	s := r.(Series)
	if !s.ByValue || s.Dims["Pass"][0] != 5 || s.Dims["Fail"][0] != 2 || s.Dims["none"][1] != 1 || len(s.Dims) != 3 {
		t.Fatalf("%+v", s)
	}
	if !s.Slice(w.Start, w.Start.Add(time.Minute)).ByValue {
		t.Error("Slice keeps ByValue")
	}
	for _, v := range []string{"2xx", "4XX", "0xx", "", "None"} {
		if !statusLike(v) {
			t.Errorf("%q is status-like", v)
		}
	}
	for _, v := range []string{"200", "Pass", "eastus", "2xxx"} {
		if statusLike(v) {
			t.Errorf("%q is a value", v)
		}
	}
}
