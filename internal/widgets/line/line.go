// Package line is the line chart widget: time series, optionally split by
// a label, from one or more queries, drawn in any chart style.
package line

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/render/chart"
	"github.com/neilpeterson/azdash/internal/theme"
	"github.com/neilpeterson/azdash/internal/widgets"
)

const (
	yw     = 6 // y-axis label width
	gutter = 8 // right-side room for last-value tags
)

// Options are the line widget's own settings (none yet).
type Options struct{}

// Kind declares the line widget.
var Kind = widgets.Kind{
	Type:      "line",
	Summary:   "line: time series from metrics queries, or logs queries that bin time by _grain, on one chart; a split draws one line per value (status classes colored 2xx/4xx/5xx)",
	Options:   func() any { return &Options{} },
	Schema:    json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
	Accepts:   Accepts,
	New:       func(spec config.Pane) (widgets.Widget, error) { return New(spec), nil },
	MinHeight: 16,
	MinWidth:  48,
	Data:      true,
}

// Accepts takes time series: every frame needs a time field and a grain. A
// long frame (KQL rows) must also fit the pivot (frame.ShapeOf).
func Accepts(fs []frame.Frame) error {
	for _, f := range fs {
		if frame.Long(f) {
			if _, err := frame.ShapeOf(f); err != nil {
				return err
			}
			continue
		}
		if _, ok := f.Field(frame.Time); !ok || f.Meta.Grain <= 0 {
			return errors.New("it isn't a time series")
		}
	}
	return nil
}

// Pane is a line chart.
type Pane struct {
	spec    config.Pane
	results widgets.Results
	conv    map[string]converted   // frames read as series, per window
	windows map[string]data.Window // each window's span, for the pivot's grid
	arrived map[string]time.Time   // first data per window, for the draw-in

	graph render.Rect
	tm    chart.Time
}

// converted remembers the series read from a window's frames.
type converted struct {
	from *frame.Frame
	s    Series
}

// New builds a line widget.
func New(spec config.Pane) *Pane {
	return &Pane{
		spec:    spec,
		results: widgets.Results{},
		conv:    map[string]converted{},
		windows: map[string]data.Window{},
		arrived: map[string]time.Time{},
	}
}

func (p *Pane) Key(string) bool         { return false }
func (p *Pane) Mouse(tea.MouseMsg) bool { return false }
func (p *Pane) Hints() []widgets.Hint   { return nil }
func (p *Pane) Graph() render.Rect      { return p.graph }
func (p *Pane) TimeAt(f float64) (time.Time, bool) {
	if p.tm.N == 0 {
		return time.Time{}, false
	}
	return p.tm.At(f), true
}

// SetData stores a window's frames.
func (p *Pane) SetData(w data.Window, fs []frame.Frame, err error) {
	if _, ok := p.arrived[w.Key]; !ok && fs != nil {
		p.arrived[w.Key] = time.Now()
	}
	p.windows[w.Key] = w
	p.results.Set(w.Key, fs, err)
}

// read returns window k's frames as a series (converted once per fetch).
func (p *Pane) read(k string, fs []frame.Frame) Series {
	var from *frame.Frame
	if len(fs) > 0 {
		from = &fs[0]
	}
	if c, ok := p.conv[k]; ok && c.from == from {
		return c.s
	}
	ss := make([]Series, len(fs))
	for i, f := range fs {
		if frame.Long(f) { // KQL rows: pivot onto the window's grid
			pf, err := frame.Pivot(f, p.windows[k].Start)
			if err != nil {
				pf = frame.Frame{Meta: f.Meta}
			}
			f = pf
		}
		ss[i] = toSeries(f, p.spec.Fields)
	}
	var s Series
	if len(ss) == 1 {
		s = ss[0]
	} else {
		s = combine(ss)
	}
	p.conv[k] = converted{from, s}
	return s
}

// Arrived returns when the window's first data landed (for the app's
// animation ticks).
func (p *Pane) Arrived(w data.Window) time.Time { return p.arrived[w.Key] }

// order and colors of split series, back to front.
var order = []string{"2xx", "3xx", "1xx", "other", "4xx", "5xx"}

var labels = map[string]string{"other": "None"}

func (p *Pane) lines(s Series, t theme.Theme) []chart.Line {
	if !s.Split {
		v := s.Dims["total"]
		if v == nil {
			return nil
		}
		return []chart.Line{{Key: "total", Label: s.Labels["total"], Vals: v, G: t.G, Fill: true}}
	}
	if s.ByValue {
		return valueLines(s, t)
	}
	col := map[string]render.Gradient{
		"2xx": t.G, "3xx": render.Flat(render.C3xx), "1xx": render.Flat(render.Other),
		"other": render.Flat(render.Other), "4xx": render.Flat(t.C4), "5xx": render.Flat(t.C5),
	}
	var out []chart.Line
	for _, k := range order {
		if v, ok := s.Dims[k]; ok {
			l := labels[k]
			if l == "" {
				l = k
			}
			out = append(out, chart.Line{Key: k, Label: l, Vals: v, G: col[k], Fill: k == "2xx"})
		}
	}
	// The first line fills: if there is no 2xx, the back-most line does.
	if len(out) > 0 && out[0].Key != "2xx" {
		out[0].Fill = true
	}
	return out
}

