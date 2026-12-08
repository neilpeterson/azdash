package line

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/widgets"
)

// click presses the left button at the middle of legend entry i.
func click(t *testing.T, p *Pane, i int, mod bool) {
	t.Helper()
	if i >= len(p.spans) || p.spans[i].Empty() {
		t.Fatalf("legend entry %d not drawn: %v", i, p.spans)
	}
	r := p.spans[i]
	m := tea.MouseMsg{X: r.X + r.W/2, Y: r.Y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: mod}
	if !p.OverLegend(m.X, m.Y) || !p.Mouse(m) {
		t.Fatalf("click on legend entry %d not handled", i)
	}
}

// peakOf is the legend row's peak text.
func peakOf(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if i := strings.Index(l, "peak "); i >= 0 {
			return strings.Fields(l[i:])[1]
		}
	}
	return ""
}

// TestIsolate (#94): a legend click shows only that series and rescales to
// it; clicking it again shows all; ctrl-click adds or removes; f cycles;
// Back (esc) shows all.
func TestIsolate(t *testing.T) {
	p, w := fake(true, "")
	ctx := widgets.DrawContext{Window: w, Style: "braille", Hover: -1}
	all := draw(p, ctx)
	if got := strings.Join(p.keys, ","); got != "2xx,4xx" {
		t.Fatalf("legend keys %q", got)
	}
	bigPeak := peakOf(all)
	if h := p.Hints(); len(h) != 1 || h[0].Key != "f" {
		t.Errorf("hints %v", h)
	}

	click(t, p, 1, false) // only 4xx
	one := draw(p, ctx)
	if !p.hidden["2xx"] || p.hidden["4xx"] || !p.Isolated() {
		t.Fatalf("click 4xx should hide 2xx: %v", p.hidden)
	}
	if pk := peakOf(one); pk == bigPeak || pk == "" {
		t.Errorf("peak should rescale to 4xx: %q (all: %q)", pk, bigPeak)
	}
	if !strings.Contains(one, "2xx") {
		t.Error("a hidden series stays in the legend")
	}
	if h := p.Hints(); len(h) != 2 || h[1].Key != "esc" {
		t.Errorf("isolated hints %v", h)
	}

	click(t, p, 1, false) // again: all
	if p.Isolated() {
		t.Error("clicking the only visible series shows all")
	}

	click(t, p, 0, true) // ctrl-click hides 2xx
	if !p.hidden["2xx"] || p.hidden["4xx"] {
		t.Errorf("ctrl-click toggles one: %v", p.hidden)
	}
	click(t, p, 1, true) // hiding the last visible shows all
	if p.Isolated() {
		t.Error("hiding every series shows all")
	}

	// f: all → 2xx → 4xx → all
	for i, want := range []string{"2xx", "4xx", ""} {
		if !p.Key("f") {
			t.Fatal("f not handled")
		}
		vis := p.visible()
		if want == "" {
			if p.Isolated() {
				t.Errorf("f step %d: want all, got %v", i, vis)
			}
		} else if len(vis) != 1 || vis[0] != want {
			t.Errorf("f step %d: want %s, got %v", i, want, vis)
		}
	}

	p.Key("f")
	if !p.Back() || p.Isolated() || p.Back() {
		t.Error("Back shows all once, then reports nothing to undo")
	}

	// isolation outlives a refresh
	click(t, p, 1, false)
	p.SetData(w, frames(w, map[string][]float64{"2xx": {1, 2}, "4xx": {3, 4}}, "GatewayResponseCodeCategory"), nil)
	draw(p, ctx)
	if !p.hidden["2xx"] {
		t.Error("isolation should survive a refresh")
	}
}

// TestIsolateOneSeries: a single series has nothing to isolate.
func TestIsolateOneSeries(t *testing.T) {
	p, w := fake(false, "")
	draw(p, widgets.DrawContext{Window: w, Style: "braille", Hover: -1})
	if p.Key("f") || p.Hints() != nil {
		t.Error("f and its hint need two or more series")
	}
}
