// Package copilot is the GitHub Copilot provider, on the Microsoft Copilot
// SDK v2 (protocol 4). The SDK starts the installed Copilot CLI over stdio
// with termetry's own Copilot home (COPILOT_HOME), so the user's hooks, plugins
// and settings never load. termetry registers only its own tools and refuses
// everything else three ways: the session's tool list holds only termetry's
// tools, the pre-tool-use hook denies any other name, and the permission
// handler rejects every request (termetry's tools skip it). Config discovery,
// skills, custom instructions, repository hooks, git, extensions, memory and
// MCP servers are off, and the CLI runs in an empty temporary folder (spec
// components 15, 16).
package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	sdk "github.com/microsoft/copilot-sdk/go/v2"
	"github.com/microsoft/copilot-sdk/go/v2/rpc"
	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/config"
)

// Provider starts Copilot sessions.
type Provider struct {
	Options agent.Options
	// CLI is the copilot executable; empty finds it (COPILOT_CLI_PATH, PATH,
	// ~/.local/bin).
	CLI string
}

func (p *Provider) Name() string { return "copilot" }

// ErrNoCLI is returned when the Copilot CLI can't be found.
var ErrNoCLI = errors.New("the GitHub Copilot CLI isn't installed: install it (https://gh.io/copilot-cli), run termetry login, then reopen termetry")

// ErrSignIn explains a session that isn't signed in.
var ErrSignIn = errors.New("Copilot isn't signed in for termetry: quit and run termetry login")

// Home is termetry's own Copilot home (COPILOT_HOME for the CLI it starts). It
// is separate from the user's ~/.copilot, so their hooks, plugins, skills,
// MCP servers and settings never load; it holds only termetry's sign-in and
// Copilot's session data.
func Home() string { return filepath.Join(config.StateDir(), "copilot") }

// Login signs termetry's Copilot home in (the browser or device-code flow of
// copilot login), attached to the terminal.
func Login(stdin io.Reader, stdout, stderr io.Writer) error {
	cli, err := FindCLI()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Home(), 0o700); err != nil {
		return err
	}
	cmd := exec.Command(cli, "login")
	cmd.Env = append(os.Environ(), "COPILOT_HOME="+Home())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// FindCLI locates the copilot executable.
