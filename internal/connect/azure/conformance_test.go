package azure

import (
	"context"
	"testing"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/connect/connecttest"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// TestConformance: the azure connector meets the connector contract
// (connecttest): metrics are series, a logs query that uses _grain is
// series-long and any other is a table, empty results are typed frames
// with no rows, and a sign-in failure names az login.
func TestConformance(t *testing.T) {
	w := data.PresetWindow("1h", time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC))
	const res = "/subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/P/x/y"
	split := &az.FakeMetrics{Resp: az.MetricResponse{Unit: "Count", Series: []az.MetricSeries{
		{Dim: "2xx", Points: []az.Point{pt(w.Start, 5), pt(w.Start.Add(10*time.Minute), 7)}},
		{Dim: "5xx", Points: []az.Point{pt(w.Start.Add(time.Minute), 1)}},
	}}}
	table := &az.FakeLogs{Resp: az.LogResponse{
		Cols: []az.Column{{Name: "TimeGenerated", Type: "datetime"}, {Name: "url_s", Type: "string"}, {Name: "DurationMs", Type: "real"}, {Name: "props", Type: "dynamic"}},
		Rows: [][]any{{"2026-12-05T11:01:00Z", "/a", 12.5, `{"k":1}`}, {"2026-12-05T11:02:00Z", "/b", nil, nil}},
	}}
	ts := data.PresetWindow("4h", fixedNow)
	connecttest.Run(t, []connecttest.Case{
		{Name: "metrics split", Conn: open(az.Clients{Metrics: split}), Query: metrics(res, "Requests", "sum", "Code"), Window: w, Kind: frame.Series},
		{Name: "metrics empty", Conn: open(az.Clients{Metrics: &az.FakeMetrics{}}), Query: metrics(res, "Requests", "", ""), Window: w, Kind: frame.Series},
		{Name: "logs table", Conn: open(az.Clients{Logs: table}), Query: logs(res, "AzureDiagnostics | take 5"), Window: w, Kind: frame.Table},
		{Name: "logs empty", Conn: open(az.Clients{Logs: &az.FakeLogs{}}), Query: logs(res, "T"), Window: w, Kind: frame.Table},
		{Name: "logs by _grain", Conn: open(az.Clients{Logs: &az.FakeLogs{Resp: recorded(t, "logs_timeseries.json")}}), Query: logs(appComp, "AppRequests | summarize count(), avg(DurationMs) by bin(TimeGenerated, _grain), ResultCode"), Window: ts, Kind: frame.SeriesLong},
	})

	signIn := &az.FakeMetrics{Err: &az.Error{Kind: az.KindAuth, Msg: "not signed in to Azure: run az login"}}
	_, err := open(az.Clients{Metrics: signIn}).Query(context.Background(), metrics(res, "Requests", "", ""), w)
	if got := connect.SignInCommand(err); got != "az login" {
		t.Errorf("sign-in: %v asks for %q", err, got)
	}
	connecttest.Error(t, err)
}
