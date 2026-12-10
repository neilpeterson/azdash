package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
)

// The query editor's pick lists (#182): a metrics query's metric,
// aggregation and split come from the resource's metric definitions, read
// once per resource while termetry runs.

var _ connect.Suggester = (*Connection)(nil)

// defCache holds metric definitions by resource (case ignored). A failed
// read isn't kept.
type defCache struct {
	mu    sync.Mutex
	byRes map[string][]az.MetricDefinition
}

func newDefCache() *defCache { return &defCache{byRes: map[string][]az.MetricDefinition{}} }

// definitions reads resource's metric definitions, or returns them from
// the cache.
func (c *Connection) definitions(ctx context.Context, resource string) ([]az.MetricDefinition, error) {
	if c.c.Definitions == nil {
		return nil, errors.New("Azure isn't available")
	}
	k := strings.ToLower(resource)
	if c.defs != nil {
		c.defs.mu.Lock()
		ds, ok := c.defs.byRes[k]
		c.defs.mu.Unlock()
		if ok {
			return ds, nil
		}
	}
	ds, err := c.c.Definitions.MetricDefinitions(ctx, resource)
	if err != nil {
		return nil, err
	}
	if c.defs != nil {
		c.defs.mu.Lock()
		c.defs.byRes[k] = ds
		c.defs.mu.Unlock()
	}
	return ds, nil
}

// Suggest lists a metrics query's metrics, the chosen metric's
// aggregations, or its dimensions (connect.Suggester).
func (c *Connection) Suggest(ctx context.Context, q connect.Query, key string) ([]connect.Choice, error) {
	var v query
	json.Unmarshal(q.Fields, &v) // leniently: the text is being edited
	if v.Kind != "metrics" {
		return nil, connect.ErrNoSuggestions
	}
	switch key {
	case "metric", "aggregation", "split":
	default:
		return nil, connect.ErrNoSuggestions
	}
	if strings.TrimSpace(v.Resource) == "" || strings.ContainsAny(v.Resource, "<>") {
		return nil, connect.NeedKeyError{Key: "resource"}
	}
	if key != "metric" && strings.TrimSpace(v.Metric) == "" {
		return nil, connect.NeedKeyError{Key: "metric"}
	}
	defs, err := c.definitions(ctx, v.Resource)
	if err != nil {
		return nil, err
	}
	if key == "metric" {
		out := make([]connect.Choice, 0, len(defs))
		for _, d := range defs {
			var detail []string
			if d.Display != "" {
				detail = append(detail, d.Display)
			}
			if d.Unit != "" {
				detail = append(detail, strings.ToLower(d.Unit))
			}
			if as := fileAggregations(d.Aggregations); len(as) > 0 {
				detail = append(detail, strings.Join(as, ", "))
			}
			out = append(out, connect.Choice{Value: d.Name, Detail: strings.Join(detail, " · ")})
		}
		return out, nil
	}
	var def *az.MetricDefinition
	for i := range defs {
		if strings.EqualFold(defs[i].Name, strings.TrimSpace(v.Metric)) {
			def = &defs[i]
			break
		}
	}
	if def == nil {
		return nil, fmt.Errorf("%s has no metric %q", resourceName(v.Resource), v.Metric)
	}
	var out []connect.Choice
	switch key {
	case "aggregation":
		for _, a := range def.Aggregations {
			if name, ok := aggNames[a]; ok {
				out = append(out, connect.Choice{Value: name, Detail: strings.ToLower(a)})
			}
		}
	case "split":
		for _, d := range def.Dimensions {
			out = append(out, connect.Choice{Value: d.Name, Detail: d.Display})
		}
	}
	return out, nil
}

// fileAggregations are Azure's aggregation names as a file writes them
// (Total → sum), in Azure's order.
func fileAggregations(as []string) []string {
	var out []string
	for _, a := range as {
		if name, ok := aggNames[a]; ok {
			out = append(out, name)
		}
	}
	return out
}
