// Package tools holds the agent's typed tools. Config tools change only the
// dashboard file being edited: every change is validated against the schema,
// saved as a version in history, and returns its diff. No tool runs commands,
// reaches URLs or writes to Azure (spec component 16, items 1, 4 and 5).
// Lookup tools (find_resources, list_metrics…) come from the data
// connections that offer them, through Lookups.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/history"
)

// Tool is one typed tool: a name, a JSON Schema for its input, and Run.
type Tool struct {
	Name        string
	Description string
	Schema      json.RawMessage
	Run         func(ctx context.Context, args json.RawMessage) (any, error)
}

// Change is what a config tool did.
type Change struct {
	Summary string   `json:"summary"`
	Diff    []string `json:"diff"`
}

// Editor applies config changes to one dashboard file.
type Editor struct {
	Path    string
	History *history.Store
	// PaneSchema is one pane's JSON Schema (catalog.PaneSchema), so the
	// tools take exactly the file format.
	PaneSchema json.RawMessage
	// OnChange is called after a change is saved (the app applies it and
	// flashes the pane).
	OnChange func(d *config.Dashboard, c Change)
	// Selection is the session's live parameter selection (the app's p
	// fly-out and -param), read only: the agent never changes it. nil =
	// every parameter at its default (as over MCP).
	Selection func() map[string]string

	mu sync.Mutex
}

// Current resolves the file's parameters with the live selection: each
// parameter and its current value. A selection the file no longer allows
// falls back to the default.
func (e *Editor) Current() ([]config.Resolved, error) {
	d, err := e.load()
	if err != nil {
		return nil, err
	}
	return current(d, e.Selection), nil
}

func current(d *config.Dashboard, sel func() map[string]string) []config.Resolved {
	keep := map[string]string{}
	if sel != nil {
		live := sel()
		for _, p := range d.Parameters {
			v, ok := live[p.Name]
			if !ok {
				continue
			}
			try := map[string]string{p.Name: v}
			for k, x := range keep {
				try[k] = x
			}
			if _, err := d.ResolveParams(try); err == nil {
				keep = try
			}
		}
	}
	rs, _ := d.ResolveParams(keep)
	return rs
}

// Values are the parameters' current values, by name (for lookups that
// resolve ${…}).
func (e *Editor) Values() (map[string]string, error) {
	rs, err := e.Current()
	if err != nil {
		return nil, err
	}
	return config.Values(rs), nil
}

// load reads the dashboard through the history store, so a store that
// keeps everything in memory (demo mode) edits its in-memory copy.
func (e *Editor) load() (*config.Dashboard, error) {
	var d *config.Dashboard
	var err error
	if e.History != nil {
		var raw []byte
		if raw, err = e.History.ReadFile(e.Path); err == nil {
			if d, err = config.Parse(raw); err != nil {
				err = fmt.Errorf("%s: %w", filepath.Base(e.Path), err)
			}
		}
	} else {
		d, err = config.Load(e.Path)
	}
	if err != nil {
		return nil, fmt.Errorf("the dashboard file doesn't load (fix it by hand first): %v", err)
	}
	return d, nil
}

// change loads the file, applies fn to a copy, validates and saves it.
func (e *Editor) change(fn func(d *config.Dashboard) error) (Change, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	old, err := e.load()
	if err != nil {
		return Change{}, err
	}
	d := old.Clone()
	if err := fn(d); err != nil {
		return Change{}, err
	}
	if errs := config.Validate(d); len(errs) > 0 {
		return Change{}, fmt.Errorf("not applied, the result is invalid: %w", errors.Join(errs...))
	}
	if err := config.UniqueTitles(d); err != nil {
		return Change{}, err
	}
	c := Change{Summary: history.Summarize(old, d), Diff: history.Diff(old, d)}
	if len(c.Diff) == 0 {
		return Change{Summary: "no change"}, nil
	}
	if _, err := e.History.Save(e.Path, d, history.ByAgent, c.Summary); err != nil {
		return Change{}, err
	}
	if e.OnChange != nil {
		e.OnChange(d, c)
	}
	return c, nil
}

