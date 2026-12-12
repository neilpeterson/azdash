package widgets

import (
	"math"
	"strconv"
	"strings"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/render"
)

// Settings resolves a field's settings: the pane's overrides for its name
// over the pane's defaults, with the unit falling back to the one the
// connection reported. Display "" reads as auto.
func Settings(fs *config.Fields, f frame.Field) config.FieldConfig {
	c := fs.For(f.Name)
	if c.Unit == "" {
		c.Unit = f.Config.Unit
	}
	if c.Display == "" {
		c.Display = "auto"
	}
	return c
}

// StatusName reports whether a column name reads like an HTTP status code
// (responseCode, statusCode, resultCode): display auto shows it as status.
func StatusName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "responsecode") || strings.Contains(n, "statuscode") || n == "resultcode"
}

// DurationName reports whether a column name reads like a duration
// (…duration…, …ms): display auto shows it as a meter.
func DurationName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "duration") || strings.HasSuffix(n, "ms")
}

// Decimals is a field's decimals setting, or -1 for automatic.
func Decimals(c config.FieldConfig) int {
	if c.Decimals == nil {
		return -1
	}
	return *c.Decimals
}

// Format formats a value by its field settings: the unit (normalized, so
// Azure's names work too) and decimals. With neither set it reads as
// today's automatic count formatting (render.Value).
func Format(c config.FieldConfig, v float64) string {
	return render.ValueDecimals(v, render.NormalizeUnit(c.Unit), Decimals(c))
}

// Number reads a value as a number: a float or integer, or a string that
// parses as one. Missing (nil), NaN and anything else aren't numbers.
func Number(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case float32:
		f = float64(x)
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	case int32:
		f = float64(x)
	case string:
		p, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		f = p
	default:
		return 0, false
	}
	if math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// Level is a value's threshold level.
type Level int

const (
	// NoLevel: the field has no thresholds, or the value is missing or not a
	// number. The widget draws it in its normal color.
	NoLevel Level = iota
	// OK: the value is short of every threshold.
	OK
	Warn
	Critical
)

// LevelOf is a value's level under its field's thresholds. With good: low
// (the default) a value at or above critical is critical, else at or above
// warn is warn; good: high reverses the comparisons (at or below).
func LevelOf(c config.FieldConfig, v any) Level {
	t := c.Thresholds
	if t == nil || (t.Warn == nil && t.Critical == nil) {
		return NoLevel
	}
	x, ok := Number(v)
	if !ok {
		return NoLevel
	}
	past := func(th *float64) bool {
		if th == nil {
			return false
		}
		if t.GoodHigh() {
			return x <= *th
		}
		return x >= *th
	}
	switch {
	case past(t.Critical):
		return Critical
	case past(t.Warn):
		return Warn
	}
	return OK
}

// LevelColor is a level's status color, the same in every theme (#111):
// warn amber, critical red. ok is false for NoLevel and OK, which keep the
// widget's normal color.
func LevelColor(l Level) (render.RGB, bool) {
	switch l {
	case Warn:
		return render.StatusWarn, true
	case Critical:
		return render.StatusError, true
	}
	return render.RGB{}, false
}

// Scale is where v sits on its field's scale, 0..1: from min to max, each
// taken from the field settings when set, else from lo and hi (the widget's
// automatic range, for example 0 and the largest value loaded). Values past
// either end are clamped; a missing (NaN) value or an empty scale is 0.
func Scale(c config.FieldConfig, v, lo, hi float64) float64 {
	if c.Min != nil {
		lo = *c.Min
	}
	if c.Max != nil {
		hi = *c.Max
	}
	if math.IsNaN(v) || !(hi > lo) {
		return 0
	}
	return math.Max(0, math.Min(1, (v-lo)/(hi-lo)))
}

// Exact is a value in full for the tooltip: a whole count with thousands
// separators, anything else by its unit with two decimals (or the field's
// own decimals).
func Exact(set config.FieldConfig, v float64) string {
	unit := render.NormalizeUnit(set.Unit)
	if (unit == "" || unit == render.UnitCount) && set.Decimals == nil && v == math.Trunc(v) && math.Abs(v) < 1e15 {
		s := group(strconv.FormatInt(int64(math.Abs(v)), 10))
		if v < 0 {
			s = "-" + s
		}
		return s
	}
	d := 2
	if set.Decimals != nil {
		d = *set.Decimals
	}
	return render.ValueDecimals(v, unit, d)
}

// group inserts thousands separators into a run of digits.
func group(s string) string {
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}
