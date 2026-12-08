package frame

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Kind is a frame's declared shape (spec, Widgets and data connections:
// the connector contract). A connection sets it on every frame it returns;
// widgets read it and never infer a shape from the columns.
type Kind string

const (
	// Series is a wide time series: one time field of ascending, unique
	// bucket starts, then one number field per series, its split in the
	// field's labels. Meta.Grain is set.
	Series Kind = "series"
	// SeriesLong is a time series as rows: a time field, number fields
	// (the values) and string fields (the split), as a KQL summarize by
	// bin(TimeGenerated, _grain) returns them. Meta.Grain is set; it's
	// pivoted into Series before it's charted.
	SeriesLong Kind = "series-long"
	// Table is rows with any columns.
	Table Kind = "table"
)

// Kinds are the kinds, in order.
var Kinds = []Kind{Series, SeriesLong, Table}

// IsSeries reports whether f is a time series (Series or SeriesLong).
func (f Frame) IsSeries() bool {
	return f.Meta.Type == Series || f.Meta.Type == SeriesLong
}

// Check reports the first way f breaks the frame contract, or nil:
//   - its kind is one of Kinds;
//   - its fields have equal lengths, and each value is its field's Go type
//     (time.Time, float64, string or bool) or nil; a nested field's values
//     are text;
//   - no two fields share a name and labels;
//   - a series has a grain, a time field and (with rows) a number field; a wide one's
//     times are ascending and unique.
//
// The app checks every connection's frames (connect.Source.Fetch), and
// connecttest checks a connector's in its tests.
func Check(f Frame) error {
	known := false
	for _, k := range Kinds {
		known = known || f.Meta.Type == k
	}
	switch {
	case f.Meta.Type == "":
		return errors.New("the frame doesn't declare its kind")
	case !known:
		return fmt.Errorf("unknown frame kind %q", f.Meta.Type)
	}
	n := f.Len()
	seen := map[string]bool{}
	for _, fl := range f.Fields {
		if len(fl.Values) != n {
			return fmt.Errorf("field %q has %d values; the first field has %d", fl.Name, len(fl.Values), n)
		}
		id := fl.Name + "\x00" + labelKey(fl.Labels)
		if seen[id] {
			return fmt.Errorf("two fields are named %q with the same labels", fl.Name)
		}
		seen[id] = true
		for i, v := range fl.Values {
			if v != nil && !ofType(fl, v) {
				return fmt.Errorf("field %q row %d: %T isn't a %s", fl.Name, i, v, fl.Type)
			}
		}
	}
	if !f.IsSeries() {
		return nil
	}
	if f.Meta.Grain <= 0 {
		return fmt.Errorf("a %s frame needs a grain", f.Meta.Type)
	}
	t, ok := f.Field(Time)
	if !ok {
		return fmt.Errorf("a %s frame needs a time field", f.Meta.Type)
	}
	if _, ok := f.Field(Number); !ok && n > 0 {
		return fmt.Errorf("a %s frame needs a number field", f.Meta.Type)
	}
	if f.Meta.Type == Series {
		var last time.Time
		for i := range t.Values {
			tm, ok := t.Time(i)
			if !ok {
				return fmt.Errorf("time field %q row %d is missing", t.Name, i)
			}
			if i > 0 && !tm.After(last) {
				return fmt.Errorf("time field %q isn't ascending at row %d", t.Name, i)
			}
			last = tm
		}
	}
	return nil
}

// CheckAll checks every frame.
func CheckAll(fs []Frame) error {
	for i, f := range fs {
		if err := Check(f); err != nil {
			if len(fs) > 1 {
				return fmt.Errorf("frame %d: %w", i+1, err)
			}
			return err
		}
	}
	return nil
}

func ofType(fl Field, v any) bool {
	if fl.Config.Nested {
		_, ok := v.(string)
		return ok
	}
	switch fl.Type {
	case Time:
		_, ok := v.(time.Time)
		return ok
	case Number:
		_, ok := v.(float64)
		return ok
	case String:
		_, ok := v.(string)
		return ok
	case Bool:
		_, ok := v.(bool)
		return ok
	}
	return false
}

// labelKey is labels in a stable order, for comparing fields.
func labelKey(ls map[string]string) string {
	keys := make([]string, 0, len(ls))
	for k := range ls {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + ls[k] + "\x00")
	}
	return b.String()
}
