package guard

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
)

const res = "/subscriptions/s/resourceGroups/g/providers/Microsoft.ApiManagement/service/x"

func TestCheck(t *testing.T) {
	allow := []struct{ m, u string }{
		{"GET", "https://management.azure.com" + res + "/providers/Microsoft.Insights/metrics?api-version=2023"},
		{"GET", "https://management.azure.com" + res + "/providers/Microsoft.Insights/metricDefinitions"},
		{"POST", "https://api.loganalytics.io/v1" + res + "/query"},
		{"POST", "https://api.loganalytics.io/v1/workspaces/abc/query"},
		{"POST", "https://management.azure.com/providers/Microsoft.ResourceGraph/resources?api-version=2022"},
		{"POST", "https://westus2.metrics.monitor.azure.com/subscriptions/s/metrics:getBatch"},
	}
	for _, c := range allow {
		u, _ := url.Parse(c.u)
		if err := Check(c.m, u); err != nil {
			t.Errorf("%s %s: %v", c.m, c.u, err)
		}
	}
	block := []struct{ m, u string }{
		{"PUT", "https://management.azure.com" + res},
		{"PATCH", "https://management.azure.com" + res},
		{"DELETE", "https://management.azure.com" + res},
		{"POST", "https://management.azure.com" + res + "/restart"},
		{"POST", "https://management.azure.com/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/a/listKeys"},
		{"GET", "https://management.azure.com/subscriptions/s/resourceGroups/g/providers/Microsoft.Web/sites/w/config/appsettings"},
		{"POST", "https://management.azure.com/subscriptions/s/resourceGroups/g/providers/Microsoft.Web/sites/w/config/appsettings/list"},
		{"GET", "https://management.azure.com/subscriptions/s/resourceGroups/g/providers/Microsoft.KeyVault/vaults/v/secrets"},
		{"POST", "https://management.azure.com" + res + "/listSecrets"},
		{"GET", "https://example.com/anything"},
		{"GET", "http://management.azure.com" + res},
		{"POST", "https://api.loganalytics.io/v1" + res + "/query/../../delete"},
		{"POST", "https://evil.metrics.monitor.azure.com.example.com/subscriptions/s/metrics:getBatch"},
		// the discovery endpoints (#2) allow only their reads
		{"PUT", "https://management.azure.com/providers/Microsoft.ResourceGraph/resources"},
		{"PATCH", "https://management.azure.com/providers/Microsoft.ResourceGraph/resources"},
		{"DELETE", "https://management.azure.com/providers/Microsoft.ResourceGraph/resources"},
		{"PUT", "https://management.azure.com/subscriptions/s/resourceGroups/g/providers/Microsoft.ResourceGraph/queries/saved"},
		{"POST", "https://management.azure.com/providers/Microsoft.ResourceGraph/resourcesHistory"},
		{"POST", "https://management.azure.com/providers/Microsoft.ResourceGraph/resources/../../subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/a/listKeys"},
		{"POST", "https://management.azure.com/providers/Microsoft.ResourceGraph/resourceChanges"},
		{"POST", "https://management.azure.com" + res + "/providers/Microsoft.Insights/metricDefinitions"},
		{"PUT", "https://management.azure.com" + res + "/providers/Microsoft.Insights/metricDefinitions"},
		{"DELETE", "https://management.azure.com" + res + "/providers/Microsoft.Insights/metricDefinitions"},
		{"PUT", "https://management.azure.com" + res + "/providers/Microsoft.Insights/diagnosticSettings/d"},
		{"GET", "https://api.loganalytics.io/v1" + res + "/metadata"},
		{"POST", "https://api.loganalytics.io/v1" + res + "/search"},
		{"GET", "https://management.azure.com" + res + "/subscriptions/listSecrets"},
	}
	for _, c := range block {
		u, _ := url.Parse(c.u)
		if err := Check(c.m, u); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s %s: expected a block, got %v", c.m, c.u, err)
		}
	}
}

type spy struct{ sent int }

func (s *spy) Do(*http.Request) (*http.Response, error) {
	s.sent++
	return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
}

// TestPolicyStopsBeforeSending runs real requests through an azcore pipeline
// and proves a refused request never reaches the transport.
func TestPolicyStopsBeforeSending(t *testing.T) {
	dir := t.TempDir()
	SetAuditPath(filepath.Join(dir, "audit.log"))
	defer SetAuditPath(filepath.Join(dir, "unused.log"))
	tr := &spy{}
	pl := runtime.NewPipeline("test", "v0", runtime.PipelineOptions{}, &policy.ClientOptions{
		Transport:       tr,
		PerCallPolicies: []policy.Policy{Policy()},
		Retry:           policy.RetryOptions{MaxRetries: -1},
	})
	for _, m := range []string{"PUT", "PATCH", "DELETE", "POST"} {
		req, _ := runtime.NewRequest(context.Background(), m, "https://management.azure.com"+res+"?api-version=1")
		if _, err := pl.Do(req); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", m, err)
		}
	}
	if tr.sent != 0 {
		t.Fatalf("%d blocked requests reached the transport", tr.sent)
	}
	req, _ := runtime.NewRequest(context.Background(), "GET", "https://management.azure.com"+res+"?api-version=1&secret=x")
	if _, err := pl.Do(req); err != nil || tr.sent != 1 {
		t.Fatalf("GET: %v (sent %d)", err, tr.sent)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "audit.log"))
	s := string(log)
	if strings.Count(s, "BLOCK") != 4 || strings.Count(s, "allow GET") != 1 || strings.Contains(s, "secret=x") {
		t.Errorf("audit log:\n%s", s)
	}
}
