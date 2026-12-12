package line

import (
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

// TestSeriesGaps (#264): a nil in a wide series frame (a Prometheus gap)
// carries the last value forward for an average, and is 0 for a sum.
func TestSeriesGaps(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	times := []any{t0, t0.Add(time.Minute), t0.Add(2 * time.Minute), t0.Add(3 * time.Minute)}
	for agg, want := range map[string][]float64{"avg": {2, 2, 2, 5}, "sum": {2, 0, 0, 5}} {
		f := frame.Frame{Meta: frame.Meta{Type: frame.Series, Grain: time.Minute}, Fields: []frame.Field{
			{Name: "time", Type: frame.Time, Values: times},
			{Name: "value", Type: frame.Number, Values: []any{2.0, nil, nil, 5.0}, Config: frame.FieldConfig{Aggregation: agg}},
		}}
		s := toSeries(f, nil)
		for _, vals := range s.Dims {
			for i, v := range want {
				if vals[i] != v {
					t.Errorf("%s: %v, want %v", agg, vals, want)
					break
				}
			}
		}
		if len(s.Dims) != 1 {
			t.Errorf("%s: %d series", agg, len(s.Dims))
		}
	}
}
