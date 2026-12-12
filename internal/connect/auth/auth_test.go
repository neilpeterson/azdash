package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/guard"
)

func init() { guard.SetAuditPath("") }

// TestParse: no block is none; a block needs a known type and only its
// own settings.
func TestParse(t *testing.T) {
	for raw, want := range map[string]string{
		``:                             "none",
		`null`:                         "none",
		`{"type":"azure"}`:             "azure",
		`{"type":"none"}`:              "none",
		`{}`:                           "auth: type is required: use none, azure",
		`"azure"`:                      "auth: use a block with a type (none, azure)",
		`{"type":"kerberos"}`:          `auth type "kerberos": use none, azure`,
		`{"type":"azure","token":"x"}`: `auth: unknown setting "token" for type azure: it takes only type`,
	} {
		c, err := Parse(json.RawMessage(raw))
		got := c.Type
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	if s, _ := json.Marshal(Schema()); !strings.Contains(string(s), `"const":"azure"`) {
		t.Errorf("schema %s", s)
	}
}

// counting is a signer that counts the requests it signs.
type counting struct{ n int }

func (c *counting) Sign(_ context.Context, r *http.Request) error {
	c.n++
	r.Header.Set("Authorization", "Bearer x")
	return nil
}
func (*counting) Refused() error { return nil }

type ok struct{ got *http.Request }

func (o *ok) RoundTrip(r *http.Request) (*http.Response, error) {
	o.got = r
	return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
}

// TestTransport: the guard runs first, so a refused request is never
// signed; an allowed one reaches the network signed, and the caller's
// request isn't changed.
func TestTransport(t *testing.T) {
	l := guard.List{Name: "x", Allow: []guard.Rule{{Method: "GET", Host: regexp.MustCompile(`^h\.example$`), Path: regexp.MustCompile(`^/ok$`)}}}
	s, net := &counting{}, &ok{}
	rt := Transport(l, s, net)
	bad, _ := http.NewRequest("GET", "https://h.example/admin", nil)
	if _, err := rt.RoundTrip(bad); !errors.Is(err, guard.ErrBlocked) || s.n != 0 {
		t.Errorf("refused: %v, signed %d", err, s.n)
	}
	good, _ := http.NewRequest("GET", "https://h.example/ok", nil)
	if _, err := rt.RoundTrip(good); err != nil || s.n != 1 || net.got.Header.Get("Authorization") != "Bearer x" {
		t.Errorf("allowed: %v, signed %d", err, s.n)
	}
	if good.Header.Get("Authorization") != "" {
		t.Error("the caller's request was changed")
	}
}

// TestAzureNeedsScope: a connector that names no Azure scope can't use
// the azure method.
func TestAzureNeedsScope(t *testing.T) {
	if _, err := (Config{Type: "azure"}).Open(Options{}); err == nil {
		t.Error("azure opened without a scope")
	}
}

// TestAzureBoundToHosts (#260): the azure method needs its hosts, and never
// signs (or asks for a token) for a request to another host.
func TestAzureBoundToHosts(t *testing.T) {
	if _, err := (Config{Type: "azure"}).Open(Options{AzureScope: "s"}); err == nil {
		t.Error("azure opened without its hosts")
	}
	s, err := (Config{Type: "azure"}).Open(Options{AzureScope: "s", AzureHosts: []string{".svc.example"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"https://evil.example/x", "https://svc.example/x", "https://svc.example.evil.example/x"} {
		r, _ := http.NewRequest("GET", u, nil)
		if err := s.Sign(context.Background(), r); err == nil || !strings.Contains(err.Error(), "signs in only to *.svc.example") || r.Header.Get("Authorization") != "" {
			t.Errorf("%s: %v", u, err)
		}
	}
	for host, ok := range map[string]bool{"a.svc.example": true, "A.SVC.example.": true, "svc.example": false, "a.svc.example.x": false} {
		if HostIn(host, []string{".svc.example"}) != ok {
			t.Errorf("HostIn(%s) != %v", host, ok)
		}
	}
}
