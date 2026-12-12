package prometheus

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// IsQuery reports whether fields are a prometheus query (the demo
// connection answers those with DemoFrames).
func IsQuery(fields json.RawMessage) bool {
	var v query
	json.Unmarshal(fields, &v)
	return (v.Kind == "range" || v.Kind == "instant") && v.PromQL != ""
}

// byClause is the labels an expression groups by: "sum by (a, b) (…)" or
// "… by (a, b)".
var byClause = regexp.MustCompile(`\bby\s*\(([^)]*)\)`)

// demoValues are made-up values for a label, by its name.
var demoValues = map[string][]string{
	"namespace": {"web", "payments", "kube-system"},
	"pod":       {"api-7f9c4", "worker-2b1d8", "web-5d8e1"},
	"node":      {"aks-system-0", "aks-user-0", "aks-user-1"},
	"container": {"api", "worker", "sidecar"},
	"job":       {"kubelet", "cadvisor", "kube-state-metrics"},
	"code":      {"200", "404", "500"},
	"status":    {"200", "404", "500"},
	"service":   {"checkout", "cart", "search"},
}

// DemoFrames are made-up frames for a prometheus query in w, for termetry
// demo: one series per value of the labels it groups by, shaped through
// the connector's own frames. Values depend only on the query and the
// time, never on the clock.
func DemoFrames(fields json.RawMessage, w data.Window, now time.Time) ([]frame.Frame, error) {
	v, err := readQuery(fields)
	if err != nil {
		return nil, err
	}
	var labels []string
	if m := byClause.FindStringSubmatch(v.PromQL); m != nil {
		for _, l := range strings.Split(m[1], ",") {
			if l = strings.TrimSpace(l); l != "" {
				labels = append(labels, l)
			}
		}
	}
	sets := []map[string]string{{}}
	for _, l := range labels {
		vals := demoValues[l]
		if vals == nil {
			vals = []string{l + "-a", l + "-b", l + "-c"}
		}
		var next []map[string]string
		for _, s := range sets {
			for _, val := range vals {
				c := map[string]string{l: val}
				for k, x := range s {
					c[k] = x
				}
				next = append(next, c)
			}
		}
		sets = next
		if len(sets) > 6 {
			sets = sets[:6]
		}
	}
	step := w.Grain
	if step <= 0 {
		step = time.Minute
	}
	start, end := w.Start.Truncate(step), w.End.Add(-time.Nanosecond).Truncate(step)
	ss := make([]series, len(sets))
	for i, s := range sets {
		seed := demoSeed(v.PromQL, labelText(s))
		scale := 1 + float64(seed%90)
		ss[i].Metric = s
		at := func(t time.Time) sample {
			return sample{T: t, V: math.Round(scale*(1+0.3*demoNoise(seed, t))*100) / 100}
		}
		if v.Kind == "range" {
			for t := start; !t.After(end); t = t.Add(step) {
				ss[i].Values = append(ss[i].Values, at(t))
			}
		} else {
			ss[i].Value = at(w.End)
		}
	}
	b, err := json.Marshal(ss)
	if err != nil {
		return nil, err
	}
	if v.Kind == "range" {
		return rangeFrames(result{Type: "matrix", Result: b}, v.Legend, start, end, step, now)
	}
	return instantFrames(result{Type: "vector", Result: b}, v.Legend, now)
}

// MarshalJSON writes a sample as the API does.
func (s sample) MarshalJSON() ([]byte, error) {
	val := "NaN"
	if f, ok := s.V.(float64); ok {
		val = fmt.Sprint(f)
	}
	return json.Marshal([]any{float64(s.T.UnixMilli()) / 1000, val})
}

func demoSeed(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

// demoNoise is smooth noise in [-1, 1] that drifts over about 20 minutes.
func demoNoise(s uint64, t time.Time) float64 {
	x := float64(t.Unix()) / 1200
	i := math.Floor(x)
	f := (1 - math.Cos((x-i)*math.Pi)) / 2
	u := func(k int64) float64 { return 2*float64(demoSeed(fmt.Sprint(s, k))>>11)/(1<<53) - 1 }
	a, b := u(int64(i)), u(int64(i)+1)
	return a + (b-a)*f
}
