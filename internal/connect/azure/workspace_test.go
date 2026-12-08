package azure

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
)

// Placeholder IDs: never real ones.
const (
	wsGUID  = "00000000-0000-0000-0000-000000000000"
	wsGUID2 = "11111111-1111-1111-1111-111111111111"
	wsARM   = "/subscriptions/s/resourceGroups/g/providers/Microsoft.OperationalInsights/workspaces/ops-ws"
	appComp = "/subscriptions/s/resourceGroups/g/providers/Microsoft.Insights/components/shop-app"
	webRes  = "/subscriptions/s/resourceGroups/g/providers/Microsoft.Web/sites/app"
)

func logsQ(kv ...string) connect.Query {
	q := config.Query{Kind: "logs"}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return connect.FromConfig(q)
}

func openWith(t *testing.T, name, cfg string, c az.Clients) *Connection {
	t.Helper()
	var raw json.RawMessage
	if cfg != "" {
		raw = json.RawMessage(cfg)
	}
	conn, err := (&Connector{Clients: &c}).Open(name, raw, connect.Env{})
	if err != nil {
		t.Fatal(err)
	}
	return conn.(*Connection)
}

// TestCheckWorkspace: a logs query takes resource or workspace (an ARM ID
// or a GUID), not both; with neither, it needs a connection with a
// workspace. The messages are the spec's.
func TestCheckWorkspace(t *testing.T) {
	c := &Connector{}
	for _, q := range []connect.Query{
		logsQ("workspace", wsGUID, "kql", "T"),
		logsQ("workspace", wsARM, "kql", "T"),
		logsQ("workspace", "<workspace-id>", "kql", "T"),
		logsQ("workspace", "/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.OperationalInsights/workspaces/<ws>", "kql", "T"),
		logsQ("resource", appComp, "kql", "AppRequests"),
		logsQ("kql", "T"), // the connection may have a workspace
	} {
		if err := c.CheckQuery(q.Fields); err != nil {
			t.Errorf("%s: %v", q.Fields, err)
		}
	}
	bad := map[string]connect.Query{
		"use resource or workspace, not both": logsQ("resource", webRes, "workspace", wsGUID, "kql", "T"),
		"is not a workspace ARM ID":           logsQ("workspace", "ops-ws", "kql", "T"),
		"or a Workspace ID (GUID)":            logsQ("workspace", "0000-0000", "kql", "T"),
		"workspace\" for a metrics query":     connect.FromConfig(config.Query{Kind: "metrics", Params: []config.Param{{Key: "resource", Value: webRes}, {Key: "metric", Value: "M"}, {Key: "workspace", Value: wsGUID}}}),
	}
	for want, q := range bad {
		if err := c.CheckQuery(q.Fields); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", q.Fields, want, err)
		}
	}
	// Neither set: fine with a connection workspace, the spec's error without.
	if err := c.CheckQueryOn(json.RawMessage(`{"workspace":"`+wsGUID+`"}`), logsQ("kql", "T").Fields); err != nil {
		t.Error(err)
	}
	for _, cfg := range []string{"", "null", "{}"} {
		err := c.CheckQueryOn(json.RawMessage(cfg), logsQ("kql", "T").Fields)
		if err == nil || err.Error() != "a logs query needs resource or workspace (or a connection with workspace)" {
			t.Errorf("cfg %q: %v", cfg, err)
		}
	}
	// Metrics ignore the connection's workspace.
	if err := c.CheckQueryOn(json.RawMessage(`{"workspace":"`+wsGUID+`"}`), metrics(webRes, "M", "", "").Fields); err != nil {
		t.Error(err)
	}
	// Connection settings.
	for _, ok := range []string{`{"workspace":"` + wsGUID + `"}`, `{"workspace":"` + wsARM + `"}`, `{}`} {
		if err := c.CheckConfig(json.RawMessage(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for cfg, want := range map[string]string{
		`{"workspace":"nope"}`:                        "not a workspace ARM ID",
		`{"workspace":5}`:                             "workspace must be text",
		`{"workspace":"` + wsGUID + `","key":"x"}`:    `unknown setting "key"`,
		`{"workspace":"` + appComp + `"}`:             "not a workspace ARM ID",
		`{"sharedKey":"never a credential, refused"}`: "unknown setting",
	} {
		if err := c.CheckConfig(json.RawMessage(cfg)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", cfg, want, err)
		}
	}
}

// TestLogsTargets: a GUID runs through the workspace query; an ARM ID
// (a resource, a workspace or an App Insights component) through the
// resource-centric query; a query with neither uses the connection's
// workspace, and metrics ignore it.
func TestLogsTargets(t *testing.T) {
	w := data.PresetWindow("1h", time.Now())
	cases := []struct {
		cfg  string
		q    connect.Query
		want string
	}{
		{"", logsQ("workspace", wsGUID, "kql", "T"), "workspace:" + wsGUID},
		{"", logsQ("workspace", wsARM, "kql", "T"), "resource:" + wsARM},
		{"", logsQ("resource", appComp, "kql", "AppRequests"), "resource:" + appComp},
		{`{"workspace":"` + wsGUID + `"}`, logsQ("kql", "T"), "workspace:" + wsGUID},
		{`{"workspace":"` + wsARM + `"}`, logsQ("kql", "T"), "resource:" + wsARM},
		{`{"workspace":"` + wsGUID + `"}`, logsQ("resource", webRes, "kql", "T"), "resource:" + webRes},
		{`{"workspace":"` + wsGUID + `"}`, logsQ("workspace", wsGUID2, "kql", "T"), "workspace:" + wsGUID2},
	}
	for _, c := range cases {
		f := &az.FakeLogs{}
		if _, err := openWith(t, "ops-logs", c.cfg, az.Clients{Logs: f}).Query(context.Background(), c.q, w); err != nil {
			t.Fatalf("%s: %v", c.q.Fields, err)
		}
		if len(f.Targets) != 1 || f.Targets[0] != c.want {
			t.Errorf("%s on %s: %v, want %s", c.q.Fields, c.cfg, f.Targets, c.want)
		}
	}
	f := &az.FakeLogs{}
	_, err := openWith(t, "azure", "", az.Clients{Logs: f}).Query(context.Background(), logsQ("kql", "T"), w)
	if err == nil || err.Error() != "a logs query needs resource or workspace (or a connection with workspace)" || len(f.Targets) != 0 {
		t.Errorf("no target: %v %v", err, f.Targets)
	}
	m := &az.FakeMetrics{}
	if _, err := openWith(t, "ops", `{"workspace":"`+wsGUID+`"}`, az.Clients{Metrics: m}).Query(context.Background(), metrics(webRes, "M", "", ""), w); err != nil || m.Count() != 1 {
		t.Errorf("metrics on a connection with a workspace: %v", err)
	}
	if _, err := (&Connector{Clients: &az.Clients{}}).Open("x", json.RawMessage(`{"workspace":"nope"}`), connect.Env{}); err == nil {
		t.Error("a bad workspace opened")
	}
}

// TestDescribeWorkspace: the title name is the workspace or component
// name (the first 8 characters of a GUID); an empty workspace says only
// "no rows for this range".
func TestDescribeWorkspace(t *testing.T) {
	conn := openWith(t, "ops", `{"workspace":"`+wsGUID2+`"}`, az.Clients{})
	cases := []struct {
		q          connect.Query
		name, hint string
	}{
		{logsQ("workspace", wsGUID, "kql", "AzureDiagnostics | take 1"), "00000000", "no rows for this range"},
		{logsQ("workspace", wsARM, "kql", "AzureDiagnostics"), "ops-ws", "no rows for this range"},
		{logsQ("kql", "ContainerLogV2"), "11111111", "no rows for this range"},
		{logsQ("resource", appComp, "kql", "AppRequests"), "shop-app", "is diagnostic logging on for shop-app?"},
	}
	for _, c := range cases {
		d := conn.Describe(c.q)
		if d.Name != c.name || !strings.HasSuffix(d.Empty, c.hint) || !strings.HasPrefix(d.Caption, "logs · ") || d.From != "Log Analytics" {
			t.Errorf("%s: %+v", c.q.Fields, d)
		}
	}
	if d := conn.Describe(logsQ("kql", "AppTraces | take 1")); d.Caption != "logs · AppTraces" {
		t.Errorf("caption: %q", d.Caption)
	}
}

// TestCacheKeySeparatesWorkspaces: two connections with the same name but
// different workspaces (two dashboards' ops-logs) never share a cache key;
// the same settings, however spelled, do.
func TestCacheKeySeparatesWorkspaces(t *testing.T) {
	q := logsQ("kql", "T")
	a := connect.Source{Conn: openWith(t, "ops-logs", `{"workspace":"`+wsGUID+`"}`, az.Clients{}), Q: q}
	b := connect.Source{Conn: openWith(t, "ops-logs", `{"workspace":"`+wsGUID2+`"}`, az.Clients{}), Q: q}
	same := connect.Source{Conn: openWith(t, "ops-logs", `{ "workspace" : "`+wsGUID+`" }`, az.Clients{}), Q: q}
	if a.ID() == b.ID() {
		t.Fatalf("different workspaces share a cache key: %s", a.ID())
	}
	if a.ID() != same.ID() {
		t.Errorf("same settings, different keys: %s %s", a.ID(), same.ID())
	}
	if !strings.HasPrefix(a.ID(), "ops-logs@azure:") || strings.Contains(a.ID(), wsGUID) {
		t.Errorf("key should name the type and hash the settings: %s", a.ID())
	}
	plain := connect.Source{Conn: openWith(t, "azure", "", az.Clients{}), Q: q}
	empty := connect.Source{Conn: openWith(t, "azure", "{}", az.Clients{}), Q: q}
	if plain.ID() != empty.ID() {
		t.Errorf("no settings and {} should be the same: %s %s", plain.ID(), empty.ID())
	}
}

// TestLookupsTakeWorkspace: list_tables and test_query take exactly one of
// resource or workspace.
func TestLookupsTakeWorkspace(t *testing.T) {
	logs := &logsFn{fn: func(kql string) (az.LogResponse, error) {
		if strings.HasPrefix(kql, "union") {
			return az.LogResponse{Rows: [][]any{{"AppRequests"}, {"AzureDiagnostics"}}}, nil
		}
		return az.LogResponse{Cols: []az.Column{cl("Name", "string")}, Rows: rows(3)}, nil
	}}
	m, _ := discovery(false, logs)
	out, err := call(t, m, "list_tables", `{"workspace":"`+wsGUID+`"}`)
	if j := asJSON(t, out); err != nil || !strings.Contains(j, `"workspace":"`+wsGUID+`"`) || !strings.Contains(j, "AppRequests") {
		t.Fatalf("%v %s", err, j)
	}
	if _, err := call(t, m, "list_tables", `{"workspace":"`+wsARM+`","table":"AzureDiagnostics"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, m, "test_query", `{"workspace":"`+wsGUID+`","kql":"AppRequests | where Success == false"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, m, "test_query", `{"resource":"`+appComp+`","kql":"AppRequests"}`); err != nil {
		t.Fatal(err)
	}
	want := []string{"workspace:" + wsGUID, "resource:" + wsARM, "workspace:" + wsGUID, "resource:" + appComp}
	if strings.Join(logs.targets, " ") != strings.Join(want, " ") {
		t.Errorf("targets %v, want %v", logs.targets, want)
	}
	for _, bad := range []string{
		`{"resource":"` + prod + `","workspace":"` + wsGUID + `"}`,
		`{}`,
		`{"workspace":"ops-ws"}`,
	} {
		if _, err := call(t, m, "list_tables", bad); err == nil {
			t.Errorf("list_tables %s accepted", bad)
		}
		var args map[string]any
		json.Unmarshal([]byte(bad), &args)
		args["kql"] = "T"
		b, _ := json.Marshal(args)
		if _, err := call(t, m, "test_query", string(b)); err == nil {
			t.Errorf("test_query %s accepted", b)
		}
	}
	if len(logs.targets) != 4 {
		t.Errorf("a refused call still queried: %v", logs.targets)
	}
	empty := &logsFn{fn: func(string) (az.LogResponse, error) { return az.LogResponse{}, nil }}
	m, _ = discovery(false, empty)
	out, _ = call(t, m, "list_tables", `{"workspace":"`+wsGUID+`"}`)
	if j := asJSON(t, out); !strings.Contains(j, "no logs in this workspace") || strings.Contains(j, "diagnostic") {
		t.Errorf("workspace note: %s", j)
	}
	for _, n := range []string{"list_tables", "test_query"} {
		if s := string(m[n].Schema); !strings.Contains(s, `"workspace"`) || !strings.Contains(s, `"resource"`) {
			t.Errorf("%s schema: %s", n, s)
		}
	}
}

// TestGuidanceNamesWorkspace: the agent learns about workspaces and
// Application Insights from the connector's paragraph.
func TestGuidanceNamesWorkspace(t *testing.T) {
	g := (&Connector{}).Guidance()
	for _, want := range []string{"workspace", "Workspace ID GUID", "Application Insights", "AppRequests", "connection's workspace"} {
		if !strings.Contains(g, want) {
			t.Errorf("guidance lacks %q", want)
		}
	}
}
