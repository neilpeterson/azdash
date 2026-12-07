// Package config defines the dashboard file format and loads, validates and
// finds dashboard files.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Dashboard is one dashboard file.
type Dashboard struct {
	Name  string `yaml:"name" json:"name"`
	Range string `yaml:"range,omitempty" json:"range,omitempty"`
	Theme string `yaml:"theme,omitempty" json:"theme,omitempty"`
	Style string `yaml:"style,omitempty" json:"style,omitempty"`
	Panes []Pane `yaml:"panes" json:"panes"`
}

// Pane is one pane in a dashboard.
type Pane struct {
	Title  string      `yaml:"title" json:"title"`
	Type   string      `yaml:"type" json:"type"`
	Width  string      `yaml:"width,omitempty" json:"width,omitempty"`
	Height int         `yaml:"height,omitempty" json:"height,omitempty"`
	Style  string      `yaml:"style,omitempty" json:"style,omitempty"`
	Theme  string      `yaml:"theme,omitempty" json:"theme,omitempty"`
	Metric *MetricSpec `yaml:"metric,omitempty" json:"metric,omitempty"`
	Query  *QuerySpec  `yaml:"query,omitempty" json:"query,omitempty"`
}

// MetricSpec is an Azure Monitor platform metric.
type MetricSpec struct {
	Resource    string `yaml:"resource" json:"resource"`
	Name        string `yaml:"name" json:"name"`
	Aggregation string `yaml:"aggregation,omitempty" json:"aggregation,omitempty"`
	Split       string `yaml:"split,omitempty" json:"split,omitempty"`
	Unit        string `yaml:"unit,omitempty" json:"unit,omitempty"`
}

// QuerySpec is a KQL query against one resource's logs.
type QuerySpec struct {
	Resource string `yaml:"resource" json:"resource"`
	KQL      string `yaml:"kql" json:"kql"`
}

// Allowed values.
var (
	Ranges       = []string{"15m", "1h", "4h", "1d", "7d", "30d"}
	Types        = []string{"line", "table"}
	Aggregations = []string{"sum", "avg", "min", "max", "count"}
	Units        = []string{"count", "ms", "seconds", "percent", "bytes", "bytes/s", "count/s"}
	Styles       = []string{"pixels", "blocks", "hd", "glow", "braille", "sextant"}
	// Themes is set by the theme package's names at init (see SetThemes) so
	// config doesn't import rendering.
	Themes = []string{"ember", "tide", "dusk", "lagoon", "neon", "steel", "copper", "orchid", "azure"}
)

// MinHeight is the smallest fixed pane height, in rows.
const MinHeight = 16

// AzureAggregation maps a file aggregation to Azure Monitor's name.
func AzureAggregation(a string) string {
	switch a {
	case "avg":
		return "Average"
	case "min":
		return "Minimum"
	case "max":
		return "Maximum"
	case "count":
		return "Count"
	}
	return "Total"
}

// Agg returns the pane's aggregation, defaulting to sum.
func (m *MetricSpec) Agg() string {
	if m == nil || m.Aggregation == "" {
		return "sum"
	}
	return m.Aggregation
}

// Resource returns the resource a pane reads from.
func (p Pane) Resource() string {
	switch {
	case p.Metric != nil:
		return p.Metric.Resource
	case p.Query != nil:
		return p.Query.Resource
	}
	return ""
}

// Parse reads a dashboard from YAML and validates it. Errors carry line
// numbers where the YAML parser knows them.
func Parse(data []byte) (*Dashboard, error) {
	var d Dashboard
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if errs := Validate(&d); len(errs) > 0 {
		return &d, errors.Join(errs...)
	}
	return &d, nil
}

