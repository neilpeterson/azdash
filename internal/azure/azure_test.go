package azure

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/neilpeterson/termetry/internal/guard"
)

const res = "/subscriptions/sub1/resourceGroups/rg/providers/Microsoft.ApiManagement/service/apim1"

type staticCred struct{}

func (staticCred) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "t", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// replay serves recorded responses by URL and records what it saw.
type replay struct {
	status int
	header http.Header
	file   string
	seen   []*http.Request
}

func (r *replay) Do(req *http.Request) (*http.Response, error) {
	r.seen = append(r.seen, req)
	body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "azure", r.file))
	if err != nil {
		return nil, err
	}
	st := r.status
	if st == 0 {
		st = 200
	}
	h := r.header
	if h == nil {
		h = http.Header{}
	}
	h.Set("Content-Type", "application/json")
	if st >= 400 {
		body = []byte(`{"error":{"code":"Err","message":"recorded error"}}`)
	}
	return &http.Response{StatusCode: st, Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}

func init() { guard.SetAuditPath("") }

func TestMetricsRecorded(t *testing.T) {
	tr := &replay{file: "metrics_split.json"}
	c, err := newWith(staticCred{}, tr)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	r, err := c.Metrics.List(context.Background(), res, MetricQuery{
		Name: "Requests", Aggregation: "Total", Split: "GatewayResponseCodeCategory",
		Start: start, End: start.Add(20 * time.Minute), Grain: 5 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Unit != "Count" || len(r.Series) != 2 || r.Series[0].Dim != "2xx" || len(r.Series[0].Points) != 3 || r.Series[1].Points[2].Value != 7 {
		t.Fatalf("%+v", r)
	}
	u := tr.seen[0].URL
	if tr.seen[0].Method != "GET" || u.Host != "management.azure.com" || !strings.Contains(u.RawQuery, "interval=PT5M") || !strings.Contains(u.RawQuery, "aggregation=Total") {
		t.Errorf("request %s %s", tr.seen[0].Method, u)
	}
}

func TestLogsRecorded(t *testing.T) {
	tr := &replay{file: "logs_apim.json"}
	c, _ := newWith(staticCred{}, tr)
	r, err := c.Logs.QueryResource(context.Background(), res, "AzureDiagnostics | take 1", time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cols) != 4 || r.Cols[0].Type != "datetime" || len(r.Rows) != 3 || r.Rows[1][3] != nil {
		t.Fatalf("%+v", r)
	}
	if req := tr.seen[0]; req.Method != "POST" || req.URL.Host != "api.loganalytics.io" || !strings.HasSuffix(req.URL.Path, "/query") {
		t.Errorf("request %s %s", req.Method, req.URL)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		status int
		header http.Header
		kind   Kind
		msg    string
	}{
		{401, nil, KindAuth, "not signed in to Azure: run az login"},
		{403, nil, KindForbidden, "no read access to apim1"},
		{404, nil, KindNotFound, "not found: apim1"},
		{429, http.Header{"Retry-After": {"30"}}, KindThrottled, "refresh delayed"},
	}
	for _, c := range cases {
		tr := &replay{file: "metrics_split.json", status: c.status, header: c.header}
		cl, _ := newWith(staticCred{}, tr)
		_, err := cl.Metrics.List(context.Background(), res, MetricQuery{Name: "Requests", Start: time.Now().Add(-time.Hour), End: time.Now(), Grain: time.Minute})
		var e *Error
		if !errors.As(err, &e) || e.Kind != c.kind || e.Msg != c.msg {
			t.Errorf("%d: %v", c.status, err)
			continue
		}
		if c.status == 429 && e.RetryAfter != 30*time.Second {
			t.Errorf("retry after %v", e.RetryAfter)
		}
		if c.status == 429 && len(tr.seen) != 1 {
			t.Errorf("429 was retried inside the SDK (%d tries)", len(tr.seen))
		}
	}
	if e := Explain(context.DeadlineExceeded, res).(*Error); e.Kind != KindNetwork {
		t.Errorf("timeout: %v", e)
	}
}

func TestISOGrain(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Minute: "PT1M", 5 * time.Minute: "PT5M", time.Hour: "PT1H", 6 * time.Hour: "PT6H", 24 * time.Hour: "P1D"} {
		if got := isoGrain(d); got != want {
			t.Errorf("%v: %s", d, got)
		}
	}
}

// TestClientsUseGuard fails if any Azure SDK client is built outside this
// package, or inside it without ClientOptions (which carries the guard).
func TestClientsUseGuard(t *testing.T) {
	for _, f := range unguardedClients(t, filepath.Join("..", "..")) {
		t.Errorf("builds an Azure client without the guard: %s", f)
	}
	// And the options themselves carry the guard.
	o := ClientOptions(nil)
	if len(o.PerCallPolicies) == 0 || len(o.PerRetryPolicies) == 0 {
		t.Fatal("ClientOptions lost the guard policy")
	}
}

// TestUnguardedClientsWalk: the scan covers only this checkout. It finds a
// client built outside internal/azure or without ClientOptions, and skips
// hidden folders (.git, .claude) and nested checkouts such as worktrees.
func TestUnguardedClientsWalk(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bad := "c, _ := armmonitor.NewMetricsClient(sub, cred, nil)\n"
	good := "c, _ := armmonitor.NewMetricsClient(sub, cred, &arm.ClientOptions{ClientOptions: ClientOptions(t)})\n"
	write("internal/azure/ok.go", good)
	write("internal/azure/noopts.go", bad)
	write("internal/app/outside.go", good)
	write("internal/azure/skip_test.go", bad)
	write(".claude/worktrees/w/internal/azure/azure.go", good)
	write(".claude/worktrees/w/internal/app/x.go", bad)
	write("nested/.git", "gitdir: /elsewhere\n")
	write("nested/internal/app/x.go", bad)

	got := unguardedClients(t, root)
	want := []string{
		filepath.Join(root, "internal", "app", "outside.go") + ":1",
		filepath.Join(root, "internal", "azure", "noopts.go") + ":1",
	}
	if len(got) != len(want) {
		t.Fatalf("found %d, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]+" ") {
			t.Errorf("finding %d = %q, want %s", i, got[i], want[i])
		}
	}
}

// unguardedClients lists, as "path:line code", every Azure SDK client built
// under root outside internal/azure or without ClientOptions. It reads only
// this checkout: hidden folders (.git, .claude, …) and any folder that is its
// own checkout (it has a .git file or folder, like a worktree) are skipped.
func unguardedClients(t *testing.T, root string) []string {
	t.Helper()
	ctor := regexp.MustCompile(`\b(azlogs|armmonitor|armresourcegraph|azmetrics|arm[a-z]+)\.New[A-Za-z]*Client\(`)
	azure := filepath.Join(root, "internal", "azure")
	var found []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !ctor.MatchString(line) {
				continue
			}
			if filepath.Dir(p) != azure || !strings.Contains(line, "ClientOptions(") {
				found = append(found, fmt.Sprintf("%s:%d %s", p, i+1, strings.TrimSpace(line)))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// TestBlockedNeverSent drives a client whose request the guard refuses.
func TestBlockedNeverSent(t *testing.T) {
	tr := &replay{file: "metrics_split.json"}
	c, _ := newWith(staticCred{}, tr)
	// A resource path that hits a secret-returning operation is refused.
	_, err := c.Metrics.List(context.Background(), "/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/a/listKeys", MetricQuery{Name: "x", Start: time.Now().Add(-time.Hour), End: time.Now(), Grain: time.Minute})
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindBlocked || len(tr.seen) != 0 {
		t.Fatalf("err %v, sent %d", err, len(tr.seen))
	}
}

// Placeholder IDs: never real ones.
const (
	wsGUID      = "00000000-0000-0000-0000-000000000000"
	wsARM       = "/subscriptions/sub1/resourceGroups/rg/providers/Microsoft.OperationalInsights/workspaces/ws1"
	appInsights = "/subscriptions/sub1/resourceGroups/rg/providers/Microsoft.Insights/components/app1"
)

// TestLogsWorkspaceRecorded: a Workspace ID (GUID) runs through the
// workspace query, POST /v1/workspaces/{id}/query.
func TestLogsWorkspaceRecorded(t *testing.T) {
	tr := &replay{file: "logs_workspace.json"}
	c, _ := newWith(staticCred{}, tr)
	r, err := c.Logs.QueryWorkspace(context.Background(), wsGUID, "union * | summarize count() by Type", time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cols) != 2 || r.Cols[1].Name != "count_" || len(r.Rows) != 3 {
		t.Fatalf("%+v", r)
	}
	req := tr.seen[0]
	if req.Method != "POST" || req.URL.Host != "api.loganalytics.io" || req.URL.Path != "/v1/workspaces/"+wsGUID+"/query" {
		t.Errorf("request %s %s", req.Method, req.URL)
	}
}

// TestLogsResourceCentricTargets: a workspace's ARM ID and an Application
// Insights component both run through the resource-centric query.
func TestLogsResourceCentricTargets(t *testing.T) {
	for id, file := range map[string]string{wsARM: "logs_workspace.json", appInsights: "logs_appinsights.json"} {
		tr := &replay{file: file}
		c, _ := newWith(staticCred{}, tr)
		r, err := c.Logs.QueryResource(context.Background(), id, "AppRequests | take 2", time.Now().Add(-time.Hour), time.Now())
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if len(r.Rows) == 0 {
			t.Errorf("%s: no rows", id)
		}
		req := tr.seen[0]
		if req.Method != "POST" || req.URL.Host != "api.loganalytics.io" || req.URL.Path != "/v1"+id+"/query" {
			t.Errorf("request %s %s", req.Method, req.URL)
		}
	}
	tr := &replay{file: "logs_appinsights.json"}
	c, _ := newWith(staticCred{}, tr)
	r, _ := c.Logs.QueryResource(context.Background(), appInsights, "AppRequests", time.Now().Add(-time.Hour), time.Now())
	if r.Cols[4].Type != "bool" || r.Rows[1][2] != "500" {
		t.Errorf("app insights rows: %+v", r)
	}
}

func TestWorkspaceIDs(t *testing.T) {
	if !IsGUID(wsGUID) || IsGUID("ws1") || IsGUID(wsGUID+"0") {
		t.Error("IsGUID")
	}
	if !IsWorkspaceID(wsARM) || IsWorkspaceID(appInsights) || IsWorkspaceID(wsARM+"/tables/x") {
		t.Error("IsWorkspaceID")
	}
}

// TestBatchRecorded: a getBatch call goes to the region's metrics
// endpoint (through the guard), and each resource's answer is the same as
// a single read of the same data; a resource's own error stays its own.
func TestBatchRecorded(t *testing.T) {
	base := "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/"
	tr := &replay{file: "metrics_batch.json"}
	c, err := newWith(staticCred{}, tr)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	q := MetricQuery{Name: "Requests", Aggregation: "Total", Split: "GatewayResponseCodeCategory", Start: start, End: start.Add(20 * time.Minute), Grain: 5 * time.Minute}
	got, err := c.Batch.QueryBatch(context.Background(), Batch{
		Subscription: "00000000-0000-0000-0000-000000000000", Region: "westus2", Namespace: "Microsoft.ApiManagement/service",
		Resources: []string{base + "<apim>", base + "<apim-west>", base + "<apim-bad>"}, Query: q,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := tr.seen[0]
	u := req.URL
	if req.Method != "POST" || u.Host != "westus2.metrics.monitor.azure.com" || u.Path != "/subscriptions/00000000-0000-0000-0000-000000000000/metrics:getBatch" ||
		!strings.Contains(u.RawQuery, "interval=PT5M") || !strings.Contains(u.RawQuery, "aggregation=total") || !strings.Contains(u.RawQuery, "metricnamespace=Microsoft.ApiManagement") {
		t.Errorf("request %s %s", req.Method, u)
	}
	// the same data read on its own
	single, err := newWith(staticCred{}, &replay{file: "metrics_split.json"})
	if err != nil {
		t.Fatal(err)
	}
	want, err := single.Metrics.List(context.Background(), res, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("%d results", len(got))
	}
	for _, name := range []string{"<apim>", "<apim-west>"} {
		r := got[strings.ToLower(base+name)]
		if r.Err != nil || !reflect.DeepEqual(r.Resp, want) {
			t.Errorf("%s: %+v (err %v), want %+v", name, r.Resp, r.Err, want)
		}
	}
	if r := got[strings.ToLower(base+"<apim-bad>")]; r.Err == nil || !strings.Contains(r.Err.Error(), "The resource was not found") {
		t.Errorf("bad resource: %v", r.Err)
	}
	if want.Region != "westus2" {
		t.Errorf("single read's region %q", want.Region)
	}
}
