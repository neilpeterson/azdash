package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Width is the display width of s in cells (one per rune; termetry only uses
// single-width glyphs).
func Width(s string) int { return len([]rune(s)) }

// Clip shortens s to n cells, ending with "…" when cut.
func Clip(s string, n int) string {
	rs := []rune(strings.ReplaceAll(s, "\n", " "))
	if n <= 0 {
		return ""
	}
	if len(rs) > n {
		if n == 1 {
			return "…"
		}
		return string(rs[:n-1]) + "…"
	}
	return string(rs)
}

// Num formats a count compactly: 1.23B, 4.56M, 7.8k, else a whole number.
func Num(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 1e9:
		return fmt.Sprintf("%.2fB", v/1e9)
	case a >= 1e6:
		return fmt.Sprintf("%.2fM", v/1e6)
	case a >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	case a > 0 && a < 10 && v != math.Trunc(v):
		return fmt.Sprintf("%.1f", v)
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

// Axis is Num without trailing zeros (200k, 1.5M).
func Axis(v float64) string {
	s := Num(v)
	for _, suf := range []string{"k", "M", "B"} {
		s = strings.Replace(s, ".00"+suf, suf, 1)
		s = strings.Replace(s, ".0"+suf, suf, 1)
	}
	return s
}

// Units, as Azure Monitor reports them, normalized.
const (
	UnitCount       = "count"
	UnitBytes       = "bytes"
	UnitSeconds     = "seconds"
	UnitMs          = "ms"
	UnitPercent     = "percent"
	UnitRatio       = "ratio" // 0–1, shown as a percent
	UnitBytesPerSec = "bytes/s"
	UnitCountPerSec = "count/s"
)

// NormalizeUnit maps Azure's unit names (Count, MilliSeconds, …) and the
// dashboard file's `unit:` values to the constants above.
func NormalizeUnit(u string) string {
	switch strings.ToLower(strings.ReplaceAll(u, " ", "")) {
	case "milliseconds", "ms", "millisecond":
		return UnitMs
	case "seconds", "s", "second":
		return UnitSeconds
	case "percent", "%", "percentage":
		return UnitPercent
	case "ratio":
		return UnitRatio
	case "bytes", "byte", "b":
		return UnitBytes
	case "bytespersecond", "bytes/s", "b/s":
		return UnitBytesPerSec
	case "countpersecond", "count/s", "/s":
		return UnitCountPerSec
	default:
		return UnitCount
	}
}

// Value formats v in its unit: 182 ms, 1.2 s, 99.5%, 3.4 MB, 12k.
func Value(v float64, unit string) string {
	switch unit {
	case UnitMs:
		if math.Abs(v) >= 1000 {
			return trimZero(fmt.Sprintf("%.1f", v/1000)) + " s"
		}
		return fmt.Sprintf("%.0f ms", v)
	case UnitSeconds:
		if math.Abs(v) < 1 && v != 0 {
			return fmt.Sprintf("%.0f ms", v*1000)
		}
		return trimZero(fmt.Sprintf("%.1f", v)) + " s"
	case UnitPercent:
		return trimZero(fmt.Sprintf("%.1f", v)) + "%"
	case UnitRatio:
		return Value(v*100, UnitPercent)
	case UnitBytes:
		return Bytes(v)
	case UnitBytesPerSec:
		return Bytes(v) + "/s"
	case UnitCountPerSec:
		return Num(v) + "/s"
	}
	return Num(v)
}

// ValueDecimals is Value with a fixed number of decimals (decimals < 0 is
// Value's automatic rules). The unit picks the scale as Value does (ms
// become s at 1000, bytes step by 1024, counts by k, M, B); decimals then
// sets the digits after the point, zeros kept: 99.50%, 1.20 s, 3 MB.
func ValueDecimals(v float64, unit string, decimals int) string {
	if decimals < 0 {
		return Value(v, unit)
	}
	f := func(x float64) string { return strconv.FormatFloat(x, 'f', decimals, 64) }
	switch unit {
	case UnitMs:
		if math.Abs(v) >= 1000 {
			return f(v/1000) + " s"
		}
		return f(v) + " ms"
	case UnitSeconds:
		if math.Abs(v) < 1 && v != 0 {
			return f(v*1000) + " ms"
		}
		return f(v) + " s"
	case UnitPercent:
		return f(v) + "%"
	case UnitRatio:
		return f(v*100) + "%"
	case UnitBytes:
		return bytesDecimals(v, f)
	case UnitBytesPerSec:
		return bytesDecimals(v, f) + "/s"
	case UnitCountPerSec:
		return numDecimals(v, f) + "/s"
	}
	return numDecimals(v, f)
}

// numDecimals is Num's compact scale with f's digits: 1.2346M, 7.8k, 12.00.
func numDecimals(v float64, f func(float64) string) string {
	a := math.Abs(v)
	switch {
	case a >= 1e9:
		return f(v/1e9) + "B"
	case a >= 1e6:
		return f(v/1e6) + "M"
	case a >= 1e3:
		return f(v/1e3) + "k"
	}
	return f(v)
}

// bytesDecimals is Bytes with f's digits.
func bytesDecimals(v float64, f func(float64) string) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for math.Abs(v) >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return f(v) + " " + units[i]
}

// AxisValue is Value for axis labels (shorter: no space before the unit).
func AxisValue(v float64, unit string) string {
	switch unit {
	case UnitCount, "":
		return Axis(v)
	case UnitCountPerSec:
		return Axis(v) + "/s"
	}
	return strings.ReplaceAll(Value(v, unit), " ", "")
}

// Bytes formats a byte count with binary multiples.
func Bytes(v float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for math.Abs(v) >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f B", v)
	}
	return trimZero(fmt.Sprintf("%.1f", v)) + " " + units[i]
}

