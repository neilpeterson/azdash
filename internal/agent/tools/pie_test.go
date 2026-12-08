package tools

import (
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/catalog"
)

// TestAddPiePane: the agent's pane schema and guidance list pie, add_pane
// adds one with its options, and bad options are refused.
func TestAddPiePane(t *testing.T) {
	e, m, _ := setup(t)
	s := string(m["add_pane"].Schema)
	if !strings.Contains(s, `"pie"`) || !strings.Contains(s, `"shape"`) {
		t.Errorf("pane schema has no pie: %s", s)
	}
	if !strings.Contains(catalog.Guidance(), "pie: shares as a donut or pie") {
		t.Error("guidance has no pie line")
	}
	pane := `{"pane":{"title":"status mix","type":"pie","options":{"shape":"pie","limit":4},"query":{"kind":"logs","resource":"` + res + `","kql":"AppRequests | summarize requests = count() by StatusCodeCategory"}}}`
	if _, err := call(t, m, "add_pane", pane); err != nil {
		t.Fatal(err)
	}
	d := load(t, e)
	p := d.Panes[len(d.Panes)-1]
	if p.Type != "pie" || p.Options["shape"] != "pie" {
		t.Errorf("added %+v", p)
	}
	for _, bad := range []string{`{"limit":9}`, `{"limit":1}`, `{"shape":"ring"}`, `{"colour":"red"}`} {
		if _, err := call(t, m, "add_pane", `{"pane":{"title":"x","type":"pie","options":`+bad+`,"query":{"kind":"logs","resource":"`+res+`","kql":"T"}}}`); err == nil {
			t.Errorf("options %s accepted", bad)
		}
	}
}
