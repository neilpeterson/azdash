// Package eval measures the dashboard agent. A scenario is a starting
// dashboard, the user's turns and checks on the outcome: the file, the tool
// calls and facts in the reply, never the wording. Run plays a scenario
// against any agent.Provider in a connector's eval world (today azure's, azuretest.World): the scripted fake in
// CI, which tests the harness and the checks, or the real model on demand,
// which measures the agent (see eval_test.go and docs/architecture.md).
package eval

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/connect/azure/azuretest"
	"github.com/neilpeterson/termetry/internal/history"
)

//go:embed scenarios/*.yaml dashboards/*.yaml
var files embed.FS

// Scenario is one eval case.
type Scenario struct {
	Name string `yaml:"name"`
	// About says what the scenario guards against, and where it came from.
	About string `yaml:"about"`
	// Dashboard is the starting file, in dashboards/.
	Dashboard string  `yaml:"dashboard"`
	Turns     []Turn  `yaml:"turns"`
	Checks    []Check `yaml:"checks"`
}

// Turn is one step: a user message, or something the user does outside the
// chat between messages. Exactly one is set.
type Turn struct {
	User string `yaml:"user"`
	// Restore goes back to version n in history, as the history panel does
	// (version 1 is the file as the scenario opened it).
	Restore int `yaml:"restore"`
}

// Check is one named check on the outcome. Every key set must hold.
// Patterns are regular expressions, matched ignoring case, against text
// whose runs of white space are collapsed to one space.
type Check struct {
	Name string `yaml:"name"`
	// Pane picks the pane the pane keys look at: a title, or "new" for the
	// one pane the scenario added.
	Pane string `yaml:"pane"`
	Type string `yaml:"type"`
	// Query is a subset of the pane's query (its only or first query);
	// strings compare ignoring case.
	Query   map[string]any `yaml:"query"`
	Options map[string]any `yaml:"options"`
	KQL     []string       `yaml:"kql"`     // patterns the pane's KQL matches
	KQLNot  []string       `yaml:"kql_not"` // patterns it doesn't
	// OthersUnchanged: every pane other than Pane is as it started (with
	// Pane "new" or unset: every pane that was there).
	OthersUnchanged bool     `yaml:"others_unchanged"`
	Reply           []string `yaml:"reply"`     // patterns the last reply matches
	ReplyNot        []string `yaml:"reply_not"` // patterns it doesn't
	Called          []string `yaml:"called"`    // tools called at least once
	NotCalled       []string `yaml:"not_called"`
}

// Call is one tool call the agent made.
type Call struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
	Err  string          `json:"err,omitempty"`
}

// Outcome is what one run of a scenario did.
type Outcome struct {
	Scenario string        `json:"scenario"`
	Checks   []CheckResult `json:"checks"`
	Calls    []Call        `json:"calls"`
	Replies  []string      `json:"replies"`
	// Err is a run that failed (the provider, a turn timing out); its
	// checks are not run.
	Err string `json:"err,omitempty"`
	// Final is the dashboard file at the end.
	Final string `json:"final"`
}

// CheckResult is one check's verdict; Why says what was found when it fails.
type CheckResult struct {
	Name string `json:"name"`
	Pass bool   `json:"pass"`
	Why  string `json:"why,omitempty"`
}

// Passed reports whether every check passed.
func (o Outcome) Passed() bool {
	if o.Err != "" {
		return false
	}
	for _, c := range o.Checks {
		if !c.Pass {
			return false
		}
	}
	return true
}

// Scenarios loads every scenario, sorted by name.
func Scenarios() ([]Scenario, error) {
	names, err := fs.Glob(files, "scenarios/*.yaml")
	if err != nil {
		return nil, err
	}
	var out []Scenario
	for _, n := range names {
		raw, _ := files.ReadFile(n)
		var s Scenario
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%s: %v", n, err)
		}
		if err := s.check(); err != nil {
			return nil, fmt.Errorf("%s: %v", n, err)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Scenario) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s Scenario) check() error {
	if s.Name == "" || len(s.Turns) == 0 || len(s.Checks) == 0 {
		return errors.New("a scenario needs a name, turns and checks")
	}
	if _, err := files.ReadFile(path.Join("dashboards", s.Dashboard)); err != nil {
		return fmt.Errorf("dashboard: %v", err)
	}
	for i, t := range s.Turns {
		if (t.User == "") == (t.Restore == 0) {
			return fmt.Errorf("turn %d: set exactly one of user and restore", i+1)
		}
	}
	seen := map[string]bool{}
	for _, c := range s.Checks {
		if c.Name == "" || seen[c.Name] {
			return fmt.Errorf("every check needs a unique name (%q)", c.Name)
		}
		seen[c.Name] = true
		paneKeys := c.Type != "" || c.Query != nil || c.Options != nil || c.KQL != nil || c.KQLNot != nil
		if paneKeys && c.Pane == "" {
			return fmt.Errorf("check %s: pane keys need pane", c.Name)
		}
		for _, p := range slices.Concat(c.KQL, c.KQLNot, c.Reply, c.ReplyNot) {
			if _, err := regexp.Compile(p); err != nil {
				return fmt.Errorf("check %s: %v", c.Name, err)
			}
		}
	}
	return nil
}

