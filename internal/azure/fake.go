package azure

import (
	"context"
	"strings"
	"sync"
	"time"
)

// FakeMetrics is a MetricsAPI for tests: it returns Resp (or Err) and counts
// calls. Fn, when set, decides instead.
type FakeMetrics struct {
	mu    sync.Mutex
	Resp  MetricResponse
	Err   error
	Fn    func(resource string, q MetricQuery) (MetricResponse, error)
	Calls []MetricQuery
}

func (f *FakeMetrics) List(_ context.Context, resource string, q MetricQuery) (MetricResponse, error) {
	f.mu.Lock()
	f.Calls = append(f.Calls, q)
	fn, resp, err := f.Fn, f.Resp, f.Err
	f.mu.Unlock()
	if fn != nil {
		return fn(resource, q)
	}
	return resp, err
}

// Count returns how many calls were made.
func (f *FakeMetrics) Count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.Calls) }

// FakeLogs is a LogsAPI for tests. Calls are the KQL of each query and
// Targets what it ran against: "resource:<ID>" or "workspace:<GUID>".
type FakeLogs struct {
	mu      sync.Mutex
	Resp    LogResponse
	Err     error
	Calls   []string
	Targets []string
}

func (f *FakeLogs) QueryResource(_ context.Context, resource, kql string, start, end time.Time) (LogResponse, error) {
	return f.record("resource:"+resource, kql)
}

func (f *FakeLogs) QueryWorkspace(_ context.Context, workspaceID, kql string, start, end time.Time) (LogResponse, error) {
	return f.record("workspace:"+workspaceID, kql)
}

func (f *FakeLogs) record(target, kql string) (LogResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, kql)
	f.Targets = append(f.Targets, target)
	return f.Resp, f.Err
}

// Count returns how many calls were made.
func (f *FakeLogs) Count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.Calls) }

// FakeDiscovery is a DiscoveryAPI for tests.
type FakeDiscovery struct {
	mu        sync.Mutex
	Resources []Resource
	Defs      map[string][]MetricDefinition
	Err       error
	Queries   []ResourceQuery
	// Subs and Groups (by subscription) are what the parameter lists return.
	Subs   []Named
	Groups map[string][]Named
}

func (f *FakeDiscovery) Subscriptions(context.Context) ([]Named, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	return append([]Named(nil), f.Subs...), nil
}

func (f *FakeDiscovery) ResourceGroups(_ context.Context, sub string) ([]Named, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	return append([]Named(nil), f.Groups[sub]...), nil
}

func (f *FakeDiscovery) FindResources(_ context.Context, q ResourceQuery) ([]Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Queries = append(f.Queries, q)
	if f.Err != nil {
		return nil, f.Err
	}
	if _, err := GraphQuery(q); err != nil { // the real client refuses the same inputs
		return nil, err
	}
	var out []Resource
	for _, r := range f.Resources {
		if (q.Type == "" || strings.EqualFold(r.Type, q.Type)) &&
			(q.Name == "" || strings.Contains(strings.ToLower(r.Name), strings.ToLower(q.Name))) &&
			(q.ResourceGroup == "" || strings.EqualFold(r.ResourceGroup, q.ResourceGroup)) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *FakeDiscovery) MetricDefinitions(_ context.Context, resource string) ([]MetricDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	// copies, so callers can't change the fake's data
	return append([]MetricDefinition(nil), f.Defs[resource]...), nil
}
