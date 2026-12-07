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
		fl := frame.Field{Name: q.Metric, Type: frame.Number, Values: vals, Config: frame.FieldConfig{Unit: resp.Unit}}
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
