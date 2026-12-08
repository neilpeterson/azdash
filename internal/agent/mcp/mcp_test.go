package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/connect"
	connazure "github.com/neilpeterson/termetry/internal/connect/azure"
	"github.com/neilpeterson/termetry/internal/history"
)

func TestServe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	os.WriteFile(path, examples.Sample, 0o644)
	e := &tools.Editor{Path: path, History: &history.Store{Dir: dir}}
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	go Server("test", append(tools.Config(e), tools.Lookups([]connect.Connection{connazure.Offline()}, connect.LookupOptions{})...)).Run(ctx, st)
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	lt, err := cs.ListTools(ctx, nil)
	if err != nil || len(lt.Tools) != 14 {
		t.Fatalf("tools: %v %v", lt, err)
	}
	r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "set_range", Arguments: map[string]any{"range": "7d"}})
	if err != nil || r.IsError || !strings.Contains(r.Content[0].(*sdk.TextContent).Text, "range 7d") {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = cs.CallTool(ctx, &sdk.CallToolParams{Name: "set_range", Arguments: map[string]any{"range": "9y"}})
	if !r.IsError {
		t.Error("invalid input should come back as a tool error")
	}
	// discovery tools are served; with no Azure they fail as tool errors
	r, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "find_resources", Arguments: map[string]any{"name": "prod"}})
	if err != nil || !r.IsError || !strings.Contains(r.Content[0].(*sdk.TextContent).Text, "Azure isn't available") {
		t.Fatalf("find_resources: %+v %v", r, err)
	}
}
