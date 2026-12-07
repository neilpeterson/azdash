package connect

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
)

// TestLegacyQuery: today's metric and query blocks become azure queries on
// the default connection.
func TestLegacyQuery(t *testing.T) {
	q := LegacyQuery(config.Pane{Metric: &config.MetricSpec{Resource: "r", Name: "Requests", Split: "Code"}})
	var m MetricsQuery
	json.Unmarshal(q.Fields, &m)
	if q.Connection != Default || m != (MetricsQuery{Kind: "metrics", Resource: "r", Metric: "Requests", Aggregation: "sum", Split: "Code"}) {
		t.Errorf("%s %+v", q.Connection, m)
	}
	q = LegacyQuery(config.Pane{Query: &config.QuerySpec{Resource: "r", KQL: "  T | take 5\n"}})
	var l LogsQuery
	json.Unmarshal(q.Fields, &l)
	if l != (LogsQuery{Kind: "logs", Resource: "r", KQL: "T | take 5"}) {
		t.Errorf("%+v", l)
	}
}

// TestSource: the ID is the connection and the compacted query (so the same
// query in two panes is fetched once), and Fetch runs the query.
func TestSource(t *testing.T) {
	f := &Fake{Fn: func(q Query, w data.Window) ([]frame.Frame, error) { return []frame.Frame{{Name: "x"}}, nil }}
	a := Source{Conn: f, Q: Query{Fields: json.RawMessage(`{"kind": "logs",  "kql": "T"}`)}}
	b := Source{Conn: f, Q: Query{Fields: json.RawMessage(`{"kind":"logs","kql":"T"}`)}}
	if a.ID() != b.ID() || a.ID() != `azure|{"kind":"logs","kql":"T"}` {
		t.Errorf("%q %q", a.ID(), b.ID())
	}
	fs, err := a.Fetch(context.Background(), data.Window{})
	if err != nil || fs[0].Name != "x" || f.Count() != 1 {
		t.Errorf("%v %v %d", fs, err, f.Count())
	}
}
