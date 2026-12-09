package azure

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// QueryMany (connect.Batcher) answers a round's queries on this
// connection (#80). Metrics queries that share subscription, region,
// resource type, metric, aggregation and split go to Azure Monitor's
// metrics:getBatch, up to az.BatchMax resources a call; everything else,
// and a metrics query whose resource's region isn't known yet, is read on
// its own. Calls run concurrently.
//
// Failures: a throttled batch (429) gives every query in it the error, so
// each backs off; any other failed call, or a resource missing from the
// answer, reads those queries on their own (so each shows its own error);
// a resource's own error in the answer goes to its query only.
func (c *Connection) QueryMany(ctx context.Context, qs []connect.Query, w data.Window) []data.Result {
	out := make([]data.Result, len(qs))
	type group struct {
		b   az.Batch
		vs  []query
		idx []int
	}
	var groups []*group
	open := map[string]*group{}
	var singles []int
	for i, q := range qs {
		v, err := decodeQuery(q)
		if err != nil || v.Kind != "metrics" || c.c.Batch == nil {
			singles = append(singles, i)
			continue
		}
		region, sub, ns := c.regions.get(v.Resource), az.Subscription(v.Resource), resourceType(v.Resource)
		if region == "" || sub == "" || ns == "" {
			singles = append(singles, i)
			continue
		}
		k := strings.ToLower(sub+"|"+region+"|"+ns) + "|" + v.Metric + "|" + v.Aggregation + "|" + v.Split
		g := open[k]
		if g == nil || len(g.idx) == az.BatchMax {
			g = &group{b: az.Batch{Subscription: sub, Region: region, Namespace: ns, Query: az.MetricQuery{
				Name: v.Metric, Aggregation: azureAggregation(v.Aggregation), Split: v.Split,
				Start: w.Start, End: w.End, Grain: w.Grain,
			}}}
			open[k] = g
			groups = append(groups, g)
		}
		g.b.Resources = append(g.b.Resources, v.Resource)
		g.vs = append(g.vs, v)
		g.idx = append(g.idx, i)
	}

	var wg sync.WaitGroup
	one := func(i int) {
		fs, err := c.Query(ctx, qs[i], w)
		out[i] = data.Result{Frames: fs, Err: err}
	}
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	for _, i := range singles {
		run(func() { one(i) })
	}
	for _, g := range groups {
		if len(g.idx) == 1 {
			run(func() { one(g.idx[0]) })
			continue
		}
		run(func() {
			rs, err := c.c.Batch.QueryBatch(ctx, g.b)
			if err != nil {
				if data.DelayOf(err) > 0 {
					for _, i := range g.idx {
						out[i] = data.Result{Err: err}
					}
					return
				}
				rs = nil // read each on its own: each gets its own answer
			}
			now := time.Now()
			var inner sync.WaitGroup
			for j, i := range g.idx {
				res, ok := rs[strings.ToLower(g.b.Resources[j])]
				switch {
				case !ok:
					inner.Add(1)
					go func() { defer inner.Done(); one(i) }()
				case res.Err != nil:
					out[i] = data.Result{Err: res.Err}
				default:
					c.regions.set(g.b.Resources[j], res.Resp.Region)
					out[i] = data.Result{Frames: []frame.Frame{metricsFrame(res.Resp, g.vs[j], w, now)}}
				}
			}
			inner.Wait()
		})
	}
	wg.Wait()
	return out
}

// resourceType is a resource ID's type, which is its metrics namespace:
// the provider and each type segment (Microsoft.Web/sites,
// Microsoft.Sql/servers/databases); "" when id isn't a resource ID.
func resourceType(id string) string {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	for i, p := range parts {
		if !strings.EqualFold(p, "providers") || i+2 >= len(parts) {
			continue
		}
		rest := parts[i+1:] // namespace, type, name, type, name…
		t := rest[0]
		for j := 1; j < len(rest); j += 2 {
			t += "/" + rest[j]
		}
		if len(rest)%2 == 0 { // a type without a name: not a resource
			return ""
		}
		return t
	}
	return ""
}

// regions remembers each resource's region, as Azure reports it with
// metrics, so later rounds can batch (#80). Regions don't change, so they
// never expire; a file keeps them across runs ("" = memory only).
type regions struct {
	mu     sync.Mutex
	file   string
	m      map[string]string // lowercased resource ID -> region
	loaded bool
}

func newRegions(file string) *regions { return &regions{file: file, m: map[string]string{}} }

func (r *regions) load() {
	if r.loaded {
		return
	}
	r.loaded = true
	if r.file == "" {
		return
	}
	if b, err := os.ReadFile(r.file); err == nil {
		json.Unmarshal(b, &r.m)
		if r.m == nil {
			r.m = map[string]string{}
		}
	}
}

func (r *regions) get(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	return r.m[strings.ToLower(id)]
}

// set records id's region (a no-op for "" or one already known) and
// saves the file.
func (r *regions) set(id, region string) {
	region = strings.ToLower(strings.ReplaceAll(region, " ", ""))
	if id == "" || region == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	k := strings.ToLower(id)
	if r.m[k] == region {
		return
	}
	r.m[k] = region
	if r.file == "" {
		return
	}
	b, err := json.Marshal(r.m)
	if err != nil || os.MkdirAll(filepath.Dir(r.file), 0o700) != nil {
		return
	}
	tmp := r.file + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, r.file)
	}
}
