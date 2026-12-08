package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"bytes"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// lookups is what the lookups read through. Every call goes through the
// read-only guard (internal/azure builds the clients).
type lookups struct {
	c az.Clients
	connect.LookupOptions
}

const (
	// testQueryCap bounds the rows test_query reads.
	testQueryCap = 50
	// sampleRows is how many rows test_query shows when SendData is on.
	sampleRows = 5
	// maxTables bounds list_tables.
	maxTables = 200
)

var tableRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// aggNames maps Azure's aggregation names to the ones a pane uses.
var aggNames = map[string]string{"Total": "sum", "Average": "avg", "Minimum": "min", "Maximum": "max", "Count": "count"}

func (a lookups) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func needResource(r string) error {
	if az.Subscription(r) == "" {
		return fmt.Errorf("%q isn't a resource ID; find one with find_resources", r)
	}
	return nil
}

// logsTarget is where a lookup's logs query runs: exactly one of resource
// or workspace (a workspace's ARM ID or its Workspace ID GUID).
func logsTarget(resource, workspace string) (id string, ws bool, err error) {
	switch {
	case resource != "" && workspace != "":
		return "", false, errors.New("give resource or workspace, not both")
	case resource != "":
		return resource, az.IsWorkspaceID(resource), needResource(resource)
	case workspace != "":
		if !az.IsGUID(workspace) && !az.IsWorkspaceID(workspace) {
			return "", false, fmt.Errorf("%q isn't a workspace ARM ID or Workspace ID (GUID); find a workspace with find_resources (type Microsoft.OperationalInsights/workspaces)", workspace)
		}
		return workspace, true, nil
	}
	return "", false, errors.New("give resource or workspace")
}

// targetSchema is the resource and workspace arguments of a logs lookup.
func targetSchema(more obj) obj {
	more["resource"] = obj{"type": "string", "description": "Azure resource ID (a resource, or an Application Insights component); or give workspace"}
	more["workspace"] = obj{"type": "string", "description": "Log Analytics workspace: its ARM ID or Workspace ID (GUID); or give resource"}
	return more
}

// withTarget puts the target into a lookup's answer.
func withTarget(out map[string]any, id string, ws bool) map[string]any {
	if ws {
		out["workspace"] = id
	} else {
		out["resource"] = id
	}
	return out
}

