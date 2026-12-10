package azure

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
)

// TestSuggest (#182): a metrics query's metric, aggregation and split come
// from the resource's metric definitions, read once per resource; a
// failed read isn't kept. IDs are placeholders.
func TestSuggest(t *testing.T) {
	const res = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg/providers/Microsoft.Web/sites/app"
	fd := &az.FakeDefinitions{Defs: map[string][]az.MetricDefinition{res: {
		{Name: "Requests", Unit: "Count", Aggregations: []string{"Total", "Average"}, Dimensions: []az.Dimension{{Name: "Instance"}}},
		{Name: "requests/duration", Display: "Server response time", Unit: "MilliSeconds", Aggregations: []string{"Average"}},
	}}}
	c, err := New(&az.Clients{Definitions: fd}).Open("azure", nil, connect.Env{})
	if err != nil {
		t.Fatal(err)
	}
	s := c.(connect.Suggester)
	ctx := context.Background()
	q := func(f map[string]any) connect.Query { b, _ := json.Marshal(f); return connect.Query{Fields: b} }

	ms, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res}), "metric")
	if err != nil || len(ms) != 2 || ms[0].Value != "Requests" || ms[0].Detail != "count · sum, avg" ||
		ms[1].Detail != "Server response time · milliseconds · avg" {
		t.Fatalf("metrics %+v %v", ms, err)
	}
	as, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res, "metric": "requests"}), "aggregation")
	if err != nil || len(as) != 2 || as[0].Value != "sum" || as[1].Value != "avg" {
		t.Fatalf("aggregations %+v %v", as, err)
	}
	ds, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res, "metric": "Requests", "bogus": 1}), "split")
	if err != nil || len(ds) != 1 || ds[0].Value != "Instance" {
		t.Fatalf("dimensions %+v %v", ds, err)
	}
	if fd.Count() != 1 {
		t.Errorf("definitions read %d times; want once per resource", fd.Count())
	}

	var need connect.NeedKeyError
	if _, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": "<resource-id>"}), "metric"); !errors.As(err, &need) || need.Key != "resource" ||
		err.Error() != "no suggestions: set resource first" {
		t.Errorf("no resource: %v", err)
	}
	if _, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res}), "split"); !errors.As(err, &need) || need.Key != "metric" {
		t.Errorf("no metric: %v", err)
	}
	if _, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res}), "resource"); !errors.Is(err, connect.ErrNoSuggestions) {
		t.Errorf("resource: %v", err)
	}
	if _, err := s.Suggest(ctx, q(map[string]any{"kind": "logs", "resource": res}), "metric"); !errors.Is(err, connect.ErrNoSuggestions) {
		t.Errorf("logs: %v", err)
	}
	if _, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res, "metric": "Nope"}), "split"); err == nil {
		t.Error("an unknown metric has no dimensions")
	}

	// a failed read isn't cached
	const other = res + "2"
	fd.Err = errors.New("no read access to app2")
	if _, err := s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": other}), "metric"); err == nil || err.Error() != "no read access to app2" {
		t.Errorf("failed read: %v", err)
	}
	fd.Err = nil
	s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": other}), "metric")
	s.Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": other}), "metric")
	if fd.Count() != 3 {
		t.Errorf("reads %d; want the failed one retried, then cached", fd.Count())
	}
	if _, err := Offline().Suggest(ctx, q(map[string]any{"kind": "metrics", "resource": res}), "metric"); err == nil {
		t.Error("offline suggests nothing")
	}
}
