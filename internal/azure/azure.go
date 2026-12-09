// Package azure holds the credential and the Azure clients. It is the only
// package that builds Azure SDK clients, and every one is built with
// ClientOptions, which puts the read-only guard in the pipeline.
package azure

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/monitor/query/azlogs"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/monitor/armmonitor"
	"github.com/neilpeterson/termetry/internal/guard"
)

// Timeout bounds each request: the longest a background refresh may run
// (data.BackgroundTimeout, #112). The loader's own deadline is shorter on a
// first load.
const Timeout = 3 * time.Minute

// MetricQuery asks for one metric over a window at a fixed grain.
type MetricQuery struct {
	Name        string
	Aggregation string // Azure's name: Total, Average, Minimum, Maximum, Count
	Split       string // dimension to split by; "" = one series
	Start, End  time.Time
	Grain       time.Duration
}

// Point is one bucket.
type Point struct {
	Time  time.Time
	Value float64
}

// MetricSeries is one timeseries; Dim is the split value ("" when not split).
type MetricSeries struct {
	Dim    string
	Points []Point
}

// MetricResponse is what a metrics read returns.
type MetricResponse struct {
	Unit   string // as Azure reports it, e.g. Count, MilliSeconds
	Series []MetricSeries
}

// Column is one log query column.
type Column struct{ Name, Type string }

// LogResponse is the first table of a log query.
type LogResponse struct {
	Cols []Column
	Rows [][]any
}

// MetricsAPI reads Azure Monitor platform metrics.
type MetricsAPI interface {
	List(ctx context.Context, resource string, q MetricQuery) (MetricResponse, error)
}

// LogsAPI runs Log Analytics queries: resource-centric (a resource's,
// an Application Insights component's or a workspace's ARM ID) or against a
// workspace by its Workspace ID (a GUID). Both are read-only POSTs on the
// guard's allowlist.
type LogsAPI interface {
	QueryResource(ctx context.Context, resource, kql string, start, end time.Time) (LogResponse, error)
	QueryWorkspace(ctx context.Context, workspaceID, kql string, start, end time.Time) (LogResponse, error)
}

// NewCredential reuses the Azure CLI sign-in (az login).
func NewCredential() (azcore.TokenCredential, error) {
	return azidentity.NewAzureCLICredential(nil)
}

// noRedirects keeps every hop under the guard: a redirect would otherwise be
// followed by net/http without passing back through the pipeline.
var noRedirects = &http.Client{
	Timeout: Timeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// ClientOptions are the pipeline options for every Azure client: the guard
// runs per call and again before each try, redirects are not followed, and
// 429s come back to termetry (which backs off and keeps the last data) instead
// of being retried inside the SDK.
func ClientOptions(transport policy.Transporter) policy.ClientOptions {
	if transport == nil {
		transport = noRedirects
	}
	return policy.ClientOptions{
		Transport:        transport,
		PerCallPolicies:  []policy.Policy{guard.Policy()},
		PerRetryPolicies: []policy.Policy{guard.Policy()},
		Retry: policy.RetryOptions{
			MaxRetries: 2,
			TryTimeout: Timeout,
			StatusCodes: []int{
				http.StatusRequestTimeout, http.StatusInternalServerError,
				http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout,
			},
		},
	}
}

// Clients are the guarded Azure clients.
type Clients struct {
	Metrics   MetricsAPI
	Logs      LogsAPI
	Discovery DiscoveryAPI
}

// New builds the clients from the Azure CLI credential.
func New() (*Clients, error) {
	cred, err := NewCredential()
	if err != nil {
		return nil, Explain(err, "")
	}
	return NewWith(cred, nil)
}

// NewWith builds the clients with a given credential and transport (nil for
// the default); tests use it with recorded responses.
func NewWith(cred azcore.TokenCredential, transport policy.Transporter) (*Clients, error) {
	logs, err := azlogs.NewClient(cred, &azlogs.ClientOptions{ClientOptions: ClientOptions(transport)})
	if err != nil {
		return nil, err
	}
	disc, err := newDiscovery(cred, transport)
	if err != nil {
		return nil, err
	}
	return &Clients{
		Metrics:   &metricsClient{cred: cred, transport: transport, bySub: map[string]*armmonitor.MetricsClient{}},
		Logs:      &logsClient{c: logs},
		Discovery: disc,
	}, nil
}

// ---------- metrics ----------

type metricsClient struct {
	cred      azcore.TokenCredential
	transport policy.Transporter
	mu        sync.Mutex
	bySub     map[string]*armmonitor.MetricsClient
}

func (m *metricsClient) client(resource string) (*armmonitor.MetricsClient, error) {
	sub := Subscription(resource)
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.bySub[sub]; c != nil {
		return c, nil
	}
	c, err := armmonitor.NewMetricsClient(sub, m.cred, &arm.ClientOptions{ClientOptions: ClientOptions(m.transport)})
	if err != nil {
		return nil, err
	}
	m.bySub[sub] = c
	return c, nil
}

// ISOGrain writes a grain as ISO 8601 (PT5M, PT1H, P1D).
func ISOGrain(d time.Duration) string {
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return fmt.Sprintf("P%dD", d/(24*time.Hour))
	case d >= time.Hour && d%time.Hour == 0:
		return fmt.Sprintf("PT%dH", d/time.Hour)
	}
	return fmt.Sprintf("PT%dM", max(1, int(d/time.Minute)))
}