// Load reads and validates a dashboard file.
func Load(path string) (*Dashboard, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d, err := Parse(data)
	if err != nil {
		return d, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return d, nil
}

// Marshal writes a dashboard as YAML.
func Marshal(d *Dashboard) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Clone deep-copies a dashboard.
func (d *Dashboard) Clone() *Dashboard {
	c := *d
	c.Panes = make([]Pane, len(d.Panes))
	for i, p := range d.Panes {
		c.Panes[i] = p
		if p.Metric != nil {
			m := *p.Metric
			c.Panes[i].Metric = &m
		}
		if p.Query != nil {
			q := *p.Query
			c.Panes[i].Query = &q
		}
	}
	return &c
}

func oneOf(v string, set []string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

var resourceRE = regexp.MustCompile(`(?i)^/subscriptions/[^/]+/resourceGroups/[^/]+/providers/[^/]+/[^/]+/[^/]+(/[^/]+/[^/]+)*$`)

// ValidResource reports whether id looks like an Azure resource ID.
func ValidResource(id string) bool { return resourceRE.MatchString(id) }

// Validate checks values the YAML decoder can't: required keys, allowed
// values and per-type rules. Errors name the pane by position and title.
func Validate(d *Dashboard) []error {
	var errs []error
	add := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	if strings.TrimSpace(d.Name) == "" {
		add("name is required")
	}
	if d.Range != "" && !oneOf(d.Range, Ranges) {
		add("range %q: use one of %s", d.Range, strings.Join(Ranges, ", "))
	}
	if d.Theme != "" && !oneOf(strings.ToLower(d.Theme), Themes) {
		add("theme %q: use one of %s", d.Theme, strings.Join(Themes, ", "))
	}
	if d.Style != "" && !oneOf(d.Style, Styles) {
		add("style %q: use one of %s", d.Style, strings.Join(Styles, ", "))
	}
	if len(d.Panes) == 0 {
		add("panes: add at least one pane")
	}
	for i, p := range d.Panes {
		where := fmt.Sprintf("pane %d", i+1)
		if p.Title != "" {
			where += fmt.Sprintf(" (%s)", p.Title)
		}
		pe := func(f string, a ...any) { add(where+": "+f, a...) }
		if strings.TrimSpace(p.Title) == "" {
			pe("title is required")
		}
		if p.Width != "" && p.Width != "full" {
			pe("width %q: leave it out or use full", p.Width)
		}
		if p.Height != 0 && p.Height < MinHeight {
			pe("height %d: use at least %d rows, or leave it out", p.Height, MinHeight)
		}
		if p.Style != "" && !oneOf(p.Style, Styles) {
			pe("style %q: use one of %s", p.Style, strings.Join(Styles, ", "))
		}
		if p.Theme != "" && !oneOf(strings.ToLower(p.Theme), Themes) {
			pe("theme %q: use one of %s", p.Theme, strings.Join(Themes, ", "))
		}
		switch p.Type {
		case "line":
			if p.Query != nil {
				pe("a line pane takes metric, not query")
			}
			m := p.Metric
			if m == nil {
				pe("metric is required for a line pane")
				continue
			}
			if !ValidResource(m.Resource) {
				pe("metric.resource %q is not an Azure resource ID", m.Resource)
			}
			if strings.TrimSpace(m.Name) == "" {
				pe("metric.name is required")
			}
			if m.Aggregation != "" && !oneOf(m.Aggregation, Aggregations) {
				pe("metric.aggregation %q: use one of %s", m.Aggregation, strings.Join(Aggregations, ", "))
			}
			if m.Unit != "" && !oneOf(m.Unit, Units) {
				pe("metric.unit %q: use one of %s", m.Unit, strings.Join(Units, ", "))
			}
		case "table":
			if p.Metric != nil {
				pe("a table pane takes query, not metric")
			}
			q := p.Query
			if q == nil {
				pe("query is required for a table pane")
				continue
			}
			if !ValidResource(q.Resource) {
				pe("query.resource %q is not an Azure resource ID", q.Resource)
			}
			if strings.TrimSpace(q.KQL) == "" {
				pe("query.kql is required")
			}
		case "":
			pe("type is required: use one of %s", strings.Join(Types, ", "))
		default:
			pe("type %q: use one of %s", p.Type, strings.Join(Types, ", "))
		}
	}
	return errs
}

var placeholderRE = regexp.MustCompile(`<[^<>]+>`)

// Placeholders lists the panes whose resource IDs still contain
// <placeholders> (as in the sample), so the UI can say what to fill in.
func Placeholders(d *Dashboard) []string {
	var out []string
	for _, p := range d.Panes {
		if placeholderRE.MatchString(p.Resource()) {
			out = append(out, p.Title)
		}
	}
	return out
}

// ---------- where files live ----------

// ConfigDir is azdash's folder in the user config directory
// (~/.config/azdash, or %APPDATA%\azdash on Windows).
func ConfigDir() string {
	if runtime.GOOS == "windows" {
		if d, err := os.UserConfigDir(); err == nil {
			return filepath.Join(d, "azdash")
		}
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "azdash")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "azdash")
}

// DashboardDir is where personal dashboards live.
func DashboardDir() string { return filepath.Join(ConfigDir(), "dashboards") }

// Find resolves a dashboard name or path: a path to a file, else
// <name>.yaml in the current folder, else in the dashboards folder.
func Find(name string) (string, error) {
	if name == "" {
		return "", errors.New("name a dashboard (azdash list shows what's available)")
	}
	if fi, err := os.Stat(name); err == nil && !fi.IsDir() {
		return filepath.Abs(name)
	}
	base := name
	if !strings.HasSuffix(base, ".yaml") && !strings.HasSuffix(base, ".yml") {
		base += ".yaml"
	}
	for _, dir := range []string{".", DashboardDir()} {
		p := filepath.Join(dir, base)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return filepath.Abs(p)
		}
	}
	return "", fmt.Errorf("no dashboard %q in the current folder or %s", name, DashboardDir())
}

// Entry is a dashboard file found by List.
type Entry struct{ Name, Path string }

// List finds dashboards in the current folder and the dashboards folder.
// Files in the current folder must look like dashboards (have panes).
func List() []Entry {
	var out []Entry
	seen := map[string]bool{}
	for _, dir := range []string{".", DashboardDir()} {
		matches, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
		more, _ := filepath.Glob(filepath.Join(dir, "*.yml"))
		for _, p := range append(matches, more...) {
			abs, _ := filepath.Abs(p)
			if seen[abs] {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil || !bytes.Contains(data, []byte("panes:")) {
				continue
			}
			seen[abs] = true
			name := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(p), ".yaml"), ".yml")
			out = append(out, Entry{name, abs})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// StateDir holds azdash's own state: dashboard history and the audit log
// (~/.local/state/azdash, or %LOCALAPPDATA%\azdash\state on Windows).
func StateDir() string {
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "azdash", "state")
		}
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "azdash")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "azdash")
}

// CacheDir holds cached data, never tokens (~/.cache/azdash on Linux,
// ~/Library/Caches/azdash on macOS, %LOCALAPPDATA%\azdash on Windows).
func CacheDir() string {
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "azdash", "cache")
		}
	}
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "azdash")
	}
	d, err := os.UserCacheDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		d = filepath.Join(home, ".cache")
	}
	return filepath.Join(d, "azdash")
}

// HasPlaceholder reports whether a resource ID still has <placeholders>.
func HasPlaceholder(id string) bool { return placeholderRE.MatchString(id) }
