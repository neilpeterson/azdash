package main

import (
	"sort"

	"github.com/neilpeterson/azdash/internal/connect"
	connazure "github.com/neilpeterson/azdash/internal/connect/azure"
)

// connectors are the kinds of data source azdash reads: a new connector is
// its package plus one line here.
func connectors() []connect.Connector {
	return []connect.Connector{
		&connazure.Connector{},
	}
}

// openConnections opens one connection per connector, named for its type
// (dashboards name their own in #57). A connection that can't reach its
// source still opens and fails each query, so panes show the error.
func openConnections(cs []connect.Connector) map[string]connect.Connection {
	out := map[string]connect.Connection{}
	for _, c := range cs {
		if conn, err := c.Open(c.Type(), nil, connect.Env{}); err == nil {
			out[conn.Name()] = conn
		}
	}
	return out
}

// sorted lists connections by name, for a stable tool order.
func sorted(m map[string]connect.Connection) []connect.Connection {
	var out []connect.Connection
	for _, c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}
