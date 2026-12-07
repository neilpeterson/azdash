package line

import (
	"math"
	"strings"
	"time"

	"github.com/neilpeterson/azdash/internal/frame"
)

// Series is a chart's data: one value slice per key ("total", a status
// class, or a split value), all the same length, starting at Start.
type Series struct {
	Start time.Time
	Grain time.Duration
	Dims  map[string][]float64
	Unit  string // as the source reports it
	// ByValue: a split whose values aren't status classes, keyed by the
	// dimension's own values ("" becomes "none"); false keys by status class.
	ByValue bool
}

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

// statusKey keys a split value by status class, so 2xx/4xx/5xx keep their
// colors; anything else is "other".
func statusKey(v string) string {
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

// toSeries reads time-series frames: each number field is one series, keyed
// "total" when not split, else by its split label's status class, or by the
// value itself when any value isn't a status class. Series with the same
// key are summed.
func toSeries(fs []frame.Frame, split string) Series {
	s := Series{Dims: map[string][]float64{}}
	var nums []frame.Field
	for _, f := range fs {
		if tf, ok := f.Field(frame.Time); ok {
			if t, ok := tf.Time(0); ok && s.Start.IsZero() {
				s.Start = t
			}
		}
		if s.Grain == 0 {
			s.Grain = f.Meta.Grain
		}
		for _, fl := range f.Fields {
			if fl.Type == frame.Number {
				nums = append(nums, fl)
			}
		}
	}
	if split != "" {
		for _, fl := range nums {
			if !statusLike(fl.Labels[split]) {
				s.ByValue = true
				break
			}
		}
	}
	for _, fl := range nums {
		if s.Unit == "" {
			s.Unit = fl.Config.Unit
		}
		raw, key := fl.Labels[split], "total"
		switch {
		case split != "" && s.ByValue && strings.TrimSpace(raw) == "":
			key = "none"
		case split != "" && s.ByValue:
			key = raw
		case split != "":
			key = statusKey(raw)
		}
		vals := s.Dims[key]
		if vals == nil {
			vals = make([]float64, len(fl.Values))
		}
		for i := range vals {
			if v, ok := fl.Float(i); ok {
				vals[i] += v
			}
		}
		s.Dims[key] = vals
	}
	return s
}
