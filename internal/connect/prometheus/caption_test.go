package prometheus

import "testing"

// TestCaption: the metrics an expression reads, its grouping and a top N.
func TestCaption(t *testing.T) {
	for promql, want := range map[string]string{
		`sum(kube_node_status_condition{cluster="aks",condition="Ready",status="true"})`:                   "kube_node_status_condition",
		`sum by (namespace) (rate(container_cpu_usage_seconds_total{namespace!="",container!="POD"}[5m]))`: "container_cpu_usage_seconds_total by namespace",
		`topk(15, sum by (namespace, pod) (container_memory_working_set_bytes{namespace!=""}))`:            "container_memory_working_set_bytes by namespace, pod · top 15",
		`sum(increase(kube_pod_container_status_restarts_total[1h]))`:                                      "kube_pod_container_status_restarts_total",
		`sum(rate(http_requests_total{code=~"5.."}[5m])) / sum(rate(http_requests_total[5m]))`:             "http_requests_total",
		`sum(rate(a_total[5m])) by (job) / on (job) sum(rate(b_total[5m])) by (job)`:                       "a_total, b_total by job",
		`histogram_quantile(0.95, sum by (le, service) (rate(request_duration_seconds_bucket[5m])))`:       "request_duration_seconds_bucket by le, service",
		`up{job="api"} offset 1h`:             "up",
		`sum without (instance) (node_load1)`: "node_load1",
		`count(up == 1) and count(kube_pod_info) or vector(0) unless count(x:recorded:rule)`: "up and 2 more",
		`bottomk(3, avg by (node) (node_memory_MemAvailable_bytes))`:                         "node_memory_MemAvailable_bytes by node · bottom 3",
		`vector(1)`: "vector(1)",
		`sum(`:      "sum(",
		`1e3 * 2`:   "1e3 * 2",
		`label_replace(up, "dst", "$1", "src", "(.*)")`: "up",
	} {
		if got := Caption(promql); got != want {
			t.Errorf("%s:\n got %q\nwant %q", promql, got, want)
		}
	}
}
