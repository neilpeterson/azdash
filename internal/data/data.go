// Package data turns dashboard sources and a time window into results: it
// picks grains, fetches concurrently as Bubble Tea commands, and caches in
// memory and on disk (stale-while-revalidate). It knows nothing about drawing.
package data

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/config"
)

// Window is the time span every pane shows.
type Window struct {
	Start, End time.Time
	Grain      time.Duration // charts; tables ignore it
	Key        string        // cache key: preset label or zoom id
	Live       bool          // preset ranges refresh; zooms don't
}

// Label is the preset label, or "zoom".
func (w Window) Label() string {
	if w.Live {
		return w.Key
	}
	return "zoom"
}

// Presets are the range labels in order, with their spans and fixed grains
// (matching the Azure portal, so values don't change with window width).
var Presets = []struct {
	Label string
	Span  time.Duration
	Grain time.Duration
}{
	{"15m", 15 * time.Minute, time.Minute},
	{"1h", time.Hour, time.Minute},
	{"4h", 4 * time.Hour, 5 * time.Minute},
	{"1d", 24 * time.Hour, 15 * time.Minute},
	{"7d", 7 * 24 * time.Hour, time.Hour},
	{"30d", 30 * 24 * time.Hour, 6 * time.Hour},
}

// PresetIndex returns the index of a range label (4h when unknown).
func PresetIndex(label string) int {
	for i, p := range Presets {
		if p.Label == label {
			return i
		}
	}
	return PresetIndex(DefaultRange)
}

// DefaultRange is used when a dashboard sets none (or an unknown one).
const DefaultRange = "4h"

// PresetWindow ends now, truncated to the minute.
func PresetWindow(label string, now time.Time) Window {
	p := Presets[PresetIndex(label)]
	end := now.Truncate(time.Minute)
	return Window{Start: end.Add(-p.Span), End: end, Grain: p.Grain, Key: p.Label, Live: true}
}

// ZoomGrains are the grains a zoomed window can use, finest first.
var ZoomGrains = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// MaxPoints bounds a zoomed window's points.
const MaxPoints = 240

// ZoomWindow uses the finest grain with at most MaxPoints points and starts
// at a grain boundary.
func ZoomWindow(start, end time.Time) Window {
	g := ZoomGrains[len(ZoomGrains)-1]
	for _, c := range ZoomGrains {
		if end.Sub(start)/c <= MaxPoints {
			g = c
			break
		}
	}
	start = start.Truncate(g)
	if !end.After(start) {
		end = start.Add(g)
	}
	return Window{Start: start, End: end, Grain: g, Key: fmt.Sprintf("zoom:%d-%d", start.Unix(), end.Unix())}
}

// ---------- results ----------

// Result is a Series or a Table.
type Result interface{ fetchedAt() time.Time }

// Series is a chart's data: one value slice per key ("total", or a status
// class when split), all the same length, starting at Start.
type Series struct {
	Start   time.Time
	Grain   time.Duration
	Dims    map[string][]float64
	Unit    string // as Azure reports it
	Fetched time.Time
	// ByValue: a split whose values aren't status classes, keyed by the
	// dimension's own values ("" becomes "none"); false keys by status class.
	ByValue bool `json:",omitempty"`
}

func (s Series) fetchedAt() time.Time { return s.Fetched }

// N is the number of points.
func (s Series) N() int {
	for _, v := range s.Dims {
		return len(v)
	}
	return 0
}

// Slice cuts a series to [start, end] for an instant zoom preview.
func (s Series) Slice(start, end time.Time) Series {
	n := s.N()
	if n == 0 || s.Grain <= 0 {
		return s
	}
	i0 := max(0, min(n-1, int(math.Floor(float64(start.Sub(s.Start))/float64(s.Grain)))))
	i1 := max(i0+1, min(n-1, int(math.Ceil(float64(end.Sub(s.Start))/float64(s.Grain)))))
	i1 = min(i1, n-1)
	out := Series{Start: s.Start.Add(time.Duration(i0) * s.Grain), Grain: s.Grain, Unit: s.Unit, Dims: map[string][]float64{}, ByValue: s.ByValue}
	for k, v := range s.Dims {
		out.Dims[k] = append([]float64(nil), v[i0:i1+1]...)
	}
	return out
}

// Column is a table column.
type Column struct{ Name, Type string }

