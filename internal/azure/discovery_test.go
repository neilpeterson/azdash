package azure

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGraphQuery(t *testing.T) {
	q, err := GraphQuery(ResourceQuery{Type: "Microsoft.ApiManagement/service", Name: "prod", ResourceGroup: "rg-1", Tag: "env=prod"})
	want := "Resources | where type =~ 'Microsoft.ApiManagement/service' and name contains 'prod' and resourceGroup =~ 'rg-1' and tostring(tags['env']) =~ 'prod' | project id, name, type, resourceGroup, location, subscriptionId | order by name asc | take 50"
	if err != nil || q != want {
		t.Fatalf("%v\n%s", err, q)
	}
	if q, _ := GraphQuery(ResourceQuery{Tag: "costcenter", Limit: 500}); !strings.Contains(q, "isnotempty(tags['costcenter'])") || !strings.HasSuffix(q, "take 50") {
		t.Errorf("tag name and limit cap: %s", q)
	}
	if q, _ := GraphQuery(ResourceQuery{Name: "x", Limit: 3}); !strings.HasSuffix(q, "take 3") {
		t.Errorf("limit: %s", q)
	}
	// nothing from the model may become query code
	bad := []ResourceQuery{
		{},
		{Name: "x' or 1==1 or name == '"},
		{Name: "x | project secrets"},
		{Name: "x\n| where true"},
		{Type: "Microsoft.Web/sites' or type != '"},
		{Type: "Microsoft.Web"},
		{ResourceGroup: "rg'"},
		{Tag: "env=prod' or '1'=='1"},
		{Tag: "a['b']"},
	}
	for _, b := range bad {
		if q, err := GraphQuery(b); err == nil {
			t.Errorf("%+v accepted: %s", b, q)
		}
	}
}

func TestFindResourcesRecorded(t *testing.T) {
	tr := &replay{file: "graph_apim.json"}
	c, err := NewWith(staticCred{}, tr)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := c.Discovery.FindResources(context.Background(), ResourceQuery{Type: "Microsoft.ApiManagement/service", Name: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].Name != "<apim-prod>" || !strings.HasSuffix(rs[0].ID, "/service/<apim-prod>") || rs[0].ResourceGroup != "<resource-group>" || rs[0].Subscription != "<subscription-id>" {
		t.Fatalf("%+v", rs)
	}
	req := tr.seen[0]
	if req.Method != "POST" || req.URL.Host != "management.azure.com" || req.URL.Path != "/providers/Microsoft.ResourceGraph/resources" {
		t.Fatalf("request %s %s", req.Method, req.URL)
	}
	body, _ := io.ReadAll(req.Body)
	var sent struct {
		Query   string
		Options struct{ ResultFormat string }
	}
	json.Unmarshal(body, &sent)
	if !strings.Contains(sent.Query, "type =~ 'Microsoft.ApiManagement/service'") || sent.Options.ResultFormat != "objectArray" {
		t.Errorf("body %s", body)
	}
}

func TestMetricDefinitionsRecorded(t *testing.T) {
	tr := &replay{file: "metricdefs_apim.json"}
	c, _ := NewWith(staticCred{}, tr)
	defs, err := c.Discovery.MetricDefinitions(context.Background(), res)
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 2 || defs[0].Name != "Capacity" || defs[1].Name != "Requests" {
		t.Fatalf("sorted by name: %+v", defs)
	}
	r := defs[1]
	if r.Unit != "Count" || r.Primary != "Total" || len(r.Aggregations) != 6 || len(r.Dimensions) != 2 || r.Dimensions[0] != "GatewayResponseCodeCategory" {
		t.Fatalf("%+v", r)
	}
	req := tr.seen[0]
	if req.Method != "GET" || req.URL.Host != "management.azure.com" || !strings.HasSuffix(req.URL.Path, "/providers/Microsoft.Insights/metricDefinitions") {
		t.Fatalf("request %s %s", req.Method, req.URL)
	}
	if _, err := c.Discovery.MetricDefinitions(context.Background(), "apim1"); err == nil {
		t.Error("a bare name isn't a resource ID")
	}
}

// TestBadRequestDetail: a 400 keeps the short message for panes and carries
// Azure's innermost explanation for the agent.
func TestBadRequestDetail(t *testing.T) {
	body := `{"error":{"message":"The request had some invalid properties","code":"BadArgumentError","innererror":{"code":"SyntaxError","message":"A recognition error occurred in the query.","innererror":{"code":"SYN0002","message":"Query could not be parsed at 'whre' on line [1,17]"}}}}`
	tr := &bodyReplay{status: 400, body: body}
	c, _ := NewWith(staticCred{}, tr)
	_, err := c.Logs.QueryResource(context.Background(), res, "T | whre x", time.Now().Add(-time.Hour), time.Now())
	var e *Error
	if !errors.As(err, &e) || e.Msg != "bad request: BadArgumentError" || e.Detail != "Query could not be parsed at 'whre' on line [1,17]" {
		t.Fatalf("%#v", err)
	}
	graph := `{"error":{"code":"BadRequest","message":"Please provide below info when asking for support","details":[{"code":"InvalidQuery","message":"Query is invalid. Please refer to the documentation for the Azure Resource Graph service and fix the error before retrying."}]}}`
	c, _ = NewWith(staticCred{}, &bodyReplay{status: 400, body: graph})
	_, err = c.Discovery.FindResources(context.Background(), ResourceQuery{Name: "x"})
	if !errors.As(err, &e) || !strings.HasPrefix(e.Detail, "Query is invalid.") {
		t.Fatalf("%#v", err)
	}
}

type bodyReplay struct {
	status int
	body   string
}

func (b *bodyReplay) Do(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: b.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(b.body)), Request: req}, nil
}