// Lookups are the read-only lookups for the agent: find_resources,
// list_metrics, list_tables and test_query. SendData lets test_query return
// sample rows; off, it returns only the shape (spec component 15).
func (c *Connection) Lookups(o connect.LookupOptions) []connect.Lookup {
	a := lookups{c.c, o}
	return []connect.Lookup{
		{
			Name: "find_resources",
			Description: "Find Azure resources the user can read, through Azure Resource Graph. Give at least one filter: type (exact, e.g. Microsoft.ApiManagement/service, Microsoft.Cdn/profiles, Microsoft.Web/sites), name (substring), resource_group, or tag (name or name=value). " +
				"Returns resource IDs to use in panes. Use only IDs this returns or the user gives; never invent one.",
			Schema: schema(obj{"type": str, "name": str, "resource_group": str, "tag": str, "limit": obj{"type": "integer", "minimum": 1, "maximum": 50}}),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Type          string `json:"type"`
					Name          string `json:"name"`
					ResourceGroup string `json:"resource_group"`
					Tag           string `json:"tag"`
					Limit         int    `json:"limit"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if a.c.Discovery == nil {
					return nil, errors.New("Azure isn't available")
				}
				rs, err := a.c.Discovery.FindResources(ctx, az.ResourceQuery{Type: in.Type, Name: in.Name, ResourceGroup: in.ResourceGroup, Tag: in.Tag, Limit: in.Limit})
				if err != nil {
					return nil, forModel(err)
				}
				if rs == nil {
					rs = []az.Resource{} // [] for the model, never null
				}
				out := map[string]any{"resources": rs, "count": len(rs)}
				if len(rs) == 0 {
					out["note"] = "nothing matched; try a broader filter, or ask the user"
				}
				return out, nil
			},
		},
		{
			Name: "list_metrics",
			Description: "List a resource's Azure Monitor platform metrics: name, unit, the aggregations a pane can use (sum, avg, min, max, count) and the dimensions it can split by. " +
				"Check a metric here before adding a line pane for it.",
			Schema: schema(obj{"resource": obj{"type": "string", "description": "Azure resource ID"}}, "resource"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Resource string `json:"resource"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if err := needResource(in.Resource); err != nil {
					return nil, err
				}
				if a.c.Discovery == nil {
					return nil, errors.New("Azure isn't available")
				}
				defs, err := a.c.Discovery.MetricDefinitions(ctx, in.Resource)
				if err != nil {
					return nil, forModel(err)
				}
				if defs == nil {
					defs = []az.MetricDefinition{}
				}
				for i := range defs {
					defs[i].Primary = aggName(defs[i].Primary)
					for j, ag := range defs[i].Aggregations {
						defs[i].Aggregations[j] = aggName(ag)
					}
				}
				out := map[string]any{"resource": in.Resource, "metrics": defs}
				if len(defs) == 0 {
					out["note"] = "no metric definitions came back: the resource has none, or this account can't read its metrics (Azure answers with an empty list, not an error)"
				}
				return out, nil
			},
		},
		{
			Name: "list_tables",
			Description: "List the Log Analytics tables with rows in the last day, for a resource (its logs, through its diagnostic settings; an Application Insights component's App* tables) or a whole workspace; give exactly one of resource or workspace. With table, list that table's columns and types instead. " +
				"Use it to write the KQL for a table pane.",
			Schema: schema(targetSchema(obj{"table": str})),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Resource  string `json:"resource"`
					Workspace string `json:"workspace"`
					Table     string `json:"table"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				id, ws, err := logsTarget(in.Resource, in.Workspace)
				if err != nil {
					return nil, err
				}
				if a.c.Logs == nil {
					return nil, errors.New("Azure isn't available")
				}
				end := a.now().Truncate(time.Minute)
				start := end.Add(-24 * time.Hour)
				if in.Table == "" {
					r, err := c.runLogs(ctx, id, fmt.Sprintf("union withsource=_Table * | distinct _Table | order by _Table asc | take %d", maxTables), start, end)
					if err != nil {
						return nil, forModel(err)
					}
					ts := []string{}
					for _, row := range r.Rows {
						if len(row) > 0 {
							if s, ok := row[0].(string); ok {
								ts = append(ts, s)
							}
						}
					}
					out := withTarget(map[string]any{"tables": ts}, id, ws)
					if len(ts) == 0 {
						out["note"] = "no logs in the last day; is diagnostic logging to Log Analytics on for this resource?"
						if ws {
							out["note"] = "no logs in this workspace in the last day"
						}
					}
					return out, nil
				}
				if !tableRE.MatchString(in.Table) {
					return nil, fmt.Errorf("%q isn't a table name", in.Table)
				}
				r, err := c.runLogs(ctx, id, in.Table+" | getschema | project ColumnName, ColumnType", start, end)
				if err != nil {
					return nil, forModel(err)
				}
				cols := []az.Column{}
				for _, row := range r.Rows {
					if len(row) >= 2 {
						n, _ := row[0].(string)
						t, _ := row[1].(string)
						cols = append(cols, az.Column{Name: n, Type: t})
					}
				}
				return withTarget(map[string]any{"table": in.Table, "columns": columns(cols)}, id, ws), nil
			},
		},
		{
			Name: "test_query",
			Description: fmt.Sprintf("Run a KQL query against a resource's logs or a workspace (exactly one of resource or workspace) to check it before adding a table or line pane (at most %d rows are read; %d for a query that uses _grain). "+
				"_grain is defined as the range's grain, as for a pane. Returns the columns and how many rows came back%s; for a query that uses _grain, also whether it fits a line chart (time, values, split, points and series) or why not. "+
				"Errors come back with Log Analytics' message.", testQueryCap, GrainRowCap, sampleNote(a.SendData)),
			Schema: schema(targetSchema(obj{"kql": str, "range": obj{"enum": config.Ranges}}), "kql"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Resource  string `json:"resource"`
					Workspace string `json:"workspace"`
					KQL       string `json:"kql"`
					Range     string `json:"range"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				id, _, err := logsTarget(in.Resource, in.Workspace)
				if err != nil {
					return nil, err
				}
				if in.Range == "" {
					in.Range = data.DefaultRange
				}
				key := "resource"
				if in.Workspace != "" {
					key = "workspace"
				}
				q, _ := json.Marshal(map[string]string{"kind": "logs", key: id, "kql": in.KQL})
				out, err := c.Validate(ctx, connect.Query{Connection: c.name, Fields: q}, data.PresetWindow(in.Range, a.now()), o)
				if err != nil {
					return nil, err
				}
				out["range"] = in.Range
				return out, nil
			},
		},
	}
}