func trimZero(s string) string { return strings.TrimSuffix(s, ".0") }

// Grain formats a bucket size: 5m, 1h, 1d.
func Grain(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

// Dur formats a span: 12m, 3.5h, 2.0d.
func Dur(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%.1fd", d.Hours()/24)
	case d >= 2*time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

// Window formats a time window in local time with its length.
func Window(a, b time.Time) string {
	a, b = a.Local(), b.Local()
	l := "3:04 PM"
	if b.Sub(a) > 20*time.Hour {
		l = "Jan 2 3:04 PM"
	}
	return a.Format(l) + " → " + b.Format(l) + "  (" + Dur(b.Sub(a)) + ")"
}

// NiceZero returns a 0-based axis with 4 round steps covering mx, like
// Azure: the top is at least 2% above the max.
func NiceZero(mx float64) (top, step float64) {
	if mx <= 0 {
		return 4, 1
	}
	step = niceStep(mx * 1.02 / 4)
	return 4 * step, step
}

// NiceRange returns an axis [lo, lo+4*step] with round steps that fits
// [mn, mx], for averages of latency and percentages; percent axes stay
// within 0..100.
func NiceRange(mn, mx float64, percent bool) (lo, step float64) {
	if mx <= mn {
		mx = mn + math.Max(1, math.Abs(mn)*0.1)
	}
	pad := (mx - mn) * 0.05
	mn, mx = mn-pad, mx+pad
	if percent && mx > 100 {
		// the padding never carries a percent axis past 100 (#142): a 99%
		// peak would otherwise need a step of 50 and a 0–200% axis
		mx = math.Max(100, mx-pad)
	}
	if mn < 0 && (percent || mn+pad >= 0) {
		mn = 0
	}
	for _, try := range []float64{1, 1.5, 2, 3} {
		step = niceStep((mx - mn) / 4 * try)
		lo = math.Floor(mn/step) * step
		if lo+4*step >= mx {
			break
		}
	}
	if percent && lo+4*step > 100 {
		lo = math.Max(0, 100-4*step)
	}
	return lo, step
}

// niceStep rounds x up to 1, 2, 2.5 or 5 × a power of ten.
func niceStep(x float64) float64 {
	if x <= 0 {
		return 1
	}
	mag := math.Pow(10, math.Floor(math.Log10(x)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*mag >= x*0.9999 {
			return m * mag
		}
	}
	return 10 * mag
}
