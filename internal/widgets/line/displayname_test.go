package line

import (
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/widgets"
)

func sp(s string) *string { return &s }

// TestDisplayName (#211): a field's displayName names its series in the
// legend and the hover readout; ${value} is each split series' value (empty
// unsplit); an override renames one field; a query label doesn't replace
// it.
func TestDisplayName(t *testing.T) {
	w := data.PresetWindow("1h", now)
	def := func(n string) *config.Fields { return &config.Fields{Defaults: config.FieldConfig{DisplayName: sp(n)}} }

	s := toSeries(frames(w, map[string][]float64{"Pass": {5}, "Fail": {2}, "": {1}}, "result")[0], def("${value} runs"))
	if s.name("Pass") != "Pass runs" || s.name("Fail") != "Fail runs" || s.name("none") != "None runs" {
		t.Errorf("value split: %v", s.Labels)
	}
	s = toSeries(frames(w, map[string][]float64{"2XX": {5}, "4xx": {2}, "": {1}}, "code")[0], def("${value} responses"))
	if s.name("2xx") != "2xx responses" || s.name("4xx") != "4xx responses" || s.name("other") != "None responses" {
		t.Errorf("status split: %v", s.Labels)
	}
	s = toSeries(frames(w, map[string][]float64{"x": {1, 2}}, "")[0], def("calls${value}"))
	if s.name("total") != "calls" {
		t.Errorf("unsplit: ${value} is empty: %v", s.Labels)
	}
	ov := &config.Fields{Overrides: []config.FieldOverride{{Match: "Requests", FieldConfig: config.FieldConfig{DisplayName: sp("hits")}}}}
	if s = toSeries(frames(w, map[string][]float64{"x": {1, 2}}, "")[0], ov); s.name("total") != "hits" {
		t.Errorf("override: %v", s.Labels)
	}
	if s = relabel(s, "A"); s.name("total") != "hits" {
		t.Errorf("a query label replaced displayName: %v", s.Labels)
	}

	// drawn: the legend and the hover readout use it
	p := New(config.Pane{Title: "jobs", Type: "line", Fields: def("${value} runs")})
	p.SetData(w, frames(w, map[string][]float64{"Pass": {5, 6, 7}, "Fail": {2, 1, 3}}, "result"), nil)
	for _, ctx := range []widgets.DrawContext{{Window: w, Hover: -1}, {Window: w, Hover: 0.5, Inspect: true}} {
		out := draw(p, ctx)
		if n := strings.Count(out, "Pass runs"); n < 1 || (ctx.Inspect && n < 2) {
			t.Errorf("legend/hover (inspect %v):\n%s", ctx.Inspect, out)
		}
	}
}

// TestDisplayNameHidden (#211): displayName "" hides a series' name but
// keeps its swatch, and hidden names in a combined chart aren't told apart
// with a query's short name.
func TestDisplayNameHidden(t *testing.T) {
	w := data.PresetWindow("1h", now)
	hide := &config.Fields{Defaults: config.FieldConfig{DisplayName: sp("")}}
	p := New(config.Pane{Title: "jobs", Type: "line", Fields: hide})
	p.SetData(w, frames(w, map[string][]float64{"x": {1, 2, 3}}, ""), nil)
	out := draw(p, widgets.DrawContext{Window: w, Hover: -1})
	var legend string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "peak") {
			legend = l
		}
	}
	if strings.Contains(legend, "Requests") || !strings.Contains(legend, "━━  6") {
		t.Errorf("hidden name, swatch and value stay:\n%s", out)
	}

	p = New(config.Pane{Type: "line", Fields: hide, Queries: []config.Query{query("a", ""), query("b", "")}})
	p.SetData(w, append(frames(w, map[string][]float64{"x": {1, 2}}, ""), frames(w, map[string][]float64{"x": {3, 4}}, "")...), nil)
	s, _, _ := p.series(widgets.DrawContext{Window: w})
	if s.Labels["1:total"] != "" || s.Labels["2:total"] != "" {
		t.Errorf("combined hidden names: %v", s.Labels)
	}
}
