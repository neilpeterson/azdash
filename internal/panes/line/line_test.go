package line

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
	"github.com/neilpeterson/azdash/internal/panes"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/render/chart"
	"github.com/neilpeterson/azdash/internal/theme"
)

const res = "/subscriptions/s/resourceGroups/g/providers/Microsoft.ApiManagement/service/apim"

// now is a fixed clock, and TestMain fixes the time zone, so the axis labels
// are the same on every run (the 4h window ends at 3 PM UTC: 12 PM to 2 PM).
var now = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	time.Local = time.UTC
	os.Exit(m.Run())
}

func fake(split bool, agg string) (*Pane, data.Window) {
	m := &config.MetricSpec{Resource: res, Name: "Requests", Aggregation: agg}
	if split {
		m.Split = "GatewayResponseCodeCategory"
	}
	p := New(config.Pane{Title: "apim", Type: "line", Metric: m}, nil)
	w := data.PresetWindow("4h", now)
	v, e := make([]float64, 48), make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 30000*math.Sin(float64(i)/4)
		e[i] = 9000 + 6000*math.Sin(float64(i)/2)
	}
	dims := map[string][]float64{"total": v}
	if split {
		dims = map[string][]float64{"2xx": v, "4xx": e}
	}
	p.SetResult(w, frames(w, dims, m.Split), nil)
	return p, w
}

// frames is a metrics connection's answer: a time field and one number
// field per key, labeled with the split's value.
func frames(w data.Window, dims map[string][]float64, split string) []frame.Frame {
	f := frame.Frame{Meta: frame.Meta{Fetched: now, Grain: w.Grain}}
	n := 0
	for _, v := range dims {
		n = len(v)
	}
	times := make([]any, n)
	for i := range times {
		times[i] = w.Start.Add(time.Duration(i) * w.Grain)
	}
	f.Fields = append(f.Fields, frame.Field{Name: "time", Type: frame.Time, Values: times})
	for k, v := range dims {
		vals := make([]any, len(v))
		for i, x := range v {
			vals[i] = x
		}
		fl := frame.Field{Name: "Requests", Type: frame.Number, Values: vals, Config: frame.FieldConfig{Unit: "Count"}}
		if split != "" {
			fl.Labels = map[string]string{split: k}
		}
		f.Fields = append(f.Fields, fl)
	}
	return []frame.Frame{f}
}

func draw(p *Pane, ctx panes.DrawContext) string {
	c := render.NewCanvas(90, 20)
	if ctx.Theme.Name == "" {
		ctx.Theme = theme.Default
	}
	if ctx.Now.IsZero() {
		ctx.Now = now.Add(time.Hour)
	}
	p.Draw(c, render.Rect{W: 90, H: 20}, ctx)
	return c.Plain()
}

func TestStyles(t *testing.T) {
	for _, st := range chart.Names {
		p, w := fake(true, "")
		out := draw(p, panes.DrawContext{Window: w, Style: st, Hover: -1, Hotkey: 1})
		want := st
		if st == "pixels" {
			want = "pixels (no kitty graphics → blocks)"
		}
		for _, s := range []string{want + " · apim · apim", "Requests (sum) by GatewayResponseCodeCategory", "2xx", "4xx", "peak", "12 PM", "2 PM", "UTC+00:00"} {
			if !strings.Contains(out, s) {
				t.Errorf("%s: missing %q\n%s", st, s, out)
			}
		}
	}
}

func TestHoverAndZoomPreview(t *testing.T) {
	p, w := fake(false, "")
	out := draw(p, panes.DrawContext{Window: w, Style: "braille", Hover: 0.5, Inspect: true})
	if !strings.Contains(out, "per 5m") {
		t.Errorf("tooltip missing\n%s", out)
	}
	if p.Graph().Empty() {
		t.Error("graph rect not recorded")
	}
	tm, ok := p.TimeAt(0.5)
	z := data.ZoomWindow(tm, tm.Add(time.Hour))
	out = draw(p, panes.DrawContext{Window: z, Parent: &w, Style: "blocks", Hover: -1})
	if !ok || strings.Contains(out, "loading") || !strings.Contains(out, "Requests") {
		t.Errorf("zoom preview should slice the parent's data\n%s", out)
	}
}

