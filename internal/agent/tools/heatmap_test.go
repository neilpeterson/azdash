package tools

import (
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/catalog"
)

// TestAddHeatmapPane: the agent's pane schema and guidance list heatmap,
// add_pane adds one with its options, and bad options are refused.
func TestAddHeatmapPane(t *testing.T) {
	e, m, _ := setup(t)
	s := string(m["add_pane"].Schema)
	if !strings.Contains(s, `"heatmap"`) || !strings.Contains(s, `"buckets"`) {
		t.Errorf("pane schema has no heatmap: %s", s)
	}
	if !strings.Contains(catalog.Guidance(), "heatmap: a distribution over time") {
		t.Error("guidance has no heatmap line")
	}
	pane := `{"pane":{"title":"latency distribution","type":"heatmap","options":{"color":"linear","buckets":12},"query":{"kind":"logs","resource":"` + res + `","kql":"AppRequests | summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)"}}}`
	if _, err := call(t, m, "add_pane", pane); err != nil {
		t.Fatal(err)
	}
	d := load(t, e)
	p := d.Panes[len(d.Panes)-1]
	if p.Type != "heatmap" || p.Options["color"] != "linear" {
		t.Errorf("added %+v", p)
	}
	for _, bad := range []string{`{"buckets":0}`, `{"color":"rainbow"}`, `{"colour":"log"}`} {
		if _, err := call(t, m, "add_pane", `{"pane":{"title":"x","type":"heatmap","options":`+bad+`,"query":{"kind":"logs","resource":"`+res+`","kql":"T"}}}`); err == nil {
			t.Errorf("options %s accepted", bad)
		}
	}
}
