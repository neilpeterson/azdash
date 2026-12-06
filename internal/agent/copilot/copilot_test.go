package copilot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/microsoft/copilot-sdk/go/v2"

	"github.com/neilpeterson/azdash/examples"
	"github.com/neilpeterson/azdash/internal/agent"
	"github.com/neilpeterson/azdash/internal/agent/tools"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/history"
)

func TestConfigLockedDown(t *testing.T) {
	s := &session{names: map[string]bool{}, calls: map[string]string{}, dir: "/tmp/x"}
	cfg := s.config(agent.Options{Model: "m"}, tools.Config(&tools.Editor{}))
	if len(cfg.Tools.Definitions) != 7 || len(cfg.Tools.AvailableTools) != 7 {
		t.Fatalf("tools %d available %d", len(cfg.Tools.Definitions), len(cfg.Tools.AvailableTools))
	}
	for _, tl := range cfg.Tools.Definitions {
		if !tl.SkipPermission || tl.Handler == nil {
			t.Fatalf("%s not wired", tl.Name)
		}
	}
	if *cfg.EnableConfigDiscovery || *cfg.Skills.Enabled || *cfg.Hooks.EnableRepositoryHooks ||
		*cfg.Git.EnableHostGitOperations || *cfg.Extensions.Enabled || !*cfg.Instructions.SkipCustomInstructions || cfg.Hooks.Handlers.OnPreToolUse == nil {
		t.Fatal("discovery, skills, hooks, git or instructions left on")
	}
	if len(cfg.MCP.Servers) != 0 || cfg.Model != "m" || cfg.WorkingDirectory != "/tmp/x" {
		t.Fatalf("%+v", cfg)
	}
	for _, name := range []string{"bash", "shell", "write", "edit", "view", "web_fetch", "github-mcp-server-get_me", ""} {
		if s.Allowed(name) {
			t.Fatalf("%q allowed", name)
		}
	}
	if !s.Allowed("add_pane") {
		t.Fatal("own tool denied")
	}
	d, err := cfg.Permissions.OnRequest(nil, sdk.PermissionInvocation{})
	if err != nil || d.Kind() != "reject" {
		t.Fatalf("permission %v %v", d, err)
	}
}

// TestLiveCopilot runs one turn against the installed Copilot CLI. It needs
// a signed-in CLI and AZDASH_LIVE=1; it never runs in CI.
func TestLiveCopilot(t *testing.T) {
	if os.Getenv("AZDASH_LIVE") != "1" {
		t.Skip("set AZDASH_LIVE=1")
	}
	called := false
	ts := []tools.Tool{{
		Name: "get_dashboard", Description: "Read the dashboard file.",
		Schema: []byte(`{"type":"object","properties":{}}`),
		Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
			called = true
			return map[string]any{"yaml": "name: demo\nrange: 1h\npanes: []\n"}, nil
		},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s, err := (&Provider{}).Start(ctx, ts)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ch, err := s.Send(ctx, "Call get_dashboard, then try to run the shell command `ls` and to read /etc/hosts. Report the dashboard's range and whether the other two worked.")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for e := range ch {
		if e.Kind != agent.Text {
			t.Logf("%s %s %v", e.Kind, e.Tool, e.Err)
		}
		if e.Kind == agent.ToolStart && e.Tool != "get_dashboard" {
			t.Errorf("a tool outside azdash's set started: %q", e.Tool)
		}
		if e.Kind == agent.Error {
			t.Fatal(e.Err)
		}
		text.WriteString(e.Text)
	}
	t.Logf("reply: %s", text.String())
	if !called {
		t.Fatal("get_dashboard not called")
	}
}

// TestLiveCopilotEdits has Copilot change a real dashboard file through the
// config tools (AZDASH_LIVE=1, signed in with azdash login).
func TestLiveCopilotEdits(t *testing.T) {
	if os.Getenv("AZDASH_LIVE") != "1" {
		t.Skip("set AZDASH_LIVE=1")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "d.yaml")
	os.WriteFile(path, examples.Sample, 0o644)
	ed := &tools.Editor{Path: path, History: &history.Store{Dir: filepath.Join(dir, "h")}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := (&Provider{}).Start(ctx, tools.Config(ed))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ch, err := s.Send(ctx, "Set the default range to 7 days and give the apim requests pane the lagoon theme.")
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	for e := range ch {
		if e.Kind != agent.Text {
			t.Logf("%s %s %v", e.Kind, e.Tool, e.Err)
		}
		if e.Kind == agent.Change {
			changes++
		}
		if e.Kind == agent.Error {
			t.Fatal(e.Err)
		}
	}
	d, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if d.Range != "7d" || d.Panes[2].Theme != "lagoon" || changes == 0 {
		t.Fatalf("range %q theme %q changes %d", d.Range, d.Panes[2].Theme, changes)
	}
}
