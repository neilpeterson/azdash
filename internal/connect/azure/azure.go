// Package azure is the azure connector: Azure Monitor metrics and Log
// Analytics queries (scoped to a resource, an Application Insights
// component or a workspace), plus the lookups the agent uses to
// find resources, metrics and tables. Every request goes through the guarded
// clients in internal/azure, so it is read-only and audited.
package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// Type is the connector's type name.
const Type = "azure"

// RowCap is appended to every logs query that doesn't use _grain.
const RowCap = 200

// GrainRowCap is appended instead to a logs query that uses _grain (a time
// series: up to 240 buckets times its splits).
const GrainRowCap = 10000

// grainRE finds _grain used as a name in KQL.
var grainRE = regexp.MustCompile(`(^|[^A-Za-z0-9_])_grain($|[^A-Za-z0-9_])`)

// UsesGrain reports whether kql uses _grain (bins time by the window's
// grain), which makes its result a time series.
func UsesGrain(kql string) bool { return grainRE.MatchString(kql) }

// Timespan is a grain as a KQL timespan literal: 1m, 5m, 1h, 1d.
func Timespan(g time.Duration) string {
	switch {
	case g <= 0:
		return "1m"
	case g%(24*time.Hour) == 0:
		return fmt.Sprintf("%dd", g/(24*time.Hour))
	case g%time.Hour == 0:
		return fmt.Sprintf("%dh", g/time.Hour)
	case g%time.Minute == 0:
		return fmt.Sprintf("%dm", g/time.Minute)
	case g%time.Second == 0:
		return fmt.Sprintf("%ds", g/time.Second)
	}
	return fmt.Sprintf("%dms", g/time.Millisecond)
}

// LogsKQL is the KQL termetry sends for kql over window w: the window
// contract's lets in front (`let _start = datetime(…); let _end =
// datetime(…); let _grain = <g>;`; a user's own let of the same name comes
// after, so theirs wins), then the query, then a row cap: capDefault, or
// GrainRowCap when the query uses _grain. It returns the KQL and the cap.
// Panes and test_query both build their KQL here.
func LogsKQL(kql string, w data.Window, capDefault int) (string, int) {
	kql = strings.TrimRight(strings.TrimSpace(kql), ";")
	limit := capDefault
	if UsesGrain(kql) {
		limit = GrainRowCap
	}
	return fmt.Sprintf("let _start = %s;\nlet _end = %s;\nlet _grain = %s;\n%s\n| take %d",
		kqlTime(w.Start), kqlTime(w.End), Timespan(w.Grain), kql, limit), limit
}

// kqlTime is t as a KQL datetime literal, in UTC.
func kqlTime(t time.Time) string {
	return "datetime(" + t.UTC().Format(time.RFC3339) + ")"
}

// Connector opens azure connections. With no Clients it builds the guarded
// clients from the az login credential on the first Open.
type Connector struct {
	Clients *az.Clients

	once sync.Once
	err  error // why the clients couldn't be built
}

// New is the azure connector over the guarded clients c (tests pass fakes).
func New(c *az.Clients) *Connector { return &Connector{Clients: c} }

// OpenDefault opens a connection over clients built from the az login
// credential.
func OpenDefault() (*Connection, error) {
	c := &Connector{}
	conn, _ := c.Open(Type, nil, connect.Env{})
	return conn.(*Connection), c.err
}

// Offline is a connection with no clients: every query and lookup fails
// with "Azure isn't available" (for tests).
func Offline() *Connection { return &Connection{name: Type} }

func (*Connector) Type() string { return Type }

// ConfigSchema: an azure connection signs in with az login and takes one
// optional setting, the workspace its logs queries use by default.
func (*Connector) ConfigSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
		`"workspace":{"type":"string","description":` + workspaceDoc + `}}}`)
}

// workspaceDoc describes a workspace key (JSON text).
const workspaceDoc = `"Log Analytics workspace: its ARM ID or its Workspace ID (GUID); an address, not a credential"`

