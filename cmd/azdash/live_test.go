package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/azdash/examples"
	"github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/guard"
)

// TestLiveSample runs examples/sample.yaml against real Azure (read-only,
// through the guard). It needs AZDASH_LIVE=1, `az login`, and the resource
// IDs in AZDASH_AFD (a Front Door profile) and AZDASH_APIM (an API
// Management service). Never run in CI.
func TestLiveSample(t *testing.T) {
	afd, apim := os.Getenv("AZDASH_AFD"), os.Getenv("AZDASH_APIM")
	if os.Getenv("AZDASH_LIVE") != "1" || afd == "" || apim == "" {
		t.Skip("set AZDASH_LIVE=1, AZDASH_AFD and AZDASH_APIM to run")
	}
	guard.SetAuditPath(t.TempDir() + "/audit.log")
	d, err := config.Parse(examples.Sample)
	if err != nil {
		t.Fatal(err)
	}
	for i := range d.Panes {
		p := &d.Panes[i]
		id := apim
		if strings.Contains(p.Resource(), "Microsoft.Cdn") {
			id = afd
		}
		if p.Metric != nil {
			p.Metric.Resource = id
		} else {
			p.Query.Resource = id
		}
	}
	if errs := config.Validate(d); len(errs) > 0 {
		t.Fatal(errs)
	}
	c, err := azure.New()
	if err != nil {
		t.Fatal(err)
	}
	w := data.PresetWindow("4h", time.Now())
	for _, p := range d.Panes {
		var src data.Source
		if p.Metric != nil {
			src = &data.MetricSource{Spec: *p.Metric, API: c.Metrics}
		} else {
			src = &data.LogSource{Spec: *p.Query, API: c.Logs}
		}
		ctx, cancel := context.WithTimeout(context.Background(), azure.Timeout)
		r, err := src.Fetch(ctx, w)
		cancel()
		if err != nil {
			t.Errorf("%s: %v", p.Title, err)
			continue
		}
		switch v := r.(type) {
		case data.Series:
			t.Logf("%s: %d points, keys %v, unit %s", p.Title, v.N(), keys(v.Dims), v.Unit)
			if v.N() == 0 {
				t.Errorf("%s: no data", p.Title)
			}
		case data.Table:
			t.Logf("%s: %d rows, %d columns, capped %v", p.Title, len(v.Rows), len(v.Cols), v.Capped)
			if len(v.Rows) == 0 {
				t.Errorf("%s: no rows", p.Title)
			}
		}
	}
	log, _ := os.ReadFile(guard.AuditPath())
	if strings.Contains(string(log), "BLOCK") || strings.Count(string(log), "allow") < 3 {
		t.Errorf("audit log:\n%s", log)
	}
}

func keys(m map[string][]float64) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
