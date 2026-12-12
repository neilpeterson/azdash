package line

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/prepare"
	"github.com/neilpeterson/termetry/internal/widgets"
)

// kqlRows is what a logs connection returns for a query that bins by
// _grain: raw rows (time, split columns, value columns), marked with the
// window's grain. Rows are (bucket index, split values…, values…).
func kqlRows(w data.Window, cols []frame.Field, rows ...[]any) frame.Frame {
	f := frame.Frame{Fields: cols, Meta: frame.Meta{Type: frame.SeriesLong, Fetched: now, Grain: w.Grain}}
	start := w.Start.Truncate(w.Grain)
	for _, r := range rows {
		for j := range f.Fields {
			v := r[j]
			if f.Fields[j].Type == frame.Time {
				v = start.Add(time.Duration(r[j].(int)) * w.Grain)
			}
			f.Fields[j].Values = append(f.Fields[j].Values, v)
		}
	}
	return f
}

// fetch runs a pane's query through a fake logs connection, as the app does.
func fetch(t *testing.T, p *Pane, w data.Window, f frame.Frame) {
	t.Helper()
	conn := &connect.Fake{Fn: func(connect.Query, data.Window) ([]frame.Frame, error) { return []frame.Frame{f}, nil }}
	fs, err := conn.Query(context.Background(), connect.Query{}, w)
	if err != nil {
		t.Fatal(err)
	}
	if fs, err = prepare.Frames(fs, Type.Prepare, w.Start); err != nil {
		t.Fatal(err)
	}
	if err := Accepts(fs); err != nil {
		t.Fatal(err)
	}
	p.SetData(w, fs, nil)
}

var (
	tcol   = frame.Field{Name: "TimeGenerated", Type: frame.Time}
	code   = frame.Field{Name: "ResultCode", Type: frame.String}
	region = frame.Field{Name: "Region", Type: frame.String}
	count  = frame.Field{Name: "count_", Type: frame.Number, Config: frame.FieldConfig{Aggregation: "count"}} // as the azure connector sets them
	avgMs  = frame.Field{Name: "avg_DurationMs", Type: frame.Number, Config: frame.FieldConfig{Aggregation: "avg"}}
)

// TestKQLSplit: one number column split by a string column draws one line
// per value; counts total in the legend, missing buckets are 0, trailing
// empty buckets are trimmed.
func TestKQLSplit(t *testing.T) {
	w := data.PresetWindow("4h", now)
	p := New(config.Pane{Title: "api", Type: "line"})
	fetch(t, p, w, kqlRows(w, []frame.Field{tcol, region, count},
		[]any{0, "eastus", 10.0}, []any{0, "eastus", 5.0}, []any{1, "westus", 4.0}, []any{3, "eastus", 2.0}))
	s := p.read(w.Key, p.results[w.Key].Frames, nil)
	if !s.ByValue || s.N() != 4 || s.Agg != "count" || !s.Start.Equal(w.Start.Truncate(w.Grain)) {
		t.Fatalf("%+v", s)
	}
	if v := s.Dims["eastus"]; v[0] != 15 || v[1] != 0 || v[3] != 2 {
		t.Errorf("eastus %v", v)
	}
	out := draw(p, widgets.DrawContext{Window: w, Hover: -1, Desc: []connect.Description{{Name: "shop-app", Caption: "logs · AppRequests"}}})
	for _, want := range []string{"eastus", "westus", "17", "logs · AppRequests"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "truncated") {
		t.Error("not truncated")
	}
}