// QuerySchema is one metrics or logs query.
func (*Connector) QuerySchema() json.RawMessage {
	return json.RawMessage(`{"oneOf":[` +
		`{"type":"object","additionalProperties":false,"required":["kind","resource","metric"],"properties":{` +
		`"kind":{"const":"metrics"},"resource":{"type":"string","description":"Azure resource ID"},"metric":{"type":"string"},` +
		`"aggregation":{"enum":["sum","avg","min","max","count"]},"split":{"type":"string"}}},` +
		`{"type":"object","additionalProperties":false,"properties":{` +
		`"kind":{"const":"logs"},"resource":{"type":"string","description":"Azure resource ID (a resource, or an Application Insights component)"},` +
		`"workspace":{"type":"string","description":` + workspaceDoc + `},"kql":{"type":"string"}},` +
		`"required":["kind","kql"],"not":{"required":["resource","workspace"]}}]}`)
}

// Aggregations are a metrics query's aggregations; sum is the default.
var Aggregations = []string{"sum", "avg", "min", "max", "count"}

var resourceRE = regexp.MustCompile(`(?i)^/subscriptions/[^/]+/resourceGroups/[^/]+/providers/[^/]+/[^/]+/[^/]+(/[^/]+/[^/]+)*$`)

// settings are an azure connection's settings.
type settings struct {
	Workspace string `json:"workspace,omitempty"`
}

// readSettings reads a connection's settings; empty or null is none.
func readSettings(cfg json.RawMessage) (settings, error) {
	var m map[string]any
	if t := bytes.TrimSpace(cfg); len(t) > 0 && string(t) != "null" {
		if err := json.Unmarshal(cfg, &m); err != nil {
			return settings{}, err
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var s settings
	for _, k := range keys {
		if k != "workspace" {
			return s, fmt.Errorf("unknown setting %q: an azure connection takes type and workspace (it signs in with az login)", k)
		}
		ws, ok := m[k].(string)
		if !ok {
			return s, errors.New("workspace must be text")
		}
		if err := checkWorkspace(ws); err != nil {
			return s, err
		}
		s.Workspace = ws
	}
	return s, nil
}

// CheckConfig checks an azure connection's settings: only workspace.
func (*Connector) CheckConfig(cfg json.RawMessage) error {
	_, err := readSettings(cfg)
	return err
}

// wholePlaceholder is a value that is all <placeholder>, left to fill in.
var wholePlaceholder = regexp.MustCompile(`^<[A-Za-z][A-Za-z0-9_-]*>$`)

// checkWorkspace accepts a workspace's ARM ID or its Workspace ID (GUID),
// or a <placeholder> still to be filled in.
func checkWorkspace(ws string) error {
	if az.IsGUID(ws) || az.IsWorkspaceID(ws) || wholePlaceholder.MatchString(ws) {
		return nil
	}
	return fmt.Errorf("workspace %q is not a workspace ARM ID (/subscriptions/…/providers/Microsoft.OperationalInsights/workspaces/<name>) or a Workspace ID (GUID)", ws)
}

// ErrNeedTarget is the error for a logs query with nowhere to run.
var ErrNeedTarget = errors.New("a logs query needs resource or workspace (or a connection with workspace)")

// CheckQueryOn checks a query as CheckQuery does, and that a logs query
// has a resource, a workspace or a connection whose workspace it uses.
func (c *Connector) CheckQueryOn(cfg, fields json.RawMessage) error {
	if err := c.CheckQuery(fields); err != nil {
		return err
	}
	s, err := readSettings(cfg)
	if err != nil {
		return err
	}
	v, _ := decodeQuery(connect.Query{Fields: fields})
	if v.Kind == "logs" && v.Resource == "" && v.Workspace == "" && s.Workspace == "" {
		return ErrNeedTarget
	}
	return nil
}

// CheckQuery checks a metrics or logs query's keys and values.
func (*Connector) CheckQuery(fields json.RawMessage) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(fields, &raw); err != nil {
		return err
	}
	var kind string
	json.Unmarshal(raw["kind"], &kind)
	allowed := map[string][]string{
		"metrics": {"kind", "resource", "metric", "aggregation", "split"},
		"logs":    {"kind", "resource", "workspace", "kql"},
	}[kind]
	if allowed == nil {
		return fmt.Errorf("kind %q: use metrics or logs", kind)
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("unknown key %q for a %s query: use %s", k, kind, strings.Join(allowed[1:], ", "))
		}
		var s string
		if json.Unmarshal(raw[k], &s) != nil {
			return fmt.Errorf("%s must be text", k)
		}
	}
	v, err := decodeQuery(connect.Query{Fields: fields})
	if err != nil {
		return err
	}
	switch kind {
	case "metrics":
		if !resourceRE.MatchString(v.Resource) {
			return fmt.Errorf("resource %q is not an Azure resource ID", v.Resource)
		}
		if strings.TrimSpace(v.Metric) == "" {
			return errors.New("metric is required (an Azure Monitor metric name, e.g. Requests)")
		}
		if v.Aggregation != "" && !slices.Contains(Aggregations, v.Aggregation) {
			return fmt.Errorf("aggregation %q: use one of %s", v.Aggregation, strings.Join(Aggregations, ", "))
		}
	case "logs":
		if err := checkTarget(v.Resource, v.Workspace); err != nil {
			return err
		}
		if strings.TrimSpace(v.KQL) == "" {
			return errors.New("kql is required")
		}
	}
	return nil
}

