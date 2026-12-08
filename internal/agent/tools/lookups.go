package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
)

// Lookups are the read-only lookups of every connection that offers them
// (for azure: find_resources, list_metrics, list_tables, test_query), as
// tools. The connection does the work; each request it makes goes through
// its connector's guard.
func Lookups(conns []connect.Connection, o connect.LookupOptions) []Tool {
	var out []Tool
	for _, c := range conns {
		d, ok := c.(connect.Discoverer)
		if !ok {
			continue
		}
		for _, l := range d.Lookups(o) {
			out = append(out, Tool{Name: l.Name, Description: l.Description, Schema: l.Schema, Run: l.Run})
		}
	}
	return out
}

// Resolved are the lookups that read ${…} with the parameters' current
// values (spec component 9, #39), so a resource or query written for a
// pane can be checked as it is.
var Resolved = []string{"test_query", "list_metrics", "list_tables"}

// ResolveParams wraps the Resolved lookups in ts so every text argument
// has ${name} replaced by values() (and $${ by ${) before the lookup runs.
// An unknown ${name} is an error. Other tools are unchanged.
func ResolveParams(ts []Tool, values func() (map[string]string, error)) []Tool {
	out := make([]Tool, len(ts))
	for i, t := range ts {
		out[i] = t
		if !slices.Contains(Resolved, t.Name) {
			continue
		}
		run := t.Run
		out[i].Run = func(ctx context.Context, args json.RawMessage) (any, error) {
			if !bytes.Contains(args, []byte("${")) {
				return run(ctx, args)
			}
			vals, err := values()
			if err != nil {
				return nil, err
			}
			var m map[string]any
			if err := json.Unmarshal(args, &m); err != nil {
				return nil, fmt.Errorf("bad arguments: %v", err)
			}
			for k, v := range m {
				if s, ok := v.(string); ok {
					if m[k], err = config.Substitute(s, vals); err != nil {
						return nil, fmt.Errorf("%s: %v", k, err)
					}
				}
			}
			b, _ := json.Marshal(m)
			return run(ctx, b)
		}
	}
	return out
}
