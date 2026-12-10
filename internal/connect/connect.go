// Package connect is how panes get data without knowing where it comes
// from: a Connector (one per kind of data source) opens named Connections,
// and a Connection runs Queries for a time window and returns frames. The
// list of connectors is in internal/catalog (connectors import this
// package, so it can't import them).
package connect

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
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
	Open(name string, cfg json.RawMessage, env Env) (Connection, error)
}

// ConnectionQueryChecker is a connector whose query check also reads the
// settings of the connection the query runs on (azure: a logs query may
// take its workspace from its connection). Validation calls it in place of
// CheckQuery when the connector has it.
type ConnectionQueryChecker interface {
	CheckQueryOn(cfg, fields json.RawMessage) error
}

// Env is what termetry hands a connector when it opens a connection. Empty
// for now. A connector that makes its own HTTP calls builds its client on
// its own allowlist (guard.List.Transport), which also writes the audit
// log.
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
	// Full: the query set incremental: false, so it's always fetched in
	// full (#112). Not part of Fields or the cache key.
	Full bool
}

// FromConfig is a dashboard query as its connection reads it.
func FromConfig(q config.Query) Query {
	return Query{Connection: q.ConnectionName(), Fields: q.Fields(), Full: !q.Incremental()}
}

// Incremental is a connection that says which of its queries a live
// refresh may fetch incrementally: only the newest buckets, spliced onto
// the cached frames (#112). It answers true only when each bucket's value
// depends on that bucket's data alone. A connection without it is always
// fetched in full.
type Incremental interface {
	Incremental(q Query) bool
}

// Batcher is a connection that answers several queries in one call (#80):
// a result per query, in order (frames, or that query's error). The loader
// groups a round's due queries by connection and window and calls it once
// per group; a connection without it gets one Query per query.
type Batcher interface {
	QueryMany(ctx context.Context, qs []Query, w data.Window) []data.Result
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

// Keyer is a connection that says what it reads from: its type and a hash
// of its resolved settings (see SettingsKey). It goes into the cache key,
// so two connections with the same name but different settings (two
// dashboards whose ops-logs point at different workspaces) never share
// cached data.
type Keyer interface {
	Key() string
}

// SettingsKey is a connection's type and a short hash of its resolved
// settings (cfg is compacted first, so spacing doesn't matter).
func SettingsKey(typ string, cfg json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, cfg) != nil {
		b.Reset()
		b.Write(cfg)
	}
	sum := sha256.Sum256(append([]byte(typ+"\x00"), b.Bytes()...))
	return typ + ":" + hex.EncodeToString(sum[:8])
}

// ---------- sources ----------

// Source runs one query through its connection: it's what a pane hands the
// data loader.
type Source struct {
	Conn Connection
	Q    Query
}

// ID is the connection (its name and, when it says, its Key) and the
// query's fields, compacted: the cache key.
func (s Source) ID() string {
	var b bytes.Buffer
	if json.Compact(&b, s.Q.Fields) != nil {
		b.Reset()
		b.Write(s.Q.Fields)
	}
	name := s.Conn.Name()
	if k, ok := s.Conn.(Keyer); ok && k.Key() != "" {
		name += "@" + k.Key()
	}
	return name + "|" + b.String()
}

// Incremental reports whether a live refresh may fetch only the newest
// buckets (data.Incrementaler): the query allows it and its connection
// says it's safe.
func (s Source) Incremental() bool {
	if s.Q.Full {
		return false
	}
	c, ok := s.Conn.(Incremental)
	return ok && c.Incremental(s.Q)
}

// BatchKey (data.Batcher) is the connection's identity when it can batch,
// so the loader groups queries on the same connection; "" otherwise.
func (s Source) BatchKey() string {
	if _, ok := s.Conn.(Batcher); !ok {
		return ""
	}
	name := s.Conn.Name()
	if k, ok := s.Conn.(Keyer); ok && k.Key() != "" {
		name += "@" + k.Key()
	}
	return name
}

