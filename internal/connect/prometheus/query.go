package prometheus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/guard"
)

// Query runs one query for w.
func (c *Connection) Query(ctx context.Context, q connect.Query, w data.Window) ([]frame.Frame, error) {
	v, err := readQuery(q.Fields)
	if err != nil {
		return nil, err
	}
	path := "/api/v1/query"
	var start, end time.Time
	step := w.Grain
	if step <= 0 {
		step = time.Minute
	}
	// as Grafana's min interval, the scrape interval floors the step (#220)
	step = max(step, c.scrape)
	p := url.Values{"query": {expand(v.PromQL, step, c.scrape, w.End.Sub(w.Start))}}
	if v.Kind == "range" {
		// every evaluation time is a multiple of the step, in the window
		start, end = epochFloor(w.Start, step), epochFloor(w.End.Add(-time.Nanosecond), step)
		if end.Before(start) {
			end = start
		}
		path += "_range"
		p.Set("start", unix(start))
		p.Set("end", unix(end))
		p.Set("step", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))
	} else {
		p.Set("time", unix(w.End))
	}
	res, err := c.get(ctx, path, p)
	if err != nil {
		return nil, err
	}
	fetched := c.clock()
	if v.Kind == "range" {
		return rangeFrames(res, v.Legend, start, end, step, fetched)
	}
	return instantFrames(res, v.Legend, fetched)
}

func unix(t time.Time) string {
	return strconv.FormatFloat(float64(t.UnixMilli())/1000, 'f', -1, 64)
}

// result is the data part of a query's answer.
type result struct {
	Type   string          `json:"resultType"`
	Result json.RawMessage `json:"result"`
}

