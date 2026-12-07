// Package connect is how panes get data without knowing where it comes
// from: a Connector (one per kind of data source) opens named Connections,
// and a Connection runs Queries for a time window and returns frames. The
// list of connectors is in internal/catalog (connectors import this
// package, so it can't import them).
package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
)

// Connector is one kind of data source.
type Connector interface {
	Type() string                  // "azure"
	ConfigSchema() json.RawMessage // a connection's settings
	QuerySchema() json.RawMessage  // one query's fields (kind and the kind's keys)
	// CheckConfig and CheckQuery validate a connection's settings and a
	// query's fields when a dashboard loads, with messages for the user.
	CheckConfig(cfg json.RawMessage) error
	CheckQuery(fields json.RawMessage) error
	// Guidance is a paragraph for the agent's instructions: how to write
	// this connector's queries and find what they need.
	Guidance() string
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

// FromConfig is a dashboard query as its connection reads it.
func FromConfig(q config.Query) Query {
	return Query{Connection: q.ConnectionName(), Fields: q.Fields()}
}

// Description is what a connection says about a query for a pane's title
// and messages, so widgets never read connector-specific keys.
type Description struct {
	Name    string // a short name for the title (azure: the resource's name)
	Caption string // what the query reads (azure: "Requests (sum) by Code", or the log table)
	From    string // the service, for "loading 4h from …" (azure: Azure Monitor, Log Analytics)
	Empty   string // what to say when a query returns no rows ("" = a plain "no rows")
}

// Describer is a connection that describes its queries.
type Describer interface {
	Describe(q Query) Description
}

// Describe asks conn to describe q; a connection that can't gets the
// query's kind as its caption.
func Describe(conn Connection, q Query) Description {
	if d, ok := conn.(Describer); ok {
		return d.Describe(q)
	}
	return describeKind(conn, q)
}

func describeKind(conn Connection, q Query) Description {
	var v struct{ Kind string }
	json.Unmarshal(q.Fields, &v)
	return Description{Caption: v.Kind, From: conn.Name()}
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