func (m *metricsClient) List(ctx context.Context, resource string, q MetricQuery) (MetricResponse, error) {
	c, err := m.client(resource)
	if err != nil {
		return MetricResponse{}, err
	}
	agg := q.Aggregation
	if agg == "" {
		agg = "Total"
	}
	opts := &armmonitor.MetricsClientListOptions{
		Metricnames: &q.Name,
		Aggregation: &agg,
		Interval:    ptr(ISOGrain(q.Grain)),
		Timespan:    ptr(q.Start.UTC().Format(time.RFC3339) + "/" + q.End.UTC().Format(time.RFC3339)),
	}
	if q.Split != "" {
		opts.Filter = ptr(q.Split + " eq '*'")
	}
	resp, err := c.List(ctx, strings.TrimPrefix(resource, "/"), opts)
	if err != nil {
		return MetricResponse{}, Explain(err, resource)
	}
	return convertMetrics(resp.Response, agg, q.Split != ""), nil
}

func convertMetrics(r armmonitor.Response, agg string, split bool) MetricResponse {
	var out MetricResponse
	for _, m := range r.Value {
		if m == nil {
			continue
		}
		if m.Unit != nil {
			out.Unit = string(*m.Unit)
		}
		for _, ts := range m.Timeseries {
			if ts == nil {
				continue
			}
			s := MetricSeries{}
			if split {
				if len(ts.Metadatavalues) > 0 && ts.Metadatavalues[0] != nil && ts.Metadatavalues[0].Value != nil {
					s.Dim = *ts.Metadatavalues[0].Value
				}
			}
			for _, d := range ts.Data {
				if d == nil || d.TimeStamp == nil {
					continue
				}
				var v *float64
				switch agg {
				case "Average":
					v = d.Average
				case "Minimum":
					v = d.Minimum
				case "Maximum":
					v = d.Maximum
				case "Count":
					v = d.Count
				default:
					v = d.Total
				}
				if v != nil {
					s.Points = append(s.Points, Point{*d.TimeStamp, *v})
				}
			}
			out.Series = append(out.Series, s)
		}
	}
	return out
}

// ---------- logs ----------

type logsClient struct{ c *azlogs.Client }

func (l *logsClient) QueryResource(ctx context.Context, resource, kql string, start, end time.Time) (LogResponse, error) {
	ti := azlogs.NewTimeInterval(start.UTC(), end.UTC())
	resp, err := l.c.QueryResource(ctx, resource, azlogs.QueryBody{Query: &kql, Timespan: &ti}, nil)
	if err == nil && resp.Error != nil {
		err = resp.Error
	}
	if err != nil {
		return LogResponse{}, Explain(err, resource)
	}
	return convertLogs(resp.QueryResults), nil
}

func (l *logsClient) QueryWorkspace(ctx context.Context, workspaceID, kql string, start, end time.Time) (LogResponse, error) {
	ti := azlogs.NewTimeInterval(start.UTC(), end.UTC())
	resp, err := l.c.QueryWorkspace(ctx, workspaceID, azlogs.QueryBody{Query: &kql, Timespan: &ti}, nil)
	if err == nil && resp.Error != nil {
		err = resp.Error
	}
	if err != nil {
		return LogResponse{}, Explain(err, workspaceID)
	}
	return convertLogs(resp.QueryResults), nil
}

func convertLogs(r azlogs.QueryResults) LogResponse {
	var out LogResponse
	if len(r.Tables) == 0 {
		return out
	}
	t := r.Tables[0]
	for _, c := range t.Columns {
		col := Column{}
		if c.Name != nil {
			col.Name = *c.Name
		}
		if c.Type != nil {
			col.Type = string(*c.Type)
		}
		out.Cols = append(out.Cols, col)
	}
	for _, row := range t.Rows {
		out.Rows = append(out.Rows, []any(row))
	}
	return out
}

// ---------- resource IDs ----------

var (
	guidRE      = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)
	workspaceRE = regexp.MustCompile(`(?i)^/subscriptions/[^/]+/resourceGroups/[^/]+/providers/Microsoft\.OperationalInsights/workspaces/[^/]+$`)
)

// IsGUID reports whether s is a GUID, such as a workspace's Workspace ID.
func IsGUID(s string) bool { return guidRE.MatchString(s) }

// IsWorkspaceID reports whether s is a Log Analytics workspace's ARM ID.
func IsWorkspaceID(s string) bool { return workspaceRE.MatchString(s) }

// Subscription returns the subscription ID in a resource ID.
func Subscription(resource string) string {
	parts := strings.Split(strings.Trim(resource, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], "subscriptions") {
			return parts[i+1]
		}
	}
	return ""
}

// Name returns the last segment of a resource ID (the resource's name).
func Name(resource string) string {
	parts := strings.Split(strings.Trim(resource, "/"), "/")
	return parts[len(parts)-1]
}

func ptr[T any](v T) *T { return &v }
