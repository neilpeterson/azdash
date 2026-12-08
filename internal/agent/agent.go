// Package agent is the glue between the chat panel and a model provider: the
// provider interface, the events a turn streams, and the instructions every
// provider gives the model. termetry owns the tools (internal/agent/tools); the
// model sits behind a Provider so later providers (model endpoint, Claude
// Code, bring-your-own-agent over MCP) slot in without changing the tools or
// the chat UI (spec component 15).
package agent

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/neilpeterson/termetry/internal/agent/tools"
)

// Provider starts chat sessions with a model.
type Provider interface {
	Name() string
	Start(ctx context.Context, ts []tools.Tool) (Session, error)
}

// Session is one conversation. Send starts a turn and streams its events;
// the channel closes after a Done or Error event.
type Session interface {
	Send(ctx context.Context, text string) (<-chan Event, error)
	// Stop ends the running turn (esc while the agent works).
	Stop()
	// Close ends the session and anything it started.
	Close() error
}

// Kind is what an Event reports.
type Kind int

const (
	Thinking  Kind = iota // the model is working (reasoning, no text yet)
	ToolStart             // a tool call began
	ToolDone              // a tool call ended (Err set when it failed)
	Text                  // a piece of the streamed reply
	Change                // a config tool changed the dashboard (Diff set)
	Done                  // the turn ended
	Error                 // the turn failed
)

func (k Kind) String() string {
	return [...]string{"thinking", "tool start", "tool done", "text", "change", "done", "error"}[k]
}

// Event is one step of a turn.
type Event struct {
	Kind Kind
	Text string
	Tool string
	Diff []string
	Err  error
}

// Options are what termetry tells a provider beyond the tools.
type Options struct {
	// Model picks the model; empty uses the provider's default.
	Model string
	// SendData allows metric values and log rows to reach the model. Off by
	// default: only the dashboard file and tool results are sent.
	SendData bool
	// Guidance describes the kinds of pane and how to write each
	// connector's queries (catalog.Guidance).
	Guidance string
}

// Instructions is the system message every provider sends. It carries no
// data: the model reads the dashboard file through get_dashboard.
func Instructions(o Options) string {
	var b strings.Builder
	b.WriteString(`You are termetry's dashboard assistant. termetry renders Azure Monitor dashboards in a terminal from a YAML file.
You change the dashboard only through the tools you are given. Call get_dashboard first to see the current file.
Every change is applied at once and saved as a version; the user can undo with u. Make the smallest change that does what was asked, then say in one or two short sentences what you changed.
You cannot run commands, read or write other files, reach URLs or change anything in Azure; do not offer to.
Pane titles must be unique. A pane has a title, a type, and its data as query: {connection, kind, …} (or queries: a list); options holds the widget's own settings and fields its field settings (unit, display, mapping).
Parameters (parameters:) let one file serve several environments or subscriptions: ${name} in a query, a connection's settings or a title is replaced by the value the user picked with p. get_dashboard shows each one's current value; test_query, list_metrics and list_tables read ${name} with those values. You may add, change or remove parameters, but never the user's current selection.`)
	if o.Guidance != "" {
		b.WriteString("\n" + o.Guidance)
	}
	if !o.SendData {
		b.WriteString("\nYou do not see metric values or log rows; answer questions about the data by pointing to the pane that shows it.")
	}
	return b.String()
}

// Result turns a tool's output into the text the model reads.
func Result(out any) string {
	b, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// IsChange reports whether a tool's output is a saved config change, and
// returns its diff.
func IsChange(out any) ([]string, bool) {
	c, ok := out.(tools.Change)
	if !ok || len(c.Diff) == 0 {
		return nil, false
	}
	return c.Diff, true
}
