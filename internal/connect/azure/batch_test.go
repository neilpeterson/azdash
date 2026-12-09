package azure

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
)

func site(n int) string {
	return fmt.Sprintf("/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Web/sites/<app-%d>", n)
}

// answer is what a resource's metrics are, the same whichever path reads them.
func answer(resource string) az.MetricResponse {
	t := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	v := float64(len(resource))
	return az.MetricResponse{Unit: "Count", Region: "eastus", Series: []az.MetricSeries{{Points: []az.Point{{Time: t, Value: v}, {Time: t.Add(time.Minute), Value: v + 1}}}}}
}

func batchConn(b *az.FakeBatch) (*Connection, *az.FakeMetrics) {
	m := &az.FakeMetrics{Fn: func(r string, q az.MetricQuery) (az.MetricResponse, error) { return answer(r), nil }}
	if b.Fn == nil {
		b.Fn = func(x az.Batch) (map[string]az.BatchResult, error) {
			out := map[string]az.BatchResult{}
			for _, r := range x.Resources {
				out[strings.ToLower(r)] = az.BatchResult{Resp: answer(r)}
			}
			return out, nil
		}
	}
	return open(az.Clients{Metrics: m, Batch: b}).(*Connection), m
}

var batchWindow = data.Window{Start: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 5, 10, 2, 0, 0, time.UTC), Grain: time.Minute, Key: "1h", Live: true}

// TestQueryMany: regions are learned from single reads; after that,
// compatible metrics queries share a getBatch call (at most 50 resources),
// other queries are read alone, and the frames are the same either way.
func TestQueryMany(t *testing.T) {
	b := &az.FakeBatch{}
	c, m := batchConn(b)
	ctx := context.Background()
	var qs []connect.Query
	for i := range 60 {
		qs = append(qs, metrics(site(i), "Requests", "", ""))
	}
	qs = append(qs, metrics(site(0), "Http5xx", "", ""), logs(site(0), "T"))
	// regions unknown: every query is read alone
	first := c.QueryMany(ctx, qs[:61], batchWindow)
	if b.Count() != 0 || m.Count() != 61 {
		t.Fatalf("first round: %d batches, %d single reads", b.Count(), m.Count())
	}
	// regions known: 60 Requests in two batches (50 + 10); Http5xx alone
	// (one resource), logs alone
	m.Calls = nil
	second := c.QueryMany(ctx, qs, batchWindow)
	if b.Count() != 2 || len(b.Calls[0].Resources)+len(b.Calls[1].Resources) != 60 || max(len(b.Calls[0].Resources), len(b.Calls[1].Resources)) != az.BatchMax {
		t.Fatalf("batches %d", b.Count())
	}
	x := b.Calls[0]
	if x.Region != "eastus" || x.Subscription != "<sub>" || x.Namespace != "Microsoft.Web/sites" || x.Query.Name != "Requests" || x.Query.Aggregation != "Total" || !x.Query.Start.Equal(batchWindow.Start) || x.Query.Grain != time.Minute {
		t.Errorf("batch %+v", x)
	}
	if m.Count() != 1 { // Http5xx; logs has no FakeLogs so it errors, alone
		t.Errorf("%d single metrics reads, want 1", m.Count())
	}
	for i := range 61 {
		if first[i].Err != nil || second[i].Err != nil {
			t.Fatalf("%d: %v / %v", i, first[i].Err, second[i].Err)
		}
		a, z := first[i].Frames, second[i].Frames
		a[0].Meta.Fetched, z[0].Meta.Fetched = time.Time{}, time.Time{}
		if !reflect.DeepEqual(a, z) {
			t.Errorf("%d: single %+v, batched %+v", i, a, z)
		}
	}
	if second[61].Err == nil {
		t.Error("logs query without a logs client should fail on its own")
	}
}

type throttle struct{}

func (throttle) Error() string        { return "429" }
func (throttle) Delay() time.Duration { return time.Minute }

// TestQueryManyFailures: a throttled batch gives every query the error; any
// other failed call, or a resource missing from the answer, reads those
// queries alone; a resource's own error stays its own.
func TestQueryManyFailures(t *testing.T) {
	ctx := context.Background()
	qs := []connect.Query{metrics(site(1), "Requests", "", ""), metrics(site(2), "Requests", "", ""), metrics(site(3), "Requests", "", "")}
	learn := func(c *Connection) {
		c.QueryMany(ctx, qs, batchWindow)
	}

	c, _ := batchConn(&az.FakeBatch{Fn: func(az.Batch) (map[string]az.BatchResult, error) { return nil, throttle{} }})
	learn(c)
	for i, r := range c.QueryMany(ctx, qs, batchWindow) {
		if data.DelayOf(r.Err) != time.Minute {
			t.Errorf("throttled %d: %v", i, r.Err)
		}
	}

	c, m := batchConn(&az.FakeBatch{Fn: func(az.Batch) (map[string]az.BatchResult, error) { return nil, errors.New("400 bad request") }})
	learn(c)
	m.Calls = nil
	for i, r := range c.QueryMany(ctx, qs, batchWindow) {
		if r.Err != nil || r.Frames == nil {
			t.Errorf("fallback %d: %v", i, r.Err)
		}
	}
	if m.Count() != 3 {
		t.Errorf("fallback read %d alone, want 3", m.Count())
	}

	c, m = batchConn(&az.FakeBatch{Fn: func(x az.Batch) (map[string]az.BatchResult, error) {
		return map[string]az.BatchResult{
			strings.ToLower(site(1)): {Resp: answer(site(1))},
			strings.ToLower(site(2)): {Err: errors.New("<app-2>: metric not found")},
			// site(3) missing from the answer
		}, nil
	}})
	learn(c)
	m.Calls = nil
	rs := c.QueryMany(ctx, qs, batchWindow)
	if rs[0].Err != nil || rs[1].Err == nil || !strings.Contains(rs[1].Err.Error(), "metric not found") || rs[2].Err != nil || rs[2].Frames == nil {
		t.Errorf("per resource: %+v", rs)
	}
	if m.Count() != 1 || m.Calls[0].Name != "Requests" {
		t.Errorf("only the missing resource is read alone: %d", m.Count())
	}
}

func TestResourceType(t *testing.T) {
	for id, want := range map[string]string{
		site(1): "Microsoft.Web/sites",
		"/subscriptions/s/resourceGroups/g/providers/Microsoft.Sql/servers/a/databases/b": "Microsoft.Sql/servers/databases",
		"/subscriptions/s/resourceGroups/g/providers/Microsoft.Sql/servers":               "",
		"/subscriptions/s/resourceGroups/g":                                               "",
		"not an id":                                                                       "",
	} {
		if got := resourceType(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

// TestRegionsFile: regions are kept across runs, keyed case-insensitively.
func TestRegionsFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "regions.json")
	r := newRegions(f)
	r.set(site(1), "East US")
	r.set(site(2), "")
	if got := newRegions(f).get(strings.ToUpper(site(1))); got != "eastus" {
		t.Errorf("region %q", got)
	}
	if newRegions(f).get(site(2)) != "" {
		t.Error("empty region stored")
	}
}
