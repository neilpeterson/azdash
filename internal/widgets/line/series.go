package line

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/frame"
	"github.com/neilpeterson/azdash/internal/widgets"
)

// Series is a chart's data: one value slice per key ("total", a status
// class, or a split value), all the same length, starting at Start.
type Series struct {
	Start time.Time
	Grain time.Duration
	Dims  map[string][]float64
	Unit  string // as the source reports it
	Agg   string // the source's aggregation (sum, count, avg…)
	// Split: the series are keyed by label values, not "total".
	Split bool
	// ByValue: a split whose values aren't status classes, keyed by the
	// dimension's own values ("" becomes "none"); false keys by status class.
	ByValue bool
	// Labels names series for the legend where the key isn't the name.
	Labels map[string]string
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
	out := Series{Start: s.Start.Add(time.Duration(i0) * s.Grain), Grain: s.Grain, Unit: s.Unit, Agg: s.Agg, Split: s.Split, Dims: map[string][]float64{}, ByValue: s.ByValue, Labels: s.Labels}
	for k, v := range s.Dims {
		out.Dims[k] = append([]float64(nil), v[i0:i1+1]...)
	}
	return out
}

// statusKey keys a split value by status class, so 2xx/4xx/5xx keep their
// colors: a class (2XX) or a code (404) keys by its class; anything else
// is "other".
func statusKey(v string) string {
	switch v = strings.ToLower(strings.TrimSpace(v)); {
	case v == "1xx" || v == "2xx" || v == "3xx" || v == "4xx" || v == "5xx":
		return v
	case len(v) == 3 && v[0] >= '1' && v[0] <= '5' && v[1] >= '0' && v[1] <= '9' && v[2] >= '0' && v[2] <= '9':
		return v[:1] + "xx"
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

// splitMode is how a field setting asks for a split to be keyed.
type splitMode int

const (
	inferSplit  splitMode = iota // display auto: status classes when every value reads as one
	statusSplit                  // mapping http-status or display status
	valueSplit                   // any other display: the values themselves
)

func modeOf(c config.FieldConfig) splitMode {
	switch {
	case c.Mapping == "http-status" || c.Display == "status":
		return statusSplit
	case c.Display != "auto":
		return valueSplit
	}
	return inferSplit
}

// splitLabel is a field's split value: its labels' values in key order,
// joined ("" when it has none).
func splitLabel(fl frame.Field) (string, bool) {
	if len(fl.Labels) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(fl.Labels))
	for k := range fl.Labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	vs := make([]string, len(keys))
	for i, k := range keys {
		vs[i] = fl.Labels[k]
	}
	return strings.Join(vs, ", "), true
}

// toSeries reads one time-series frame: each number field is one series,
// keyed "total" when it has no labels, else by its label's status class,
// or by the value itself when any value isn't a status class (or the field
// settings say how). Series with the same key are summed.
func toSeries(f frame.Frame, fields *config.Fields) Series {
	s := Series{Dims: map[string][]float64{}, Labels: map[string]string{}}
	if tf, ok := f.Field(frame.Time); ok {
		if t, ok := tf.Time(0); ok {
			s.Start = t
		}
	}
	s.Grain = f.Meta.Grain
	var nums []frame.Field
	names := map[string]bool{}
	mode, split := inferSplit, false
	for _, fl := range f.Fields {
		if fl.Type != frame.Number {
			continue
		}
		nums = append(nums, fl)
		names[fl.Name] = true
		c := widgets.Settings(fields, fl)
		if s.Unit == "" {
			s.Unit = c.Unit
		}
		if s.Agg == "" {
			s.Agg = fl.Config.Aggregation
		}
		if m := modeOf(c); m != inferSplit {
			mode = m
		}
		if _, ok := splitLabel(fl); ok {
			split = true
		}
	}
	if s.Agg == "" {
		s.Agg = "sum"
	}
	// several value columns (KQL): one series per column, keyed and labeled
	// by its name, or "<column> · <value>" with a split
	multi := len(names) > 1
	if multi {
		split, s.ByValue = true, true
	}
	if split && !multi {
		switch mode {
		case valueSplit:
			s.ByValue = true
		case inferSplit:
			for _, fl := range nums {
				if v, _ := splitLabel(fl); !statusLike(v) {
					s.ByValue = true
					break
				}
			}
		}
	}
	for _, fl := range nums {
		raw, _ := splitLabel(fl)
		key := "total"
		switch {
		case multi && strings.TrimSpace(raw) == "" && len(fl.Labels) == 0:
			key = fl.Name
		case multi:
			v := raw
			if strings.TrimSpace(v) == "" {
				v = "None"
			}
			key = fl.Name + " · " + v
		case split && s.ByValue && strings.TrimSpace(raw) == "":
			key = "none"
		case split && s.ByValue:
			key = raw
		case split:
			key = statusKey(raw)
		default:
			s.Labels[key] = fl.Name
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
	s.Split = split
	return s
}

// combine draws several queries' series on one chart: every series becomes
// a value line, labeled with its field name (and split value), cut to the
// shortest so they share a time axis.
func combine(ss []Series) Series {
	out := Series{Dims: map[string][]float64{}, Labels: map[string]string{}, ByValue: true, Split: true}
	n := -1
	for _, s := range ss {
		if s.N() > 0 && (n < 0 || s.N() < n) {
			n = s.N()
		}
	}
	for i, s := range ss {
		if i == 0 || out.Start.IsZero() {
			out.Start, out.Grain = s.Start, s.Grain
		}
		if out.Unit == "" {
			out.Unit = s.Unit
		}
		if out.Agg == "" {
			out.Agg = s.Agg
		}
		for k, v := range s.Dims {
			if len(v) == 0 {
				continue
			}
			key := fmt.Sprintf("%d:%s", i+1, k)
			label := s.Labels[k]
			if label == "" {
				label = k
				if k == "other" && !s.ByValue {
					label = "None"
				}
			}
			out.Dims[key] = v[:n]
			out.Labels[key] = label
		}
	}
	return out
}
