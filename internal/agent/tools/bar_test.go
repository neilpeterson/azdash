package tools

import (
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/catalog"
)

// TestAddBarPane: the agent's pane schema and guidance list bar, add_pane
// adds one with its options, and bad options are refused.
func TestAddBarPane(t *testing.T) {
	e, m, _ := setup(t)
	s := string(m["add_pane"].Schema)
	if !strings.Contains(s, `"bar"`) || !strings.Contains(s, `"limit"`) {
		t.Errorf("pane schema has no bar: %s", s)
	}
	if !strings.Contains(catalog.Guidance(), "bar: horizontal bars by category") {
		t.Error("guidance has no bar line")
	}
	pane := `{"pane":{"title":"requests by api","type":"bar","options":{"sort":"name","limit":8},"query":{"kind":"logs","resource":"` + res + `","kql":"ApiManagementGatewayLogs | summarize requests = count() by ApiId"}}}`
	if _, err := call(t, m, "add_pane", pane); err != nil {
		t.Fatal(err)
	}
	d := load(t, e)
	p := d.Panes[len(d.Panes)-1]
	if p.Type != "bar" || p.Options["sort"] != "name" {
		t.Errorf("added %+v", p)
	}
	for _, bad := range []string{`{"limit":51}`, `{"sort":"size"}`, `{"colour":"red"}`} {
		if _, err := call(t, m, "add_pane", `{"pane":{"title":"x","type":"bar","options":`+bad+`,"query":{"kind":"logs","resource":"`+res+`","kql":"T"}}}`); err == nil {
			t.Errorf("options %s accepted", bad)
		}
	}
}