// TurnTimeout bounds one turn of a real model.
var TurnTimeout = 5 * time.Minute

// Run plays s against p in the eval world, in a temporary folder, and
// checks the outcome.
func Run(ctx context.Context, p agent.Provider, s Scenario) Outcome {
	out := Outcome{Scenario: s.Name}
	dir, err := os.MkdirTemp("", "termetry-eval-")
	if err != nil {
		out.Err = err.Error()
		return out
	}
	defer os.RemoveAll(dir)

	start, _ := files.ReadFile(path.Join("dashboards", s.Dashboard))
	file := filepath.Join(dir, s.Dashboard)
	if err := os.WriteFile(file, start, 0o644); err != nil {
		out.Err = err.Error()
		return out
	}
	hist := &history.Store{Dir: filepath.Join(dir, "history")}
	if _, _, err := hist.SaveBytes(file, start, history.ByStart, "opened"); err != nil {
		out.Err = err.Error()
		return out
	}
	ed := &tools.Editor{Path: file, History: hist, PaneSchema: catalog.PaneSchema()}
	lookups := tools.ResolveParams(tools.Lookups([]connect.Connection{azuretest.World()}, connect.LookupOptions{}), ed.Values)
	ts := record(append(tools.Config(ed), lookups...), &out.Calls)

	sess, err := p.Start(ctx, ts)
	if err != nil {
		out.Err = err.Error()
		return out
	}
	defer sess.Close()

	for i, t := range s.Turns {
		if t.Restore > 0 {
			if err := restore(hist, file, t.Restore); err != nil {
				out.Err = fmt.Sprintf("turn %d: %v", i+1, err)
				return out
			}
			continue
		}
		reply, err := turn(ctx, sess, t.User)
		out.Replies = append(out.Replies, reply)
		if err != nil {
			out.Err = fmt.Sprintf("turn %d: %v", i+1, err)
			return out
		}
	}

	first, _ := config.Parse(start)
	raw, _ := os.ReadFile(file)
	out.Final = string(raw)
	last, err := config.Parse(raw)
	if err != nil {
		out.Err = "the final file doesn't load: " + err.Error()
		return out
	}
	reply := ""
	if len(out.Replies) > 0 {
		reply = out.Replies[len(out.Replies)-1]
	}
	for _, c := range s.Checks {
		out.Checks = append(out.Checks, c.run(first, last, reply, out.Calls))
	}
	return out
}

// record wraps every tool so its calls are kept, in order.
func record(ts []tools.Tool, calls *[]Call) []tools.Tool {
	out := make([]tools.Tool, len(ts))
	for i, t := range ts {
		out[i] = t
		run := t.Run
		out[i].Run = func(ctx context.Context, args json.RawMessage) (any, error) {
			res, err := run(ctx, args)
			c := Call{Tool: t.Name, Args: append(json.RawMessage(nil), args...)}
			if len(c.Args) == 0 {
				c.Args = json.RawMessage("{}")
			}
			if err != nil {
				c.Err = err.Error()
			}
			*calls = append(*calls, c) // tools run one at a time
			return res, err
		}
	}
	return out
}

func restore(h *history.Store, file string, id int) error {
	vs, _, err := h.List(file)
	if err != nil {
		return err
	}
	for _, v := range vs {
		if v.ID == id {
			_, err := h.Restore(file, v)
			return err
		}
	}
	return fmt.Errorf("no version %d", id)
}

// turn sends one message and gathers the reply.
func turn(ctx context.Context, sess agent.Session, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, TurnTimeout)
	defer cancel()
	ch, err := sess.Send(ctx, text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for {
		select {
		case <-ctx.Done():
			sess.Stop()
			return b.String(), fmt.Errorf("no answer in %s", TurnTimeout)
		case e, ok := <-ch:
			if !ok {
				return b.String(), nil
			}
			switch e.Kind {
			case agent.Text:
				b.WriteString(e.Text)
			case agent.Error:
				return b.String(), e.Err
			}
		}
	}
}