// MaxValues is how many values of a non-status split get their own line;
// the rest are summed into one "other" line.
const MaxValues = widgets.MaxCategories

// OtherKey is the line for the values past MaxValues.
const OtherKey = "\x00other"

// valueLines draws a split by a dimension's own values, colored by the
// shared categorical palette: the largest (by total) at the back and
// filled, and any values past MaxValues summed into a muted "other" line.
func valueLines(s Series, t theme.Theme) []chart.Line {
	type kv struct {
		k   string
		v   []float64
		sum float64
	}
	var all []kv
	for k, v := range s.Dims {
		all = append(all, kv{k, v, chart.Sum(v)})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].sum != all[j].sum {
			return all[i].sum > all[j].sum
		}
		return all[i].k < all[j].k
	})
	var rest []float64
	if len(all) > MaxValues {
		for _, e := range all[MaxValues:] {
			if rest == nil {
				rest = make([]float64, len(e.v))
			}
			for i, x := range e.v {
				if i < len(rest) {
					rest[i] += x
				}
			}
		}
		all = all[:MaxValues]
	}
	var out []chart.Line
	pal := widgets.Categorical(t, len(all))
	for i, e := range all {
		g := pal[i]
		label := e.k
		if l, ok := s.Labels[e.k]; ok {
			label = l
		} else if label == "none" {
			label = "None"
		}
		out = append(out, chart.Line{Key: e.k, Label: label, Vals: e.v, G: g, Fill: i == 0})
	}
	if rest != nil {
		out = append(out, chart.Line{Key: OtherKey, Label: "other", Vals: rest, G: render.Flat(widgets.Other(t))})
	}
	return out
}

// series picks the data for the window: its own, else the parent's sliced
// (instant zoom preview).
func (p *Pane) series(ctx widgets.DrawContext) (Series, widgets.Entry, bool) {
	e, ok := p.results[ctx.Window.Key]
	if ok && e.Frames != nil {
		return p.read(ctx.Window.Key, e.Frames), e, true
	}
	if ctx.Parent != nil {
		if pe, ok := p.results[ctx.Parent.Key]; ok && pe.Frames != nil {
			return p.read(ctx.Parent.Key, pe.Frames).Slice(ctx.Window.Start, ctx.Window.End), widgets.Entry{}, true
		}
	}
	return Series{}, e, false
}

