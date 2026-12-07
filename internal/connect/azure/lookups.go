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

	az "github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/connect"
	"github.com/neilpeterson/azdash/internal/data"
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
			Schema: schema(`"type":{"type":"string"},"name":{"type":"string"},"resource_group":{"type":"string"},"tag":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":50}`),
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
			Schema: schema(`"resource":{"type":"string","description":"Azure resource ID"}`, "resource"),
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
			Description: "List the Log Analytics tables that hold this resource's logs in the last day (through its diagnostic settings), or, with table, that table's columns and types. " +
				"Use it to write the KQL for a table pane.",
			Schema: schema(`"resource":{"type":"string","description":"Azure resource ID"},"table":{"type":"string"}`, "resource"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Resource string `json:"resource"`
					Table    string `json:"table"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if err := needResource(in.Resource); err != nil {
					return nil, err
				}
				if a.c.Logs == nil {
					return nil, errors.New("Azure isn't available")
				}
				end := a.now().Truncate(time.Minute)
				start := end.Add(-24 * time.Hour)
				if in.Table == "" {
					r, err := a.c.Logs.QueryResource(ctx, in.Resource, fmt.Sprintf("union withsource=_Table * | distinct _Table | order by _Table asc | take %d", maxTables), start, end)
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
					out := map[string]any{"resource": in.Resource, "tables": ts}
					if len(ts) == 0 {
						out["note"] = "no logs in the last day; is diagnostic logging to Log Analytics on for this resource?"
					}
					return out, nil
				}
				if !tableRE.MatchString(in.Table) {
					return nil, fmt.Errorf("%q isn't a table name", in.Table)
				}
				r, err := a.c.Logs.QueryResource(ctx, in.Resource, in.Table+" | getschema | project ColumnName, ColumnType", start, end)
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
				return map[string]any{"resource": in.Resource, "table": in.Table, "columns": columns(cols)}, nil
			},
		},
		{
			Name: "test_query",
			Description: fmt.Sprintf("Run a KQL query against a resource's logs to check it before adding a table pane (at most %d rows are read). "+
				"Returns the columns and how many rows came back%s. Errors come back with Log Analytics' message.", testQueryCap, sampleNote(a.SendData)),
			Schema: schema(`"resource":{"type":"string","description":"Azure resource ID"},"kql":{"type":"string"},"range":{"enum":`+rangeEnum()+`}`, "resource", "kql"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Resource string `json:"resource"`
					KQL      string `json:"kql"`
					Range    string `json:"range"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if err := needResource(in.Resource); err != nil {
					return nil, err
				}
				if in.Range == "" {
					in.Range = data.DefaultRange
				}
				q, _ := json.Marshal(map[string]string{"kind": "logs", "resource": in.Resource, "kql": in.KQL})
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
	kql := strings.TrimRight(strings.TrimSpace(v.KQL), ";") + fmt.Sprintf("\n| take %d", testQueryCap)
	r, err := c.c.Logs.QueryResource(ctx, v.Resource, kql, w.Start, w.End)
	if err != nil {
		return nil, forModel(err)
	}
	out := map[string]any{"columns": columns(r.Cols), "rows": len(r.Rows), "capped": len(r.Rows) >= testQueryCap}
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

// rangeEnum is the JSON list of range labels, kept in step with the file format.
func rangeEnum() string {
	b, _ := json.Marshal(config.Ranges)
	return string(b)
}

func schema(props string, required ...string) json.RawMessage {
	req, _ := json.Marshal(required)
	if required == nil {
		req = []byte("[]")
	}
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + props + `},"required":` + string(req) + `}`)
}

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
