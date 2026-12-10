package azure

import (
	"context"
	"fmt"
	"strings"
)

// MetricDefinition is one metric a resource offers (#182): its name, unit,
// the aggregations Azure Monitor supports for it (Azure's names: Total,
// Average, …) and its dimensions.
type MetricDefinition struct {
	Name         string
	Display      string // Azure's localized name ("" = the name)
	Unit         string
	Primary      string
	Aggregations []string
	Dimensions   []Dimension
}

// Dimension is one dimension of a metric.
type Dimension struct {
	Name    string
	Display string // "" = the name
}

// DefinitionsAPI reads a resource's metric definitions: ARM GET
// {resource}/providers/Microsoft.Insights/metricDefinitions, a read the
// guard allows.
type DefinitionsAPI interface {
	MetricDefinitions(ctx context.Context, resource string) ([]MetricDefinition, error)
}

// metricDefinitionsAPI is the API version of the definitions read.
const metricDefinitionsAPI = "2018-01-01"

// checkResource keeps anything but a plain ARM resource ID out of a URL path.
func checkResource(resource string) error {
	if !strings.HasPrefix(strings.ToLower(resource), "/subscriptions/") || strings.ContainsAny(resource, "?#%\\ \t") || strings.Contains(resource, "..") {
		return fmt.Errorf("%q isn't a resource ID", resource)
	}
	return nil
}

// MetricDefinitions lists resource's metric definitions.
func (l *armLister) MetricDefinitions(ctx context.Context, resource string) ([]MetricDefinition, error) {
	if err := checkResource(resource); err != nil {
		return nil, err
	}
	var out []MetricDefinition
	path := strings.TrimRight(resource, "/") + "/providers/Microsoft.Insights/metricDefinitions"
	err := l.list(ctx, path, metricDefinitionsAPI, func(raw map[string]any) {
		d := MetricDefinition{}
		if n, ok := raw["name"].(map[string]any); ok {
			d.Name, _ = n["value"].(string)
			d.Display, _ = n["localizedValue"].(string)
		}
		if d.Name == "" {
			return
		}
		if d.Display == d.Name {
			d.Display = ""
		}
		d.Unit, _ = raw["unit"].(string)
		d.Primary, _ = raw["primaryAggregationType"].(string)
		if as, ok := raw["supportedAggregationTypes"].([]any); ok {
			for _, a := range as {
				if s, ok := a.(string); ok && s != "" && s != "None" {
					d.Aggregations = append(d.Aggregations, s)
				}
			}
		}
		if ds, ok := raw["dimensions"].([]any); ok {
			for _, x := range ds {
				m, _ := x.(map[string]any)
				name, _ := m["value"].(string)
				disp, _ := m["localizedValue"].(string)
				if name == "" {
					continue
				}
				if disp == name {
					disp = ""
				}
				d.Dimensions = append(d.Dimensions, Dimension{Name: name, Display: disp})
			}
		}
		out = append(out, d)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
