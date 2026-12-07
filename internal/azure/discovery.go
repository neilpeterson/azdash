package azure

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/monitor/armmonitor"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/resourcegraph/armresourcegraph"
)

// DiscoveryAPI reads what exists, for the agent's discovery tools (spec
// component 15). Every call is a read: Resource Graph's query POST and GETs
// on ARM, both through the guard.
type DiscoveryAPI interface {
	FindResources(ctx context.Context, q ResourceQuery) ([]Resource, error)
	MetricDefinitions(ctx context.Context, resource string) ([]MetricDefinition, error)
	// Subscriptions and ResourceGroups list what a dashboard parameter can
	// choose (#39): ARM GET /subscriptions and
	// GET /subscriptions/{id}/resourcegroups.
	Subscriptions(ctx context.Context) ([]Named, error)
	ResourceGroups(ctx context.Context, subscription string) ([]Named, error)
}

// ResourceQuery filters resources. Every field is optional, but at least one
// must be set; matching is case-insensitive.
type ResourceQuery struct {
	Type          string // exact, e.g. Microsoft.ApiManagement/service
	Name          string // substring of the name
	ResourceGroup string // exact
	Tag           string // a tag name, or name=value
	Limit         int    // at most MaxResources
}

// MaxResources caps a FindResources result.
const MaxResources = 50

// Resource is one Resource Graph row.
type Resource struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	ResourceGroup string `json:"resource_group"`
	Location      string `json:"location"`
	Subscription  string `json:"subscription"`
}

// MetricDefinition describes one platform metric of a resource.
type MetricDefinition struct {
	Name         string   `json:"name"`
	DisplayName  string   `json:"display_name,omitempty"`
	Unit         string   `json:"unit"`
	Primary      string   `json:"primary_aggregation"`
	Aggregations []string `json:"aggregations"`
	Dimensions   []string `json:"dimensions,omitempty"`
}

// identifier is what a type, group or tag may look like; values are quoted,
// but anything else is refused rather than escaped.
var (
	typeRE  = regexp.MustCompile(`^[A-Za-z0-9.]+(/[A-Za-z0-9.]+)+$`)
	plainRE = regexp.MustCompile(`^[A-Za-z0-9 ._()\-]+$`)
)

// GraphQuery builds the Resource Graph query for q. Only fixed operators are
// used and every value is checked and quoted, so no input becomes query code.
func GraphQuery(q ResourceQuery) (string, error) {
	var where []string
	if q.Type != "" {
		if !typeRE.MatchString(q.Type) {
			return "", fmt.Errorf("type %q isn't a resource type such as Microsoft.ApiManagement/service", q.Type)
		}
		where = append(where, fmt.Sprintf("type =~ '%s'", q.Type))
	}
	if q.Name != "" {
		if !plainRE.MatchString(q.Name) {
			return "", fmt.Errorf("name %q has characters a resource name can't", q.Name)
		}
		where = append(where, fmt.Sprintf("name contains '%s'", q.Name))
	}
	if q.ResourceGroup != "" {
		if !plainRE.MatchString(q.ResourceGroup) {
			return "", fmt.Errorf("resource group %q has characters a group name can't", q.ResourceGroup)
		}
		where = append(where, fmt.Sprintf("resourceGroup =~ '%s'", q.ResourceGroup))
	}
	if q.Tag != "" {
		k, v, hasV := strings.Cut(q.Tag, "=")
		if !plainRE.MatchString(k) || (hasV && !plainRE.MatchString(v)) {
			return "", fmt.Errorf("tag %q should be a name or name=value", q.Tag)
		}
		if hasV {
			where = append(where, fmt.Sprintf("tostring(tags['%s']) =~ '%s'", k, v))
		} else {
			where = append(where, fmt.Sprintf("isnotempty(tags['%s'])", k))
		}
	}
	if len(where) == 0 {
		return "", fmt.Errorf("give at least one of type, name, resource_group or tag")
	}
	limit := q.Limit
	if limit <= 0 || limit > MaxResources {
		limit = MaxResources
	}
	return fmt.Sprintf("Resources | where %s | project id, name, type, resourceGroup, location, subscriptionId | order by name asc | take %d",
		strings.Join(where, " and "), limit), nil
}

