// Package demo is the built-in demo connection: `termetry demo` uses it in
// place of every connection, so a dashboard renders without Azure. It is
// not a connector type in the file format, the schema or the agent's
// guidance.
//
// It answers azure-shaped queries (metrics and logs) and ignores keys it
// doesn't know. Every value is a function of the query and the time bucket,
// never of the clock or a random seed, so refreshes, zooms, a previous
// window and tests all see the same numbers. Shapes are chosen from names:
// a metric's name and split, a log column's name.
package demo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// Name is the demo connection's name.
const Name = "demo"

// Caption ends every caption, so a demo pane says where its data is from.
const Caption = "demo data"

// ErrNotInDemo is what the agent's Azure lookups answer in demo mode.
var ErrNotInDemo = errors.New("not in demo")

// Connection is the demo connection.
type Connection struct {
	// Now stamps frames (Meta.Fetched); nil = time.Now. Values never
	// depend on it.
	Now func() time.Time
	// lookups are the agent's lookups this stands in for (their names and
	// schemas), each answering ErrNotInDemo.
	lookups []connect.Lookup
}

// New is a demo connection. lookups are the lookups of the connections it
// replaces (for azure: find_resources, list_metrics, list_tables,
// test_query): the agent still sees them, and each answers "not in demo".
func New(lookups []connect.Lookup) *Connection {
	c := &Connection{}
	for _, l := range lookups {
		l.Run = func(context.Context, json.RawMessage) (any, error) { return nil, ErrNotInDemo }
		c.lookups = append(c.lookups, l)
	}
	return c
}

var (
	_ connect.Connection = (*Connection)(nil)
	_ connect.Describer  = (*Connection)(nil)
	_ connect.Discoverer = (*Connection)(nil)
	_ connect.Chooser    = (*Connection)(nil)
)

// Subscriptions and ResourceGroups are what demo mode lists for
// subscription and resource-group parameters: made-up names and
// placeholder-shaped IDs, never real ones.
var (
	Subscriptions = []connect.Choice{
		{Value: "00000000-0000-0000-0000-000000000001", Label: "demo-production"},
		{Value: "00000000-0000-0000-0000-000000000002", Label: "demo-staging"},
		{Value: "00000000-0000-0000-0000-000000000003", Label: "demo-sandbox"},
	}
	ResourceGroups = []string{"rg-web", "rg-data", "rg-network", "rg-monitoring"}
)

// Choices lists demo subscriptions and resource groups (the same groups
// for every subscription).
func (c *Connection) Choices(_ context.Context, q connect.ChoiceQuery) ([]connect.Choice, error) {
	switch q.Type {
	case "subscription":
		return append([]connect.Choice(nil), Subscriptions...), nil
	case "resource-group":
		out := make([]connect.Choice, len(ResourceGroups))
		for i, g := range ResourceGroups {
			out[i] = connect.Choice{Value: g}
		}
		return out, nil
	}
	return nil, errors.New("demo lists subscriptions and resource groups")
}

func (c *Connection) Name() string { return Name }

func (c *Connection) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Lookups are the replaced connections' lookups, each answering "not in
// demo".
func (c *Connection) Lookups(connect.LookupOptions) []connect.Lookup { return c.lookups }

// query is the keys the demo reads from any query; the rest are ignored.
type query struct {
	Kind        string `json:"kind"`
	Resource    string `json:"resource"`
	Workspace   string `json:"workspace"`
	Metric      string `json:"metric"`
	Aggregation string `json:"aggregation"`
	Split       string `json:"split"`
	KQL         string `json:"kql"`
}

func read(q connect.Query) query {
	var raw map[string]any
	json.Unmarshal(q.Fields, &raw)
	s := func(k string) string {
		v, _ := raw[k].(string)
		return v
	}
	return query{Kind: s("kind"), Resource: s("resource"), Workspace: s("workspace"), Metric: s("metric"),
		Aggregation: s("aggregation"), Split: s("split"), KQL: s("kql")}
}

// Describe names a query the way the azure connection would, without the
// <placeholder> brackets, and says the data is demo data.
func (c *Connection) Describe(q connect.Query) connect.Description {
	v := read(q)
	name := shortName(v.Resource)
	if name == "" {
		name = shortName(v.Workspace)
	}
	caption := v.Kind
	switch {
	case v.Metric != "":
		agg := v.Aggregation
		if agg == "" {
			agg = "sum"
		}
		caption = v.Metric + " (" + agg + ")"
		if v.Split != "" {
			caption += " by " + v.Split
		}
	case v.KQL != "":
		table := "logs"
		if f := strings.Fields(v.KQL); len(f) > 0 {
			table = f[0]
		}
		caption = "logs · " + table
	}
	if caption == "" {
		caption = Caption
	} else {
		caption += " · " + Caption
	}
	return connect.Description{Name: name, Caption: caption, From: Caption}
}

// shortName is the last segment of a resource or workspace ID, without
// <placeholder> brackets.
func shortName(id string) string {
	id = strings.Trim(id, "/ ")
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	return strings.NewReplacer("<", "", ">", "").Replace(id)
}

// Query answers q for w: a metrics query (one with a metric) as a time
// series, a logs query (one with KQL) read loosely from its KQL, anything
// else as a generic table.
func (c *Connection) Query(_ context.Context, q connect.Query, w data.Window) ([]frame.Frame, error) {
	v := read(q)
	now := c.now()
	if v.Metric != "" || v.Kind == "metrics" {
		return []frame.Frame{metrics(v, w, now)}, nil
	}
	return []frame.Frame{logs(v, w, now)}, nil
}
