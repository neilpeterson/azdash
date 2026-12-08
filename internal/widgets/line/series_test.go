package line

import (
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/data"
)

// TestToSeries: status splits are keyed by class (anything else is
// "other"), and a split with any non-status value keeps the values ("" is
// "none"); Slice keeps the mode.
func TestToSeries(t *testing.T) {
	w := data.PresetWindow("1h", now)
	s := toSeries(frames(w, map[string][]float64{"2XX": {5, 6}, "None": {1, 0}, "": {1, 1}, "4xx": {2, 2}}, "code")[0], nil)
	if s.ByValue || s.Dims["2xx"][1] != 6 || s.Dims["other"][0] != 2 || s.Dims["4xx"][0] != 2 || len(s.Dims) != 3 || s.Unit != "Count" {
		t.Fatalf("%+v", s)
	}
	if !s.Start.Equal(w.Start) || s.Grain != w.Grain || s.N() != 2 {
		t.Errorf("axis %+v", s)
	}
	s = toSeries(frames(w, map[string][]float64{"Pass": {5}, "Fail": {2}, "": {1}}, "result")[0], nil)
	if !s.ByValue || s.Dims["Pass"][0] != 5 || s.Dims["Fail"][0] != 2 || s.Dims["none"][0] != 1 || len(s.Dims) != 3 {
		t.Fatalf("%+v", s)
	}
	if !s.Slice(w.Start, w.Start.Add(time.Minute)).ByValue {
		t.Error("Slice keeps ByValue")
	}
	s = toSeries(frames(w, map[string][]float64{"x": {1, 2}}, "")[0], nil)
	if s.Dims["total"][1] != 2 || len(s.Dims) != 1 || s.Split || s.Labels["total"] != "Requests" || s.Agg != "sum" {
		t.Errorf("unsplit %+v", s)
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

// TestSlice cuts a window for the zoom preview.
func TestSlice(t *testing.T) {
	w := data.PresetWindow("1h", now)
	v := make([]float64, 11)
	v[2] = 1
	s := toSeries(frames(w, map[string][]float64{"2xx": v}, "code")[0], nil)
	sl := s.Slice(w.Start.Add(2*time.Minute), w.Start.Add(5*time.Minute))
	if sl.N() != 4 || sl.Dims["2xx"][0] != 1 || !sl.Start.Equal(w.Start.Add(2*time.Minute)) {
		t.Errorf("slice %+v", sl)
	}
}
