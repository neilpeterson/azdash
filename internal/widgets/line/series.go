package line

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/widgets"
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
	// Aggs is each series' own aggregation (its legend value); Agg when
	// missing.
	Aggs map[string]string
	// Conf is each series' field settings (thresholds).
	Conf map[string]config.FieldConfig
	// Display marks series named by their field's displayName (#209): their
	// Labels entry is that name ("" = none), and a query label doesn't
	// replace it.
	Display map[string]bool
	// Combined: the series come from several queries (combine).
	Combined bool
	// Status maps a combined series to its status class, when a status
	// split is the chart's only split and keeps its status colors.
	Status map[string]string
	// Others marks a combined query's muted "other" line.
	Others map[string]bool
}

// AggOf is series k's aggregation.
func (s Series) AggOf(k string) string {
	if a := s.Aggs[k]; a != "" {
		return a
	}
	return s.Agg
}

// StatusOf is series k's status class ("" for a value series).
func (s Series) StatusOf(k string) string {
	if s.Combined {
		return s.Status[k]
	}
	if s.Split && !s.ByValue {
		return k
	}
	return ""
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
	out := s
	out.Start, out.Dims = s.Start.Add(time.Duration(i0)*s.Grain), map[string][]float64{}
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
	s := Series{Dims: map[string][]float64{}, Labels: map[string]string{}, Aggs: map[string]string{}, Conf: map[string]config.FieldConfig{}, Display: map[string]bool{}}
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
		key, sv := "total", "" // sv: the split value, for displayName's ${value}
		switch {
		case multi && strings.TrimSpace(raw) == "" && len(fl.Labels) == 0:
			key = fl.Name
		case multi:
			sv = raw
			if strings.TrimSpace(sv) == "" {
				sv = "None"
			}
			key = fl.Name + " · " + sv
		case split && s.ByValue && strings.TrimSpace(raw) == "":
			key, sv = "none", "None"
		case split && s.ByValue:
			key, sv = raw, raw
		case split:
			key = statusKey(raw)
			sv = s.name(key)
		default:
			s.Labels[key] = fl.Name
		}
		vals := s.Dims[key]
		if vals == nil {
			vals = make([]float64, len(fl.Values))
			c := widgets.Settings(fields, fl)
			s.Conf[key] = c
			if n := c.DisplayName; n != nil {
				s.Labels[key] = strings.ReplaceAll(*n, "${value}", sv)
				s.Display[key] = true
			}
			if a := fl.Config.Aggregation; a != "" {
				s.Aggs[key] = a
			}
		}
		// a missing value (nil: a gap in a source's wide frame) is filled by
		// the field's aggregation, never left at 0 for an average (#264)
		agg := fl.Config.Aggregation
		if agg == "" {
			agg = frame.AggregationOf(fl.Name)
		}
		filled := append([]any(nil), fl.Values...)
		frame.Fill(filled, agg)
		for i := range vals {
			if v, ok := filled[i].(float64); ok {
				vals[i] += v
			}
		}
		s.Dims[key] = vals
	}
	s.Split = split
	return s
}

// name is series k's legend name within its own query.
func (s Series) name(k string) string {
	switch l := s.Labels[k]; {
	case s.Display[k], l != "":
		return l
	case k == OtherKey:
		return "other"
	case k == "other" && !s.ByValue, k == "none" && s.ByValue:
		return "None"
	}
	return k
}

// relabel names a query's series by its label: the label alone without a
// split, else "<label> · <value>".
func relabel(s Series, label string) Series {
	if label == "" {
		return s
	}
	ls := map[string]string{}
	for k := range s.Dims {
		if s.Display[k] {
			ls[k] = s.Labels[k]
		} else if s.Split {
			ls[k] = label + " · " + s.name(k)
		} else {
			ls[k] = label
		}
	}
	s.Labels = ls
	return s
}

// capSplit sums a value split's series past MaxValues into one "other"
// series (OtherKey), so other only merges within one query's split.
func capSplit(s Series) map[string][]float64 {
	if !s.Split || !s.ByValue || len(s.Dims) <= MaxValues {
		return s.Dims
	}
	keys := make([]string, 0, len(s.Dims))
	for k := range s.Dims {
		keys = append(keys, k)
	}
	sortBySum(keys, s.Dims)
	out := map[string][]float64{}
	var rest []float64
	for i, k := range keys {
		if i < MaxValues {
			out[k] = s.Dims[k]
			continue
		}
		if rest == nil {
			rest = make([]float64, len(s.Dims[k]))
		}
		for j, x := range s.Dims[k] {
			if j < len(rest) {
				rest[j] += x
			}
		}
	}
	out[OtherKey] = rest
	return out
}

