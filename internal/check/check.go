// Package check runs a dashboard's queries the way its panes would and
// reports what each pane would show (`termetry check`, #167): rows and
// series, the time span covered, errors with the pane's own messages, a hit
// row cap, the fetch time, and data the widget can't show. It reads through
// the same connections and the same prepare step as the app, and never
// reads or writes the cache.
package check

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/prepare"
	"github.com/neilpeterson/termetry/internal/widgets"
)

// Slow is when a fetch counts as slow: the pane's caption says so (the
// app's SlowFetch).
const Slow = 10 * time.Second

// Timeout bounds each query: the app's background limit, so a query that
// would only land in the cache on the first launch is still reported.
const Timeout = data.BackgroundTimeout

// Status is a pane's or a report's outcome.
type Status string

const (
	OK    Status = "ok"
	Warn  Status = "warn"  // shows, but not what was meant: no data, a row cap, slow, not run
	Error Status = "error" // the pane would show an error
)

// Report is what `termetry check` prints (and, with -json, writes).
type Report struct {
	File   string    `json:"file"`
	Range  string    `json:"range"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Grain  string    `json:"grain"`
	Panes  []Pane    `json:"panes"`
	Status Status    `json:"status"` // the worst pane's
	// Counts per status.
	OK, Warnings, Errors int `json:"-"`
}

// Pane is one pane's outcome.
type Pane struct {
	Index   int     `json:"index"` // 1-based, the pane's position in the file
	Title   string  `json:"title"`
	Type    string  `json:"type"`
	Status  Status  `json:"status"`
	Rows    int     `json:"rows"`
	Series  int     `json:"series"`
	Queries []Query `json:"queries,omitempty"`
	// Problems are why the pane isn't ok, in the words the pane would use.
	Problems []string `json:"problems,omitempty"`
	// Took is the slowest query's fetch time.
	Took time.Duration `json:"-"`
	Ms   int64         `json:"took_ms"`
}

// Query is one of a pane's queries.
type Query struct {
	Connection string        `json:"connection"`
	Caption    string        `json:"caption,omitempty"` // what it reads, as the pane's caption says
	Rows       int           `json:"rows"`
	Series     int           `json:"series"`
	First      *time.Time    `json:"first,omitempty"` // the time span its rows cover
	Last       *time.Time    `json:"last,omitempty"`
	Capped     int           `json:"capped,omitempty"` // the row cap it hit
	Error      string        `json:"error,omitempty"`
	Took       time.Duration `json:"-"` // Ms is what -json reports (#266)
	Ms         int64         `json:"took_ms"`
}

// Options are what Run needs besides the dashboard.
type Options struct {
	File       string
	Window     data.Window
	Connectors []connect.Connector
	// Connections are already open, by name (the default connection).
	Connections map[string]connect.Connection
	Timeout     time.Duration // per query; 0 = Timeout
}

// Run runs every pane's queries in d (parameters already substituted),
// all at once, and reports each pane.
func Run(ctx context.Context, d *config.Dashboard, o Options) Report {
	if o.Timeout == 0 {
		o.Timeout = Timeout
	}
	r := Report{File: o.File, Range: o.Window.Label(), Start: o.Window.Start, End: o.Window.End, Grain: o.Window.Grain.String()}
	conns := &opener{o: o, d: d, open: map[string]connect.Connection{}}
	r.Panes = make([]Pane, len(d.Panes))
	var wg sync.WaitGroup
	for i, spec := range d.Panes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Panes[i] = pane(ctx, d, i, spec, conns, o)
		}()
	}
	wg.Wait()
	for _, p := range r.Panes {
		switch p.Status {
		case OK:
			r.OK++
		case Warn:
			r.Warnings++
		default:
			r.Errors++
		}
	}
	r.Status = OK
	if r.Warnings > 0 {
		r.Status = Warn
	}
	if r.Errors > 0 {
		r.Status = Error
	}
	return r
}

// pane runs one pane's queries and judges the result as the pane would.
func pane(ctx context.Context, d *config.Dashboard, i int, spec config.Pane, conns *opener, o Options) Pane {
	p := Pane{Index: i + 1, Title: spec.Title, Type: spec.Type, Status: OK}
	k, ok := catalog.Type(spec.Type)
	if !ok {
		return p.fail(Error, fmt.Sprintf("no widget for type %q", spec.Type))
	}
	if _, err := k.New(spec); err != nil {
		return p.fail(Error, err.Error())
	}
	qs := spec.AllQueries()
	if !k.Data || len(qs) == 0 {
		return p // text: nothing to fetch
	}
	if ph := d.Placeholder(spec); ph != "" {
		return p.fail(Warn, fmt.Sprintf("not run: fill in %s", ph))
	}
	p.Queries = make([]Query, len(qs))
	results := make([][]frame.Frame, len(qs))
	var wg sync.WaitGroup
	for j, q := range qs {
		conn := conns.get(q.ConnectionName())
		cq := connect.FromConfig(q)
		desc := connect.Describe(conn, cq)
		if p.Title == "" && desc.Name != "" {
			p.Title = desc.Name
		}
		p.Queries[j] = Query{Connection: q.ConnectionName(), Caption: desc.Caption}
		wg.Add(1)
		go func() {
			defer wg.Done()
			qctx, cancel := context.WithTimeout(ctx, o.Timeout)
			defer cancel()
			start := time.Now()
			fs, err := query(qctx, conn, cq, o.Window)
			took := time.Since(start)
			if errors.Is(qctx.Err(), context.DeadlineExceeded) {
				fs, err = nil, fmt.Errorf("timed out after %s", o.Timeout)
			}
			results[j] = fs
			p.Queries[j] = Describe(p.Queries[j], fs, err, took)
		}()
	}
	wg.Wait()

	return Judge(p, k, spec.Fields, results, o.Window)
}

// Judge fills in a pane's totals and status from its queries' outcomes
// (p.Queries, from Describe) and their frames (results, by query), the
// way the pane would show them: errors, no data, a row cap, data the
// widget can't show, slow. The query editor uses it for its preview.
func Judge(p Pane, k widgets.Type, fields *config.Fields, results [][]frame.Frame, w data.Window) Pane {
	var all []frame.Frame
	for j, q := range p.Queries {
		p.Rows += q.Rows
		p.Series += q.Series
		p.Took = max(p.Took, q.Took)
		if q.Error != "" {
			p.problem(Error, q.Error)
			continue
		}
		all = append(all, results[j]...)
		if q.Capped > 0 {
			p.problem(Warn, fmt.Sprintf("hit the %d-row cap: the pane shows only the first %d rows", q.Capped, q.Capped))
		}
	}
	p.Ms = p.Took.Milliseconds()
	if p.Status == Error {
		return p
	}
	if p.Rows == 0 {
		return p.fail(Warn, "no data: the queries returned no rows for "+w.Label())
	}
	// the app's data path: prepare to the widget's shape, then its check
	prepared, err := prepare.Frames(all, k.Prepare, w.Start)
	if err == nil && k.Accepts != nil {
		err = k.Accepts(prepared)
	}
	if err != nil {
		p.problem(Error, fmt.Sprintf("this %s pane can't show this data: %v", k.Name, err))
	} else if k.Lint != nil {
		if msg := k.Lint(prepared, fields); msg != "" {
			p.problem(Warn, msg)
		}
	}
	if p.Took > Slow {
		p.problem(Warn, fmt.Sprintf("slow (%ds): the caption says so; a first load waits up to %ds", int(p.Took.Seconds()), int(data.Timeout.Seconds())))
	}
	return p
}

// query runs q, giving up when ctx ends even if the connection doesn't.
func query(ctx context.Context, conn connect.Connection, q connect.Query, w data.Window) ([]frame.Frame, error) {
	type answer struct {
		fs  []frame.Frame
		err error
	}
	got := make(chan answer, 1)
	go func() {
		fs, err := conn.Query(ctx, q, w)
		got <- answer{fs, err}
	}()
	select {
	case a := <-got:
		return a.fs, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Describe fills a query's outcome from its frames (or its error).
func Describe(q Query, fs []frame.Frame, err error, took time.Duration) Query {
	q.Took, q.Ms = took, took.Milliseconds()
	if err != nil {
		q.Error = err.Error()
		if d := connect.ErrorDetail(err); d != "" && !strings.Contains(q.Error, d) {
			q.Error += ": " + d // the source's reason: where KQL failed to parse, say
		}
		return q
	}
	for _, f := range fs {
		q.Rows += f.Len()
		q.Capped = max(q.Capped, f.Meta.Capped)
		for _, fl := range f.Fields {
			if fl.Type == frame.Number {
				q.Series++
			}
		}
		tf, ok := f.Field(frame.Time)
		if !ok {
			continue
		}
		for i := range tf.Values {
			t, ok := tf.Time(i)
			if !ok {
				continue
			}
			if q.First == nil || t.Before(*q.First) {
				q.First = &t
			}
			if q.Last == nil || t.After(*q.Last) {
				q.Last = &t
			}
		}
	}
	return q
}

func (p Pane) fail(s Status, msg string) Pane {
	p.problem(s, msg)
	return p
}

// problem adds msg and raises the pane's status to s.
func (p *Pane) problem(s Status, msg string) {
	p.Problems = append(p.Problems, msg)
	if s == Error || p.Status == OK {
		p.Status = s
	}
}

// opener opens each connection once, as the app does: one that can't open,
// or that d doesn't declare, fails every query with why.
type opener struct {
	o    Options
	d    *config.Dashboard
	mu   sync.Mutex
	open map[string]connect.Connection
}

func (c *opener) get(name string) connect.Connection {
	if conn, ok := c.o.Connections[name]; ok {
		return conn
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if conn, ok := c.open[name]; ok {
		return conn
	}
	conn := c.dial(name)
	c.open[name] = conn
	return conn
}

func (c *opener) dial(name string) connect.Connection {
	cfg, ok := c.d.Connection(name)
	if !ok {
		return failing{name, fmt.Errorf("no connection named %q (declare it under connections)", name)}
	}
	b, _ := json.Marshal(cfg.Settings)
	for _, k := range c.o.Connectors {
		if k.Type() != cfg.Type {
			continue
		}
		conn, err := k.Open(name, b, connect.Env{})
		if err != nil {
			return failing{name, err}
		}
		return conn
	}
	return failing{name, fmt.Errorf("no connector for connection type %q", cfg.Type)}
}

type failing struct {
	name string
	err  error
}

func (f failing) Name() string { return f.name }
func (f failing) Query(context.Context, connect.Query, data.Window) ([]frame.Frame, error) {
	return nil, f.err
}
