package connect

import (
	"strings"

	"github.com/neilpeterson/termetry/internal/frame"
)

// AggregationsFromNames sets the aggregation of f's number fields that
// have none from their names, by KQL's own column names: count_ is count,
// sum_* sum, avg_* avg, min_* min, max_* max, percentile* avg; any other
// name is left unset ("last"). A connector opts in: azure for logs, where
// these are the names KQL gives, and sqlserver, which has no naming of its
// own, so an alias such as AS sum_bytes marks a total there too (#268).
func AggregationsFromNames(f *frame.Frame) {
	for i := range f.Fields {
		fl := &f.Fields[i]
		if fl.Type == frame.Number && fl.Config.Aggregation == "" {
			fl.Config.Aggregation = aggregationOf(fl.Name)
		}
	}
}

func aggregationOf(name string) string {
	n := strings.ToLower(name)
	switch {
	case n == "count_":
		return "count"
	case strings.HasPrefix(n, "sum_"):
		return "sum"
	case strings.HasPrefix(n, "avg_"):
		return "avg"
	case strings.HasPrefix(n, "min_"):
		return "min"
	case strings.HasPrefix(n, "max_"):
		return "max"
	case strings.HasPrefix(n, "percentile"):
		return "avg"
	}
	return ""
}
