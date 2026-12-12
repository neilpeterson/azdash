package prometheus

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestExpand (#220): Grafana's interval and range variables, both
// spellings, written as Grafana writes them.
func TestExpand(t *testing.T) {
	for _, c := range []struct {
		in, want     string
		step, scrape time.Duration
	}{
		{"rate(x[$__rate_interval])", "rate(x[1m15s])", time.Minute, 15 * time.Second},
		{"rate(x[${__rate_interval}])", "rate(x[4m])", 30 * time.Second, time.Minute},
		{"rate(x[$__interval]) $__interval_ms ${__interval_ms}", "rate(x[5m]) 300000 300000", 5 * time.Minute, 15 * time.Second},
		{"increase(x[$__range]) / $__range_s * $__range_ms", "increase(x[3600s]) / 3600 * 3600000", time.Minute, 15 * time.Second},
		{"$__rate_interval_ms", "75000", time.Minute, 15 * time.Second},
		{"sum(x) by (le) $__unknown", "sum(x) by (le) $__unknown", time.Minute, 15 * time.Second},
	} {
		if got := expand(c.in, c.step, c.scrape, time.Hour); got != c.want {
			t.Errorf("%s: got %q, want %q", c.in, got, c.want)
		}
	}
	for d, want := range map[time.Duration]string{15 * time.Second: "15s", time.Minute: "1m", 75 * time.Second: "1m15s", 25 * time.Hour: "1d1h", 500 * time.Millisecond: "500ms"} {
		if got := duration(d); got != want {
			t.Errorf("duration %v: %q, want %q", d, got, want)
		}
	}
}

// TestScrapeInterval (#220): the scrape interval floors the step and feeds
// $__rate_interval.
func TestScrapeInterval(t *testing.T) {
	c, f := open(t, `{"url":"`+base+`","scrapeInterval":"2m"}`, func(*http.Request) (int, string) {
		return 200, ok(`{"resultType":"matrix","result":[]}`)
	})
	if _, err := c.Query(context.Background(), q(`{"kind":"range","promql":"rate(x[$__rate_interval])"}`), window); err != nil {
		t.Fatal(err)
	}
	p := f.lastURL().Query()
	if p.Get("step") != "120" || p.Get("query") != "rate(x[8m])" {
		t.Errorf("params %v", p)
	}
	for cfg, want := range map[string]string{
		`{"url":"https://p","scrapeInterval":"fast"}`: "scrapeInterval \"fast\"",
		`{"url":"https://p","scrapeInterval":"10ms"}`: "a second or more",
		`{"url":"https://p","scrapeInterval":"30s"}`:  "",
	} {
		err := New().CheckConfig([]byte(cfg))
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", cfg, err, want)
		}
	}
}

// TestEpochFloor (#266): steps align to the Unix epoch, as Prometheus does.
func TestEpochFloor(t *testing.T) {
	at := time.Unix(1000003, 500)
	for step, want := range map[time.Duration]int64{7 * time.Second: 999999, time.Minute: 999960, 15 * time.Second: 999990} {
		if got := epochFloor(at, step); got.Unix() != want || got.UnixNano()%int64(time.Second) != 0 {
			t.Errorf("step %v: %v, want %d", step, got.Unix(), want)
		}
	}
}
