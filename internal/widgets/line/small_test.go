package line

import (
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/widgets"
)

// smallPane is a CPU chart in cores: two series between 0.03 and 0.13.
func smallPane(fields *config.Fields) (*Pane, data.Window) {
	w := data.PresetWindow("1h", now)
	p := New(config.Pane{Title: "cpu", Type: "line", Fields: fields})
	p.SetData(w, agg(frames(w, map[string][]float64{
		"kube-system": {0.05, 0.09, 0.12, 0.11, 0.13},
		"apps":        {0.03, 0.04, 0.05, 0.04, 0.03},
	}, "namespace"), "avg", ""), nil)
	return p, w
}

// axisLabels is a drawing's y-axis labels, top down: what the label
// column holds besides borders and the legend's swatches.
func axisLabels(out string) []string {
	var ls []string
	for _, l := range strings.Split(axis(out), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "│"))
		if l != "" && !strings.ContainsAny(l, "─━╭╰") {
			ls = append(ls, l)
		}
	}
	return ls
}

// TestSmallValues (#251): a chart of values between 0.03 and 0.13 labels
// its axis with distinct values at the same decimals, and its legend and
// last-value tag aren't rounded to 0.1.
func TestSmallValues(t *testing.T) {
	p, w := smallPane(nil)
	out := draw(p, widgets.DrawContext{Window: w, Hover: -1})
	if got := strings.Join(axisLabels(out), " "); got != "0.20 0.15 0.10 0.05 0" {
		t.Errorf("axis: %q\n%s", got, out)
	}
	for _, want := range []string{"kube-system 0.13", "apps 0.03", "◂0.13", "peak 0.13"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	hover := draw(p, widgets.DrawContext{Window: w, Hover: 1, Inspect: true})
	if !strings.Contains(hover, "0.13") || !strings.Contains(hover, "0.03") {
		t.Errorf("tooltip:\n%s", hover)
	}
}

// TestSmallValuesDecimals (#251): a field's decimals setting wins over the
// automatic choice in the axis, legend, tag and tooltip.
func TestSmallValuesDecimals(t *testing.T) {
	three := 3
	p, w := smallPane(&config.Fields{Defaults: config.FieldConfig{Decimals: &three}})
	out := draw(p, widgets.DrawContext{Window: w, Hover: -1})
	if got := strings.Join(axisLabels(out), " "); got != "0.200 0.150 0.100 0.050 0" {
		t.Errorf("axis: %q\n%s", got, out)
	}
	for _, want := range []string{"kube-system 0.130", "apps 0.030", "◂0.130", "peak 0.130"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if hover := draw(p, widgets.DrawContext{Window: w, Hover: 1, Inspect: true}); !strings.Contains(hover, "0.130") {
		t.Errorf("tooltip:\n%s", hover)
	}
}

// TestByteScale (#251): a byte axis steps by round 1024 multiples (1 MB,
// 2 MB), not by round numbers of bytes (0.95 MB, 1.9 MB).
func TestByteScale(t *testing.T) {
	s := scale("sum", render.UnitBytes, 0, 3.5*1024*1024)
	if s.Top != 4*1024*1024 {
		t.Errorf("0-based: %+v", s)
	}
	s = scale("last", render.UnitBytes, 1.2*1024*1024, 1.8*1024*1024)
	if step := (s.Top - s.Lo) / 4 / 1024; step != float64(int(step)) {
		t.Errorf("fitted, steps of whole KB: %+v", s)
	}
}
