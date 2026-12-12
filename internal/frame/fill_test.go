package frame

import (
	"reflect"
	"testing"
)

// TestFill (#264): missing buckets are 0 for sum and count, and carry the
// last value forward for others (0 before the first value).
func TestFill(t *testing.T) {
	for agg, want := range map[string][]any{
		"sum":   {0.0, 2.0, 0.0, 0.0, 5.0},
		"count": {0.0, 2.0, 0.0, 0.0, 5.0},
		"avg":   {0.0, 2.0, 2.0, 2.0, 5.0},
		"":      {0.0, 2.0, 2.0, 2.0, 5.0},
	} {
		vs := []any{nil, 2.0, nil, nil, 5.0}
		Fill(vs, agg)
		if !reflect.DeepEqual(vs, want) {
			t.Errorf("%q: %v, want %v", agg, vs, want)
		}
	}
}