// checkTarget checks a logs query's resource and workspace, either of which
// may be empty (the connection's workspace is checked on its own).
func checkTarget(resource, workspace string) error {
	switch {
	case resource != "" && workspace != "":
		return errors.New("use resource or workspace, not both")
	case resource != "":
		if !resourceRE.MatchString(resource) {
			return fmt.Errorf("resource %q is not an Azure resource ID", resource)
		}
	case workspace != "":
		return checkWorkspace(workspace)
	}
	return nil
}

// Guidance is the azure paragraph of the agent's instructions.
func (*Connector) Guidance() string {
	return `Azure queries (connection azure, the default): {kind: metrics, resource, metric, aggregation (sum, avg, min, max or count; default sum), split (optional dimension)} reads an Azure Monitor platform metric; {kind: logs, resource or workspace, kql} runs KQL: with resource, against that resource's logs (through its diagnostic settings); with workspace (a Log Analytics workspace's ARM ID or its Workspace ID GUID), against the whole workspace. A logs query with neither uses its connection's workspace (connections: {name: {type: azure, workspace: ...}}). For Application Insights, pass the component's resource ID as resource; its tables are AppRequests, AppDependencies, AppExceptions and AppTraces. A line pane charts a metrics query, or a logs query that bins time by _grain: termetry defines _grain as the range's grain (15m and 1h: 1m, 4h: 5m, 1d: 15m, 7d: 1h, 30d: 6h; a zoom's own), and _start and _end as the range's start and end, and puts their lets in front of every logs query, so write summarize count() by bin(TimeGenerated, _grain), ResultCode, never a literal bin such as 5m. Every number column is a series and every string column splits it; name aggregates so their kind shows (count_, sum_*, avg_*, min_*, max_*, percentile*); any other name shows its last value. A table pane usually shows a logs query.
To add a pane for a resource or workspace you were not given, look it up with find_resources (workspaces are type Microsoft.OperationalInsights/workspaces, components Microsoft.Insights/components); if several match, ask which one. Check a metric with list_metrics before charting it, and check KQL with list_tables and test_query (each takes resource or workspace) before adding a table or line pane; for a query that uses _grain, test_query says whether it fits a line chart.
Use only resource and workspace IDs a tool returned or the user gave; never invent one. If nothing matches, leave a <placeholder> and say so.
The lookup tools only read; they cannot change anything in Azure.`
}

