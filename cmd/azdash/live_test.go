package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neilpeterson/azdash/examples"
	"github.com/neilpeterson/azdash/internal/catalog"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/connect"
	connazure "github.com/neilpeterson/azdash/internal/connect/azure"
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
		if strings.Contains(p.Query.String("resource"), "Microsoft.Cdn") {
			id = afd
		}
		p.Query.Set("resource", id)
	}
	catalog.Use()
	if errs := config.Validate(d); len(errs) > 0 {
		t.Fatal(errs)
	}
	conn, err := connazure.OpenDefault()
	if err != nil {
		t.Fatal(err)
	}
	w := data.PresetWindow("4h", time.Now())
	for _, p := range d.Panes {
		ctx, cancel := context.WithTimeout(context.Background(), data.Timeout)
		fs, err := conn.Query(ctx, connect.FromConfig(*p.Query), w)
		cancel()
		if err != nil {
			t.Errorf("%s: %v", p.Title, err)
			continue
		}
		for _, f := range fs {
			var labels []string
			for _, fl := range f.Fields {
				for k, v := range fl.Labels {
					labels = append(labels, k+"="+v)
				}
			}
			t.Logf("%s: %d rows, %d fields %v, capped %d", p.Title, f.Len(), len(f.Fields), labels, f.Meta.Capped)
			if f.Len() == 0 {
				t.Errorf("%s: no data", p.Title)
			}
		}
	}
	log, _ := os.ReadFile(guard.AuditPath())
	if strings.Contains(string(log), "BLOCK") || strings.Count(string(log), "allow") < 3 {
		t.Errorf("audit log:\n%s", log)
	}
}
