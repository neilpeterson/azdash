// Package demo is the built-in demo connection: `termetry demo` uses it in
// place of every connection, so a dashboard renders without Azure. It is
// not a connector type in the file format or the schema.
//
// It answers azure-shaped queries (metrics and logs) and github ones
// (issues, prs, runs: made-up items through the github connector's own
// frames) and prometheus ones (range, instant: made-up series through the
// prometheus connector's own frames), and ignores keys it doesn't know. It doesn't run sqlserver
// queries (#98). Every value is a function of the query and the time bucket,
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
	"github.com/neilpeterson/termetry/internal/connect/github"
	"github.com/neilpeterson/termetry/internal/connect/prometheus"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// Name is the demo connection's name.
const Name = "demo"

// Caption ends every caption, so a demo pane says where its data is from.
const Caption = "demo data"

// Connection is the demo connection.
type Connection struct {
	// Now stamps frames (Meta.Fetched); nil = time.Now. Values never
	// depend on it.
	Now func() time.Time
}

// New is a demo connection.
func New() *Connection { return &Connection{} }

var (
	_ connect.Connection = (*Connection)(nil)
	_ connect.Describer  = (*Connection)(nil)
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
	if prometheus.IsQuery(q.Fields) {
		d := prometheus.Describe("", q.Fields)
		d.Caption += " · " + Caption
		d.From = Caption
		return d
	}
	if github.IsKind(v.Kind) {
		d := github.Describe(v.Kind, "", q.Fields)
		d.Caption += " · " + Caption
		d.From = Caption
		return d
	}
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
	if v.Kind == "sql" {
		return nil, errors.New("the demo doesn't run SQL queries")
	}
	if prometheus.IsQuery(q.Fields) {
		return prometheus.DemoFrames(q.Fields, w, now)
	}
	if github.IsKind(v.Kind) {
		return github.Frames(q.Fields, github.DemoItems(q.Fields, w), w, now), nil
	}
	if v.Metric != "" || v.Kind == "metrics" {
		return []frame.Frame{metrics(v, w, now)}, nil
	}
	f := logs(v, w, now)
	connect.AggregationsFromNames(&f) // as the azure connector does
	return []frame.Frame{f}, nil
}
