package azure

import (
	"testing"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/data"
)

// TestMetricsGaps (#264): a bucket with no point is 0 for a sum, and carries
// the last value forward for an average, never a dive to 0.
func TestMetricsGaps(t *testing.T) {
	w := data.Window{Start: time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 11, 11, 5, 0, 0, time.UTC), Grain: time.Minute}
	resp := az.MetricResponse{Series: []az.MetricSeries{{Points: []az.Point{
		{Time: w.Start, Value: 4}, {Time: w.Start.Add(3 * time.Minute), Value: 6},
	}}}}
	for agg, want := range map[string][]float64{"avg": {4, 4, 4, 6}, "sum": {4, 0, 0, 6}} {
		f := metricsFrame(resp, query{Metric: "m", Aggregation: agg}, w, w.End)
		for i, v := range want {
			if got, ok := f.Fields[1].Float(i); !ok || got != v {
				t.Errorf("%s bucket %d: %v, want %v", agg, i, f.Fields[1].Values[i], v)
			}
		}
	}
}
