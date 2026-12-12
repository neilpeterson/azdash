package prometheus

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// defaultScrape is the scrape interval a connection assumes when it sets
// none: Grafana's default, and Prometheus's (#220).
const defaultScrape = 15 * time.Second

// expand puts Grafana's interval and range variables into a PromQL
// expression, as Grafana's Prometheus data source does, so a query copied
// from a Grafana panel runs unchanged (#220):
//   - $__interval: the step (1m); $__interval_ms: in milliseconds (60000);
//   - $__rate_interval: max($__interval + scrape, 4 × scrape) (1m15s);
//     $__rate_interval_ms: in milliseconds;
//   - $__range: the window in whole seconds (3600s); $__range_s: 3600;
//     $__range_ms: 3600000.
//
// Each is also written ${__name}. Other text is left as it is.
func expand(promql string, step, scrape, rng time.Duration) string {
	if !strings.Contains(promql, "$") {
		return promql
	}
	rate := max(step+scrape, 4*scrape)
	rs := int64(math.Round(rng.Seconds()))
	ms := func(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }
	vars := []struct{ name, value string }{
		// longest first: $__interval is a prefix of $__interval_ms
		{"__rate_interval_ms", ms(rate)},
		{"__rate_interval", duration(rate)},
		{"__interval_ms", ms(step)},
		{"__interval", duration(step)},
		{"__range_ms", ms(rng.Round(time.Millisecond))},
		{"__range_s", strconv.FormatInt(rs, 10)},
		{"__range", strconv.FormatInt(rs, 10) + "s"},
	}
	var pairs []string
	for _, v := range vars {
		pairs = append(pairs, "${"+v.name+"}", v.value)
	}
	for _, v := range vars {
		pairs = append(pairs, "$"+v.name, v.value)
	}
	return strings.NewReplacer(pairs...).Replace(promql)
}

// duration writes d as a PromQL duration, largest unit first, as Grafana
// writes intervals: 15s, 1m, 1m15s, 1h, 1d, 500ms.
func duration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	var b strings.Builder
	for _, u := range []struct {
		d time.Duration
		s string
	}{{24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}, {time.Millisecond, "ms"}} {
		if n := d / u.d; n > 0 {
			b.WriteString(strconv.FormatInt(int64(n), 10) + u.s)
			d -= n * u.d
		}
	}
	if b.Len() == 0 {
		return "1ms"
	}
	return b.String()
}
