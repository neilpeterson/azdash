package heatmap

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/widgets"
)

// ErrShape: the frames aren't a distribution over time.
var ErrShape = errors.New("it needs a time, a bucket and a count")

// maxCols bounds the time grid, so a stray far-future row can't allocate
// without limit.
const maxCols = 100_000

// maxFill is the most numeric buckets gap filling adds (a bin step that
// leaves more holes than this is drawn as it comes).
const maxFill = 1000

// Grid is a distribution over time: counts per time bucket (columns) and
// value bucket (rows).
type Grid struct {
	Start time.Time
	Grain time.Duration
	N     int // time buckets
	// Buckets are bottom first: numeric buckets ascending, text buckets by
	// total, largest first.
	Buckets []Bucket
	Numeric bool
	// Count is the count field's settings (min, max, unit, decimals).
	Count config.FieldConfig
	// Unit is the bucket field's unit (normalized), for y labels.
	Unit string
}

// Bucket is one row of the grid: a value range (numeric) or a label.
type Bucket struct {
	Label  string
	Lo, Hi float64 // numeric: [Lo, Hi)
	Vals   []float64
	Total  float64
}

// Accepts takes a time series whose number fields are the buckets (a
// metrics split) or long KQL frames with a time, a bucket and a count.
func Accepts(fs []frame.Frame) error {
	for _, f := range fs {
		if frame.Long(f) {
			if _, err := longCols(f); err != nil {
				return err
			}
			continue
		}
		_, hasT := f.Field(frame.Time)
		_, hasN := f.Field(frame.Number)
		if !hasT || !hasN {
			return ErrShape
		}
		if f.Meta.Grain <= 0 {
			return frame.ErrNoGrain
		}
	}
	return nil
}

// cols are a long frame's time, bucket and count fields.
type cols struct{ t, b, c int }

// longCols finds a long frame's fields: the first time field, the first
// other string or number field as the bucket (KQL puts the by columns
// first), and the next number field as the count.
func longCols(f frame.Frame) (cols, error) {
	for _, fl := range f.Fields {
		if fl.Config.Nested {
			return cols{}, frame.ErrNested
		}
	}
	c := cols{-1, -1, -1}
	for i, fl := range f.Fields {
		switch {
		case fl.Type == frame.Time:
			if c.t < 0 {
				c.t = i
			}
		case c.b < 0 && (fl.Type == frame.String || fl.Type == frame.Number):
			c.b = i
		case c.c < 0 && fl.Type == frame.Number:
			c.c = i
		}
	}
	if c.t < 0 || c.b < 0 || c.c < 0 {
		return cols{}, ErrShape
	}
	if f.Meta.Grain <= 0 {
		return cols{}, frame.ErrNoGrain
	}
	return c, nil
}

// Read turns frames into a grid on the first frame's grain, starting at
// start truncated to the grain (the earliest row when start is zero).
// Several frames (queries) are joined, a bucket's counts summed; gaps in
// time are 0, and trailing time buckets with no rows are trimmed. Numeric
// buckets (every label a number) go up from the bottom with missing steps
// filled with 0; text buckets are ordered by total, largest at the bottom.
func Read(fs []frame.Frame, start time.Time, fields *config.Fields) (Grid, error) {
	if err := Accepts(fs); err != nil {
		return Grid{}, err
	}
	var g Grid
	for _, f := range fs {
		if f.Meta.Grain > 0 {
			g.Grain = f.Meta.Grain
			break
		}
	}
	if g.Grain <= 0 {
		return g, nil
	}
	if start.IsZero() {
		for _, f := range fs {
			tf, _ := f.Field(frame.Time)
			for i := range tf.Values {
				if t, ok := tf.Time(i); ok && (start.IsZero() || t.Before(start)) {
					start = t
				}
			}
		}
	}
	g.Start = start.Truncate(g.Grain)

	type acc struct {
		label string
		cells map[int]float64
	}
	by := map[string]*acc{}
	var order []string
	last := -1
	put := func(label string, t time.Time, v float64) {
		if t.Before(g.Start) {
			return
		}
		i := int(t.Sub(g.Start) / g.Grain)
		if i >= maxCols {
			return
		}
		a := by[label]
		if a == nil {
			a = &acc{label: label, cells: map[int]float64{}}
			by[label] = a
			order = append(order, label)
		}
		a.cells[i] += v
		last = max(last, i)
	}
	setCount := false
	for _, f := range fs {
		if frame.Long(f) {
			c, _ := longCols(f)
			tf, bf, cf := f.Fields[c.t], f.Fields[c.b], f.Fields[c.c]
			if !setCount {
				g.Count = widgets.Settings(fields, cf)
				g.Unit = render.NormalizeUnit(widgets.Settings(fields, bf).Unit)
				setCount = true
			}
			for r := range f.Len() {
				t, ok := tf.Time(r)
				if !ok {
					continue
				}
				label, ok := bucketLabel(bf, r)
				if !ok {
					continue
				}
				v, _ := cf.Float(r)
				if math.IsNaN(v) {
					v = 0
				}
				put(label, t, v)
			}
			continue
		}
		tf, _ := f.Field(frame.Time)
		for _, fl := range f.Fields {
			if fl.Type != frame.Number {
				continue
			}
			if !setCount {
				g.Count = widgets.Settings(fields, fl)
				setCount = true
			}
			label := widgets.SeriesLabel(fl)
			for r := range fl.Values {
				t, ok := tf.Time(r)
				if !ok {
					continue
				}
				v, ok := fl.Float(r)
				if !ok || math.IsNaN(v) {
					v = 0
				}
				put(label, t, v)
			}
		}
	}
	g.N = last + 1

	g.Numeric = len(order) > 0
	nums := map[string]float64{}
	for _, l := range order {
		x, err := strconv.ParseFloat(strings.TrimSpace(l), 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			g.Numeric = false
			break
		}
		nums[l] = x
	}
	for _, l := range order {
		a := by[l]
		b := Bucket{Label: l, Vals: make([]float64, g.N)}
		for i, v := range a.cells {
			b.Vals[i] = v
			b.Total += v
		}
		if g.Numeric {
			b.Lo, b.Hi = nums[l], nums[l]
		}
		g.Buckets = append(g.Buckets, b)
	}
	if g.Numeric {
		sort.SliceStable(g.Buckets, func(i, j int) bool { return g.Buckets[i].Lo < g.Buckets[j].Lo })
		g.Buckets = fill(g.Buckets, g.N)
	} else {
		sort.SliceStable(g.Buckets, func(i, j int) bool {
			a, b := g.Buckets[i], g.Buckets[j]
			if a.Total != b.Total {
				return a.Total > b.Total
			}
			return a.Label < b.Label
		})
	}
	return g, nil
}

