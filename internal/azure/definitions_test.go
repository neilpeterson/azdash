package azure

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
)

// TestMetricDefinitionsRead (#182): the query editor's pick lists read a
// resource's metric definitions with one ARM GET, a read on the
// allowlist. IDs are placeholders.
func TestMetricDefinitionsRead(t *testing.T) {
	res := "/subscriptions/" + sub0 + "/resourceGroups/rg/providers/Microsoft.Web/sites/app"
	path := res + "/providers/Microsoft.Insights/metricDefinitions"
	tr := &armPages{pages: map[string]string{
		path + "?api-version=2018-01-01": `{"value":[
			{"name":{"value":"Requests","localizedValue":"Requests"},"unit":"Count","primaryAggregationType":"Total","supportedAggregationTypes":["None","Total","Average"],
			 "dimensions":[{"value":"Instance","localizedValue":"Instance"}]},
			{"name":{"value":"requests/duration","localizedValue":"Server response time"},"unit":"MilliSeconds","supportedAggregationTypes":["Average","Maximum"]}]}`,
	}}
	c, err := NewWith(staticCred{}, tr)
	if err != nil {
		t.Fatal(err)
	}
	defs, err := c.Definitions.MetricDefinitions(context.Background(), res)
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 2 || defs[0].Name != "Requests" || defs[0].Display != "" || defs[0].Unit != "Count" ||
		len(defs[0].Aggregations) != 2 || defs[0].Aggregations[0] != "Total" || len(defs[0].Dimensions) != 1 || defs[0].Dimensions[0].Name != "Instance" ||
		defs[1].Display != "Server response time" {
		t.Fatalf("%+v", defs)
	}
	r := tr.seen[0]
	if r.Method != http.MethodGet || r.URL.Path != path {
		t.Errorf("request %s %s", r.Method, r.URL)
	}
	u, _ := url.Parse("https://management.azure.com" + path + "?api-version=2018-01-01")
	if err := Allowlist.Check("GET", u); err != nil {
		t.Errorf("the read is off the allowlist: %v", err)
	}
	// anything but a resource ID never reaches the URL
	n := len(tr.seen)
	for _, bad := range []string{"", "<resource-id>", "/subscriptions/s/../x", "/subscriptions/s?x=1", "https://example.com/subscriptions/s"} {
		if _, err := c.Definitions.MetricDefinitions(context.Background(), bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if len(tr.seen) != n {
		t.Error("a bad resource was sent")
	}
	// a failed read explains itself
	var e *Error
	if _, err := c.Definitions.MetricDefinitions(context.Background(), res+"x"); !errors.As(err, &e) {
		t.Errorf("error %T %v", err, err)
	}
}