func find(d *config.Dashboard, title string) (int, error) {
	for i, p := range d.Panes {
		if strings.EqualFold(p.Title, title) {
			return i, nil
		}
	}
	var ts []string
	for _, p := range d.Panes {
		ts = append(ts, p.Title)
	}
	return -1, fmt.Errorf("no pane titled %q (panes: %s)", title, strings.Join(ts, ", "))
}

// decode reads args strictly: unknown fields are errors.
func decode(args json.RawMessage, v any) error {
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad arguments: %v", err)
	}
	return nil
}

// ---------- schemas ----------

func (e *Editor) paneSchema() string {
	if len(e.PaneSchema) == 0 {
		return `{"type":"object"}`
	}
	return string(e.PaneSchema)
}

// rangeEnum is the JSON list of range labels, kept in step with the file format.
func rangeEnum() string {
	b, _ := json.Marshal(config.Ranges)
	return string(b)
}

// themeEnum is the JSON list of theme names.
func themeEnum() string {
	b, _ := json.Marshal(config.Themes)
	return string(b)
}

func schema(props string, required ...string) json.RawMessage {
	req, _ := json.Marshal(required)
	if required == nil {
		req = []byte("[]")
	}
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + props + `},"required":` + string(req) + `}`)
}

// ---------- the config tools ----------

// Config returns the config tools for e.
func Config(e *Editor) []Tool {
	return append([]Tool{
		{
			Name:        "get_dashboard",
			Description: "Read the dashboard file: its name, range, theme, style, parameters and panes (YAML), plus each parameter's current value in this session.",
			Schema:      schema(``),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct{}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				d, err := e.load()
				if err != nil {
					return nil, err
				}
				y, _ := config.Marshal(d)
				out := map[string]any{"yaml": string(y)}
				if len(d.Parameters) > 0 {
					var ps []map[string]any
					for _, r := range current(d, e.Selection) {
						ps = append(ps, map[string]any{"name": r.Name, "type": r.Type, "value": r.Value, "default": r.Default})
					}
					out["parameters"] = ps
				}
				return out, nil
			},
		},
		{
			Name:        "add_pane",
			Description: "Add a pane: title, type, and its data as query {connection?, kind, …the connector's keys} (or queries: a list); options and fields are optional. position is 1-based (default: last).",
			Schema:      schema(`"pane":`+e.paneSchema()+`,"position":{"type":"integer","minimum":1}`, "pane"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Pane     json.RawMessage `json:"pane"`
					Position int             `json:"position"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				var p config.Pane
				if err := decode(in.Pane, &p); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					pos := len(d.Panes)
					if in.Position > 0 {
						pos = min(in.Position-1, len(d.Panes))
					}
					d.Panes = append(d.Panes[:pos], append([]config.Pane{p}, d.Panes[pos:]...)...)
					return nil
				})
			},
		},
		{
			Name:        "update_pane",
			Description: "Change a pane, found by title. changes holds only the keys to change (same shape as a pane). A query's keys merge, except that setting its kind replaces the query whole; lists (queries, fields.overrides) are replaced whole. Set a key to null to remove it.",
			Schema:      schema(`"title":{"type":"string"},"changes":{"type":"object"}`, "title", "changes"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Title   string          `json:"title"`
					Changes json.RawMessage `json:"changes"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					i, err := find(d, in.Title)
					if err != nil {
						return err
					}
					p, err := merge(d.Panes[i], in.Changes)
					if err != nil {
						return err
					}
					d.Panes[i] = p
					return nil
				})
			},
		},
		{
			Name:        "remove_pane",
			Description: "Remove a pane, found by title.",
			Schema:      schema(`"title":{"type":"string"}`, "title"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Title string `json:"title"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					i, err := find(d, in.Title)
					if err != nil {
						return err
					}
					d.Panes = append(d.Panes[:i], d.Panes[i+1:]...)
					return nil
				})
			},
		},
		{
			Name:        "move_pane",
			Description: "Move a pane, found by title, to a 1-based position.",
			Schema:      schema(`"title":{"type":"string"},"position":{"type":"integer","minimum":1}`, "title", "position"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Title    string `json:"title"`
					Position int    `json:"position"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					i, err := find(d, in.Title)
					if err != nil {
						return err
					}
					if in.Position < 1 {
						return errors.New("position starts at 1")
					}
					p := d.Panes[i]
					rest := append(append([]config.Pane{}, d.Panes[:i]...), d.Panes[i+1:]...)
					to := min(in.Position-1, len(rest))
					d.Panes = append(rest[:to], append([]config.Pane{p}, rest[to:]...)...)
					return nil
				})
			},
		},
		{
			Name:        "set_range",
			Description: "Set the dashboard's default time range.",
			Schema:      schema(`"range":{"enum":`+rangeEnum()+`}`, "range"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Range string `json:"range"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error { d.Range = in.Range; return nil })
			},
		},
		{
			Name:        "set_theme",
			Description: "Set the dashboard's theme, or one pane's (by title) when pane is given.",
			Schema:      schema(`"theme":{"enum":`+themeEnum()+`},"pane":{"type":"string"}`, "theme"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Theme string `json:"theme"`
					Pane  string `json:"pane"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					if in.Pane == "" {
						d.Theme = in.Theme
						return nil
					}
					i, err := find(d, in.Pane)
					if err != nil {
						return err
					}
					d.Panes[i].Theme = in.Theme
					return nil
				})
			},
		},
	}, paramTools(e)...)
}

