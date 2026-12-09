package main

import (
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
)

// openDefault opens the default connection (azure) up front. A connection that can't reach its
// source still opens and fails each query, so panes show the error.
func openDefault(cs []connect.Connector) map[string]connect.Connection {
	out := map[string]connect.Connection{}
	for _, c := range cs {
		if c.Type() != config.DefaultConnection {
			continue
		}
		if conn, err := c.Open(config.DefaultConnection, nil, connect.Env{}); err == nil {
			out[conn.Name()] = conn
		}
	}
	return out
}
