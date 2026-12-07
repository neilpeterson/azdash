package connect

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
)

// TestFromConfig: a file's query becomes the connector's fields, kind
// first, on its connection (azure when it names none).
func TestFromConfig(t *testing.T) {
	q := FromConfig(config.Query{Kind: "metrics", Params: []config.Param{{Key: "resource", Value: "r"}, {Key: "metric", Value: "M"}}})
	if q.Connection != config.DefaultConnection || string(q.Fields) != `{"kind":"metrics","resource":"r","metric":"M"}` {
		t.Errorf("%s %s", q.Connection, q.Fields)
	}
	if q := FromConfig(config.Query{Connection: "prod", Kind: "logs"}); q.Connection != "prod" {
		t.Errorf("%s", q.Connection)
	}
}

// TestDescribe: a connection that can't describe its queries gets the kind
// as the caption and its name as the source.
func TestDescribe(t *testing.T) {
	d := Describe(&Fake{N: "x"}, Query{Fields: json.RawMessage(`{"kind":"logs"}`)})
	if d != (Description{Caption: "logs", From: "x"}) {
		t.Errorf("%+v", d)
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
