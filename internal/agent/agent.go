// Package agent is the glue between the chat panel and a model provider: the
// provider interface, the events a turn streams, and the instructions every
// provider gives the model. azdash owns the tools (internal/agent/tools); the
// model sits behind a Provider so later providers (model endpoint, Claude
// Code, bring-your-own-agent over MCP) slot in without changing the tools or
// the chat UI (spec component 15).
package agent

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/neilpeterson/azdash/internal/agent/tools"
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

// Options are what azdash tells a provider beyond the tools.
type Options struct {
	// Model picks the model; empty uses the provider's default.
	Model string
	// SendData allows metric values and log rows to reach the model. Off by
	// default: only the dashboard file and tool results are sent.
	SendData bool
}

// Instructions is the system message every provider sends. It carries no
// data: the model reads the dashboard file through get_dashboard.
func Instructions(o Options) string {
	var b strings.Builder
	b.WriteString(`You are azdash's dashboard assistant. azdash renders Azure Monitor dashboards in a terminal from a YAML file.
You change the dashboard only through the tools you are given. Call get_dashboard first to see the current file.
Every change is applied at once and saved as a version; the user can undo with u. Make the smallest change that does what was asked, then say in one or two short sentences what you changed.
You cannot run commands, read or write other files, reach URLs or change anything in Azure; do not offer to.
Pane titles must be unique. A line pane charts one Azure Monitor metric (resource ID, metric name, aggregation, optional split dimension). A table pane runs a KQL query against a resource's logs.
To add a pane for a resource you were not given, look it up with find_resources; if several match, ask which one. Check a metric with list_metrics before charting it, and check KQL with list_tables and test_query before adding a table pane.
Use only resource IDs a tool returned or the user gave; never invent one. If nothing matches, leave a <placeholder> and say so.
The discovery tools only read; they cannot change anything in Azure.`)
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
