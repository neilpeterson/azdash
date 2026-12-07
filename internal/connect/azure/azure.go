// Package azure is the azure connector: Azure Monitor metrics and
// resource-scoped Log Analytics queries, plus the lookups the agent uses to
// find resources, metrics and tables. Every request goes through the guarded
// clients in internal/azure, so it is read-only and audited.
package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	az "github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/connect"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
)

// Type is the connector's type name.
const Type = "azure"

// RowCap is appended to every logs query.
const RowCap = 200

// Connector opens azure connections. With no Clients it builds the guarded
// clients from the az login credential on the first Open.
type Connector struct {
	Clients *az.Clients

	once sync.Once
	err  error // why the clients couldn't be built
}

// New is the azure connector over the guarded clients c (tests pass fakes).
func New(c *az.Clients) *Connector { return &Connector{Clients: c} }

// OpenDefault opens a connection over clients built from the az login
// credential.
func OpenDefault() (*Connection, error) {
	c := &Connector{}
	conn, _ := c.Open(Type, nil, connect.Env{})
	return conn.(*Connection), c.err
}

// Offline is a connection with no clients: every query and lookup fails
// with "Azure isn't available" (for tests).
func Offline() *Connection { return &Connection{name: Type} }

func (*Connector) Type() string { return Type }

// ConfigSchema: an azure connection has no settings yet (it uses az login).
func (*Connector) ConfigSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`)
}

// QuerySchema is one metrics or logs query.
func (*Connector) QuerySchema() json.RawMessage {
	return json.RawMessage(`{"oneOf":[` +
		`{"type":"object","additionalProperties":false,"required":["kind","resource","metric"],"properties":{` +
		`"kind":{"const":"metrics"},"resource":{"type":"string","description":"Azure resource ID"},"metric":{"type":"string"},` +
		`"aggregation":{"enum":["sum","avg","min","max","count"]},"split":{"type":"string"}}},` +
		`{"type":"object","additionalProperties":false,"required":["kind","resource","kql"],"properties":{` +
		`"kind":{"const":"logs"},"resource":{"type":"string","description":"Azure resource ID"},"kql":{"type":"string"}}}]}`)
}

// Aggregations are a metrics query's aggregations; sum is the default.
var Aggregations = []string{"sum", "avg", "min", "max", "count"}

var resourceRE = regexp.MustCompile(`(?i)^/subscriptions/[^/]+/resourceGroups/[^/]+/providers/[^/]+/[^/]+/[^/]+(/[^/]+/[^/]+)*$`)

// CheckConfig: an azure connection takes no settings yet.
func (*Connector) CheckConfig(cfg json.RawMessage) error {
	var m map[string]any
	if len(bytes.TrimSpace(cfg)) > 0 && string(bytes.TrimSpace(cfg)) != "null" {
		if err := json.Unmarshal(cfg, &m); err != nil {
			return err
		}
	}
	for k := range m {
		return fmt.Errorf("unknown setting %q: an azure connection takes only type (it signs in with az login)", k)
	}
	return nil
}

// CheckQuery checks a metrics or logs query's keys and values.
func (*Connector) CheckQuery(fields json.RawMessage) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(fields, &raw); err != nil {
		return err
	}
	var kind string
	json.Unmarshal(raw["kind"], &kind)
	allowed := map[string][]string{
		"metrics": {"kind", "resource", "metric", "aggregation", "split"},
		"logs":    {"kind", "resource", "kql"},
	}[kind]
	if allowed == nil {
		return fmt.Errorf("kind %q: use metrics or logs", kind)
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("unknown key %q for a %s query: use %s", k, kind, strings.Join(allowed[1:], ", "))
		}
		var s string
		if json.Unmarshal(raw[k], &s) != nil {
			return fmt.Errorf("%s must be text", k)
		}
	}
	v, err := decodeQuery(connect.Query{Fields: fields})
	if err != nil {
		return err
	}
	if !resourceRE.MatchString(v.Resource) {
		return fmt.Errorf("resource %q is not an Azure resource ID", v.Resource)
	}
	switch kind {
	case "metrics":
		if strings.TrimSpace(v.Metric) == "" {
			return errors.New("metric is required (an Azure Monitor metric name, e.g. Requests)")
		}
		if v.Aggregation != "" && !slices.Contains(Aggregations, v.Aggregation) {
			return fmt.Errorf("aggregation %q: use one of %s", v.Aggregation, strings.Join(Aggregations, ", "))
		}
	case "logs":
		if strings.TrimSpace(v.KQL) == "" {
			return errors.New("kql is required")
		}
	}
	return nil
}

// Guidance is the azure paragraph of the agent's instructions.
func (*Connector) Guidance() string {
	return `Azure queries (connection azure, the default): {kind: metrics, resource, metric, aggregation (sum, avg, min, max or count; default sum), split (optional dimension)} reads an Azure Monitor platform metric; {kind: logs, resource, kql} runs KQL against a resource's logs. A line pane usually charts a metrics query; a table pane usually shows a logs query.
