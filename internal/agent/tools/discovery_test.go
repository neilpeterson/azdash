package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/config"
)

const prod = "/subscriptions/s/resourceGroups/g/providers/Microsoft.ApiManagement/service/apim-prod"

// logsFn is a LogsAPI that answers per query and records them.
type logsFn struct {
	fn    func(kql string) (azure.LogResponse, error)
	calls []string
	spans [][2]time.Time
}

func (l *logsFn) QueryResource(_ context.Context, _, kql string, start, end time.Time) (azure.LogResponse, error) {
	l.calls = append(l.calls, kql)
	l.spans = append(l.spans, [2]time.Time{start, end})
	return l.fn(kql)
}

var fixedNow = time.Date(2026, 12, 1, 15, 0, 30, 0, time.UTC)

func discovery(send bool, logs *logsFn) (map[string]Tool, *azure.FakeDiscovery) {
	fd := &azure.FakeDiscovery{
		Resources: []azure.Resource{
			{ID: prod, Name: "apim-prod", Type: "Microsoft.ApiManagement/service", ResourceGroup: "g", Subscription: "s"},
			{ID: strings.Replace(prod, "prod", "test", 1), Name: "apim-test", Type: "Microsoft.ApiManagement/service", ResourceGroup: "g", Subscription: "s"},
			{ID: "/subscriptions/s/resourceGroups/g/providers/Microsoft.Cdn/profiles/fd", Name: "fd", Type: "Microsoft.Cdn/profiles", ResourceGroup: "g", Subscription: "s"},
		},
		Defs: map[string][]azure.MetricDefinition{prod: {
			{Name: "Requests", Unit: "Count", Primary: "Total", Aggregations: []string{"Total", "Average", "Count"}, Dimensions: []string{"GatewayResponseCodeCategory"}},
		}},
	}
	m := map[string]Tool{}
	for _, tl := range Discovery(Azure{Discovery: fd, Logs: logs, SendData: send, Now: func() time.Time { return fixedNow }}) {
		var s map[string]any
		if err := json.Unmarshal(tl.Schema, &s); err != nil {
			panic(tl.Name + ": " + err.Error())
		}
		m[tl.Name] = tl
	}
	return m, fd
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFindResources(t *testing.T) {
	m, fd := discovery(false, nil)
	out, err := call(t, m, "find_resources", `{"type":"Microsoft.ApiManagement/service","name":"PROD"}`)
	if err != nil {
		t.Fatal(err)
	}
	if j := asJSON(t, out); !strings.Contains(j, prod) || strings.Contains(j, "apim-test") || !strings.Contains(j, `"count":1`) {
		t.Fatalf("%s", j)
	}
	if q := fd.Queries[0]; q.Type != "Microsoft.ApiManagement/service" || q.Name != "PROD" {
		t.Fatalf("%+v", q)
	}
	out, _ = call(t, m, "find_resources", `{"name":"nothing-like-this"}`)
	if j := asJSON(t, out); !strings.Contains(j, `"resources":[]`) || !strings.Contains(j, "nothing matched") {
		t.Errorf("empty: %s", j)
	}
	for _, bad := range []string{`{}`, `{"name":"x' or 1==1"}`, `{"type":"Microsoft.Web"}`, `{"name":"x","kql":"Resources"}`} {
		if _, err := call(t, m, "find_resources", bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestListMetrics(t *testing.T) {
	m, _ := discovery(false, nil)
	out, err := call(t, m, "list_metrics", `{"resource":"`+prod+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	j := asJSON(t, out)
	// Azure's aggregation names become the ones a pane uses
	if !strings.Contains(j, `"primary_aggregation":"sum"`) || !strings.Contains(j, `"aggregations":["sum","avg","count"]`) || !strings.Contains(j, "GatewayResponseCodeCategory") {
		t.Fatalf("%s", j)
	}
	// the fake's data isn't changed by the mapping
	out2, _ := call(t, m, "list_metrics", `{"resource":"`+prod+`"}`)
	if asJSON(t, out2) != j {
		t.Error("second call differs")
	}
	if _, err := call(t, m, "list_metrics", `{"resource":"apim-prod"}`); err == nil || !strings.Contains(err.Error(), "find_resources") {
		t.Errorf("a name isn't an ID: %v", err)
	}
	out, _ = call(t, m, "list_metrics", `{"resource":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Web/sites/none"}`)
	if !strings.Contains(asJSON(t, out), "no metric definitions came back") {
		t.Error("no metrics note")
	}
}

func TestListTables(t *testing.T) {
	logs := &logsFn{fn: func(kql string) (azure.LogResponse, error) {
		if strings.HasPrefix(kql, "union") {
			return azure.LogResponse{Cols: []azure.Column{cl("_Table", "string")}, Rows: [][]any{{"AzureDiagnostics"}, {"ApiManagementGatewayLogs"}}}, nil
		}
		return azure.LogResponse{Rows: [][]any{{"TimeGenerated", "System.DateTime"}, {"ResponseCode", "System.Int32"}}}, nil
	}}
	m, _ := discovery(false, logs)
	out, err := call(t, m, "list_tables", `{"resource":"`+prod+`"}`)
	if err != nil || !strings.Contains(asJSON(t, out), `"tables":["AzureDiagnostics","ApiManagementGatewayLogs"]`) {
		t.Fatalf("%v %s", err, asJSON(t, out))
	}
	if sp := logs.spans[0]; sp[1].Sub(sp[0]) != 24*time.Hour || !sp[1].Equal(fixedNow.Truncate(time.Minute)) {
		t.Errorf("last day: %v", sp)
	}
	out, err = call(t, m, "list_tables", `{"resource":"`+prod+`","table":"ApiManagementGatewayLogs"}`)
	if err != nil || logs.calls[1] != "ApiManagementGatewayLogs | getschema | project ColumnName, ColumnType" ||
		!strings.Contains(asJSON(t, out), `{"name":"ResponseCode","type":"System.Int32"}`) {
		t.Fatalf("%v %v %s", err, logs.calls, asJSON(t, out))
	}
	for _, bad := range []string{"T | take 1", "T;", "T\n| where 1", "x' ", "9T", ""} {
		if bad == "" {
			continue
		}
		args, _ := json.Marshal(map[string]string{"resource": prod, "table": bad})
		if _, err := call(t, m, "list_tables", string(args)); err == nil {
			t.Errorf("table %q accepted", bad)
		}
	}
	if len(logs.calls) != 2 {
		t.Errorf("a refused table still queried: %v", logs.calls)
	}
	empty := &logsFn{fn: func(string) (azure.LogResponse, error) { return azure.LogResponse{}, nil }}
	m, _ = discovery(false, empty)
	out, _ = call(t, m, "list_tables", `{"resource":"`+prod+`"}`)
	if !strings.Contains(asJSON(t, out), "diagnostic logging") {
		t.Error("no-logs note")
	}
}

func cl(name, typ string) azure.Column { return azure.Column{Name: name, Type: typ} }

func rows(n int) [][]any {
	var r [][]any
	for i := 0; i < n; i++ {
		r = append(r, []any{"2026-12-01T14:00:00Z", "secret-looking-value-" + string(rune('a'+i%26)), 200})
	}
	return r
}

func TestTestQueryShapeOnly(t *testing.T) {
	logs := &logsFn{fn: func(string) (azure.LogResponse, error) {
		return azure.LogResponse{Cols: []azure.Column{cl("TimeGenerated", "datetime"), cl("Url", "string"), cl("ResponseCode", "int")}, Rows: rows(50)}, nil
	}}
	m, _ := discovery(false, logs)
	out, err := call(t, m, "test_query", `{"resource":"`+prod+`","kql":"ApiManagementGatewayLogs | where ResponseCode >= 500;","range":"1h"}`)
	if err != nil {
		t.Fatal(err)
	}
	j := asJSON(t, out)
	if strings.Contains(j, "secret-looking-value") || strings.Contains(j, "sample") || strings.Contains(j, "2026-12-01T14") {
		t.Fatalf("row values reached the model with sendData off: %s", j)
	}
	if !strings.Contains(j, `"rows":50`) || !strings.Contains(j, `"capped":true`) || !strings.Contains(j, `{"name":"Url","type":"string"}`) {
		t.Fatalf("%s", j)
	}
	if logs.calls[0] != "ApiManagementGatewayLogs | where ResponseCode >= 500\n| take 50" {
		t.Errorf("row cap: %q", logs.calls[0])
	}
	if sp := logs.spans[0]; sp[1].Sub(sp[0]) != time.Hour {
		t.Errorf("range: %v", sp)
	}
	if !strings.Contains(m["test_query"].Description, "never the row values") {
		t.Error("description should say rows aren't returned")
	}
}

func TestTestQuerySampleWithSendData(t *testing.T) {
	logs := &logsFn{fn: func(string) (azure.LogResponse, error) {
		return azure.LogResponse{Cols: []azure.Column{cl("a", "string")}, Rows: rows(8)}, nil
	}}
	m, _ := discovery(true, logs)
	out, err := call(t, m, "test_query", `{"resource":"`+prod+`","kql":"T"}`)
	if err != nil {
		t.Fatal(err)
	}
	o := out.(map[string]any)
	if s, _ := o["sample"].([][]any); len(s) != 5 || o["rows"] != 8 || o["capped"] != false || o["range"] != "4h" {
		t.Fatalf("%s", asJSON(t, out))
	}
}

func TestTestQueryErrors(t *testing.T) {
	logs := &logsFn{fn: func(string) (azure.LogResponse, error) {
		return azure.LogResponse{}, &azure.Error{Msg: "bad request: BadArgumentError", Detail: "Query could not be parsed at 'whre' on line [1,5]"}
	}}
	m, _ := discovery(false, logs)
	if _, err := call(t, m, "test_query", `{"resource":"`+prod+`","kql":"T | whre x"}`); err == nil || err.Error() != "bad request: BadArgumentError: Query could not be parsed at 'whre' on line [1,5]" {
		t.Errorf("KQL error should reach the model: %v", err)
	}
	for _, bad := range []string{`{"resource":"` + prod + `","kql":"  "}`, `{"resource":"apim","kql":"T"}`, `{"resource":"` + prod + `","kql":"T","range":"9y"}`} {
		if _, err := call(t, m, "test_query", bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	none := Discovery(Azure{})
	for _, tl := range none {
		args := map[string]string{
			"find_resources": `{"name":"x"}`,
			"list_metrics":   `{"resource":"` + prod + `"}`,
			"list_tables":    `{"resource":"` + prod + `"}`,
			"test_query":     `{"resource":"` + prod + `","kql":"T"}`,
		}[tl.Name]
		if _, err := tl.Run(context.Background(), json.RawMessage(args)); err == nil {
			t.Errorf("%s ran without Azure", tl.Name)
		}
	}
}

// TestDiscoverThenAdd is the flow the agent follows: find the resource,
// check the metric, add the pane with the ID it found.
func TestDiscoverThenAdd(t *testing.T) {
	e, cfg, changes := setup(t)
	disc, _ := discovery(false, nil)
	out, _ := call(t, disc, "find_resources", `{"type":"Microsoft.ApiManagement/service","name":"prod"}`)
	id := out.(map[string]any)["resources"].([]azure.Resource)[0].ID
	if _, err := call(t, disc, "list_metrics", `{"resource":"`+id+`"}`); err != nil {
		t.Fatal(err)
	}
	pane := `{"pane":{"title":"prod apim","type":"line","metric":{"resource":"` + id + `","name":"Requests","aggregation":"sum","split":"GatewayResponseCodeCategory"}}}`
	if _, err := call(t, cfg, "add_pane", pane); err != nil {
		t.Fatal(err)
	}
	d, _ := config.Load(e.Path)
	last := d.Panes[len(d.Panes)-1]
	if last.Metric == nil || last.Metric.Resource != prod || len(*changes) != 1 {
		t.Fatalf("%+v", last)
	}
	if ph := config.Placeholders(&config.Dashboard{Panes: []config.Pane{last}}); len(ph) != 0 {
		t.Errorf("placeholders left: %v", ph)
	}
}