// Open opens a connection named name. When the clients can't be built (no
// Azure CLI, say), the connection still opens and every query fails with
// that error, so panes show it and the dashboard stays up.
func (c *Connector) Open(name string, cfg json.RawMessage, env connect.Env) (connect.Connection, error) {
	c.once.Do(func() {
		if c.Clients != nil {
			return
		}
		cl, err := az.New()
		if err != nil {
			c.err = err
			f := failing{err}
			c.Clients = &az.Clients{Metrics: f, Logs: f, Discovery: f}
			return
		}
		c.Clients = cl
	})
	s, err := readSettings(cfg)
	if err != nil {
		return nil, err
	}
	return &Connection{name: name, c: *c.Clients, workspace: s.Workspace, key: settingsKey(s)}, nil
}

// settingsKey is the connection's type and a hash of its resolved settings.
func settingsKey(s settings) string {
	b, _ := json.Marshal(s)
	return connect.SettingsKey(Type, b)
}

// failing stands in for the clients when they can't be built.
type failing struct{ err error }

func (f failing) List(context.Context, string, az.MetricQuery) (az.MetricResponse, error) {
	return az.MetricResponse{}, f.err
}

func (f failing) QueryResource(context.Context, string, string, time.Time, time.Time) (az.LogResponse, error) {
	return az.LogResponse{}, f.err
}

func (f failing) QueryWorkspace(context.Context, string, string, time.Time, time.Time) (az.LogResponse, error) {
	return az.LogResponse{}, f.err
}

func (f failing) FindResources(context.Context, az.ResourceQuery) ([]az.Resource, error) {
	return nil, f.err
}

func (f failing) MetricDefinitions(context.Context, string) ([]az.MetricDefinition, error) {
	return nil, f.err
}

func (f failing) Subscriptions(context.Context) ([]az.Named, error) { return nil, f.err }

func (f failing) ResourceGroups(context.Context, string) ([]az.Named, error) { return nil, f.err }

var (
	_ connect.Connector  = (*Connector)(nil)
	_ connect.Validator  = (*Connection)(nil)
	_ connect.Discoverer = (*Connection)(nil)
	_ connect.Keyer      = (*Connection)(nil)
	_ connect.Chooser    = (*Connection)(nil)
)

// Connection runs metrics and logs queries.
type Connection struct {
	name      string
	c         az.Clients
	workspace string // the default workspace of logs queries ("" = none)
	key       string
}

func (c *Connection) Name() string { return c.name }

// Key is the connection's type and a hash of its settings (the cache key).
func (c *Connection) Key() string {
	if c.key == "" {
		return settingsKey(settings{Workspace: c.workspace})
	}
	return c.key
}

// target is where a logs query runs: its resource, else its workspace,
// else the connection's workspace. workspace reports which kind it is.
func (c *Connection) target(v query) (id string, workspace bool, err error) {
	switch {
	case v.Resource != "" && v.Workspace != "":
		return "", false, errors.New("use resource or workspace, not both")
	case v.Resource != "":
		return v.Resource, az.IsWorkspaceID(v.Resource), nil
	case v.Workspace != "":
		return v.Workspace, true, nil
	case c.workspace != "":
		return c.workspace, true, nil
	}
	return "", false, ErrNeedTarget
}

// runLogs runs kql against a resource or a workspace: an ARM ID through the
// resource-centric query, a Workspace ID (GUID) through the workspace query.
func (c *Connection) runLogs(ctx context.Context, id, kql string, start, end time.Time) (az.LogResponse, error) {
	if c.c.Logs == nil {
		return az.LogResponse{}, errors.New("Azure isn't available")
	}
	if az.IsGUID(id) {
		return c.c.Logs.QueryWorkspace(ctx, id, kql, start, end)
	}
	return c.c.Logs.QueryResource(ctx, id, kql, start, end)
}

// query is any azure query's fields.
type query struct {
	Kind        string `json:"kind"`
	Resource    string `json:"resource"`
	Metric      string `json:"metric"`
	Aggregation string `json:"aggregation"`
	Split       string `json:"split"`
	Workspace   string `json:"workspace"`
	KQL         string `json:"kql"`
}

