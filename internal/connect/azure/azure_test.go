package azure

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	az "github.com/neilpeterson/azdash/internal/azure"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/connect"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
)

func pt(t time.Time, v float64) az.Point { return az.Point{Time: t, Value: v} }

func open(c az.Clients) connect.Connection {
	conn, err := (&Connector{Clients: &c}).Open(Type, nil, connect.Env{})
	if err != nil {
		panic(err)
	}
	return conn
}

// TestMetricsFrame: points land in fixed grain buckets from the window's
// start, series with the same split value are summed, each split value is
// a number field labeled with it, and buckets after the last data are cut.
func TestMetricsFrame(t *testing.T) {
	w := data.PresetWindow("1h", time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC))
	f := &az.FakeMetrics{Resp: az.MetricResponse{Unit: "Count", Series: []az.MetricSeries{
		{Dim: "2xx", Points: []az.Point{pt(w.Start, 5), pt(w.Start.Add(10*time.Minute), 7)}},
		{Dim: "None", Points: []az.Point{pt(w.Start.Add(2*time.Minute), 1)}},
		{Dim: "4XX", Points: []az.Point{pt(w.Start.Add(time.Minute), 2)}},
		{Dim: "2xx", Points: []az.Point{pt(w.Start, 1), pt(w.Start.Add(-time.Hour), 99)}},
	}}}
	p := config.Pane{Type: "line", Metric: &config.MetricSpec{Resource: "/subscriptions/s/resourceGroups/g/providers/P/x/y", Name: "Requests", Aggregation: "avg", Split: "GatewayResponseCodeCategory"}}
	fs, err := open(az.Clients{Metrics: f}).Query(context.Background(), connect.LegacyQuery(p), w)
	if err != nil {
		t.Fatal(err)
	}
	if f.Calls[0].Aggregation != "Average" || f.Calls[0].Grain != time.Minute || f.Calls[0].Split != "GatewayResponseCodeCategory" {
		t.Errorf("query %+v", f.Calls[0])
	}
	fr := fs[0]
	if fr.Len() != 11 || len(fr.Fields) != 4 || fr.Meta.Grain != time.Minute || fr.Meta.Fetched.IsZero() {
		t.Fatalf("%+v", fr)
	}
	tf := fr.Fields[0]
	if tm, _ := tf.Time(10); tf.Type != frame.Time || !tm.Equal(w.Start.Add(10*time.Minute)) {
		t.Errorf("time field %+v", tf)
	}
	byLabel := map[string]frame.Field{}
	for _, fl := range fr.Fields[1:] {
		if fl.Type != frame.Number || fl.Config.Unit != "Count" || fl.Name != "Requests" {
			t.Errorf("field %+v", fl)
		}
		byLabel[fl.Labels["GatewayResponseCodeCategory"]] = fl
	}
	v0, _ := byLabel["2xx"].Float(0)
	v10, _ := byLabel["2xx"].Float(10)
	n2, _ := byLabel["None"].Float(2)
	f1, _ := byLabel["4XX"].Float(1)
	if v0 != 6 || v10 != 7 || n2 != 1 || f1 != 2 {
		t.Errorf("values: %v %v %v %v", v0, v10, n2, f1)
	}

	// not split: one unlabeled field
	p.Metric.Split = ""
	f.Resp = az.MetricResponse{Unit: "Count", Series: []az.MetricSeries{{Points: []az.Point{pt(w.Start, 3)}}}}
	fs, _ = open(az.Clients{Metrics: f}).Query(context.Background(), connect.LegacyQuery(p), w)
	if len(fs[0].Fields) != 2 || fs[0].Fields[1].Labels != nil || fs[0].Len() != 1 {
		t.Errorf("unsplit %+v", fs[0])
	}
}

