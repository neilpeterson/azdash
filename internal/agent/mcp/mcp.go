// Package mcp serves termetry's tools over MCP on stdio only: it never opens a
// network port, so nothing else on the machine can call it (spec component
// 16, item 7).
package mcp

import (
	"context"
	"encoding/json"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/config"
)

// Server builds an MCP server with the given tools.
func Server(version string, ts []tools.Tool) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: config.Name, Version: version}, nil)
	for _, t := range ts {
		t := t
		var schema any
		json.Unmarshal(t.Schema, &schema)
		s.AddTool(&sdk.Tool{Name: t.Name, Description: t.Description, InputSchema: schema},
			func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				out, err := t.Run(ctx, req.Params.Arguments)
				if err != nil {
					// tool errors go back to the model, not as protocol errors
					return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: err.Error()}}}, nil
				}
				b, _ := json.Marshal(out)
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(b)}}}, nil
			})
	}
	return s
}

// ServeStdio serves the tools on stdin/stdout until the client disconnects.
func ServeStdio(ctx context.Context, version string, ts []tools.Tool) error {
	return Server(version, ts).Run(ctx, &sdk.StdioTransport{})
}
