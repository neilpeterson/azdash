package stat

import (
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/widgets"
)

// TestOneReduction (#265): stat and the bar/pie categories reduce a series
// the same way: total for sum and count, else (no aggregation included)
// the last value.
func TestOneReduction(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	for agg, want := range map[string]float64{"": 3, "avg": 3, "sum": 6, "count": 6} {
		f := frame.Frame{Meta: frame.Meta{Type: frame.Series, Grain: time.Minute}, Fields: []frame.Field{
			{Name: "time", Type: frame.Time, Values: []any{t0, t0.Add(time.Minute), t0.Add(2 * time.Minute)}},
			{Name: "v", Type: frame.Number, Values: []any{1.0, 2.0, 3.0}, Config: frame.FieldConfig{Aggregation: agg}},
		}}
		cs, err := widgets.ReadCategories([]frame.Frame{f}, nil)
		if err != nil || len(cs) != 1 {
			t.Fatalf("%q: %v %v", agg, cs, err)
		}
		st, _ := Reduced("auto", agg, []float64{1, 2, 3})
		if cs[0].Value != want || st != want {
			t.Errorf("%q: bar/pie %v, stat %v, want %v", agg, cs[0].Value, st, want)
		}
	}
}
