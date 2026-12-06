package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/theme"
)

func root(t *testing.T) string {
	t.Helper()
	wd, _ := os.Getwd()
	return filepath.Join(wd, "..", "..")
}

func TestSampleLoads(t *testing.T) {
	d, err := config.Load(filepath.Join(root(t), "examples", "sample.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "sample" || len(d.Panes) != 3 {
		t.Fatalf("got %q with %d panes", d.Name, len(d.Panes))
	}
	if d.Panes[0].Type != "line" || d.Panes[1].Metric.Split != "GatewayResponseCodeCategory" || d.Panes[2].Width != "full" {
		t.Errorf("unexpected panes: %+v", d.Panes)
	}
	if got := config.Placeholders(d); len(got) != 3 {
		t.Errorf("placeholders: %v", got)
	}
	if strings.Contains(string(mustRead(t, filepath.Join(root(t), "examples", "sample.yaml"))), "/subscriptions/0") {
		t.Error("examples must use placeholder IDs")
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key":   "name: x\npanes: []\ncolor: red\n",
		"bad range":     "name: x\nrange: 2h\npanes:\n- {title: a, type: table, query: {resource: /subscriptions/s/resourceGroups/g/providers/P.X/y/z, kql: T}}\n",
		"no metric":     "name: x\npanes:\n- {title: a, type: line}\n",
		"bad agg":       "name: x\npanes:\n- {title: a, type: line, metric: {resource: /subscriptions/s/resourceGroups/g/providers/P.X/y/z, name: M, aggregation: total}}\n",
		"short height":  "name: x\npanes:\n- {title: a, type: table, height: 5, query: {resource: /subscriptions/s/resourceGroups/g/providers/P.X/y/z, kql: T}}\n",
		"bad resource":  "name: x\npanes:\n- {title: a, type: table, query: {resource: nope, kql: T}}\n",
		"mixed sources": "name: x\npanes:\n- {title: a, type: table, metric: {resource: /subscriptions/s/resourceGroups/g/providers/P.X/y/z, name: M}, query: {resource: /subscriptions/s/resourceGroups/g/providers/P.X/y/z, kql: T}}\n",
	}
	for name, src := range cases {
		if _, err := config.Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	_, err := config.Parse([]byte("name: x\npanes: []\ncolor: red\n"))
	if err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("unknown key error should name the line: %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	d, err := config.Load(filepath.Join(root(t), "examples", "sample.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := config.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := config.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d, d2) {
		t.Error("marshal/parse round trip changed the dashboard")
	}
}

// TestSchemaMatchesTypes keeps schema/dashboard.schema.json in step with the
// Go types and the allowed values.
func TestSchemaMatchesTypes(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal(mustRead(t, filepath.Join(root(t), "schema", "dashboard.schema.json")), &s); err != nil {
		t.Fatal(err)
	}
	defs := s["$defs"].(map[string]any)
	check := func(name string, props map[string]any, typ reflect.Type) {
		var want, got []string
		for i := 0; i < typ.NumField(); i++ {
			want = append(want, strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0])
		}
		for k := range props {
			got = append(got, k)
		}
		sort.Strings(want)
		sort.Strings(got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s: schema has %v, Go type has %v", name, got, want)
		}
	}
	check("dashboard", s["properties"].(map[string]any), reflect.TypeOf(config.Dashboard{}))
	check("pane", defs["pane"].(map[string]any)["properties"].(map[string]any), reflect.TypeOf(config.Pane{}))
	check("metric", defs["metric"].(map[string]any)["properties"].(map[string]any), reflect.TypeOf(config.MetricSpec{}))
	check("query", defs["query"].(map[string]any)["properties"].(map[string]any), reflect.TypeOf(config.QuerySpec{}))

	enum := func(v any) []string {
		var out []string
		for _, x := range v.(map[string]any)["enum"].([]any) {
			out = append(out, x.(string))
		}
		return out
	}
	props := s["properties"].(map[string]any)
	if got := enum(props["theme"]); !reflect.DeepEqual(got, theme.Names()) || !reflect.DeepEqual(config.Themes, theme.Names()) {
		t.Errorf("theme names out of step: schema %v, config %v, theme %v", got, config.Themes, theme.Names())
	}
	if got := enum(props["range"]); !reflect.DeepEqual(got, config.Ranges) {
		t.Errorf("ranges: %v vs %v", got, config.Ranges)
	}
	if got := enum(defs["style"]); !reflect.DeepEqual(got, config.Styles) {
		t.Errorf("styles: %v vs %v", got, config.Styles)
	}
	m := defs["metric"].(map[string]any)["properties"].(map[string]any)
	if got := enum(m["aggregation"]); !reflect.DeepEqual(got, config.Aggregations) {
		t.Errorf("aggregations: %v vs %v", got, config.Aggregations)
	}
	if got := enum(m["unit"]); !reflect.DeepEqual(got, config.Units) {
		t.Errorf("units: %v vs %v", got, config.Units)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("APPDATA", filepath.Join(dir, "cfg")) // Windows reads %APPDATA%
	os.MkdirAll(config.DashboardDir(), 0o755)
	os.WriteFile(filepath.Join(config.DashboardDir(), "personal.yaml"), []byte("name: p\npanes: []\n"), 0o644)
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	os.WriteFile("local.yaml", []byte("name: l\npanes: []\n"), 0o644)
	if p, err := config.Find("local"); err != nil || filepath.Base(p) != "local.yaml" {
		t.Errorf("local: %v %v", p, err)
	}
	if p, err := config.Find("personal"); err != nil || !strings.Contains(p, "cfg") {
		t.Errorf("personal: %v %v", p, err)
	}
	if _, err := config.Find("missing"); err == nil {
		t.Error("missing should fail")
	}
	if got := config.List(); len(got) != 2 {
		t.Errorf("list: %v", got)
	}
}
