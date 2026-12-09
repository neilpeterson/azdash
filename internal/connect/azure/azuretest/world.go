// Package azuretest is the azure connector's eval world: a fixed, made-up
// Azure served through the real connector with in-memory clients, for the
// agent's evals (internal/agent/eval) and tests.
package azuretest

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/connect/azure"
)

// The world is a fixed, made-up Azure: a few resources with their
// metrics and log tables, served through the real azure connector with
// in-memory clients. The agent sees the same tools, schemas and errors as
// against Azure, so a scenario measures the agent, not a mock. Every ID is a
// placeholder: no real subscription, and no network.

const sub = "00000000-0000-0000-0000-000000000000"

func id(group, typ, name string) string {
	return fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/%s/%s", sub, group, typ, name)
}

// The world's resources, by role. Scenario dashboards use these IDs.
var (
	APIM      = id("rg-demo", "Microsoft.ApiManagement/service", "apim-demo")
	WebApp    = id("rg-demo", "Microsoft.Web/sites", "web-demo")
	Workspace = id("rg-demo", "Microsoft.OperationalInsights/workspaces", "log-demo")
)

var resources = []az.Resource{
	{ID: APIM, Name: "apim-demo", Type: "Microsoft.ApiManagement/service", ResourceGroup: "rg-demo", Location: "eastus", Subscription: sub},
	{ID: WebApp, Name: "web-demo", Type: "Microsoft.Web/sites", ResourceGroup: "rg-demo", Location: "eastus", Subscription: sub},
	{ID: Workspace, Name: "log-demo", Type: "Microsoft.OperationalInsights/workspaces", ResourceGroup: "rg-demo", Location: "eastus", Subscription: sub},
}

// Metric definitions as Azure reports them (Azure's aggregation names). APIM
// Capacity's primary aggregation is Average, as in Azure: the trap a
// capacity pane falls into (its peaks want max).
var definitions = map[string][]az.MetricDefinition{
	APIM: {
		{Name: "Capacity", DisplayName: "Capacity", Unit: "Percent", Primary: "Average", Aggregations: []string{"Average", "Maximum", "Minimum"}, Dimensions: []string{"Location"}},
		{Name: "Requests", DisplayName: "Requests", Unit: "Count", Primary: "Total", Aggregations: []string{"Total"}, Dimensions: []string{"Location", "GatewayResponseCode", "GatewayResponseCodeCategory", "ApiId", "Hostname"}},
		{Name: "Duration", DisplayName: "Overall Duration of Gateway Requests", Unit: "MilliSeconds", Primary: "Average", Aggregations: []string{"Average", "Maximum", "Minimum"}, Dimensions: []string{"Location", "Hostname"}},
		{Name: "BackendDuration", DisplayName: "Duration of Backend Requests", Unit: "MilliSeconds", Primary: "Average", Aggregations: []string{"Average", "Maximum", "Minimum"}, Dimensions: []string{"Location", "Hostname"}},
	},
	WebApp: {
		{Name: "Requests", DisplayName: "Requests", Unit: "Count", Primary: "Total", Aggregations: []string{"Total"}, Dimensions: []string{"Instance"}},
		{Name: "Http5xx", DisplayName: "Http Server Errors", Unit: "Count", Primary: "Total", Aggregations: []string{"Total"}, Dimensions: []string{"Instance"}},
		{Name: "HttpResponseTime", DisplayName: "Response Time", Unit: "Seconds", Primary: "Average", Aggregations: []string{"Average", "Maximum", "Minimum"}, Dimensions: []string{"Instance"}},
	},
}

// splits are the values each dimension takes.
var splits = map[string][]string{
	"Location":                    {"East US", "West Europe"},
	"GatewayResponseCode":         {"200", "404", "500"},
	"GatewayResponseCodeCategory": {"2xx", "4xx", "5xx"},
	"Instance":                    {"web0", "web1"},
}

// tables are the log tables of each logs target, with their columns.
type table struct {
	name string
	cols []az.Column
}

var apimDiagnostics = table{"AzureDiagnostics", []az.Column{
	{Name: "TimeGenerated", Type: "datetime"},
	{Name: "ResourceId", Type: "string"},
	{Name: "Category", Type: "string"},
	{Name: "OperationName", Type: "string"},
	{Name: "method_s", Type: "string"},
	{Name: "url_s", Type: "string"},
	{Name: "responseCode_d", Type: "real"},
	{Name: "DurationMs", Type: "real"},
	{Name: "BackendTime_d", Type: "real"},
	{Name: "apiId_s", Type: "string"},
	{Name: "Region_s", Type: "string"},
	{Name: "callerIpAddress_s", Type: "string"},
}}

var azureMetrics = table{"AzureMetrics", []az.Column{
	{Name: "TimeGenerated", Type: "datetime"},
	{Name: "ResourceId", Type: "string"},
	{Name: "MetricName", Type: "string"},
	{Name: "Total", Type: "real"},
	{Name: "Average", Type: "real"},
	{Name: "Maximum", Type: "real"},
}}

var webLogs = table{"AppServiceHTTPLogs", []az.Column{
	{Name: "TimeGenerated", Type: "datetime"},
	{Name: "CsMethod", Type: "string"},
	{Name: "CsUriStem", Type: "string"},
	{Name: "ScStatus", Type: "int"},
	{Name: "TimeTaken", Type: "int"},
}}

var logTables = map[string][]table{
	strings.ToLower(APIM):      {apimDiagnostics, azureMetrics},
	strings.ToLower(WebApp):    {webLogs},
	strings.ToLower(Workspace): {apimDiagnostics, azureMetrics, webLogs},
}