func FindCLI() (string, error) {
	if p := os.Getenv("COPILOT_CLI_PATH"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("copilot"); err == nil {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", "copilot")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoCLI
}

// Start launches the CLI and opens a session with only ts as tools.
func (p *Provider) Start(ctx context.Context, ts []tools.Tool) (agent.Session, error) {
	cli := p.CLI
	if cli == "" {
		var err error
		if cli, err = FindCLI(); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(Home(), 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "termetry-agent-")
	if err != nil {
		return nil, err
	}
	client := sdk.NewClient(&sdk.ClientOptions{
		// ModeCodingAgent, locked down by the session options below.
		// ModeEmpty would be stricter by default, but it turns off the system
		// credential store (COPILOT_DISABLE_KEYTAR), so a copilot login
		// can't be used.
		Mode:          sdk.ModeCodingAgent,
		Runtime:       sdk.SpawnedStdioConnection{Path: cli, WorkingDirectory: dir, BaseDirectory: Home()},
		Observability: sdk.ClientObservabilityOptions{LogLevel: "error"},
	})
	if err := client.Start(ctx); err != nil {
		os.RemoveAll(dir)
		if strings.Contains(err.Error(), "protocol version mismatch") {
			return nil, fmt.Errorf("this Copilot CLI and termetry's Copilot SDK don't speak the same protocol; update the CLI (copilot update) or termetry (%v)", err)
		}
		return nil, fmt.Errorf("starting Copilot: %w", err)
	}
	s := &session{client: client, dir: dir, names: map[string]bool{}, calls: map[string]string{}}
	cfg := s.config(p.Options, ts)
	cs, err := client.CreateSession(ctx, cfg)
	if err != nil {
		client.Stop()
		os.RemoveAll(dir)
		return nil, fmt.Errorf("starting a Copilot session: %w", err)
	}
	s.cs = cs
	cs.On(s.onEvent)
	return s, nil
}

type session struct {
	client *sdk.Client
	cs     *sdk.Session
	dir    string
	names  map[string]bool

	mu    sync.Mutex
	out   chan agent.Event
	calls map[string]string // tool call ID → tool name
}

// config builds the locked-down session config.
func (s *session) config(o agent.Options, ts []tools.Tool) *sdk.CreateSessionOptions {
	var sts []sdk.Tool
	var avail []string
	for _, t := range ts {
		t := t
		s.names[t.Name] = true
		avail = append(avail, t.Name)
		var params map[string]any
		json.Unmarshal(t.Schema, &params)
		sts = append(sts, sdk.Tool{
			Name:           t.Name,
			Description:    t.Description,
			Parameters:     params,
			SkipPermission: true,
			Handler:        s.handler(t),
		})
	}
	off := sdk.Bool(false)
	return &sdk.CreateSessionOptions{
		ClientName:            config.Name,
		Model:                 o.Model,
		SystemMessage:         &sdk.SystemMessageConfig{Mode: "append", Content: agent.Instructions(o)},
		WorkingDirectory:      s.dir,
		EnableConfigDiscovery: off,
		Tools:                 sdk.SessionToolOptions{Definitions: sts, AvailableTools: avail},
		Events:                sdk.SessionEventOptions{Streaming: sdk.Bool(true)},
		Skills:                sdk.SessionSkillOptions{Enabled: off},
		Hooks: sdk.SessionHookOptions{
			EnableRepositoryHooks: off,
			Handlers:              &sdk.SessionHooks{OnPreToolUse: s.preToolUse},
		},
		Git:          sdk.SessionGitOptions{EnableHostGitOperations: off},
		Instructions: sdk.CreateSessionInstructionOptions{SkipCustomInstructions: sdk.Bool(true), OnDemandDiscovery: off},
		Extensions:   sdk.SessionExtensionOptions{Enabled: off},
		Agents:       sdk.SessionAgentOptions{LocalDiscoveryOnly: sdk.Bool(true), IncludedBuiltinAgents: []string{}},
		State: sdk.SessionStateOptions{
			EnableCrossSessionStore: off,
			SkipEmbeddingRetrieval:  sdk.Bool(true),
			Memory:                  &sdk.MemoryConfiguration{Enabled: false},
		},
		Experiments: sdk.SessionExperimentOptions{EnableExperimentalMode: off},
		GitHub:      sdk.SessionGitHubOptions{TelemetryEnabled: off},
		MCP:         sdk.SessionMCPOptions{Servers: map[string]sdk.MCPServerConfig{}},
		Permissions: sdk.SessionPermissionOptions{
			OnRequest: func(req sdk.PermissionRequest, inv sdk.PermissionInvocation) (rpc.PermissionDecision, error) {
				msg := "termetry allows only its own dashboard tools"
				return &rpc.PermissionDecisionReject{Feedback: &msg}, nil
			},
		},
	}
}

// preToolUse denies every tool that isn't termetry's.
func (s *session) preToolUse(in sdk.PreToolUseHookInput, _ sdk.HookInvocation) (*sdk.PreToolUseHookOutput, error) {
	if s.names[in.ToolName] {
		return &sdk.PreToolUseHookOutput{PermissionDecision: "allow"}, nil
	}
	return &sdk.PreToolUseHookOutput{
		PermissionDecision:       "deny",
		PermissionDecisionReason: "termetry allows only its own dashboard tools",
	}, nil
}

// Allowed reports whether the hook would let a tool run (for tests).
func (s *session) Allowed(name string) bool {
	out, _ := s.preToolUse(sdk.PreToolUseHookInput{ToolName: name}, sdk.HookInvocation{})
	return out.PermissionDecision == "allow"
}

func (s *session) handler(t tools.Tool) sdk.ToolHandler {
	return func(inv sdk.ToolInvocation) (sdk.ToolResult, error) {
		args, _ := json.Marshal(inv.Arguments)
		if string(args) == "null" {
			args = []byte("{}")
		}
		out, err := t.Run(context.Background(), args)
		if err != nil {
			return sdk.ToolResult{TextResultForLLM: err.Error(), ResultType: "failure", Error: err.Error()}, nil
		}
		if diff, ok := agent.IsChange(out); ok {
			s.emit(agent.Event{Kind: agent.Change, Tool: t.Name, Diff: diff})
		}
		return sdk.ToolResult{TextResultForLLM: agent.Result(out), ResultType: "success"}, nil
	}
}

func (s *session) emit(e agent.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.out == nil {
		return
	}
	s.out <- e
	if e.Kind == agent.Done || e.Kind == agent.Error {
		close(s.out)
		s.out = nil
	}
}

func (s *session) onEvent(ev sdk.SessionEvent) {
	switch d := ev.Data.(type) {
	case *sdk.AssistantReasoningDeltaData:
		s.emit(agent.Event{Kind: agent.Thinking})
	case *sdk.AssistantMessageDeltaData:
		if ev.AgentID == nil && d.DeltaContent != "" { // root agent only
			s.emit(agent.Event{Kind: agent.Text, Text: d.DeltaContent})
		}
	case *sdk.ToolExecutionStartData:
		s.mu.Lock()
		s.calls[d.ToolCallID] = d.ToolName
		s.mu.Unlock()
		s.emit(agent.Event{Kind: agent.ToolStart, Tool: d.ToolName})
	case *sdk.ToolExecutionCompleteData:
		s.mu.Lock()
		name := s.calls[d.ToolCallID]
		s.mu.Unlock()
		e := agent.Event{Kind: agent.ToolDone, Tool: name}
		if !d.Success {
			msg := "failed"
			if d.Error != nil && d.Error.Message != "" {
				msg = d.Error.Message
			}
			e.Err = errors.New(msg)
		}
		s.emit(e)
	case *sdk.SessionErrorData:
		err := errors.New(d.Message)
		if strings.Contains(strings.ToLower(d.Message), "not signed in") {
			err = ErrSignIn
		}
		s.emit(agent.Event{Kind: agent.Error, Err: err})
	case *sdk.SessionIdleData:
		s.emit(agent.Event{Kind: agent.Done})
	}
}

func (s *session) Send(ctx context.Context, text string) (<-chan agent.Event, error) {
	s.mu.Lock()
	if s.out != nil {
		s.mu.Unlock()
		return nil, errors.New("a turn is already running")
	}
	out := make(chan agent.Event, 256)
	s.out = out
	s.mu.Unlock()
	out <- agent.Event{Kind: agent.Thinking}
	if _, err := s.cs.Send(ctx, sdk.MessageOptions{Prompt: text}); err != nil {
		s.emit(agent.Event{Kind: agent.Error, Err: err})
	}
	return out, nil
}

func (s *session) Stop() {
	go s.cs.Abort(context.Background())
	s.emit(agent.Event{Kind: agent.Done, Text: "stopped"})
}

func (s *session) Close() error {
	s.Stop()
	s.cs.Disconnect()
	err := s.client.Stop()
	os.RemoveAll(s.dir)
	return err
}
