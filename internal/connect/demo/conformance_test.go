package demo

import (
	"testing"

	"github.com/neilpeterson/termetry/internal/connect/connecttest"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// TestConformance: the demo connector meets the connector contract and
// declares the same kinds as the azure connector for the same queries.
func TestConformance(t *testing.T) {
	w := data.PresetWindow("4h", now)
	c := conn()
	connecttest.Run(t, []connecttest.Case{
		{Name: "metrics", Conn: c, Query: q(map[string]string{"kind": "metrics", "resource": "<r>", "metric": "Requests"}), Window: w, Kind: frame.Series},
		{Name: "metrics split", Conn: c, Query: q(map[string]string{"kind": "metrics", "resource": "<r>", "metric": "Requests", "split": "GatewayResponseCodeCategory"}), Window: w, Kind: frame.Series},
		{Name: "logs by _grain", Conn: c, Query: logsQ("AppRequests | summarize count() by bin(TimeGenerated, _grain), ResultCode"), Window: w, Kind: frame.SeriesLong},
		{Name: "logs summary", Conn: c, Query: logsQ("AppRequests | summarize count() by ResultCode"), Window: w, Kind: frame.Table},
		{Name: "logs rows", Conn: c, Query: logsQ("AzureDiagnostics | project TimeGenerated, url_s, DurationMs"), Window: w, Kind: frame.Table},
	})
}