To add a pane for a resource you were not given, look it up with find_resources; if several match, ask which one. Check a metric with list_metrics before charting it, and check KQL with list_tables and test_query before adding a table pane.
Use only resource IDs a tool returned or the user gave; never invent one. If nothing matches, leave a <placeholder> and say so.
The lookup tools only read; they cannot change anything in Azure.`
}

// Open opens a connection named name. When the clients can't be built (no
// Azure CLI, say), the connection still opens and every query fails with
// that error, so panes show it and the dashboard stays up.
func (c *Connector) Open(name string, cfg json.RawMessage, env connect.Env) (connect.Connection, error) {
	c.once.Do(func() {
		if c.Clients != nil {
			return
		}
		cl, err := az.New()
		if err != nil {
			c.err = err
			f := failing{err}
			c.Clients = &az.Clients{Metrics: f, Logs: f, Discovery: f}
			return
		}
		c.Clients = cl
	})
	return &Connection{name: name, c: *c.Clients}, nil
}

// failing stands in for the clients when they can't be built.
type failing struct{ err error }

func (f failing) List(context.Context, string, az.MetricQuery) (az.MetricResponse, error) {
	return az.MetricResponse{}, f.err
}

func (f failing) QueryResource(context.Context, string, string, time.Time, time.Time) (az.LogResponse, error) {
	return az.LogResponse{}, f.err
}

func (f failing) FindResources(context.Context, az.ResourceQuery) ([]az.Resource, error) {
	return nil, f.err
}

func (f failing) MetricDefinitions(context.Context, string) ([]az.MetricDefinition, error) {
	return nil, f.err
}

var (
	_ connect.Connector  = (*Connector)(nil)
	_ connect.Validator  = (*Connection)(nil)
	_ connect.Discoverer = (*Connection)(nil)
)

// Connection runs metrics and logs queries.
type Connection struct {
	name string
	c    az.Clients
}

func (c *Connection) Name() string { return c.name }

// query is any azure query's fields.
type query struct {
	Kind        string `json:"kind"`
	Resource    string `json:"resource"`
	Metric      string `json:"metric"`
	Aggregation string `json:"aggregation"`
	Split       string `json:"split"`
	KQL         string `json:"kql"`
}

// decodeQuery reads a query's fields strictly: an unknown field is an error.
func decodeQuery(q connect.Query) (query, error) {
	var v query
	dec := json.NewDecoder(bytes.NewReader(q.Fields))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("bad azure query: %v", err)
	}
	return v, nil
}

// azureAggregation is Azure Monitor's name for a file's aggregation.
func azureAggregation(a string) string {
	for azName, name := range aggNames {
		if name == a {
			return azName
		}
	}
	return "Total"
}

// Describe names a query's resource and says what it reads.
func (c *Connection) Describe(q connect.Query) connect.Description {
	v, _ := decodeQuery(q)
	name := resourceName(v.Resource)
	switch v.Kind {
	case "metrics":
		agg := v.Aggregation
		if agg == "" {
			agg = "sum"
		}
		caption := v.Metric + " (" + agg + ")"
		if v.Split != "" {
			caption += " by " + v.Split
		}
		return connect.Description{Name: name, Caption: caption, From: "Azure Monitor"}
	case "logs":
		table := "logs"
		if f := strings.Fields(v.KQL); len(f) > 0 {
			table = f[0]
		}
		return connect.Description{Name: name, Caption: "logs · " + table, From: "Log Analytics",
			Empty: "no rows for this range; is diagnostic logging on for " + name + "?"}
	}
	return connect.Description{Name: name, Caption: v.Kind, From: "Azure"}
}

// resourceName is the last segment of a resource ID (the resource's name).
func resourceName(id string) string {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	return parts[len(parts)-1]
}

// Query runs q for w. Failures come back as *az.Error with a message for
// the user.
func (c *Connection) Query(ctx context.Context, q connect.Query, w data.Window) ([]frame.Frame, error) {
	v, err := decodeQuery(q)
	if err != nil {
		return nil, err
	}
	switch v.Kind {
	case "metrics":
		if c.c.Metrics == nil {
			return nil, errors.New("Azure isn't available")
		}
		resp, err := c.c.Metrics.List(ctx, v.Resource, az.MetricQuery{
			Name: v.Metric, Aggregation: azureAggregation(v.Aggregation), Split: v.Split,
			Start: w.Start, End: w.End, Grain: w.Grain,
		})
		if err != nil {
			return nil, az.Explain(err, v.Resource)
		}
		return []frame.Frame{metricsFrame(resp, v, w, time.Now())}, nil
	case "logs":
		if c.c.Logs == nil {
			return nil, errors.New("Azure isn't available")
		}
		kql := strings.TrimSpace(v.KQL) + fmt.Sprintf("\n| take %d", RowCap)
		resp, err := c.c.Logs.QueryResource(ctx, v.Resource, kql, w.Start, w.End)
		if err != nil {
			return nil, az.Explain(err, v.Resource)
		}
		f := logsFrame(resp, time.Now())
		if len(resp.Rows) >= RowCap {
			f.Meta.Capped = RowCap
		}
		return []frame.Frame{f}, nil
	}
	return nil, fmt.Errorf("unknown azure query kind %q (metrics or logs)", v.Kind)
}

// metricsFrame places points into fixed grain buckets from w.Start: a time
// field, then one number field per series (labeled with its split value),
// trimmed after the last bucket with data so lines don't dive to 0.
func metricsFrame(resp az.MetricResponse, q query, w data.Window, now time.Time) frame.Frame {
	size := max(1, int(math.Ceil(float64(w.End.Sub(w.Start))/float64(w.Grain))))
	dims := map[string][]float64{}
	var keys []string
	last := -1
	for _, ts := range resp.Series {
		vals := dims[ts.Dim]
		if vals == nil {
			vals = make([]float64, size)
			keys = append(keys, ts.Dim)
		}
		for _, p := range ts.Points {
			i := int(p.Time.Sub(w.Start) / w.Grain)
			if i < 0 || i >= size {
				continue
			}
			vals[i] += p.Value
			last = max(last, i)
		}
		dims[ts.Dim] = vals
	}
	sort.Strings(keys)
	n := last + 1
	times := make([]any, n)
	for i := range times {
		times[i] = w.Start.Add(time.Duration(i) * w.Grain)
	}
	f := frame.Frame{
		Name:   q.Metric,
		Fields: []frame.Field{{Name: "time", Type: frame.Time, Values: times}},
		Meta:   frame.Meta{Fetched: now, Grain: w.Grain},
	}
	for _, k := range keys {
		vals := make([]any, n)
		for i := range vals {
			vals[i] = dims[k][i]
		}
		agg := q.Aggregation
		if agg == "" {
			agg = "sum"
		}
		fl := frame.Field{Name: q.Metric, Type: frame.Number, Values: vals, Config: frame.FieldConfig{Unit: resp.Unit, Aggregation: agg}}
		if q.Split != "" {
			fl.Labels = map[string]string{q.Split: k}
		}
		f.Fields = append(f.Fields, fl)
	}
	return f
}

// kqlTypes maps Log Analytics column types to field types; the rest
// (guid, dynamic, timespan…) are text.
var kqlTypes = map[string]frame.FieldType{
	"datetime": frame.Time, "int": frame.Number, "long": frame.Number,
	"real": frame.Number, "decimal": frame.Number, "bool": frame.Bool, "boolean": frame.Bool,
}

// logsFrame is a log query's first table, one field per column.
func logsFrame(resp az.LogResponse, now time.Time) frame.Frame {
	f := frame.Frame{Meta: frame.Meta{Fetched: now}}
	for i, c := range resp.Cols {
		t, ok := kqlTypes[c.Type]
		if !ok {
			t = frame.String
		}
		vals := make([]any, len(resp.Rows))
		for r, row := range resp.Rows {
			if i < len(row) {
				vals[r] = frame.Value(t, row[i])
			}
		}
		f.Fields = append(f.Fields, frame.Field{Name: c.Name, Type: t, Values: vals})
	}
	return f
}