// FetchMany (data.Batcher) runs srcs, all on this source's connection, in
// one QueryMany and checks each result's frames like Fetch.
func (s Source) FetchMany(ctx context.Context, srcs []data.Source, w data.Window) []data.Result {
	qs := make([]Query, len(srcs))
	for i, x := range srcs {
		qs[i] = x.(Source).Q
	}
	rs := s.Conn.(Batcher).QueryMany(ctx, qs, w)
	for i := range rs {
		if rs[i].Err != nil {
			rs[i].Frames = nil
			continue
		}
		if err := frame.CheckAll(rs[i].Frames); err != nil {
			rs[i] = data.Result{Err: fmt.Errorf("the %s connection returned data termetry can't read: %w", s.Conn.Name(), err)}
		}
	}
	return rs
}

// Fetch runs the query for w and checks the frames against the frame
// contract (frame.Check), so a connector's bad frame shows as a pane error
// instead of being drawn wrong.
func (s Source) Fetch(ctx context.Context, w data.Window) ([]frame.Frame, error) {
	fs, err := s.Conn.Query(ctx, s.Q, w)
	if err != nil {
		return nil, err
	}
	if err := frame.CheckAll(fs); err != nil {
		return nil, fmt.Errorf("the %s connection returned data termetry can't read: %w", s.Conn.Name(), err)
	}
	return fs, nil
}

// SignIn is implemented by an error that means the user must sign in with
// another tool: termetry never signs in itself (spec, Sign-in belongs to
// other tools). Command is what to run ("az login", "gh auth login"), and
// the error's message names it.
type SignIn interface{ SignInCommand() string }

// SignInCommand is the command err asks the user to run, or "".
func SignInCommand(err error) string {
	var s SignIn
	if errors.As(err, &s) {
		return s.SignInCommand()
	}
	return ""
}

// Explained is implemented by an error that carries the source's own,
// longer explanation (where a query failed to parse, say) beside its short
// message: panes show the message; check and the query editor add this.
type Explained interface{ ErrorDetail() string }

// ErrorDetail is err's longer explanation, or "".
func ErrorDetail(err error) string {
	var e Explained
	if errors.As(err, &e) {
		return e.ErrorDetail()
	}
	return ""
}

// ---------- parameter choices ----------

// Choice is one value a dashboard parameter can take: the value
// substituted into queries, and what to show for it.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"` // "" = the value
	// Detail is a dim note beside the choice in a pick list (#182): a
	// metric's unit and aggregations, say.
	Detail string `json:"detail,omitempty"`
}

// ChoiceQuery asks a connection for a discovered parameter's choices:
// its type (subscription, resource-group) and, for resource-group, the
// subscription to list.
type ChoiceQuery struct {
	Type         string
	Subscription string
}

// Chooser is a connection that lists a parameter's choices (#39). Every
// listing is a read.
type Chooser interface {
	Choices(ctx context.Context, q ChoiceQuery) ([]Choice, error)
}

// ---------- suggestions ----------

// Suggester is a connection that suggests values for a query's keys in the
// query editor's pick lists (#182): ctrl+space on a `key: value` line asks
// the connection of the query under the cursor, with that query's fields
// (parameters resolved) and the key. Every suggestion is a read, and a
// connection should cache what it reads. A connection without it offers
// nothing.
//
// Suggest returns ErrNoSuggestions when it has nothing for key, a
// NeedKeyError when the query needs another key set first (a resource,
// say), or the source's own error.
type Suggester interface {
	Suggest(ctx context.Context, q Query, key string) ([]Choice, error)
}

// ErrNoSuggestions: the connection suggests nothing for that key.
var ErrNoSuggestions = errors.New("no suggestions")

// NeedKeyError says the query needs Key set before the connection can
// suggest anything for it.
type NeedKeyError struct{ Key string }

func (e NeedKeyError) Error() string { return "no suggestions: set " + e.Key + " first" }
