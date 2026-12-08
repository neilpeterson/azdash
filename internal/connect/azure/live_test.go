package azure

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/guard"
)

// TestLiveDiscovery runs the four discovery tools against the signed-in
// az account (TERMETRY_LIVE=1; never in CI). TERMETRY_LIVE_TYPE picks the
// resource type to look for (default API Management) and TERMETRY_LIVE_NAME
// narrows it by name. Every request must
// pass the guard, and the audit log must show only reads.
func TestLiveDiscovery(t *testing.T) {
	if os.Getenv("TERMETRY_LIVE") != "1" {
		t.Skip("set TERMETRY_LIVE=1")
	}
	audit := filepath.Join(t.TempDir(), "audit.log")
	guard.SetAuditPath(audit)
	defer guard.SetAuditPath("")
	c, err := az.New()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]connect.Lookup{}
	conn, _ := New(c).Open(Type, nil, connect.Env{})
	for _, tl := range conn.(connect.Discoverer).Lookups(connect.LookupOptions{}) {
		m[tl.Name] = tl
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	run := func(name string, args any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(args)
		out, err := m[name].Run(ctx, b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		j, _ := json.Marshal(out)
		t.Logf("%s %s\n  → %s", name, b, clip(string(j), 600))
		var o map[string]any
		json.Unmarshal(j, &o)
		return o
	}
	typ := os.Getenv("TERMETRY_LIVE_TYPE")
	if typ == "" {
		typ = "Microsoft.ApiManagement/service"
	}
	found := run("find_resources", map[string]any{"type": typ, "name": os.Getenv("TERMETRY_LIVE_NAME")})
	rs, _ := found["resources"].([]any)
	if len(rs) == 0 {
		t.Fatalf("no %s in this account", typ)
	}
	id := rs[0].(map[string]any)["id"].(string)

	metrics := run("list_metrics", map[string]any{"resource": id})
	if ms, _ := metrics["metrics"].([]any); len(ms) == 0 {
		t.Error("no metric definitions")
	}
	tables := run("list_tables", map[string]any{"resource": id})
	ts, _ := tables["tables"].([]any)
	if len(ts) > 0 {
		table := ts[0].(string)
		run("list_tables", map[string]any{"resource": id, "table": table})
		q := run("test_query", map[string]any{"resource": id, "kql": table + " | project TimeGenerated", "range": "1d"})
		if _, ok := q["sample"]; ok {
			t.Error("rows returned with sendData off")
		}
		// a broken query comes back as an error the model can read
		if _, err := m["test_query"].Run(ctx, json.RawMessage(`{"resource":"`+id+`","kql":"`+table+` | whre x"}`)); err == nil {
			t.Error("bad KQL accepted")
		} else {
			t.Logf("bad KQL → %v", clip(err.Error(), 200))
		}
	} else {
		t.Log("no logs for this resource in the last day; list_tables and test_query checked only for the empty case")
	}

	raw, _ := os.ReadFile(audit)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) < 4 || f[1] != "allow" || (f[2] != "GET" && f[2] != "POST") {
			t.Errorf("audit: %s", l)
		}
	}
	t.Logf("audit: %d requests, all allowed reads", len(lines))
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