// Table is a log query's rows.
type Table struct {
	Cols    []Column
	Rows    [][]any
	Capped  bool // the row cap was hit
	Fetched time.Time
}

func (t Table) fetchedAt() time.Time { return t.Fetched }

// Fetched returns when a result was fetched.
func Fetched(r Result) time.Time {
	if r == nil {
		return time.Time{}
	}
	return r.fetchedAt()
}

// ---------- sources ----------

// Source is one pane's data.
type Source interface {
	ID() string // stable, for the cache
	Fetch(ctx context.Context, w Window) (Result, error)
}

// MetricSource reads a platform metric.
type MetricSource struct {
	Spec config.MetricSpec
	API  azure.MetricsAPI
}

func (m *MetricSource) ID() string {
	return strings.Join([]string{"metric", strings.ToLower(m.Spec.Resource), m.Spec.Name, m.Spec.Agg(), m.Spec.Split}, "|")
}

// StatusKey keys a split value by status class, so 2xx/4xx/5xx keep their
// colors; anything else is "other".
func StatusKey(v string) string {
	switch v = strings.ToLower(v); v {
	case "1xx", "2xx", "3xx", "4xx", "5xx":
		return v
	}
	return "other"
}

// statusLike reports whether a split value reads as a status class (2xx,
// 4XX, 0xx) or carries no value; a split is a status split only when every
// value does.
func statusLike(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" || v == "none" {
		return true
	}
	return len(v) == 3 && v[0] >= '0' && v[0] <= '9' && v[1:] == "xx"
}

func (m *MetricSource) Fetch(ctx context.Context, w Window) (Result, error) {
	resp, err := m.API.List(ctx, m.Spec.Resource, azure.MetricQuery{
		Name: m.Spec.Name, Aggregation: config.AzureAggregation(m.Spec.Agg()), Split: m.Spec.Split,
		Start: w.Start, End: w.End, Grain: w.Grain,
	})
	if err != nil {
		return nil, err
	}
	return bucket(resp, w, m.Spec.Split != ""), nil
}

// bucket places points into fixed grain buckets and trims trailing buckets
// with no data yet, so lines don't dive to 0.
func bucket(resp azure.MetricResponse, w Window, split bool) Series {
	size := max(1, int(math.Ceil(float64(w.End.Sub(w.Start))/float64(w.Grain))))
	s := Series{Start: w.Start, Grain: w.Grain, Unit: resp.Unit, Dims: map[string][]float64{}, Fetched: time.Now()}
	last := -1
	if split {
		for _, ts := range resp.Series {
			if !statusLike(ts.Dim) {
				s.ByValue = true
				break
			}
		}
	}
	for _, ts := range resp.Series {
		key := "total"
		switch {
		case split && s.ByValue && strings.TrimSpace(ts.Dim) == "":
			key = "none"
		case split && s.ByValue:
			key = ts.Dim
		case split:
			key = StatusKey(ts.Dim)
		}
		vals := s.Dims[key]
		if vals == nil {
			vals = make([]float64, size)
		}
		for _, p := range ts.Points {
			i := int(p.Time.Sub(w.Start) / w.Grain)
			if i < 0 || i >= size {
				continue
			}
			vals[i] += p.Value
			last = max(last, i)
		}
		s.Dims[key] = vals
	}
	for k, v := range s.Dims {
		s.Dims[k] = v[:last+1]
	}
	return s
}

// RowCap is appended to every table query.
const RowCap = 200

// LogSource runs a KQL query against one resource.
type LogSource struct {
	Spec config.QuerySpec
	API  azure.LogsAPI
}

func (l *LogSource) ID() string {
	return "logs|" + strings.ToLower(l.Spec.Resource) + "|" + strings.TrimSpace(l.Spec.KQL)
}

func (l *LogSource) Fetch(ctx context.Context, w Window) (Result, error) {
	q := strings.TrimSpace(l.Spec.KQL) + fmt.Sprintf("\n| take %d", RowCap)
	resp, err := l.API.QueryResource(ctx, l.Spec.Resource, q, w.Start, w.End)
	if err != nil {
		return nil, err
	}
	t := Table{Rows: resp.Rows, Capped: len(resp.Rows) >= RowCap, Fetched: time.Now()}
	for _, c := range resp.Cols {
		t.Cols = append(t.Cols, Column{c.Name, c.Type})
	}
	return t, nil
}