// Draw renders the legend, chart, tags, axes and hover overlay.
func (p *Pane) Draw(c *render.Canvas, r render.Rect, ctx widgets.DrawContext) {
	style := ctx.Style
	pixels := style == "pixels" && ctx.Pixels != nil && ctx.Pixels.Enabled
	title := style
	if style == "pixels" && !pixels {
		title = "pixels (no kitty graphics → blocks)"
	}
	in := c.Box(r, ctx.Hotkey, widgets.Title(title, p.spec.Title, ctx.Name()), p.caption(ctx))
	widgets.Border(c, r, ctx)
	p.graph, p.tm = render.Rect{}, chart.Time{}

	// three blank columns inside each side; in a full-height pane a blank row
	// under the title, then the legend, then a blank row before the chart
	side, legendY := 3, in.Y+1
	gr := render.Rect{X: in.X + yw + 3, Y: in.Y + 3, W: in.W - yw - 5 - gutter, H: in.H - 5}
	axisY := gr.Y + gr.H + 1
	if in.H < 12 { // compact: no spacer rows
		legendY = in.Y
		gr.Y, gr.H = in.Y+1, in.H-2
		axisY = gr.Y + gr.H
	}
	if gr.W < 4 || gr.H < 2 {
		return
	}

	s, e, ok := p.series(ctx)
	if widgets.Waiting(c, in, ctx, ok, e.Err) {
		return
	}
	lines := p.lines(s, ctx.Theme)
	if len(lines) == 0 || s.N() == 0 {
		widgets.Center(c, in, "no data for this range", render.Dim)
		return
	}
	if e.Err != nil {
		c.Text(in.X+side, legendY+1, render.Clip(staleText(e.Err), in.W-2*side), render.Accent, false)
	}
	p.graph = gr
	p.tm = chart.Time{Start: s.Start, Grain: s.Grain, N: s.N()}
	unit := render.NormalizeUnit(s.Unit)

	// legend: swatch, name, total (sum) or peak
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, l := range lines {
		for _, v := range l.Vals {
			mn, mx = math.Min(mn, v), math.Max(mx, v)
		}
	}
	peak := "peak " + render.Value(mx, unit)
	if unit == render.UnitCount && s.Agg == "sum" {
		peak += "/" + render.Grain(s.Grain)
	}
	rank := map[string]int{"total": 0, "2xx": 0, "4xx": 1, "5xx": 2, "3xx": 3, "other": 4, "1xx": 5}
	legend := append([]chart.Line(nil), lines...)
	if !s.ByValue { // value splits are already largest first
		sort.SliceStable(legend, func(i, j int) bool { return rank[legend[i].Key] < rank[legend[j].Key] })
	}
	var entries []chart.LegendEntry
	for _, l := range legend {
		v := render.Value(chart.Sum(l.Vals), unit)
		if s.Agg != "sum" && s.Agg != "count" {
			v = render.Value(last(l.Vals), unit)
		}
		entries = append(entries, chart.LegendEntry{Label: l.Label, Value: v, Color: l.G.At(0.15)})
	}
	chart.Legend(c, in.X+side, legendY, in.X+in.W-render.Width(peak)-side-2, entries)
	c.RightText(in.X+in.W-side, legendY, peak, render.Dim, false)

	sc := scale(s.Agg, unit, mn, mx)
	chart.Axis(c, gr, gr.X-2, sc, unit)

	var tops [][]int
	drawn := false
	if pixels { // no draw-in: each frame would be a new image
		tops, drawn = ctx.Pixels.Draw(c, ctx.ID, gr, lines, sc, ctx.OnScreen)
	}
	if !drawn {
		st := chart.ByName(style)
		grown := make([]chart.Line, len(lines))
		copy(grown, lines)
		if at, ok := p.arrived[ctx.Window.Key]; ok && !pixels {
			for i := range grown {
				grown[i].Vals = chart.Grow(grown[i].Vals, sc.Lo, ctx.Now.Sub(at))
			}
		}
		tops = st.Draw(c, gr, grown, sc)
	}
	chart.TimeAxis(c, gr, axisY, in.X+in.W-1, p.tm)

	// last-value tags: the main series and 4xx only, to stay uncluttered
	used := map[int]bool{}
	for li := len(lines) - 1; li >= 0; li-- {
		l := lines[li]
		if li >= len(tops) || len(tops[li]) == 0 || chart.Sum(l.Vals) == 0 || (li != 0 && l.Key != "4xx") {
			continue
		}
		top := tops[li][len(tops[li])-1]
		chart.Tag(c, gr.X+gr.W+1, gr, top, render.Value(last(l.Vals), unit), l.G.At(float64(top)/float64(gr.H*4)), used)
	}
	if ctx.Drag != nil {
		chart.Selection(c, gr, ctx.Drag[0], ctx.Drag[1], p.tm, ctx.Theme.G[0])
	} else if ctx.Hover >= 0 && ctx.Inspect {
		box := chart.Overlay(c, gr, ctx.Hover, p.tm, lines, tops, unit)
		if pixels && ctx.Occlude != nil && !box.Empty() {
			ctx.Occlude(box)
		}
	}
}

// caption is the queries' captions, ending "(truncated)" when a query hit
// its row cap (the series may be missing rows).
func (p *Pane) caption(ctx widgets.DrawContext) string {
	s := ctx.Caption()
	key := ctx.Window.Key
	if e, ok := p.results[key]; !ok || e.Frames == nil {
		if ctx.Parent == nil {
			return s
		}
		key = ctx.Parent.Key
	}
	for _, f := range p.results[key].Frames {
		if f.Meta.Capped > 0 {
			return s + " (truncated)"
		}
	}
	return s
}

// scale picks the y-axis: 0-based for counts, sums and bytes; fitted to the
// data for avg/min/max of time and percent metrics, and for "last" (a KQL
// column whose aggregation its name doesn't say).
func scale(agg, unit string, mn, mx float64) chart.Scale {
	fit := agg == "last" || (agg == "avg" || agg == "min" || agg == "max") &&
		(unit == render.UnitMs || unit == render.UnitSeconds || unit == render.UnitPercent)
	if fit {
		lo, step := render.NiceRange(mn, mx, unit == render.UnitPercent)
		return chart.Scale{Lo: lo, Top: lo + 4*step}
	}
	top, _ := render.NiceZero(mx)
	return chart.Scale{Lo: 0, Top: top}
}

func last(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	return v[len(v)-1]
}

func staleText(err error) string {
	if data.DelayOf(err) > 0 {
		return "refresh delayed"
	}
	return "refresh failed: " + err.Error()
}

// Has reports whether the pane has data for window key k.
func (p *Pane) Has(k string) bool { e, ok := p.results[k]; return ok && e.Frames != nil }