// paramSchema is one parameter's JSON Schema.
func paramSchema() string {
	types, _ := json.Marshal(config.ParamTypes)
	return `{"type":"object","additionalProperties":false,"required":["name","type"],"properties":{` +
		`"name":{"type":"string","pattern":"^[A-Za-z_][A-Za-z0-9_]*$"},"type":{"enum":` + string(types) + `},"label":{"type":"string"},` +
		`"choices":{"type":"array","items":{"type":"string"}},"default":{"type":"string"},"subscription":{"type":"string"},"connection":{"type":"string"}}}`
}

// findParam is parameter name's index in d.
func findParam(d *config.Dashboard, name string) (int, error) {
	var ns []string
	for i, p := range d.Parameters {
		if p.Name == name {
			return i, nil
		}
		ns = append(ns, p.Name)
	}
	if len(ns) == 0 {
		return -1, fmt.Errorf("no parameter named %q (the dashboard has none)", name)
	}
	return -1, fmt.Errorf("no parameter named %q (parameters: %s)", name, strings.Join(ns, ", "))
}

// paramTools edit the file's parameters. They never change the session's
// live selection: that is the user's, through p.
func paramTools(e *Editor) []Tool {
	return []Tool{
		{
			Name: "add_parameter",
			Description: "Add a dashboard parameter: name, type (choice, text, subscription or resource-group), label, choices (choice), default (required for text, subscription and resource-group; a choice's is its first choice), subscription (resource-group: an ID or ${sub}) and connection (subscription, resource-group; default azure). " +
				"Use it in queries, connection settings and titles as ${name}; $${ is a literal ${. A parameter may use only earlier ones. Values are 1-90 letters, digits, . _ ( ) or -. position is 1-based (default: last).",
			Schema: schema(`"parameter":`+paramSchema()+`,"position":{"type":"integer","minimum":1}`, "parameter"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Parameter json.RawMessage `json:"parameter"`
					Position  int             `json:"position"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				var p config.Parameter
				if err := decode(in.Parameter, &p); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					if _, err := findParam(d, p.Name); err == nil {
						return fmt.Errorf("a parameter named %q already exists; use update_parameter", p.Name)
					}
					pos := len(d.Parameters)
					if in.Position > 0 {
						pos = min(in.Position-1, len(d.Parameters))
					}
					d.Parameters = append(d.Parameters[:pos], append([]config.Parameter{p}, d.Parameters[pos:]...)...)
					return nil
				})
			},
		},
		{
			Name:        "update_parameter",
			Description: "Change a parameter, found by name. changes holds only the keys to change (same shape as a parameter; choices is replaced whole; null removes a key). Renaming one doesn't rewrite the ${…} that use it. This changes the file, not the value the user has selected.",
			Schema:      schema(`"name":{"type":"string"},"changes":{"type":"object"}`, "name", "changes"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Name    string          `json:"name"`
					Changes json.RawMessage `json:"changes"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					i, err := findParam(d, in.Name)
					if err != nil {
						return err
					}
					var b map[string]any
					if err := json.Unmarshal(in.Changes, &b); err != nil {
						return fmt.Errorf("bad changes: %v", err)
					}
					base, _ := json.Marshal(d.Parameters[i])
					var a map[string]any
					json.Unmarshal(base, &a)
					out, _ := json.Marshal(mergeMap(a, b))
					var p config.Parameter
					if err := decode(out, &p); err != nil {
						return err
					}
					d.Parameters[i] = p
					return nil
				})
			},
		},
		{
			Name:        "remove_parameter",
			Description: "Remove a parameter, found by name. It fails while a query, connection, title or another parameter still uses ${name}.",
			Schema:      schema(`"name":{"type":"string"}`, "name"),
			Run: func(ctx context.Context, args json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return e.change(func(d *config.Dashboard) error {
					i, err := findParam(d, in.Name)
					if err != nil {
						return err
					}
					if d.Uses(in.Name) {
						return fmt.Errorf("${%s} is still used; change what uses it first", in.Name)
					}
					d.Parameters = append(d.Parameters[:i], d.Parameters[i+1:]...)
					return nil
				})
			},
		},
	}
}

