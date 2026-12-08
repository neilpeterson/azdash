package azure

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// recorded reads a recorded Log Analytics response's first table.
func recorded(t *testing.T, file string) az.LogResponse {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "azure", file))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tables []struct {
			Columns []az.Column `json:"columns"`
			Rows    [][]any     `json:"rows"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return az.LogResponse{Cols: doc.Tables[0].Columns, Rows: doc.Tables[0].Rows}
}

func TestTimespan(t *testing.T) {
	for g, want := range map[time.Duration]string{
		time.Minute: "1m", 5 * time.Minute: "5m", 15 * time.Minute: "15m", 30 * time.Minute: "30m",
		time.Hour: "1h", 6 * time.Hour: "6h", 12 * time.Hour: "12h", 24 * time.Hour: "1d", 30 * time.Second: "30s",
	} {
		if got := Timespan(g); got != want {
			t.Errorf("%v: %s, want %s", g, got, want)
		}
	}
}

func TestUsesGrain(t *testing.T) {
	for kql, want := range map[string]bool{
		"T | summarize count() by bin(TimeGenerated, _grain)":                 true,
		"let _grain = 1h; T | summarize count() by bin(TimeGenerated,_grain)": true,
		"T | summarize count() by bin(TimeGenerated, 5m)":                     false,
		"T | project my_grain, _grains":                                       false,
	} {
		if UsesGrain(kql) != want {
			t.Errorf("%q: want %v", kql, want)
		}
	}
}

// lets is the window contract's KQL lets for w.
func lets(w data.Window) string {
	return "let _start = datetime(" + w.Start.UTC().Format(time.RFC3339) + ");\nlet _end = datetime(" + w.End.UTC().Format(time.RFC3339) + ");\nlet _grain = " + Timespan(w.Grain) + ";\n"
}

// TestLogsGrain: every logs query gets the window's lets (_start, _end,
// _grain) in front; only one that uses _grain is a series-long frame with
// the grain and capped at 10,000 rows (reported when hit), and any other is
// a table; a zoom sends the zoom's window and grain.
func TestLogsGrain(t *testing.T) {
	f := &az.FakeLogs{Resp: recorded(t, "logs_timeseries.json")}
	conn := open(az.Clients{Logs: f})
	w := data.PresetWindow("4h", fixedNow)
	kql := "AppRequests | summarize count(), avg(DurationMs) by bin(TimeGenerated, _grain), ResultCode;"
	fs, err := conn.Query(context.Background(), logs(appComp, kql), w)
	if err != nil {
		t.Fatal(err)
	}
	want := lets(w) + strings.TrimSuffix(kql, ";") + "\n| take 10000"
	if f.Calls[0] != want {
		t.Errorf("sent %q, want %q", f.Calls[0], want)
	}
	if fs[0].Meta.Type != frame.SeriesLong || fs[0].Meta.Grain != 5*time.Minute || fs[0].Meta.Capped != 0 || fs[0].Len() != 5 {
		t.Errorf("meta %+v len %d", fs[0].Meta, fs[0].Len())
	}
	// the raw rows stay rows (a table pane shows them); the pivot makes series
	p, err := frame.Pivot(fs[0], w.Start)
	if err != nil || len(p.Fields) != 5 || p.Len() != 39 { // 11:00 to 14:10
		t.Fatalf("pivot %v %+v", err, p)
	}

	// a literal bin: no grain, the usual cap
	fs, _ = conn.Query(context.Background(), logs(appComp, "AppRequests | summarize count() by bin(TimeGenerated, 5m)"), w)
	if fs[0].Meta.Type != frame.Table || fs[0].Meta.Grain != 0 || !strings.HasPrefix(f.Calls[1], lets(w)) || !strings.HasSuffix(f.Calls[1], "| take 200") {
		t.Errorf("literal bin: %+v %q", fs[0].Meta, f.Calls[1])
	}

	// the cap hit
	f.Resp = az.LogResponse{Cols: []az.Column{{Name: "TimeGenerated", Type: "datetime"}}, Rows: make([][]any, GrainRowCap)}
	fs, _ = conn.Query(context.Background(), logs(appComp, kql), w)
	if fs[0].Meta.Capped != GrainRowCap {
		t.Errorf("capped %d", fs[0].Meta.Capped)
	}

	// a zoom refetches with its own grain
	z := data.ZoomWindow(w.Start, w.Start.Add(2*time.Hour))
	conn.Query(context.Background(), logs(appComp, kql), z)
	if !strings.HasPrefix(f.Calls[3], lets(z)) || z.Grain != time.Minute {
		t.Errorf("zoom sent %q (grain %v)", f.Calls[3], z.Grain)
	}

	// a dynamic column is marked nested
	f.Resp = az.LogResponse{Cols: []az.Column{{Name: "TimeGenerated", Type: "dynamic"}}, Rows: [][]any{{[]any{"x"}}}}
	fs, _ = conn.Query(context.Background(), logs(appComp, kql), w)
	if !fs[0].Fields[0].Config.Nested {
		t.Error("dynamic should be nested")
	}
}

// TestTestQueryLine: test_query defines _grain from its range and reports
// the line shape, or why it doesn't fit.
func TestTestQueryLine(t *testing.T) {
	resp := recorded(t, "logs_timeseries.json")
	lg := &logsFn{fn: func(string) (az.LogResponse, error) { return resp, nil }}
	m, _ := discovery(false, lg)
	out, err := call(t, m, "test_query", `{"resource":"`+prod+`","kql":"AppRequests | summarize count(), avg(DurationMs) by bin(TimeGenerated, _grain), ResultCode","range":"4h"}`)
	if err != nil {
		t.Fatal(err)
	}
	j := asJSON(t, out)
	if !strings.HasPrefix(lg.calls[0], lets(data.PresetWindow("4h", fixedNow))) || !strings.HasSuffix(lg.calls[0], "| take 10000") {
		t.Errorf("sent %q", lg.calls[0])
	}
	for _, s := range []string{`"fits":true`, `"time":"TimeGenerated"`, `"values":["count_","avg_DurationMs"]`, `"split":["ResultCode"]`, `"series":4`, `"grain":"5m"`} {
		if !strings.Contains(j, s) {
			t.Errorf("missing %s in %s", s, j)
		}
	}
	if strings.Contains(j, "410") {
		t.Errorf("row values reached the model: %s", j)
	}
	resp = az.LogResponse{Cols: []az.Column{{Name: "TimeGenerated", Type: "datetime"}, {Name: "s", Type: "dynamic"}}}
	out, _ = call(t, m, "test_query", `{"resource":"`+prod+`","kql":"T | make-series count() on TimeGenerated step _grain"}`)
	if j := asJSON(t, out); !strings.Contains(j, `"fits":false`) || !strings.Contains(j, "use summarize") {
		t.Errorf("make-series: %s", j)
	}
	out, _ = call(t, m, "test_query", `{"resource":"`+prod+`","kql":"T | take 5"}`)
	if j := asJSON(t, out); strings.Contains(j, `"line"`) {
		t.Errorf("no _grain, no line shape: %s", j)
	}
}