// World is the world's azure connection, named "azure" (the default
// connection), so a pane's query needs no connection key.
func World() connect.Connection {
	c := azure.New(&az.Clients{
		Metrics:   &az.FakeMetrics{Fn: metrics},
		Logs:      logs{},
		Discovery: &az.FakeDiscovery{Resources: resources, Defs: definitions},
	})
	conn, err := c.Open(azure.Type, nil, connect.Env{})
	if err != nil {
		panic(err) // fixed clients: Open can't fail
	}
	return conn
}

// metrics answers any defined metric with a smooth, made-up series per
// split value.
func metrics(resource string, q az.MetricQuery) (az.MetricResponse, error) {
	var def *az.MetricDefinition
	for i, d := range definitions[resource] {
		if strings.EqualFold(d.Name, q.Name) {
			def = &definitions[resource][i]
		}
	}
	if def == nil {
		return az.MetricResponse{}, fmt.Errorf("Failed to find metric configuration for provider, resource and metric %q", q.Name)
	}
	dims := []string{""}
	if q.Split != "" {
		vs, ok := splits[q.Split]
		if !ok {
			return az.MetricResponse{}, fmt.Errorf("Metric %s does not have dimension %s", q.Name, q.Split)
		}
		dims = vs
	}
	resp := az.MetricResponse{Unit: def.Unit}
	for i, dim := range dims {
		s := az.MetricSeries{Dim: dim}
		for t := q.Start; t.Before(q.End); t = t.Add(q.Grain) {
			s.Points = append(s.Points, az.Point{Time: t, Value: wave(t, i)})
		}
		resp.Series = append(resp.Series, s)
	}
	return resp, nil
}

func wave(t time.Time, i int) float64 {
	m := float64(t.Unix()/60%240) / 240
	return 20 + 10*float64(i) + 40*m*(1-m)*4
}

// logs answers the few query shapes the lookups and scenarios send: the
// table list, a table's schema, and queries over one table (their columns
// from a project clause, else the table's). It is no KQL engine: a query
// over an unknown table fails as Log Analytics would.
type logs struct{}

func (logs) QueryResource(ctx context.Context, resource, kql string, start, end time.Time) (az.LogResponse, error) {
	return answer(resource, kql)
}

func (logs) QueryWorkspace(ctx context.Context, workspaceID, kql string, start, end time.Time) (az.LogResponse, error) {
	return az.LogResponse{}, fmt.Errorf("workspace %s not found", workspaceID)
}

var (
	firstWord = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)`)
	project   = regexp.MustCompile(`(?i)\|\s*project\s+([^|]+)`)
)

func answer(target, kql string) (az.LogResponse, error) {
	ts, ok := logTables[strings.ToLower(target)]
	if !ok {
		return az.LogResponse{}, fmt.Errorf("the resource %s has no logs", target)
	}
	// the connector puts its lets (_grain, _start, _end) in front
	stmts := strings.Split(kql, ";")
	body := strings.TrimSpace(stmts[len(stmts)-1])
	if strings.HasPrefix(body, "union withsource=_Table") {
		r := az.LogResponse{Cols: []az.Column{{Name: "_Table", Type: "string"}}}
		for _, t := range ts {
			r.Rows = append(r.Rows, []any{t.name})
		}
		return r, nil
	}
	m := firstWord.FindStringSubmatch(body)
	if m == nil {
		return az.LogResponse{}, fmt.Errorf("Query could not be parsed")
	}
	var tb *table
	for i := range ts {
		if strings.EqualFold(ts[i].name, m[1]) {
			tb = &ts[i]
		}
	}
	if tb == nil {
		return az.LogResponse{}, fmt.Errorf("'%s' operator: Failed to resolve table or column expression named '%s'", "where", m[1])
	}
	if strings.Contains(body, "getschema") {
		r := az.LogResponse{Cols: []az.Column{{Name: "ColumnName", Type: "string"}, {Name: "ColumnType", Type: "string"}}}
		for _, c := range tb.cols {
			r.Rows = append(r.Rows, []any{c.Name, c.Type})
		}
		return r, nil
	}
	cols := tb.cols
	if p := project.FindAllStringSubmatch(body, -1); p != nil {
		cols = nil
		for _, name := range strings.Split(p[len(p)-1][1], ",") {
			name = strings.TrimSpace(name)
			if l, _, ok := strings.Cut(name, "="); ok { // a computed column
				cols = append(cols, az.Column{Name: strings.TrimSpace(l), Type: "string"})
				continue
			}
			c := az.Column{Name: name, Type: "string"}
			for _, tc := range tb.cols {
				if strings.EqualFold(tc.Name, name) {
					c = tc
				}
			}
			if c.Type == "string" && name != "" && !known(tb, name) {
				return az.LogResponse{}, fmt.Errorf("'project' operator: Failed to resolve scalar expression named '%s'", name)
			}
			cols = append(cols, c)
		}
	}
	r := az.LogResponse{Cols: cols}
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 20 {
		row := make([]any, len(cols))
		for j, c := range cols {
			switch c.Type {
			case "datetime":
				row[j] = base.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
			case "real", "int", "long":
				row[j] = float64((i*37 + j*11) % 900)
			default:
				row[j] = fmt.Sprintf("%s-%d", strings.TrimSuffix(c.Name, "_s"), i%4)
			}
		}
		r.Rows = append(r.Rows, row)
	}
	return r, nil
}

func known(tb *table, name string) bool {
	for _, c := range tb.cols {
		if strings.EqualFold(c.Name, name) {
			return true
		}
	}
	return false
}