// answer is the API's envelope.
type answer struct {
	Status    string `json:"status"`
	Data      result `json:"data"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
}

// get sends GET base+path?p and returns the result.
func (c *Connection) get(ctx context.Context, path string, p url.Values) (result, error) {
	u := *c.base
	u.Path += path
	u.RawQuery = p.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		var signIn interface{ SignInCommand() string }
		switch {
		case errors.As(err, &signIn) && signIn.SignInCommand() != "":
			return result{}, errors.Unwrap(err) // the signer's own error, not url.Error's wrapping
		case errors.Is(err, guard.ErrBlocked):
			return result{}, &Error{Msg: firstLine(err), Err: err}
		case ctx.Err() != nil:
			return result{}, ctx.Err()
		}
		return result{}, &Error{Msg: "can't reach " + c.base.Host + ": " + cause(err), Err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBody)+1))
	if err != nil {
		return result{}, &Error{Msg: "can't read " + c.base.Host + "'s answer: " + firstLine(err), Err: err}
	}
	if len(body) > maxBody { // said, never cut silently (#262)
		return result{}, &Error{Msg: "the answer is larger than 64 MB: narrow the query (fewer labels in by (...), or topk)"}
	}
	var a answer
	jerr := json.Unmarshal(body, &a)
	if resp.StatusCode == http.StatusOK && jerr == nil && a.Status == "success" {
		return a.Data, nil
	}
	return result{}, c.explain(resp, a, jerr)
}

// explain turns a failed answer into an error for the user.
func (c *Connection) explain(resp *http.Response, a answer, jerr error) error {
	msg, detail := trimRequestID(a.Error), requestID(a.Error)
	host := c.base.Host
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		if err := c.signer.Refused(); err != nil {
			return err
		}
		return &Error{Msg: host + " needs a sign-in: set auth on the connection"}
	case http.StatusForbidden:
		if c.auth == "azure" {
			return &Error{Msg: "no read access to " + host + ": it needs the Monitoring Data Reader role on the Azure Monitor workspace"}
		}
		return &Error{Msg: "no read access to " + host}
	case http.StatusNotFound:
		return &Error{Msg: "not found: " + c.base.String() + " has no Prometheus query API (check the url)"}
	case http.StatusTooManyRequests:
		return &Error{Msg: "refresh delayed: " + host + " is busy", Wait: retryAfter(resp.Header)}
	case http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		if a.ErrorType == "timeout" || resp.StatusCode == http.StatusGatewayTimeout {
			return &Error{Msg: "the query timed out: make it cheaper, or use a shorter range", Detail: detail}
		}
	}
	switch {
	case a.ErrorType == "bad_data", resp.StatusCode == http.StatusBadRequest && msg != "":
		return &Error{Msg: "PromQL error: " + msg, Detail: detail}
	case a.ErrorType == "execution":
		return &Error{Msg: "Prometheus couldn't run the query: " + msg, Detail: detail}
	case a.ErrorType == "timeout", a.ErrorType == "canceled":
		return &Error{Msg: "the query timed out: make it cheaper, or use a shorter range", Detail: detail}
	}
	if a.ErrorType != "" && msg != "" {
		return &Error{Msg: fmt.Sprintf("%s: %s", a.ErrorType, msg), Detail: detail}
	}
	if resp.StatusCode == http.StatusOK && jerr != nil {
		return &Error{Msg: host + " didn't answer like a Prometheus server (check the url)"}
	}
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &Error{Msg: fmt.Sprintf("%s answered %d: %s", host, resp.StatusCode, msg), Detail: detail}
}

// trimRequestID drops the ". RequestId: …" Azure appends to its messages
// (kept in the detail).
// Azure also starts some with "Bad Request: ".
func trimRequestID(s string) string {
	if i := strings.Index(s, " RequestId: "); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimPrefix(strings.TrimSpace(s), "Bad Request: ")
	return strings.TrimRight(s, ".")
}

// requestID is the "RequestId: …" in an Azure message, for a support
// ticket ("" when there is none).
func requestID(s string) string {
	if i := strings.Index(s, "RequestId: "); i >= 0 {
		return strings.TrimRight(strings.TrimSpace(s[i:]), ".")
	}
	return ""
}

func retryAfter(h http.Header) time.Duration {
	if n, err := strconv.Atoi(h.Get("Retry-After")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 30 * time.Second
}

// ---------- frames ----------

// series is one series of a vector or matrix.
type series struct {
	Metric map[string]string `json:"metric"`
	Value  sample            `json:"value"`
	Values []sample          `json:"values"`
}

// sample is [unix seconds, "value"].
type sample struct {
	T time.Time
	V any // float64, or nil when it isn't finite
}

func (s *sample) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != 2 {
		return fmt.Errorf("a sample is [time, value]: %s", b)
	}
	var t float64
	var v string
	if err := json.Unmarshal(raw[0], &t); err != nil {
		return err
	}
	if err := json.Unmarshal(raw[1], &v); err != nil {
		return err
	}
	s.T = time.UnixMilli(int64(math.Round(t * 1000))).UTC()
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fmt.Errorf("value %q isn't a number", v)
	}
	if !math.IsNaN(f) && !math.IsInf(f, 0) {
		s.V = f
	}
	return nil
}

// Error is a failed query, with a message for the user.
type Error struct {
	Msg    string
	Detail string        // the server's own explanation (connect.Explained)
	Wait   time.Duration // a throttled read: how long to back off
	Err    error
}

func (e *Error) Error() string        { return e.Msg }
func (e *Error) Unwrap() error        { return e.Err }
func (e *Error) ErrorDetail() string  { return e.Detail }
func (e *Error) Delay() time.Duration { return e.Wait }

func badShape(err error) error {
	return &Error{Msg: "can't read the answer: " + firstLine(err), Err: err}
}

// valueConfig marks a PromQL value: each is the expression evaluated at
// one time, not a total over the bucket, so widgets show the latest one
// and don't add them up.
var valueConfig = frame.FieldConfig{Aggregation: "avg"}

// fieldName names a series' field: its metric name, else "value".
func fieldName(labels map[string]string) string {
	if n := labels["__name__"]; n != "" {
		return n
	}
	return "value"
}

// seriesLabels are what tells a series apart in a chart: its legend
// rendered, or its labels without __name__.
func seriesLabels(legend string, m map[string]string) map[string]string {
	if legend != "" {
		return map[string]string{"legend": render(legend, m)}
	}
	out := map[string]string{}
	for k, v := range m {
		if k != "__name__" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// maxBody bounds an answer's size; MaxSeries the series (range) or rows
// (instant) kept from it, as Azure caps rows: a high-cardinality or hostile
// answer can't exhaust memory, and the pane says (truncated) (#262).
const MaxSeries = 1000

var maxBody = 64 << 20 // a var so a test can lower it

// rangeFrames turns a range query's matrix into one series frame: a time
// field of every evaluation time from start to end, and a number field per
// series; a time with no sample is nil.
func rangeFrames(r result, legend string, start, end time.Time, step time.Duration, fetched time.Time) ([]frame.Frame, error) {
	var times []any
	for t := start; !t.After(end); t = t.Add(step) {
		times = append(times, t)
	}
	fs := []frame.Field{{Name: "time", Type: frame.Time, Values: times}}
	var ss []series
	switch r.Type {
	case "matrix":
		if err := json.Unmarshal(r.Result, &ss); err != nil {
			return nil, badShape(err)
		}
	case "vector", "scalar", "string":
		return nil, &Error{Msg: "a range query returned a " + r.Type + ": use kind: instant for it"}
	default:
		return nil, &Error{Msg: "unexpected result type " + r.Type}
	}
	if len(ss) == 0 { // no series: no rows, so no data rather than zeros
		fs[0].Values = []any{}
		return []frame.Frame{{Fields: fs, Meta: frame.Meta{Type: frame.Series, Fetched: fetched, Grain: step}}}, nil
	}
	sortSeries(ss)
	capped := 0
	if len(ss) > MaxSeries {
		ss, capped = ss[:MaxSeries], MaxSeries
	}
	seen := map[string]int{}
	for _, s := range ss {
		labels := seriesLabels(legend, s.Metric)
		if legend != "" { // two series the legend names alike stay apart
			id := fieldName(s.Metric) + "\x00" + labels["legend"]
			if seen[id]++; seen[id] > 1 {
				labels["legend"] += fmt.Sprintf(" (%d)", seen[id])
			}
		}
		vals := make([]any, len(times))
		for _, smp := range s.Values {
			i := int(smp.T.Sub(start) / step)
			if i >= 0 && i < len(vals) && smp.T.Equal(start.Add(time.Duration(i)*step)) {
				vals[i] = smp.V
			}
		}
		fs = append(fs, frame.Field{Name: fieldName(s.Metric), Type: frame.Number, Values: vals, Labels: labels, Config: valueConfig})
	}
	return []frame.Frame{{Fields: fs, Meta: frame.Meta{Type: frame.Series, Fetched: fetched, Grain: step, Capped: capped}}}, nil
}

// instantFrames turns an instant query's vector (or scalar) into a table:
// a column per label (or one "series" column, from the legend), then
// value.
func instantFrames(r result, legend string, fetched time.Time) ([]frame.Frame, error) {
	meta := frame.Meta{Type: frame.Table, Fetched: fetched}
	switch r.Type {
	case "scalar":
		var s sample
		if err := json.Unmarshal(r.Result, &s); err != nil {
			return nil, badShape(err)
		}
		return []frame.Frame{{Fields: []frame.Field{{Name: "value", Type: frame.Number, Values: []any{s.V}, Config: valueConfig}}, Meta: meta}}, nil
	case "vector":
	case "matrix":
		return nil, &Error{Msg: "an instant query returned a range of samples: wrap the selector in a function such as rate(), or use kind: range"}
	default:
		return nil, &Error{Msg: "an instant query returned a " + r.Type + ": it must return numbers"}
	}
	var ss []series
	if err := json.Unmarshal(r.Result, &ss); err != nil {
		return nil, badShape(err)
	}
	sortSeries(ss)
	if len(ss) > MaxSeries {
		ss, meta.Capped = ss[:MaxSeries], MaxSeries
	}
	var cols []string
	if legend != "" {
		cols = []string{"series"}
	} else {
		seen := map[string]bool{}
		for _, s := range ss {
			for k := range s.Metric {
				if !seen[k] {
					seen[k] = true
					cols = append(cols, k)
				}
			}
		}
		sort.Strings(cols)
	}
	fields := make([]frame.Field, 0, len(cols)+1)
	for _, k := range cols {
		vals := make([]any, len(ss))
		for i, s := range ss {
			if legend != "" {
				vals[i] = render(legend, s.Metric)
			} else if v, ok := s.Metric[k]; ok {
				vals[i] = v
			}
		}
		fields = append(fields, frame.Field{Name: k, Type: frame.String, Values: vals})
	}
	vals := make([]any, len(ss))
	for i, s := range ss {
		vals[i] = s.Value.V
	}
	fields = append(fields, frame.Field{Name: "value", Type: frame.Number, Values: vals, Config: valueConfig})
	return []frame.Frame{{Fields: fields, Meta: meta}}, nil
}

// sortSeries orders series by their labels, so frames are stable from one
// fetch to the next.
func sortSeries(ss []series) {
	key := func(s series) string { return s.Metric["__name__"] + "\x00" + labelText(s.Metric) }
	sort.SliceStable(ss, func(i, j int) bool { return key(ss[i]) < key(ss[j]) })
}

func firstLine(err error) string {
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// cause is a transport error without Go's "Get \"url\": " prefix.
func cause(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return firstLine(ue.Err)
	}
	return firstLine(err)
}

// epochFloor is t rounded down to a multiple of step since the Unix epoch,
// as Prometheus and Grafana align steps. time.Truncate counts from year 1,
// which differs for a step that doesn't divide the gap, such as 7s (#266).
func epochFloor(t time.Time, step time.Duration) time.Time {
	r := t.UnixNano() % int64(step)
	if r < 0 {
		r += int64(step)
	}
	return t.Add(-time.Duration(r))
}