func TestStates(t *testing.T) {
	p := New(config.Pane{Title: "fd", Type: "line", Metric: &config.MetricSpec{Resource: res, Name: "RequestCount"}}, nil)
	w := data.PresetWindow("1h", now)
	if out := draw(p, panes.DrawContext{Window: w, Style: "blocks", Hover: -1}); !strings.Contains(out, "loading 1h from Azure Monitor") {
		t.Error(out)
	}
	p.SetResult(w, nil, errString("no read access to apim"))
	if out := draw(p, panes.DrawContext{Window: w, Style: "blocks", Hover: -1}); !strings.Contains(out, "error: no read access to apim") {
		t.Error(out)
	}
	q, w2 := fake(false, "")
	q.SetResult(w2, nil, &data.Delayed{Wait: time.Minute})
	if out := draw(q, panes.DrawContext{Window: w2, Style: "blocks", Hover: -1}); !strings.Contains(out, "refresh delayed") || strings.Contains(out, "loading") {
		t.Errorf("throttle should keep data\n%s", out)
	}
}

func TestScale(t *testing.T) {
	if s := scale("sum", render.UnitCount, 100, 950); s.Lo != 0 || s.Top < 950 {
		t.Errorf("sum: %+v", s)
	}
	if s := scale("avg", render.UnitMs, 180, 220); s.Lo == 0 || s.Lo > 180 || s.Top < 220 {
		t.Errorf("avg ms should fit the data: %+v", s)
	}
	if s := scale("avg", render.UnitPercent, 97, 99.9); s.Top > 100 || s.Lo < 0 {
		t.Errorf("percent bounds: %+v", s)
	}
}

// TestValueLines: a value split draws one line per value in the pane's
// theme, largest first and filled, with values past MaxValues summed into
// "other".
func TestValueLines(t *testing.T) {
	dims := map[string][]float64{}
	for i, k := range []string{"eastus", "westus", "northeurope", "japaneast", "brazilsouth", "uksouth", "none"} {
		dims[k] = []float64{float64(100 - i*10), float64(100 - i*10)}
	}
	s := Series{Grain: time.Minute, Dims: dims, ByValue: true}
	ls := valueLines(s, theme.Default)
	if len(ls) != MaxValues+1 || ls[0].Key != "eastus" || !ls[0].Fill || ls[1].Fill || ls[MaxValues].Key != OtherKey {
		t.Fatalf("lines: %+v", ls)
	}
	if got := ls[MaxValues].Vals[0]; got != 50+40 {
		t.Errorf("other sums the rest: %v", got)
	}
	if ls[0].G != theme.Default.G || ls[1].G[0] != theme.Default.G.At(1) {
		t.Error("colors come from the theme's gradient")
	}
	other := theme.Named[1]
	if valueLines(s, other)[2].G == ls[2].G {
		t.Error("colors change with the theme")
	}
	seen := map[render.RGB]bool{}
	for _, l := range ls[:MaxValues] {
		if seen[l.G.At(0.15)] {
			t.Errorf("two series share a color: %v", l.G.At(0.15))
		}
		seen[l.G.At(0.15)] = true
	}
	if len(valueLines(Series{Dims: map[string][]float64{"Pass": {1}}, ByValue: true}, theme.Default)) != 1 {
		t.Error("a single value is one line")
	}

	p, w := fake(false, "sum")
	p.spec.Metric.Split = "Location"
	p.SetResult(w, frames(w, map[string][]float64{"eastus": {5, 6, 7}, "westus": {1, 2, 3}}, "Location"), nil)
	out := draw(p, panes.DrawContext{Window: w, Style: "braille"})
	if !strings.Contains(out, "eastus") || !strings.Contains(out, "westus") || strings.Contains(out, "None") {
		t.Errorf("legend names the values:\n%s", out)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