// TestLogsFrame: one field per column, typed from Log Analytics' types,
// with the row cap appended to the query and reported when hit.
func TestLogsFrame(t *testing.T) {
	f := &az.FakeLogs{Resp: az.LogResponse{
		Cols: []az.Column{{Name: "t", Type: "datetime"}, {Name: "d", Type: "long"}, {Name: "ok", Type: "bool"}, {Name: "id", Type: "guid"}},
		Rows: [][]any{{"2026-12-05T10:00:00Z", 12.0, true, "abc"}, {"2026-12-05T10:01:00Z", nil, false, nil}},
	}}
	p := config.Pane{Type: "table", Query: &config.QuerySpec{Resource: "r", KQL: "T | sort by x\n"}}
	fs, err := open(az.Clients{Logs: f}).Query(context.Background(), connect.LegacyQuery(p), data.PresetWindow("4h", time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.Calls[0], "| sort by x\n| take 200") {
		t.Errorf("%q", f.Calls[0])
	}
	fr := fs[0]
	want := []frame.FieldType{frame.Time, frame.Number, frame.Bool, frame.String}
	for i, fl := range fr.Fields {
		if fl.Type != want[i] {
			t.Errorf("%s: %s, want %s", fl.Name, fl.Type, want[i])
		}
	}
	if tm, ok := fr.Fields[0].Time(0); !ok || tm.Minute() != 0 || fr.Fields[1].Values[1] != nil || fr.Meta.Capped != 0 {
		t.Errorf("%+v", fr)
	}
	f.Resp = az.LogResponse{Cols: []az.Column{{Name: "a", Type: "string"}}, Rows: make([][]any, RowCap)}
	fs, _ = open(az.Clients{Logs: f}).Query(context.Background(), connect.LegacyQuery(p), data.PresetWindow("4h", time.Now()))
	if fs[0].Meta.Capped != RowCap {
		t.Error("the cap should be reported")
	}
}

// TestQueryErrors: failures come back explained, a 429 asks the loader to
// wait, and unknown kinds are refused.
func TestQueryErrors(t *testing.T) {
	p := config.Pane{Type: "line", Metric: &config.MetricSpec{Resource: "r", Name: "M"}}
	f := &az.FakeMetrics{Err: &az.Error{Kind: az.KindThrottled, Msg: "refresh delayed", RetryAfter: time.Minute}}
	_, err := open(az.Clients{Metrics: f}).Query(context.Background(), connect.LegacyQuery(p), data.PresetWindow("1h", time.Now()))
	if data.DelayOf(err) != time.Minute {
		t.Errorf("throttle: %v", err)
	}
	bad, _ := json.Marshal(map[string]string{"kind": "traces"})
	if _, err := open(az.Clients{}).Query(context.Background(), connect.Query{Fields: bad}, data.PresetWindow("1h", time.Now())); err == nil {
		t.Error("unknown kind accepted")
	}
	if _, err := Offline().Query(context.Background(), connect.LegacyQuery(p), data.PresetWindow("1h", time.Now())); err == nil {
		t.Error("offline connection answered")
	}
}

// TestAggregation maps every file aggregation to Azure's name and back.
func TestAggregation(t *testing.T) {
	for file, want := range map[string]string{"sum": "Total", "avg": "Average", "min": "Minimum", "max": "Maximum", "count": "Count", "": "Total"} {
		if got := azureAggregation(file); got != want {
			t.Errorf("%q: %s, want %s", file, got, want)
		}
		if file != "" && aggName(want) != file {
			t.Errorf("%s back: %s", want, aggName(want))
		}
	}
	bad, _ := json.Marshal(map[string]string{"kind": "metrics", "resource": "r", "metric": "M", "extra": "x"})
	if _, err := open(az.Clients{}).Query(context.Background(), connect.Query{Fields: bad}, data.PresetWindow("1h", time.Now())); err == nil {
		t.Error("unknown query field accepted")
	}
}

// TestSchemas: the connector's schemas are JSON.
func TestSchemas(t *testing.T) {
	c := &Connector{}
	for _, s := range []json.RawMessage{c.ConfigSchema(), c.QuerySchema()} {
		var v map[string]any
		if err := json.Unmarshal(s, &v); err != nil {
			t.Error(err)
		}
	}
	if c.Type() != "azure" {
		t.Error(c.Type())
	}
}
