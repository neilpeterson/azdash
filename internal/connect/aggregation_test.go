package connect

import (
	"testing"

	"github.com/neilpeterson/termetry/internal/frame"
)

// TestAggregationsFromNames (#268): KQL's names set a number field's
// aggregation when its connector opts in; a set one and other types stay.
func TestAggregationsFromNames(t *testing.T) {
	for name, want := range map[string]string{
		"count_": "count", "sum_BytesSent": "sum", "avg_DurationMs": "avg", "min_x": "min", "max_x": "max",
		"percentile_DurationMs_95": "avg", "percentiles_x": "avg", "rps": "", "dcount_User": "", "countif_": "",
	} {
		f := frame.Frame{Fields: []frame.Field{{Name: name, Type: frame.Number}}}
		AggregationsFromNames(&f)
		if got := f.Fields[0].Config.Aggregation; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	f := frame.Frame{Fields: []frame.Field{
		{Name: "sum_x", Type: frame.Number, Config: frame.FieldConfig{Aggregation: "avg"}},
		{Name: "count_", Type: frame.String},
	}}
	AggregationsFromNames(&f)
	if f.Fields[0].Config.Aggregation != "avg" || f.Fields[1].Config.Aggregation != "" {
		t.Errorf("%+v", f.Fields)
	}
}
