package guard

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
)

// list is a made-up connector's allowlist: GET on two paths of one host.
var list = List{
	Name: "test",
	Allow: []Rule{
		{Method: "GET", Host: regexp.MustCompile(`^api\.example\.com$`), Path: regexp.MustCompile(`^/items(/[0-9]+)?$`)},
		{Method: "GET", Host: regexp.MustCompile(`^api\.example\.com$`), Path: regexp.MustCompile(`^/repos/[^/]+/[^/]+/runs$`)},
	},
	Deny: []*regexp.Regexp{regexp.MustCompile(`/secrets(/|$)`)},
}

func TestCheck(t *testing.T) {
	allow := []string{
		"https://api.example.com/items",
		"https://api.example.com/items/42?page=2",
		"https://API.example.com/repos/o/r/runs",
	}
	for _, s := range allow {
		u, _ := url.Parse(s)
		if err := list.Check("GET", u); err != nil {
			t.Errorf("GET %s: %v", s, err)
		}
	}
	block := []struct{ m, u string }{
		{"POST", "https://api.example.com/items"},
		{"PUT", "https://api.example.com/items/42"},
		{"PATCH", "https://api.example.com/items/42"},
		{"DELETE", "https://api.example.com/items/42"},
		{"HEAD", "https://api.example.com/items"},
		{"GET", "http://api.example.com/items"},
		{"GET", "https://api.example.com.evil.com/items"},
		{"GET", "https://evil.com/items"},
		{"GET", "https://api.example.com/items/42/delete"},
		{"GET", "https://api.example.com/repos/o/r/runs/../../../admin"},
		{"GET", "https://api.example.com/repos/o/r/runs/%2e%2e/x"},
		{"GET", "https://api.example.com/items/./42"},
		{"GET", "https://api.example.com/repos/o/secrets/runs"},
		{"GET", "https://api.example.com/repos/o/r/runs/"},
	}
	for _, c := range block {
		u, _ := url.Parse(c.u)
		if err := list.Check(c.m, u); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s %s: expected a block, got %v", c.m, c.u, err)
		}
	}
	u, _ := url.Parse("https://api.example.com/items")
	if err := (List{}).Check("GET", u); !errors.Is(err, ErrBlocked) {
		t.Errorf("an empty list allowed a GET: %v", err)
	}
}

type spy struct{ sent int }

func (s *spy) Do(*http.Request) (*http.Response, error) {
	s.sent++
	return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
}

func (s *spy) RoundTrip(r *http.Request) (*http.Response, error) { return s.Do(r) }

// TestTransportStopsBeforeSending: a plain HTTP client built on Transport
// never sends a refused request, and every request is audited without its
// query string.
func TestTransportStopsBeforeSending(t *testing.T) {
	dir := t.TempDir()
	SetAuditPath(filepath.Join(dir, "audit.log"))
	defer SetAuditPath("")
	tr := &spy{}
	c := &http.Client{Transport: list.Transport(tr)}
	for _, m := range []string{"PUT", "PATCH", "DELETE", "POST"} {
		req, _ := http.NewRequest(m, "https://api.example.com/items/42", strings.NewReader("{}"))
		if _, err := c.Do(req); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", m, err)
		}
	}
	if tr.sent != 0 {
		t.Fatalf("%d blocked requests reached the transport", tr.sent)
	}
	resp, err := c.Get("https://api.example.com/items?token=x")
	if err != nil || tr.sent != 1 {
		t.Fatalf("GET: %v (sent %d)", err, tr.sent)
	}
	resp.Body.Close()
	log, _ := os.ReadFile(filepath.Join(dir, "audit.log"))
	s := string(log)
	if strings.Count(s, "BLOCK") != 4 || strings.Count(s, "allow GET") != 1 || strings.Contains(s, "token=x") {
		t.Errorf("audit log:\n%s", s)
	}
}

// TestPolicyStopsBeforeSending: the same through an azcore pipeline.
func TestPolicyStopsBeforeSending(t *testing.T) {
	SetAuditPath("")
	tr := &spy{}
	pl := runtime.NewPipeline("test", "v0", runtime.PipelineOptions{}, &policy.ClientOptions{
		Transport:       tr,
		PerCallPolicies: []policy.Policy{list.Policy()},
		Retry:           policy.RetryOptions{MaxRetries: -1},
	})
	for _, m := range []string{"PUT", "PATCH", "DELETE", "POST"} {
		req, _ := runtime.NewRequest(context.Background(), m, "https://api.example.com/items")
		if _, err := pl.Do(req); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", m, err)
		}
	}
	if tr.sent != 0 {
		t.Fatalf("%d blocked requests reached the transport", tr.sent)
	}
	req, _ := runtime.NewRequest(context.Background(), "GET", "https://api.example.com/items")
	if _, err := pl.Do(req); err != nil || tr.sent != 1 {
		t.Fatalf("GET: %v (sent %d)", err, tr.sent)
	}
}

// TestLoopback (#217): plain http passes only to this machine, and only
// for a list that opts in.
func TestLoopback(t *testing.T) {
	rule := Rule{Method: "GET", Host: regexp.MustCompile(`.*`), Path: regexp.MustCompile(`^/api/v1/query$`)}
	off := List{Name: "x", Allow: []Rule{rule}}
	on := List{Name: "x", Allow: []Rule{rule}, Loopback: true}
	for _, c := range []struct {
		l    List
		url  string
		pass bool
	}{
		{off, "http://localhost:9090/api/v1/query", false},
		{on, "http://localhost:9090/api/v1/query", true},
		{on, "http://127.0.0.1:9090/api/v1/query", true},
		{on, "http://[::1]:9090/api/v1/query", true},
		{on, "http://prometheus.internal:9090/api/v1/query", false},
		{on, "http://127.0.0.1.example.com/api/v1/query", false},
		{on, "http://10.0.0.5:9090/api/v1/query", false},
		{on, "ftp://localhost/api/v1/query", false},
		{on, "https://prometheus.internal/api/v1/query", true},
	} {
		u, _ := url.Parse(c.url)
		if err := c.l.Check("GET", u); (err == nil) != c.pass {
			t.Errorf("%s (loopback %v): %v, want pass %v", c.url, c.l.Loopback, err, c.pass)
		}
	}
}

// TestIsLoopback (#261): only localhost and literal loopback addresses are
// this machine, never a DNS name that looks like one.
func TestIsLoopback(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST": true, "127.0.0.1": true, "127.1.2.3": true, "::1": true, "[::1]": true,
		"127.evil.example.com": false, "127.0.0.1.nip.io": false, "localhost.example.com": false,
		"127.0.0.1.": false, "128.0.0.1": false, "::2": false, "": false, "0.0.0.0": false,
	} {
		if got := IsLoopback(host); got != want {
			t.Errorf("IsLoopback(%q) = %v, want %v", host, got, want)
		}
	}
}
