package azure

import (
	"context"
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

// FakeLogs is a LogsAPI for tests.
type FakeLogs struct {
	mu    sync.Mutex
	Resp  LogResponse
	Err   error
	Calls []string
}

func (f *FakeLogs) QueryResource(_ context.Context, resource, kql string, start, end time.Time) (LogResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, kql)
	return f.Resp, f.Err
}

// Count returns how many calls were made.
func (f *FakeLogs) Count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.Calls) }
