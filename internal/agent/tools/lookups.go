package tools

import "github.com/neilpeterson/azdash/internal/connect"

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