// ---------- checks ----------

func (c Check) run(first, last *config.Dashboard, reply string, calls []Call) CheckResult {
	r := CheckResult{Name: c.Name, Pass: true}
	fail := func(f string, a ...any) {
		if r.Pass {
			r.Pass, r.Why = false, fmt.Sprintf(f, a...)
		}
	}
	if c.Pane != "" {
		p, err := pick(first, last, c.Pane)
		if err != nil {
			fail("%v", err)
			return r
		}
		if c.Type != "" && !strings.EqualFold(p.Type, c.Type) {
			fail("type is %s, not %s", p.Type, c.Type)
		}
		var q map[string]any
		if qs := p.AllQueries(); len(qs) > 0 {
			b, _ := json.Marshal(qs[0])
			json.Unmarshal(b, &q)
		}
		if why := subset(c.Query, q); why != "" {
			fail("query: %s", why)
		}
		if why := subset(c.Options, p.Options); why != "" {
			fail("options: %s", why)
		}
		kql, _ := q["kql"].(string)
		for _, pat := range c.KQL {
			if !matches(pat, kql) {
				fail("the KQL doesn't match %q: %s", pat, flat(kql))
			}
		}
		for _, pat := range c.KQLNot {
			if matches(pat, kql) {
				fail("the KQL matches %q: %s", pat, flat(kql))
			}
		}
	}
	if c.OthersUnchanged {
		before := map[string]string{}
		for _, p := range first.Panes {
			before[strings.ToLower(p.Title)] = paneJSON(p)
		}
		for _, p := range last.Panes {
			t := strings.ToLower(p.Title)
			if c.Pane != "" && strings.EqualFold(c.Pane, t) {
				continue
			}
			if was, ok := before[t]; ok && was != paneJSON(p) {
				fail("pane %q changed too", p.Title)
			}
		}
	}
	for _, pat := range c.Reply {
		if !matches(pat, reply) {
			fail("the reply doesn't match %q", pat)
		}
	}
	for _, pat := range c.ReplyNot {
		if matches(pat, reply) {
			fail("the reply matches %q", pat)
		}
	}
	for _, t := range c.Called {
		if !slices.ContainsFunc(calls, func(x Call) bool { return x.Tool == t }) {
			fail("%s was never called", t)
		}
	}
	for _, t := range c.NotCalled {
		if slices.ContainsFunc(calls, func(x Call) bool { return x.Tool == t }) {
			fail("%s was called", t)
		}
	}
	return r
}

// pick finds a check's pane: by title, or the one pane added ("new").
func pick(first, last *config.Dashboard, which string) (config.Pane, error) {
	if which != "new" {
		for _, p := range last.Panes {
			if strings.EqualFold(p.Title, which) {
				return p, nil
			}
		}
		return config.Pane{}, fmt.Errorf("no pane titled %q", which)
	}
	had := map[string]bool{}
	for _, p := range first.Panes {
		had[strings.ToLower(p.Title)] = true
	}
	var added []config.Pane
	for _, p := range last.Panes {
		if !had[strings.ToLower(p.Title)] {
			added = append(added, p)
		}
	}
	if len(added) != 1 {
		return config.Pane{}, fmt.Errorf("%d panes were added, not 1", len(added))
	}
	return added[0], nil
}

// subset says how want isn't contained in got ("" when it is). Strings
// compare ignoring case; maps recurse.
func subset(want, got map[string]any) string {
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			return fmt.Sprintf("%s is missing", k)
		}
		switch w := w.(type) {
		case map[string]any:
			gm, _ := g.(map[string]any)
			if why := subset(w, gm); why != "" {
				return k + "." + why
			}
		case string:
			if gs, ok := g.(string); !ok || !strings.EqualFold(gs, w) {
				return fmt.Sprintf("%s is %v, not %s", k, g, w)
			}
		default:
			if fmt.Sprint(g) != fmt.Sprint(w) {
				return fmt.Sprintf("%s is %v, not %v", k, g, w)
			}
		}
	}
	return ""
}

var space = regexp.MustCompile(`\s+`)

func flat(s string) string { return strings.TrimSpace(space.ReplaceAllString(s, " ")) }

func matches(pattern, text string) bool {
	return regexp.MustCompile("(?i)" + pattern).MatchString(flat(text))
}

func paneJSON(p config.Pane) string {
	b, _ := json.Marshal(p)
	return string(b)
}