// decodeQuery reads a query's fields strictly: an unknown field is an error.
func decodeQuery(q connect.Query) (query, error) {
	var v query
	dec := json.NewDecoder(bytes.NewReader(q.Fields))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("bad azure query: %v", err)
	}
	return v, nil
}

// azureAggregation is Azure Monitor's name for a file's aggregation.
func azureAggregation(a string) string {
	for azName, name := range aggNames {
		if name == a {
			return azName
		}
	}
	return "Total"
}

// Describe names a query's resource and says what it reads.
func (c *Connection) Describe(q connect.Query) connect.Description {
	v, _ := decodeQuery(q)
	name := resourceName(v.Resource)
	switch v.Kind {
	case "metrics":
		agg := v.Aggregation
		if agg == "" {
			agg = "sum"
		}
		caption := v.Metric + " (" + agg + ")"
		if v.Split != "" {
			caption += " by " + v.Split
		}
		return connect.Description{Name: name, Caption: caption, From: "Azure Monitor"}
	case "logs":
		table := "logs"
		if f := strings.Fields(v.KQL); len(f) > 0 {
			table = f[0]
		}
		d := connect.Description{Caption: "logs · " + table, From: "Log Analytics"}
		id, ws, err := c.target(v)
		switch {
		case err != nil:
			d.Name = name
		case ws:
			d.Name, d.Empty = workspaceName(id), "no rows for this range"
		default:
			d.Name = resourceName(id)
			d.Empty = "no rows for this range; is diagnostic logging on for " + d.Name + "?"
		}
		return d
	}
	return connect.Description{Name: name, Caption: v.Kind, From: "Azure"}
}

// workspaceName is a workspace's name: the last segment of its ARM ID, or
// the first 8 characters of its Workspace ID (GUID).
func workspaceName(id string) string {
	if az.IsGUID(id) {
		return id[:8]
	}
	return resourceName(id)
}

// resourceName is the last segment of a resource ID (the resource's name).
func resourceName(id string) string {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	return parts[len(parts)-1]
}

// Query runs q for w. Failures come back as *az.Error with a message for
// the user.
func (c *Connection) Query(ctx context.Context, q connect.Query, w data.Window) ([]frame.Frame, error) {
	v, err := decodeQuery(q)
	if err != nil {
		return nil, err
	}
	switch v.Kind {
	case "metrics":
		if c.c.Metrics == nil {
			return nil, errors.New("Azure isn't available")
		}
		resp, err := c.c.Metrics.List(ctx, v.Resource, az.MetricQuery{
			Name: v.Metric, Aggregation: azureAggregation(v.Aggregation), Split: v.Split,
			Start: w.Start, End: w.End, Grain: w.Grain,
		})
		if err != nil {
			return nil, az.Explain(err, v.Resource)
		}
		return []frame.Frame{metricsFrame(resp, v, w, time.Now())}, nil
	case "logs":
		if c.c.Logs == nil {
			return nil, errors.New("Azure isn't available")
		}
		id, _, err := c.target(v)
		if err != nil {
			return nil, err
		}
		kql, limit := LogsKQL(v.KQL, w, RowCap)
		resp, err := c.runLogs(ctx, id, kql, w.Start, w.End)
		if err != nil {
			return nil, az.Explain(err, id)
		}
		f := logsFrame(resp, time.Now())
		if UsesGrain(v.KQL) { // only a query that bins by _grain is a time series
			f.Meta.Type, f.Meta.Grain = frame.SeriesLong, w.Grain
		}
		if len(resp.Rows) >= limit {
			f.Meta.Capped = limit
		}
		return []frame.Frame{f}, nil
	}
	return nil, fmt.Errorf("unknown azure query kind %q (metrics or logs)", v.Kind)
}