type discoveryClient struct {
	*armLister
	cred      azcore.TokenCredential
	transport policy.Transporter
	graph     *armresourcegraph.Client
	mu        sync.Mutex
	defs      map[string]*armmonitor.MetricDefinitionsClient
}

func newDiscovery(cred azcore.TokenCredential, transport policy.Transporter) (*discoveryClient, error) {
	g, err := armresourcegraph.NewClient(cred, &arm.ClientOptions{ClientOptions: ClientOptions(transport)})
	if err != nil {
		return nil, err
	}
	l, err := newARMLister(cred, transport)
	if err != nil {
		return nil, err
	}
	return &discoveryClient{armLister: l, cred: cred, transport: transport, graph: g, defs: map[string]*armmonitor.MetricDefinitionsClient{}}, nil
}

func (d *discoveryClient) FindResources(ctx context.Context, q ResourceQuery) ([]Resource, error) {
	kql, err := GraphQuery(q)
	if err != nil {
		return nil, err
	}
	format := armresourcegraph.ResultFormatObjectArray
	resp, err := d.graph.Resources(ctx, armresourcegraph.QueryRequest{
		Query:   &kql,
		Options: &armresourcegraph.QueryRequestOptions{ResultFormat: &format},
	}, nil)
	if err != nil {
		return nil, Explain(err, "")
	}
	rows, _ := resp.Data.([]any)
	out := make([]Resource, 0, len(rows))
	for _, r := range rows {
		m, _ := r.(map[string]any)
		s := func(k string) string { v, _ := m[k].(string); return v }
		out = append(out, Resource{ID: s("id"), Name: s("name"), Type: s("type"), ResourceGroup: s("resourceGroup"), Location: s("location"), Subscription: s("subscriptionId")})
	}
	return out, nil
}

func (d *discoveryClient) defsClient(resource string) (*armmonitor.MetricDefinitionsClient, error) {
	sub := Subscription(resource)
	if sub == "" {
		return nil, fmt.Errorf("%q isn't a resource ID (it has no /subscriptions/…)", resource)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if c := d.defs[sub]; c != nil {
		return c, nil
	}
	c, err := armmonitor.NewMetricDefinitionsClient(sub, d.cred, &arm.ClientOptions{ClientOptions: ClientOptions(d.transport)})
	if err != nil {
		return nil, err
	}
	d.defs[sub] = c
	return c, nil
}

func (d *discoveryClient) MetricDefinitions(ctx context.Context, resource string) ([]MetricDefinition, error) {
	c, err := d.defsClient(resource)
	if err != nil {
		return nil, err
	}
	var out []MetricDefinition
	pager := c.NewListPager(strings.TrimPrefix(resource, "/"), nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, Explain(err, resource)
		}
		for _, m := range page.Value {
			if m != nil {
				out = append(out, convertDefinition(m))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func convertDefinition(m *armmonitor.MetricDefinition) MetricDefinition {
	var md MetricDefinition
	if m.Name != nil {
		if m.Name.Value != nil {
			md.Name = *m.Name.Value
		}
		if m.Name.LocalizedValue != nil && *m.Name.LocalizedValue != md.Name {
			md.DisplayName = *m.Name.LocalizedValue
		}
	}
	if m.Unit != nil {
		md.Unit = string(*m.Unit)
	}
	if m.PrimaryAggregationType != nil {
		md.Primary = string(*m.PrimaryAggregationType)
	}
	for _, a := range m.SupportedAggregationTypes {
		if a != nil {
			md.Aggregations = append(md.Aggregations, string(*a))
		}
	}
	for _, dim := range m.Dimensions {
		if dim != nil && dim.Value != nil {
			md.Dimensions = append(md.Dimensions, *dim.Value)
		}
	}
	return md
}