// bucketLabel is row r's bucket: a number's shortest form, or a string
// (an empty one is None). A missing number has no bucket.
func bucketLabel(bf frame.Field, r int) (string, bool) {
	if bf.Type == frame.Number {
		x, ok := bf.Float(r)
		if !ok || math.IsNaN(x) {
			return "", false
		}
		return strconv.FormatFloat(x, 'g', -1, 64), true
	}
	s := ""
	if r < len(bf.Values) {
		s, _ = bf.Values[r].(string)
	}
	if strings.TrimSpace(s) == "" {
		s = "None"
	}
	return s, true
}

// fill sets numeric buckets' upper ends and adds the steps missing between
// them (as zeros), when they sit on a regular step: the smallest gap.
func fill(bs []Bucket, n int) []Bucket {
	if len(bs) < 2 {
		return bs
	}
	step := math.Inf(1)
	for i := 1; i < len(bs); i++ {
		if d := bs[i].Lo - bs[i-1].Lo; d > 0 && d < step {
			step = d
		}
	}
	if math.IsInf(step, 1) {
		return bs
	}
	regular := (bs[len(bs)-1].Lo-bs[0].Lo)/step <= maxFill
	for _, b := range bs {
		k := (b.Lo - bs[0].Lo) / step
		if math.Abs(k-math.Round(k)) > 1e-6 {
			regular = false
		}
	}
	if !regular {
		for i := range bs {
			if i+1 < len(bs) {
				bs[i].Hi = bs[i+1].Lo
			} else {
				bs[i].Hi = float64(bs[i].Lo + step)
			}
		}
		return bs
	}
	k := int(math.Round((bs[len(bs)-1].Lo - bs[0].Lo) / step))
	out := make([]Bucket, k+1)
	for i := range out {
		lo := float64(bs[0].Lo + float64(float64(i)*step))
		out[i] = Bucket{Label: strconv.FormatFloat(lo, 'g', -1, 64), Lo: lo, Hi: float64(lo + step), Vals: make([]float64, n)}
	}
	for _, b := range bs {
		i := int(math.Round((b.Lo - bs[0].Lo) / step))
		out[i].Label, out[i].Lo, out[i].Hi = b.Label, b.Lo, float64(b.Lo+step)
		for j, v := range b.Vals {
			out[i].Vals[j] += v
		}
		out[i].Total += b.Total
	}
	return out
}

// Slice is the grid's time buckets from the one holding start up to end
// (a zoom's preview from its parent's data).
func (g Grid) Slice(start, end time.Time) Grid {
	if g.Grain <= 0 {
		return g
	}
	i0 := max(0, min(g.N, int(math.Floor(float64(start.Sub(g.Start))/float64(g.Grain)))))
	i1 := max(i0, min(g.N, int(math.Ceil(float64(end.Sub(g.Start))/float64(g.Grain)))))
	out := g
	out.Start = g.Start.Add(time.Duration(i0) * g.Grain)
	out.N = i1 - i0
	out.Buckets = make([]Bucket, len(g.Buckets))
	for i, b := range g.Buckets {
		b.Vals = append([]float64(nil), b.Vals[i0:i1]...)
		b.Total = 0
		for _, v := range b.Vals {
			b.Total += v
		}
		out.Buckets[i] = b
	}
	return out
}

// View is a grid fitted to the screen: buckets merged so at most rows
// remain, and time buckets summed k at a time so at most cols remain.
type View struct {
	Buckets []Bucket // merged; Vals has one value per column
	K       int      // time buckets per column
	M       int      // columns
	Max     float64  // the largest cell
}

// Fit merges neighboring buckets (in display order) and time buckets.
func (g Grid) Fit(rows, cols int) View {
	rows, cols = max(1, rows), max(1, cols)
	v := View{K: max(1, (g.N+cols-1)/cols)}
	v.M = (g.N + v.K - 1) / v.K
	per := max(1, (len(g.Buckets)+rows-1)/rows)
	for i := 0; i < len(g.Buckets); i += per {
		grp := g.Buckets[i:min(len(g.Buckets), i+per)]
		b := Bucket{Label: grp[0].Label, Lo: grp[0].Lo, Hi: grp[len(grp)-1].Hi, Vals: make([]float64, v.M)}
		if len(grp) > 1 && !g.Numeric {
			b.Label += " +" + strconv.Itoa(len(grp)-1)
		}
		for _, s := range grp {
			for j, x := range s.Vals {
				b.Vals[j/v.K] += x
			}
			b.Total += s.Total
		}
		for _, x := range b.Vals {
			v.Max = math.Max(v.Max, x)
		}
		v.Buckets = append(v.Buckets, b)
	}
	return v
}
