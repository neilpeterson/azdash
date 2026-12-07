// Package connect is how panes get data without knowing where it comes
// from: a Connector (one per kind of data source) opens named Connections,
// and a Connection runs Queries for a time window and returns frames. The
// list of connectors is built in cmd/azdash (connectors import this package,
// so it can't import them).
package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
)

// Connector is one kind of data source.
type Connector interface {
	Type() string                  // "azure"
	ConfigSchema() json.RawMessage // a connection's settings
	QuerySchema() json.RawMessage  // one query's fields
	Open(name string, cfg json.RawMessage, env Env) (Connection, error)
}

// Env is what azdash hands a connector when it opens a connection. Empty
// for now; a connector that makes its own HTTP calls will get the guarded
// transport and the audit log here.
type Env struct{}

// Connection is an opened data source.
type Connection interface {
	Name() string
	Query(ctx context.Context, q Query, w data.Window) ([]frame.Frame, error)
}

// Query is one query: which connection, and fields only its connector reads.
type Query struct {
	Connection string
	Fields     json.RawMessage
}

// Validator is a connection that can check a query before it's saved.
type Validator interface {
	// Validate runs q and describes what came back (columns, row count),
	// for the agent; an error says what's wrong with q.
	Validate(ctx context.Context, q Query, w data.Window, o LookupOptions) (map[string]any, error)
}

// Discoverer is a connection with lookups the agent can call (find
// resources, list metrics…). Every lookup is a read.
type Discoverer interface {
	Lookups(o LookupOptions) []Lookup
}

// LookupOptions are the user's settings that shape a lookup's answer.
type LookupOptions struct {
	// SendData lets a lookup return sample values; off, only shapes.
	SendData bool
	Now      func() time.Time
}

// Lookup is one agent-callable lookup (a tool).
type Lookup struct {
	Name        string
	Description string
	Schema      json.RawMessage // JSON Schema of the arguments
	Run         func(ctx context.Context, args json.RawMessage) (any, error)
}

// ---------- sources ----------

// Source runs one query through its connection: it's what a pane hands the
// data loader.
type Source struct {
	Conn Connection
	Q    Query
}

// ID is the connection and the query's fields, compacted (the cache key).
func (s Source) ID() string {
	var b bytes.Buffer
	if json.Compact(&b, s.Q.Fields) != nil {
		b.Reset()
		b.Write(s.Q.Fields)
	}
	return s.Conn.Name() + "|" + b.String()
}

// Fetch runs the query for w.
func (s Source) Fetch(ctx context.Context, w data.Window) ([]frame.Frame, error) {
	return s.Conn.Query(ctx, s.Q, w)
}

// ---------- today's file format ----------

// Default is the connection every pane uses until dashboards name their
// own (#57).
const Default = "azure"

// MetricsQuery is the azure connector's metrics query, as today's `metric:`
// block writes it.
type MetricsQuery struct {
	Kind        string `json:"kind"` // "metrics"
	Resource    string `json:"resource"`
	Metric      string `json:"metric"`
	Aggregation string `json:"aggregation"` // sum, avg, min, max, count
	Split       string `json:"split,omitempty"`
}

// LogsQuery is the azure connector's resource-scoped logs query, as today's
// `query:` block writes it.
type LogsQuery struct {
	Kind     string `json:"kind"` // "logs"
	Resource string `json:"resource"`
	KQL      string `json:"kql"`
}

// LegacyQuery is a pane's query in today's file format, for the default
// connection. #57 replaces it with the `query:`/`queries:` blocks.
func LegacyQuery(p config.Pane) Query {
	var v any
	switch {
	case p.Metric != nil:
		m := p.Metric
		v = MetricsQuery{Kind: "metrics", Resource: m.Resource, Metric: m.Name, Aggregation: m.Agg(), Split: m.Split}
	case p.Query != nil:
		v = LogsQuery{Kind: "logs", Resource: p.Query.Resource, KQL: strings.TrimSpace(p.Query.KQL)}
	default:
		return Query{Connection: Default}
	}
	b, _ := json.Marshal(v)
	return Query{Connection: Default, Fields: b}
}