// TestKQLColumns: several number columns with a split are keyed
// "<column> · <value>"; without a split, by column name; several string
// columns join their values.
func TestKQLColumns(t *testing.T) {
	w := data.PresetWindow("1h", now)
	s := toSeriesKQL(t, w, kqlRows(w, []frame.Field{tcol, code, count, avgMs},
		[]any{0, "200", 5.0, 80.0}, []any{1, "500", 1.0, 400.0}))
	for _, k := range []string{"count_ · 200", "count_ · 500", "avg_DurationMs · 200", "avg_DurationMs · 500"} {
		if _, ok := s.Dims[k]; !ok {
			t.Errorf("missing %q in %v", k, keys(s))
		}
	}
	// avg carries forward after its first value; 0 before it
	if v := s.Dims["avg_DurationMs · 200"]; v[1] != 80 {
		t.Errorf("carry forward %v", v)
	}
	if v := s.Dims["avg_DurationMs · 500"]; v[0] != 0 || v[1] != 400 {
		t.Errorf("leading %v", v)
	}
	s = toSeriesKQL(t, w, kqlRows(w, []frame.Field{tcol, count, avgMs}, []any{0, 5.0, 80.0}))
	if _, ok := s.Dims["count_"]; !ok || len(s.Dims) != 2 || s.Labels["count_"] != "" && s.Labels["count_"] != "count_" {
		t.Errorf("no split: %v", keys(s))
	}
	s = toSeriesKQL(t, w, kqlRows(w, []frame.Field{tcol, region, code, count}, []any{0, "eastus", "200", 5.0}))
	if _, ok := s.Dims["eastus, 200"]; !ok {
		if _, ok := s.Dims["200, eastus"]; !ok {
			t.Errorf("joined labels: %v", keys(s))
		}
	}
}

func toSeriesKQL(t *testing.T, w data.Window, f frame.Frame) Series {
	t.Helper()
	p := New(config.Pane{Type: "line"})
	fetch(t, p, w, f)
	return p.read(w.Key, p.results[w.Key].Frames, nil)
}

func keys(s Series) []string {
	var out []string
	for k := range s.Dims {
		out = append(out, k)
	}
	return out
}

// TestKQLAggregation: the aggregation comes from the column name; an
// unknown name shows the last value and doesn't force the axis to 0.
func TestKQLAggregation(t *testing.T) {
	w := data.PresetWindow("1h", now)
	rps := frame.Field{Name: "rps", Type: frame.Number}
	p := New(config.Pane{Title: "api", Type: "line"})
	fetch(t, p, w, kqlRows(w, []frame.Field{tcol, rps}, []any{0, 900.0}, []any{1, 950.0}, []any{2, 930.0}))
	s := p.read(w.Key, p.results[w.Key].Frames, nil)
	if s.Agg != "last" {
		t.Fatalf("agg %q", s.Agg)
	}
	if sc := scale(s.Agg, "", 900, 950); sc.Lo == 0 {
		t.Errorf("last shouldn't force 0: %+v", sc)
	}
	out := draw(p, widgets.DrawContext{Window: w, Hover: -1})
	if !strings.Contains(out, "930") || strings.Contains(out, "2.8k") {
		t.Errorf("legend should show the last value\n%s", out)
	}
}

// TestKQLRejected: a literal bin (no grain) and make-series output are
// refused with the spec's messages; a capped query says (truncated).
func TestKQLRejected(t *testing.T) {
	w := data.PresetWindow("1h", now)
	f := kqlRows(w, []frame.Field{tcol, count}, []any{0, 1.0})
	f.Meta.Grain = 0
	if err := Accepts([]frame.Frame{f}); err == nil || err.Error() != "it isn't a time series: bin the time column by _grain" {
		t.Errorf("literal bin: %v", err)
	}
	nested := frame.Field{Name: "count_", Type: frame.String, Config: frame.FieldConfig{Nested: true}}
	if err := Accepts([]frame.Frame{kqlRows(w, []frame.Field{nested})}); !errors.Is(err, frame.ErrNested) || err.Error() != "use summarize … by bin(TimeGenerated, _grain)" {
		t.Errorf("make-series: %v", err)
	}
	p := New(config.Pane{Title: "api", Type: "line"})
	f = kqlRows(w, []frame.Field{tcol, count}, []any{0, 1.0}, []any{1, 2.0})
	f.Meta.Capped = 10000
	fetch(t, p, w, f)
	if out := draw(p, widgets.DrawContext{Window: w, Hover: -1}); !strings.Contains(out, "(truncated)") {
		t.Errorf("caption\n%s", out)
	}
	// zero rows: no data
	p = New(config.Pane{Title: "api", Type: "line"})
	fetch(t, p, w, kqlRows(w, []frame.Field{tcol, count}))
	if out := draw(p, widgets.DrawContext{Window: w, Hover: -1}); !strings.Contains(out, "no data for this range") {
		t.Errorf("empty\n%s", out)
	}
}