// merge applies a JSON merge patch to a pane and decodes it strictly. A
// query merges key by key in place (keeping the file's order) unless the
// change sets its kind, which replaces it whole; lists such as queries and
// fields.overrides are replaced whole. null removes a key.
func merge(p config.Pane, patch json.RawMessage) (config.Pane, error) {
	var b map[string]any
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(patch, &b); err != nil {
		return p, fmt.Errorf("bad changes: %v", err)
	}
	json.Unmarshal(patch, &raw)
	base, _ := json.Marshal(p)
	var a map[string]any
	json.Unmarshal(base, &a)
	// queries keep their key order: they're merged apart from the map
	delete(a, "query")
	delete(a, "queries")
	delete(b, "query")
	delete(b, "queries")
	out, _ := json.Marshal(mergeMap(a, b))
	var np config.Pane
	if err := decode(out, &np); err != nil {
		return p, err
	}
	np.Query, np.Queries = p.Query, p.Queries
	if r, ok := raw["query"]; ok {
		q, err := mergeQuery(p.Query, r)
		if err != nil {
			return p, err
		}
		np.Query = q
	}
	if r, ok := raw["queries"]; ok {
		np.Queries = nil
		if string(bytes.TrimSpace(r)) != "null" {
			if err := json.Unmarshal(r, &np.Queries); err != nil {
				return p, fmt.Errorf("bad changes: queries: %v", err)
			}
		}
	}
	return np, nil
}

// mergeQuery applies changes to a query (nil = none yet).
func mergeQuery(old *config.Query, patch json.RawMessage) (*config.Query, error) {
	if string(bytes.TrimSpace(patch)) == "null" {
		return nil, nil
	}
	type kv struct {
		k string
		v any
	}
	var kvs []kv
	dec := json.NewDecoder(bytes.NewReader(patch))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("bad changes: query is an object of keys (kind, resource, …)")
	}
	replace := old == nil
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("bad changes: query: %v", err)
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("bad changes: query: %v", err)
		}
		k, _ := t.(string)
		if k == "kind" && v != nil {
			replace = true
		}
		kvs = append(kvs, kv{k, v})
	}
	q := config.Query{}
	if !replace {
		q = old.Clone()
	}
	for _, e := range kvs {
		switch {
		case e.k == "connection" || e.k == "kind":
			s, ok := e.v.(string)
			if e.v != nil && !ok {
				return nil, fmt.Errorf("bad changes: query %s must be text", e.k)
			}
			if e.k == "connection" {
				q.Connection = s
			} else {
				q.Kind = s
			}
		case e.v == nil:
			q.Delete(e.k)
		default:
			q.Set(e.k, e.v)
		}
	}
	return &q, nil
}

func mergeMap(a, b map[string]any) map[string]any {
	if a == nil {
		a = map[string]any{}
	}
	for k, v := range b {
		if v == nil {
			delete(a, k)
			continue
		}
		if bm, ok := v.(map[string]any); ok {
			am, _ := a[k].(map[string]any)
			a[k] = mergeMap(am, bm)
			continue
		}
		a[k] = v
	}
	return a
}
