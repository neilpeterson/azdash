package azure

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// armPages serves ARM list pages by path and records each request.
type armPages struct {
	pages map[string]string // path?query -> body
	seen  []*http.Request
}

func (a *armPages) Do(req *http.Request) (*http.Response, error) {
	a.seen = append(a.seen, req)
	body, ok := a.pages[req.URL.Path+"?"+req.URL.RawQuery]
	st := 200
	if !ok {
		st, body = 404, `{"error":{"code":"NotFound","message":"no page"}}`
	}
	return &http.Response{StatusCode: st, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// Placeholder IDs only.
const sub0 = "00000000-0000-0000-0000-000000000000"

func TestSubscriptionsListed(t *testing.T) {
	tr := &armPages{pages: map[string]string{
		"/subscriptions?api-version=2022-12-01":               `{"value":[{"subscriptionId":"` + sub0 + `","displayName":"zeta"}],"nextLink":"https://management.azure.com/subscriptions?api-version=2022-12-01&$skiptoken=p2"}`,
		"/subscriptions?api-version=2022-12-01&$skiptoken=p2": `{"value":[{"subscriptionId":"11111111-1111-1111-1111-111111111111","displayName":"alpha"}]}`,
	}}
	c, err := newWith(staticCred{}, tr)
	if err != nil {
		t.Fatal(err)
	}
	subs, err := c.Discovery.Subscriptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 2 || subs[0].Name != "alpha" || subs[1].ID != sub0 {
		t.Fatalf("both pages, by name: %+v", subs)
	}
	for _, r := range tr.seen {
		if r.Method != http.MethodGet || r.URL.Host != "management.azure.com" || r.URL.Path != "/subscriptions" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
	}
}

func TestResourceGroupsListed(t *testing.T) {
	tr := &armPages{pages: map[string]string{
		"/subscriptions/" + sub0 + "/resourcegroups?api-version=2021-04-01": `{"value":[{"name":"rg-web"},{"name":"rg-app"}]}`,
	}}
	c, _ := newWith(staticCred{}, tr)
	gs, err := c.Discovery.ResourceGroups(context.Background(), sub0)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].ID != "rg-app" || gs[1].Name != "rg-web" {
		t.Fatalf("%+v", gs)
	}
	if r := tr.seen[0]; r.Method != http.MethodGet || r.URL.Path != "/subscriptions/"+sub0+"/resourcegroups" {
		t.Errorf("request %s %s", r.Method, r.URL)
	}
	// a subscription that isn't an ID never reaches the URL
	n := len(tr.seen)
	for _, bad := range []string{"", "a/b", "../providers", "x?y", "s'"} {
		if _, err := c.Discovery.ResourceGroups(context.Background(), bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if len(tr.seen) != n {
		t.Error("a bad subscription was sent")
	}
	// a failed list explains itself
	if _, err := c.Discovery.ResourceGroups(context.Background(), "nope"); err == nil {
		t.Error("a 404 should fail")
	}
	var e *Error
	_, err = c.Discovery.ResourceGroups(context.Background(), "nope")
	if !errors.As(err, &e) {
		t.Errorf("error %T %v", err, err)
	}
}
