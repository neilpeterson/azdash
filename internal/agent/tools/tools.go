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
	// OnChange is called after a change is saved (the app applies it and
	// flashes the pane).
	OnChange func(d *config.Dashboard, c Change)

	mu sync.Mutex
}

func (e *Editor) load() (*config.Dashboard, error) {
	d, err := config.Load(e.Path)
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
	if err := uniqueTitles(d); err != nil {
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

func uniqueTitles(d *config.Dashboard) error {
	seen := map[string]bool{}
	for _, p := range d.Panes {
		k := strings.ToLower(p.Title)
		if seen[k] {
			return fmt.Errorf("two panes are titled %q; titles must be unique", p.Title)
		}
		seen[k] = true
	}
	return nil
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

const paneSchema = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "title": {"type": "string"},
    "type": {"enum": ["line", "table"]},
    "width": {"enum": ["", "full"]},
    "height": {"type": "integer", "minimum": 0},
    "style": {"enum": ["", "pixels", "blocks", "hd", "glow", "braille", "sextant"]},
    "theme": {"enum": ["", "ember", "tide", "dusk", "lagoon", "neon", "steel", "copper", "orchid", "azure"]},
    "metric": {
      "type": "object", "additionalProperties": false,
      "properties": {
        "resource": {"type": "string", "description": "Azure resource ID"},
        "name": {"type": "string"},
        "aggregation": {"enum": ["sum", "avg", "min", "max", "count"]},
        "split": {"type": "string"},
        "unit": {"enum": ["", "count", "ms", "seconds", "percent", "bytes", "bytes/s", "count/s"]}
      }
    },
    "query": {
      "type": "object", "additionalProperties": false,
      "properties": {"resource": {"type": "string"}, "kql": {"type": "string"}}
    }
  }
}`

// rangeEnum is the JSON list of range labels, kept in step with the file format.
func rangeEnum() string {
	b, _ := json.Marshal(config.Ranges)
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
	return []Tool{
		{
			Name:        "get_dashboard",
			Description: "Read the dashboard file: its name, range, theme, style and panes (YAML).",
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
				return map[string]any{"yaml": string(y)}, nil
			},
		},
		{
			Name:        "add_pane",
			Description: "Add a pane. A line pane needs metric {resource, name, aggregation, split?, unit?}; a table pane needs query {resource, kql}. position is 1-based (default: last).",
			Schema:      schema(`"pane":`+paneSchema+`,"position":{"type":"integer","minimum":1}`, "pane"),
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
			Description: "Change a pane, found by title. changes holds only the fields to change (same shape as a pane; nested metric/query fields merge). Set a field to null to remove it.",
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
			Schema:      schema(`"theme":{"enum":["ember","tide","dusk","lagoon","neon","steel","copper","orchid","azure"]},"pane":{"type":"string"}`, "theme"),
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
	}
}

// merge applies a JSON merge patch to a pane and decodes it strictly.
func merge(p config.Pane, patch json.RawMessage) (config.Pane, error) {
	base, _ := json.Marshal(p)
	var a, b map[string]any
	json.Unmarshal(base, &a)
	if err := json.Unmarshal(patch, &b); err != nil {
		return p, fmt.Errorf("bad changes: %v", err)
	}
	out, _ := json.Marshal(mergeMap(a, b))
	var np config.Pane
	if err := decode(out, &np); err != nil {
		return p, err
	}
	return np, nil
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
