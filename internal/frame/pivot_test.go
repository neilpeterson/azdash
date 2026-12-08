package frame

import (
	"errors"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

// long builds a long frame: rows of (time offset in minutes, labels…, values…).
func long(grain time.Duration, cols []Field, rows ...[]any) Frame {
	f := Frame{Fields: cols, Meta: Meta{Grain: grain}}
	for _, r := range rows {
		for j := range f.Fields {
			v := r[j]
			if m, ok := v.(int); ok && f.Fields[j].Type == Time {
				v = t0.Add(time.Duration(m) * time.Minute)
			}
			f.Fields[j].Values = append(f.Fields[j].Values, v)
		}
	}
	return f
}

func vals(fl Field) []float64 {
	out := make([]float64, len(fl.Values))
	for i := range out {
		out[i], _ = fl.Float(i)
	}
	return out
}

func eq(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestPivot: several number columns and several string columns become one
// field per (column, split); duplicates sum; rows align to the grain from
// the start truncated to it; trailing empty buckets are trimmed; missing
// buckets are 0 for counts and carried forward for others.
func TestPivot(t *testing.T) {
	cols := []Field{
		{Name: "TimeGenerated", Type: Time}, {Name: "Region", Type: String}, {Name: "Api", Type: String},
		{Name: "Ok", Type: Bool}, {Name: "count_", Type: Number}, {Name: "avg_DurationMs", Type: Number},
	}
	f := long(5*time.Minute, cols,
		[]any{0, "east", "orders", true, 2.0, 100.0},
		[]any{0, "east", "orders", false, 3.0, 50.0}, // same time and labels: summed
		[]any{7, "east", "orders", true, 1.0, 10.0},  // 10:07 lands in the 10:05 bucket
		[]any{15, "east", "orders", true, 4.0, 40.0}, // 10:10 has no row: count 0, avg carried
		[]any{5, "west", "", true, 1.0, 20.0},
		[]any{-10, "east", "orders", true, 9.0, 9.0}, // before the start: dropped
	)
	start := t0.Add(2 * time.Minute) // truncated to 10:00
	p, err := Pivot(f, start)
	if err != nil {
		t.Fatal(err)
	}
	if p.Len() != 4 || p.Fields[0].Name != "TimeGenerated" {
		t.Fatalf("len %d, %+v", p.Len(), p.Fields[0])
	}
	if tm, _ := p.Fields[0].Time(1); !tm.Equal(t0.Add(5 * time.Minute)) {
		t.Errorf("grid time %v", tm)
	}
	if len(p.Fields) != 5 {
		t.Fatalf("fields %d", len(p.Fields))
	}
	want := []struct {
		name, region, api, agg string
		v                      []float64
	}{
		{"count_", "east", "orders", "count", []float64{5, 1, 0, 4}},
		{"count_", "west", "", "count", []float64{0, 1, 0, 0}},
		{"avg_DurationMs", "east", "orders", "avg", []float64{150, 10, 10, 40}},
		{"avg_DurationMs", "west", "", "avg", []float64{0, 20, 20, 20}},
	}
	for i, w := range want {
		fl := p.Fields[i+1]
		if fl.Name != w.name || fl.Labels["Region"] != w.region || fl.Labels["Api"] != w.api || fl.Config.Aggregation != w.agg || !eq(vals(fl), w.v) {
			t.Errorf("field %d: %s %v %s %v, want %+v", i, fl.Name, fl.Labels, fl.Config.Aggregation, vals(fl), w)
		}
	}

	// no split: no labels; an aggregation already set is kept
	f = long(time.Minute, []Field{{Name: "t", Type: Time}, {Name: "rps", Type: Number, Config: FieldConfig{Aggregation: "sum"}}},
		[]any{0, 1.0}, []any{2, 3.0})
	p, _ = Pivot(f, t0)
	if len(p.Fields) != 2 || p.Fields[1].Labels != nil || p.Fields[1].Config.Aggregation != "sum" || !eq(vals(p.Fields[1]), []float64{1, 0, 3}) {
		t.Errorf("no split: %+v", p.Fields)
	}

	// no rows: a time series with no points
	f = long(time.Minute, []Field{{Name: "t", Type: Time}, {Name: "count_", Type: Number}})
	if p, err = Pivot(f, t0); err != nil || p.Len() != 0 {
		t.Errorf("empty: %v %d", err, p.Len())
	}
}

// TestShapeOf: the reasons a long frame isn't a time series.
func TestShapeOf(t *testing.T) {
	tm, n, s := Field{Name: "t", Type: Time}, Field{Name: "count_", Type: Number}, Field{Name: "Api", Type: String}
	cases := []struct {
		f    Frame
		want error
	}{
		{Frame{Fields: []Field{tm, n}}, ErrNoGrain},
		{Frame{Fields: []Field{tm, {Name: "series", Type: String, Config: FieldConfig{Nested: true}}}, Meta: Meta{Grain: time.Minute}}, ErrNested},
		{Frame{Fields: []Field{s, n}, Meta: Meta{Grain: time.Minute}}, ErrNoTime},
		{Frame{Fields: []Field{tm, s}, Meta: Meta{Grain: time.Minute}}, ErrNoValues},
	}
	for i, c := range cases {
		if _, err := ShapeOf(c.f); !errors.Is(err, c.want) {
			t.Errorf("case %d: %v, want %v", i, err, c.want)
		}
	}
	sh, err := ShapeOf(Frame{Fields: []Field{s, tm, {Name: "t2", Type: Time}, n, {Name: "ok", Type: Bool}}, Meta: Meta{Grain: time.Minute}})
	if err != nil || sh.Time != "t" || len(sh.Values) != 1 || len(sh.Split) != 1 {
		t.Errorf("%+v %v", sh, err)
	}
	if _, err := Pivot(Frame{Fields: []Field{tm, n}}, t0); !errors.Is(err, ErrNoGrain) {
		t.Errorf("pivot without a grain: %v", err)
	}
}

func TestAggregationOf(t *testing.T) {
	for name, want := range map[string]string{
		"count_": "count", "sum_BytesSent": "sum", "avg_DurationMs": "avg", "min_x": "min", "max_x": "max",
		"percentile_DurationMs_95": "avg", "percentiles_x": "avg", "rps": "last", "dcount_User": "last", "countif_": "last",
	} {
		if got := AggregationOf(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// TestLong: the declared kind decides, never the columns (#99): a wide
// series without aggregations isn't long, and series-long or table rows are.
func TestLong(t *testing.T) {
	wide := Frame{Fields: []Field{{Type: Time}, {Type: Number}}, Meta: Meta{Type: Series}}
	if Long(wide) {
		t.Error("a declared series isn't long")
	}
	for _, k := range []Kind{SeriesLong, Table} {
		if !Long(Frame{Fields: []Field{{Type: Time}, {Type: Number, Config: FieldConfig{Aggregation: "sum"}}}, Meta: Meta{Type: k}}) {
			t.Errorf("%s is long", k)
		}
	}
}