// sortBySum orders keys largest total first, then by name.
func sortBySum(keys []string, dims map[string][]float64) {
	sum := map[string]float64{}
	for _, k := range keys {
		for _, x := range dims[k] {
			sum[k] += x
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if sum[keys[i]] != sum[keys[j]] {
			return sum[keys[i]] > sum[keys[j]]
		}
		return keys[i] < keys[j]
	})
}

// pad lays v (starting at from) onto a grid of n points from start: the
// buckets it doesn't cover are 0 for count and sum, else its nearest value
// carries out (as missing buckets do in the KQL pivot).
func pad(v []float64, from, start time.Time, grain time.Duration, n int, agg string) []float64 {
	out := make([]float64, n)
	if len(v) == 0 {
		return out
	}
	off := int(math.Round(float64(from.Sub(start)) / float64(grain)))
	zero := agg == "sum" || agg == "count"
	for j := range out {
		switch i := j - off; {
		case i >= 0 && i < len(v):
			out[j] = v[i]
		case zero:
		case i < 0:
			out[j] = v[0]
		default:
			out[j] = v[len(v)-1]
		}
	}
	return out
}

// combine draws several queries' series on one chart. They share one time
// grid (padded, not cut to the shortest) and keep their own aggregation and
// field settings. A series is named by its query's label (with a split,
// "<label> · <value>"); without a label, a name that collides with another
// gets the query's short name (shorts[i]) appended, then "#2" if it still
// collides. A value split past MaxValues merges into its own query's
// "other"; a status split keeps its status colors when it is the chart's
// only split. The axis takes the first query's unit and aggregation.
func combine(ss []Series, labels, shorts []string) Series {
	out := Series{Dims: map[string][]float64{}, Labels: map[string]string{}, Aggs: map[string]string{},
		Conf: map[string]config.FieldConfig{}, Status: map[string]string{}, Others: map[string]bool{},
		ByValue: true, Split: true, Combined: true}
	if len(ss) == 0 {
		return out
	}
	out.Unit, out.Agg = ss[0].Unit, ss[0].Agg
	var end time.Time
	for _, s := range ss {
		if s.N() == 0 || s.Grain <= 0 {
			continue
		}
		if out.Grain == 0 {
			out.Grain = s.Grain
		}
		if out.Start.IsZero() || s.Start.Before(out.Start) {
			out.Start = s.Start
		}
		if e := s.Start.Add(time.Duration(s.N()-1) * s.Grain); e.After(end) {
			end = e
		}
	}
	if out.Grain == 0 {
		return out
	}
	n := int(end.Sub(out.Start)/out.Grain) + 1
	splits, status := 0, -1
	for i, s := range ss {
		if s.Split {
			splits++
			if !s.ByValue {
				status = i
			}
		}
	}
	if splits != 1 {
		status = -1
	}
	at := func(xs []string, i int) string {
		if i < len(xs) {
			return xs[i]
		}
		return ""
	}
	type entry struct {
		key, name string
		q         int
		display   bool
	}
	var es []entry
	for i, s := range ss {
		if s.N() == 0 || s.Grain != out.Grain {
			continue
		}
		label := at(labels, i)
		named := relabel(s, label)
		dims := capSplit(s)
		keys := make([]string, 0, len(dims))
		for k := range dims {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			key := fmt.Sprintf("%d:%s", i+1, k)
			agg := s.AggOf(k)
			out.Dims[key] = pad(dims[k], s.Start, out.Start, out.Grain, n, agg)
			out.Aggs[key] = agg
			if c, ok := s.Conf[k]; ok {
				out.Conf[key] = c
			}
			if i == status {
				out.Status[key] = k
			}
			name := named.name(k)
			if k == OtherKey {
				out.Others[key] = true
				if label != "" {
					name = label + " · other"
				}
			}
			es = append(es, entry{key, name, i, s.Display[k]})
		}
	}
	count := map[string]int{}
	for _, e := range es {
		count[e.name]++
	}
	seen := map[string]int{}
	for _, e := range es {
		name := e.name
		if e.display && name == "" { // hidden: nothing to tell apart
			out.Labels[e.key] = name
			continue
		}
		if count[name] > 1 && at(labels, e.q) == "" && at(shorts, e.q) != "" {
			name += " · " + at(shorts, e.q)
		}
		if seen[name]++; seen[name] > 1 {
			name = fmt.Sprintf("%s #%d", name, seen[name])
		}
		out.Labels[e.key] = name
	}
	return out
}