// metricsFrame places points into fixed grain buckets from w.Start: a time
// field, then one number field per series (labeled with its split value),
// trimmed after the last bucket with data so lines don't dive to 0.
func metricsFrame(resp az.MetricResponse, q query, w data.Window, now time.Time) frame.Frame {
	size := max(1, int(math.Ceil(float64(w.End.Sub(w.Start))/float64(w.Grain))))
	dims := map[string][]float64{}
	var keys []string
	last := -1
	for _, ts := range resp.Series {
		vals := dims[ts.Dim]
		if vals == nil {
			vals = make([]float64, size)
			keys = append(keys, ts.Dim)
		}
		for _, p := range ts.Points {
			i := int(p.Time.Sub(w.Start) / w.Grain)
			if i < 0 || i >= size {
				continue
			}
			vals[i] += p.Value
			last = max(last, i)
		}
		dims[ts.Dim] = vals
	}
	sort.Strings(keys)
	n := last + 1
	times := make([]any, n)
	for i := range times {
		times[i] = w.Start.Add(time.Duration(i) * w.Grain)
	}
	f := frame.Frame{
		Name:   q.Metric,
		Fields: []frame.Field{{Name: "time", Type: frame.Time, Values: times}},
		Meta:   frame.Meta{Type: frame.Series, Fetched: now, Grain: w.Grain},
	}
	for _, k := range keys {
		vals := make([]any, n)
		for i := range vals {
			vals[i] = dims[k][i]
		}
		agg := q.Aggregation
		if agg == "" {
			agg = "sum"
		}
		fl := frame.Field{Name: q.Metric, Type: frame.Number, Values: vals, Config: frame.FieldConfig{Unit: resp.Unit, Aggregation: agg}}
		if q.Split != "" {
			fl.Labels = map[string]string{q.Split: k}
		}
		f.Fields = append(f.Fields, fl)
	}
	return f
}

// kqlTypes maps Log Analytics column types to field types; the rest
// (guid, dynamic, timespan…) are text.
var kqlTypes = map[string]frame.FieldType{
	"datetime": frame.Time, "int": frame.Number, "long": frame.Number,
	"real": frame.Number, "decimal": frame.Number, "bool": frame.Bool, "boolean": frame.Bool,
}

// logsFrame is a log query's first table, one field per column.
func logsFrame(resp az.LogResponse, now time.Time) frame.Frame {
	f := frame.Frame{Meta: frame.Meta{Type: frame.Table, Fetched: now}}
	for i, c := range resp.Cols {
		t, ok := kqlTypes[c.Type]
		if !ok {
			t = frame.String
		}
		vals := make([]any, len(resp.Rows))
		for r, row := range resp.Rows {
			if i < len(row) {
				vals[r] = frame.Value(t, row[i])
			}
		}
		fl := frame.Field{Name: c.Name, Type: t, Values: vals}
		fl.Config.Nested = c.Type == "dynamic"
		f.Fields = append(f.Fields, fl)
	}
	return f
}

// Choices lists a subscription or resource-group parameter's choices
// (#39): ARM GET /subscriptions or GET /subscriptions/{id}/resourcegroups,
// reads the guard allows.
func (c *Connection) Choices(ctx context.Context, q connect.ChoiceQuery) ([]connect.Choice, error) {
	if c.c.Discovery == nil {
		return nil, errors.New("Azure isn't available")
	}
	var ns []az.Named
	var err error
	switch q.Type {
	case "subscription":
		ns, err = c.c.Discovery.Subscriptions(ctx)
	case "resource-group":
		if q.Subscription == "" {
			return nil, errors.New("a resource-group parameter needs a subscription")
		}
		ns, err = c.c.Discovery.ResourceGroups(ctx, q.Subscription)
	default:
		return nil, fmt.Errorf("an azure connection doesn't list %s choices", q.Type)
	}
	if err != nil {
		return nil, err
	}
	out := make([]connect.Choice, 0, len(ns))
	for _, n := range ns {
		ch := connect.Choice{Value: n.ID}
		if n.Name != n.ID {
			ch.Label = n.Name
		}
		out = append(out, ch)
	}
	return out, nil
}