// Validate runs a logs query (at most testQueryCap rows) and describes what
// came back: columns, row count and, with SendData, a few sample rows.
// Errors carry Log Analytics' detail, so the agent can fix the query.
func (c *Connection) Validate(ctx context.Context, q connect.Query, w data.Window, o connect.LookupOptions) (map[string]any, error) {
	v, err := decodeQuery(q)
	if err != nil {
		return nil, err
	}
	if v.Kind != "logs" {
		return nil, fmt.Errorf("only logs queries can be tested, not %q", v.Kind)
	}
	if strings.TrimSpace(v.KQL) == "" {
		return nil, errors.New("kql is empty")
	}
	if c.c.Logs == nil {
		return nil, errors.New("Azure isn't available")
	}
	id, _, err := c.target(v)
	if err != nil {
		return nil, err
	}
	kql, limit := LogsKQL(v.KQL, w, testQueryCap)
	r, err := c.runLogs(ctx, id, kql, w.Start, w.End)
	if err != nil {
		return nil, forModel(err)
	}
	out := map[string]any{"columns": columns(r.Cols), "rows": len(r.Rows), "capped": len(r.Rows) >= limit}
	if UsesGrain(v.KQL) {
		out["line"] = lineShape(r, w)
	}
	if len(r.Rows) == 0 {
		out["note"] = "no rows in this range: the query is valid, but the table may be empty or the filter too narrow"
	}
	if o.SendData && len(r.Rows) > 0 {
		out["sample"] = r.Rows[:min(sampleRows, len(r.Rows))]
	}
	return out, nil
}

// forModel adds Azure's detail to an error, so the model can fix its input
// (for example the place a KQL query failed to parse).
func forModel(err error) error {
	var e *az.Error
	if errors.As(err, &e) && e.Detail != "" {
		return fmt.Errorf("%s: %s", e.Msg, e.Detail)
	}
	return err
}

func aggName(s string) string {
	if n, ok := aggNames[s]; ok {
		return n
	}
	return strings.ToLower(s)
}

// obj is a JSON object in a schema. Schemas are built as values and
// marshalled once, never joined as strings.
type obj = map[string]any

// schema is a tool's argument schema: an object with these properties,
// no others, and the required ones named.
func schema(props obj, required ...string) json.RawMessage {
	if props == nil {
		props = obj{}
	}
	if required == nil {
		required = []string{}
	}
	b, err := json.Marshal(obj{"type": "object", "additionalProperties": false, "properties": props, "required": required})
	if err != nil {
		panic(err) // only maps, strings, numbers and RawMessage: can't fail
	}
	return b
}

var str = obj{"type": "string"}

// decode reads args strictly: unknown fields are errors.
func decode(args json.RawMessage, v any) error {
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad arguments: %v", err)
	}
	return nil
}

func sampleNote(send bool) string {
	if send {
		return fmt.Sprintf(" and up to %d sample rows", sampleRows)
	}
	return " (never the row values)"
}

type col struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func columns(cs []az.Column) []col {
	out := make([]col, 0, len(cs))
	for _, c := range cs {
		out = append(out, col{c.Name, c.Type})
	}
	return out
}

// lineShape says whether a logs result that uses _grain fits a line chart:
// its time, value and split columns, and how many points and series it
// draws; or why it doesn't fit (the reason a line pane would show).
func lineShape(r az.LogResponse, w data.Window) map[string]any {
	f := logsFrame(r, time.Time{})
	f.Meta.Type, f.Meta.Grain = frame.SeriesLong, w.Grain
	sh, err := frame.ShapeOf(f)
	if err != nil {
		return map[string]any{"fits": false, "reason": err.Error()}
	}
	p, _ := frame.Pivot(f, w.Start)
	split := sh.Split
	if split == nil {
		split = []string{}
	}
	return map[string]any{
		"fits": true, "grain": Timespan(w.Grain), "time": sh.Time, "values": sh.Values, "split": split,
		"points": p.Len(), "series": len(p.Fields) - 1,
	}
}
