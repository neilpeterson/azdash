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
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Dashboard is one dashboard file.
type Dashboard struct {
	Name  string `yaml:"name" json:"name"`
	Range string `yaml:"range,omitempty" json:"range,omitempty"`
	Theme string `yaml:"theme,omitempty" json:"theme,omitempty"`
	Style string `yaml:"style,omitempty" json:"style,omitempty"`
	// Parameters are the dashboard's parameters, in order (#39).
	Parameters  []Parameter           `yaml:"parameters,omitempty" json:"parameters,omitempty"`
	Connections map[string]Connection `yaml:"connections,omitempty" json:"connections,omitempty"`
	Panes       []Pane                `yaml:"panes" json:"panes"`
}

// DefaultConnection is the connection a query uses when it names none. It
// exists even when the file doesn't declare it.
const DefaultConnection = "azure"

// Connection is a named data source: a connector type and its settings.
type Connection struct {
	Type     string         `yaml:"type" json:"type"`
	Settings map[string]any `yaml:",inline" json:"settings,omitempty"`
}

// Connection returns the connection called name ("" = the default): the
// file's, else one shared in settings.yaml (see SetShared), else the
// implicit azure connection. The file wins on a name clash.
func (d *Dashboard) Connection(name string) (Connection, bool) {
	if name == "" {
		name = DefaultConnection
	}
	if c, ok := d.Connections[name]; ok {
		return c, true
	}
	if c, ok := shared[name]; ok {
		return c, true
	}
	if name == DefaultConnection {
		return Connection{Type: "azure"}, true
	}
	return Connection{}, false
}

// Pane is one pane in a dashboard.
type Pane struct {
	Title  string `yaml:"title" json:"title"`
	Type   string `yaml:"type" json:"type"`
	Width  string `yaml:"width,omitempty" json:"width,omitempty"`
	Height int    `yaml:"height,omitempty" json:"height,omitempty"`
	Style  string `yaml:"style,omitempty" json:"style,omitempty"`
	Theme  string `yaml:"theme,omitempty" json:"theme,omitempty"`
	// Query is a pane's one query; Queries is the list form. A pane has
	// one or the other.
	Query   *Query         `yaml:"query,omitempty" json:"query,omitempty"`
	Queries []Query        `yaml:"queries,omitempty" json:"queries,omitempty"`
	Options map[string]any `yaml:"options,omitempty" json:"options,omitempty"`
	Fields  *Fields        `yaml:"fields,omitempty" json:"fields,omitempty"`

	// OldMetric is the old file format's metric block, read only to be
	// upgraded (see upgrade); never written.
	OldMetric *OldMetric `yaml:"metric,omitempty" json:"-"`
}

// OldMetric is the old `metric:` block.
type OldMetric struct {
	Resource    string `yaml:"resource"`
	Name        string `yaml:"name"`
	Aggregation string `yaml:"aggregation,omitempty"`
	Split       string `yaml:"split,omitempty"`
	Unit        string `yaml:"unit,omitempty"`
}

// AllQueries returns the pane's queries, whichever form they're written in.
func (p Pane) AllQueries() []Query {
	if p.Query != nil {
		return []Query{*p.Query}
	}
	return p.Queries
}

// Fields are a pane's field settings: defaults, and overrides for fields
// whose name matches exactly.
type Fields struct {
	Defaults  FieldConfig     `yaml:"defaults,omitempty" json:"defaults,omitzero"`
	Overrides []FieldOverride `yaml:"overrides,omitempty" json:"overrides,omitempty"`
}

// FieldConfig is how a field reads. Unset keys are empty or nil: a nil
// Decimals is automatic, and Decimals 0 is a real value.
type FieldConfig struct {
	Unit    string `yaml:"unit,omitempty" json:"unit,omitempty"`
	Display string `yaml:"display,omitempty" json:"display,omitempty"`
	Mapping string `yaml:"mapping,omitempty" json:"mapping,omitempty"`
	// Decimals is how many decimals values show (0–6); nil = automatic.
	Decimals *int `yaml:"decimals,omitempty" json:"decimals,omitempty"`
	// Min and Max fix a scale (a meter, a bar, a heatmap's colors); nil =
	// automatic.
	Min *float64 `yaml:"min,omitempty" json:"min,omitempty"`
	Max *float64 `yaml:"max,omitempty" json:"max,omitempty"`
	// Thresholds give values a level: ok, warn or critical.
	Thresholds *Thresholds `yaml:"thresholds,omitempty" json:"thresholds,omitempty"`
}

// Thresholds are the values where a field turns warn and critical. Good is
// "low" (the default: higher is worse) or "high" (lower is worse).
type Thresholds struct {
	Good     string   `yaml:"good,omitempty" json:"good,omitempty"`
	Warn     *float64 `yaml:"warn,omitempty" json:"warn,omitempty"`
	Critical *float64 `yaml:"critical,omitempty" json:"critical,omitempty"`
}

// GoodHigh reports whether lower values are worse (good: high).
func (t Thresholds) GoodHigh() bool { return t.Good == "high" }

// clone deep-copies the pointer keys.
func (c FieldConfig) clone() FieldConfig {
	if c.Decimals != nil {
		d := *c.Decimals
		c.Decimals = &d
	}
	if c.Min != nil {
		v := *c.Min
		c.Min = &v
	}
	if c.Max != nil {
		v := *c.Max
		c.Max = &v
	}
	if c.Thresholds != nil {
		t := *c.Thresholds
		if t.Warn != nil {
			v := *t.Warn
			t.Warn = &v
		}
		if t.Critical != nil {
			v := *t.Critical
			t.Critical = &v
		}
		c.Thresholds = &t
	}
	return c
}

// over is c with o's set keys on top; thresholds are replaced whole.
func (c FieldConfig) over(o FieldConfig) FieldConfig {
	if o.Unit != "" {
		c.Unit = o.Unit
	}
	if o.Display != "" {
		c.Display = o.Display
	}
	if o.Mapping != "" {
		c.Mapping = o.Mapping
	}
	if o.Decimals != nil {
		c.Decimals = o.Decimals
	}
	if o.Min != nil {
		c.Min = o.Min
	}
	if o.Max != nil {
		c.Max = o.Max
	}
	if o.Thresholds != nil {
		c.Thresholds = o.Thresholds
	}
	return c
}

// FieldOverride applies to the field called Match.
type FieldOverride struct {
	Match       string `yaml:"match" json:"match"`
	FieldConfig `yaml:",inline"`
}

// For is the settings for the field called name: the defaults, with each
// matching override's keys on top, one by one, except thresholds, which an
// override replaces whole.
func (f *Fields) For(name string) FieldConfig {
	if f == nil {
		return FieldConfig{}
	}
	c := f.Defaults
	for _, o := range f.Overrides {
		if o.Match == name {
			c = c.over(o.FieldConfig)
		}
	}
	return c.clone()
}

// Allowed values.
var (
	Ranges = []string{"15m", "1h", "4h", "1d", "7d", "30d"}
	Units  = []string{"count", "ms", "seconds", "percent", "ratio", "bytes", "bytes/s", "count/s"}
	Styles = []string{"pixels", "blocks", "hd", "glow", "braille", "sextant"}
	// Widths are a pane's widths as a fraction of a row; no width is 1/2.
	Widths = []string{"1/4", "1/3", "1/2", "2/3", "3/4", "full"}
	// Displays are a field's display settings; auto infers from the data.
	Displays = []string{"auto", "text", "number", "time", "status", "meter"}
	// Mappings are the built-in value mappings.
	Mappings = []string{"http-status"}
	// Goods are thresholds' good directions; low is the default.
	Goods = []string{"low", "high"}
	// Themes is set by the theme package's names at init (see SetThemes) so
	// config doesn't import rendering.
	Themes = []string{"ember", "tide", "dusk", "lagoon", "neon", "steel", "copper", "orchid", "azure"}
)

// MinHeight is the smallest fixed pane height, in rows, for line and table
// panes; validation asks the catalog for each widget's own (Catalog.MinHeight)
// and uses this only without one.
const MinHeight = 16

// MaxDecimals is the most decimals a field may show.
const MaxDecimals = 6

// ---------- the catalog ----------

// Catalog is what validation learns from the widget and connector lists
// (internal/catalog builds it; config can't import them): which pane and
// connection types exist, and what their options, settings and queries may
// hold.
type Catalog interface {
	PaneTypes() []string
	ConnectionTypes() []string
	// CheckPane checks a pane's options and number of queries for its type.
	CheckPane(p Pane) error
	// CheckConnection checks a connection's settings for its type.
	CheckConnection(c Connection) error
	// CheckQuery checks a query for the connection it runs on (its type,
	// and settings a query may lean on, such as a default workspace).
	CheckQuery(c Connection, q Query) error
	// MinHeight is the fewest rows a pane type draws in (0 = unknown).
	MinHeight(paneType string) int
}

var catalog Catalog

// SetCatalog gives validation the widget and connector lists. cmd/azdash
// calls it once at startup; until it's called, types, options and query
// fields aren't checked.
func SetCatalog(c Catalog) { catalog = c }

// ---------- reading and writing ----------

// Parse reads a dashboard from YAML, upgrades the old format and validates
// it. Errors carry line numbers where the YAML parser knows them.
func Parse(data []byte) (*Dashboard, error) {
	var d Dashboard
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	errs := upgrade(&d)
	errs = append(errs, Validate(&d)...)
	if len(errs) > 0 {
		return &d, errors.Join(errs...)
	}
	return &d, nil
}

// upgrade turns the old format into the new one in memory: `metric:`
// becomes a metrics query (its unit a field setting), and a `query:`
// without a kind but with kql becomes a logs query. The file itself is
// only rewritten by the next save.
func upgrade(d *Dashboard) []error {
	var errs []error
	for i := range d.Panes {
		p := &d.Panes[i]
		if m := p.OldMetric; m != nil {
			p.OldMetric = nil
			if p.Query != nil || len(p.Queries) > 0 {
				errs = append(errs, fmt.Errorf("%s: use query, not both metric and query", where(i, *p)))
				continue
			}
			q := Query{Kind: "metrics"}
			q.Set("resource", m.Resource)
			q.Set("metric", m.Name)
			if m.Aggregation != "" {
				q.Set("aggregation", m.Aggregation)
			}
			if m.Split != "" {
				q.Set("split", m.Split)
			}
			p.Query = &q
			if m.Unit != "" {
				if p.Fields == nil {
					p.Fields = &Fields{}
				}
				if p.Fields.Defaults.Unit == "" {
					p.Fields.Defaults.Unit = m.Unit
				}
			}
		}
		if q := p.Query; q != nil && q.Kind == "" && q.Connection == "" {
			if _, ok := q.Get("kql"); ok {
				q.Kind = "logs"
			}
		}
	}
	return errs
}

// IsOld reports whether data is a dashboard in the old file format, which
// Parse upgrades in memory. A file that doesn't parse is not old.
func IsOld(data []byte) bool {
	var d Dashboard
	if err := yaml.Unmarshal(data, &d); err != nil {
		return false
	}
	for _, p := range d.Panes {
		if p.OldMetric != nil {
			return true
		}
		if q := p.Query; q != nil && q.Kind == "" && q.Connection == "" {
			if _, ok := q.Get("kql"); ok {
				return true
			}
		}
	}
	return false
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

// Marshal writes a dashboard as YAML (always the new format).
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
	if d.Parameters != nil {
		c.Parameters = make([]Parameter, len(d.Parameters))
		for i, p := range d.Parameters {
			p.Choices = append([]string(nil), p.Choices...)
			c.Parameters[i] = p
		}
	}
	if d.Connections != nil {
		c.Connections = make(map[string]Connection, len(d.Connections))
		for k, v := range d.Connections {
			if v.Settings != nil {
				v.Settings = deepCopy(v.Settings).(map[string]any)
			}
			c.Connections[k] = v
		}
	}
	c.Panes = make([]Pane, len(d.Panes))
	for i, p := range d.Panes {
		c.Panes[i] = p.Clone()
	}
	return &c
}

// Clone deep-copies a pane.
func (p Pane) Clone() Pane {
	c := p
	if p.Query != nil {
		q := p.Query.Clone()
		c.Query = &q
	}
	if p.Queries != nil {
		c.Queries = make([]Query, len(p.Queries))
		for i, q := range p.Queries {
			c.Queries[i] = q.Clone()
		}
	}
	if p.Options != nil {
		c.Options = deepCopy(p.Options).(map[string]any)
	}
	if p.Fields != nil {
		f := Fields{Defaults: p.Fields.Defaults.clone()}
		if p.Fields.Overrides != nil {
			f.Overrides = make([]FieldOverride, len(p.Fields.Overrides))
			for i, o := range p.Fields.Overrides {
				f.Overrides[i] = FieldOverride{Match: o.Match, FieldConfig: o.FieldConfig.clone()}
			}
		}
		c.Fields = &f
	}
	if p.OldMetric != nil {
		m := *p.OldMetric
		c.OldMetric = &m
	}
	return c
}

func oneOf(v string, set []string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

func where(i int, p Pane) string {
	w := fmt.Sprintf("pane %d", i+1)
	if p.Title != "" {
		w += fmt.Sprintf(" (%s)", p.Title)
	}
	return w
}

// Validate checks values the YAML decoder can't: required keys, allowed
// values, the parameters, and (through the catalog) pane types, options,
// connections and query fields. Errors name the pane by position and
// title. Panes and connections are checked with the parameters' defaults
// substituted (an unknown ${name} is an error).
func Validate(d *Dashboard) []error {
	if errs := checkParameters(d.Parameters); len(errs) > 0 {
		return errs
	}
	r, err := d.Resolve(nil)
	if err != nil {
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			return j.Unwrap()
		}
		return []error{err}
	}
	return validate(r)
}

// validate checks a dashboard whose parameters are substituted.
func validate(d *Dashboard) []error {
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
	errs = append(errs, checkConnections(d.Connections)...)
	if len(d.Panes) == 0 {
		add("panes: add at least one pane")
	}
	for i, p := range d.Panes {
		pe := func(f string, a ...any) { add(where(i, p)+": "+f, a...) }
		if strings.TrimSpace(p.Title) == "" {
			pe("title is required")
		}
		if p.Width != "" && !oneOf(p.Width, Widths) {
			pe("width %q: use one of %s", p.Width, strings.Join(Widths, ", "))
		}
		if p.Style != "" && !oneOf(p.Style, Styles) {
			pe("style %q: use one of %s", p.Style, strings.Join(Styles, ", "))
		}
		if p.Theme != "" && !oneOf(strings.ToLower(p.Theme), Themes) {
			pe("theme %q: use one of %s", p.Theme, strings.Join(Themes, ", "))
		}
		typeOK := true
		switch {
		case p.Type == "":
			typeOK = false
			if catalog != nil {
				pe("type is required: use one of %s", strings.Join(catalog.PaneTypes(), ", "))
			} else {
				pe("type is required")
			}
		case catalog != nil && !oneOf(p.Type, catalog.PaneTypes()):
			typeOK = false
			pe("type %q: use one of %s", p.Type, strings.Join(catalog.PaneTypes(), ", "))
		}
		if p.Height != 0 {
			minH := MinHeight
			if typeOK && catalog != nil && catalog.MinHeight(p.Type) > 0 {
				minH = catalog.MinHeight(p.Type)
			}
			switch {
			case p.Height >= minH:
			case typeOK && p.Type != "":
				pe("height %d: a %s pane needs at least %d rows; use %d or more, or leave it out", p.Height, p.Type, minH, minH)
			default:
				pe("height %d: use at least %d rows, or leave it out", p.Height, minH)
			}
		}
		if p.Query != nil && len(p.Queries) > 0 {
			pe("use query or queries, not both")
		}
		if typeOK && catalog != nil {
			if err := catalog.CheckPane(p); err != nil {
				pe("%v", err)
			}
		}
		for j, q := range p.AllQueries() {
			label := "query"
			if p.Query == nil {
				label = fmt.Sprintf("queries[%d]", j+1)
			}
			qe := func(f string, a ...any) { pe(label+": "+f, a...) }
			c, ok := d.Connection(q.Connection)
			switch {
			case !ok:
				qe("no connection named %q (declare it under connections)", q.Connection)
			case q.Kind == "":
				qe("kind is required")
			case catalog != nil:
				if err := catalog.CheckQuery(c, q); err != nil {
					qe("%v", err)
				}
			}
		}
		if f := p.Fields; f != nil {
			checkField := func(at string, c FieldConfig) {
				if c.Unit != "" && !oneOf(c.Unit, Units) {
					pe("%s.unit %q: use one of %s", at, c.Unit, strings.Join(Units, ", "))
				}
				if c.Display != "" && !oneOf(c.Display, Displays) {
					pe("%s.display %q: use one of %s", at, c.Display, strings.Join(Displays, ", "))
				}
				if c.Mapping != "" && !oneOf(c.Mapping, Mappings) {
					pe("%s.mapping %q: use one of %s", at, c.Mapping, strings.Join(Mappings, ", "))
				}
				if c.Decimals != nil && (*c.Decimals < 0 || *c.Decimals > MaxDecimals) {
					pe("%s.decimals %d: use 0 to %d", at, *c.Decimals, MaxDecimals)
				}
				if c.Min != nil && c.Max != nil && *c.Min >= *c.Max {
					pe("%s: min (%s) must be less than max (%s)", at, num(*c.Min), num(*c.Max))
				}
				if t := c.Thresholds; t != nil {
					at := at + ".thresholds"
					switch {
					case t.Good != "" && !oneOf(t.Good, Goods):
						pe("%s.good %q: use one of %s", at, t.Good, strings.Join(Goods, ", "))
					case t.Warn == nil && t.Critical == nil:
						pe("%s: set warn, critical or both", at)
					case t.Warn != nil && t.Critical != nil && !t.GoodHigh() && *t.Warn >= *t.Critical:
						pe("%s: with good: low, warn (%s) must be less than critical (%s)", at, num(*t.Warn), num(*t.Critical))
					case t.Warn != nil && t.Critical != nil && t.GoodHigh() && *t.Warn <= *t.Critical:
						pe("%s: with good: high, warn (%s) must be greater than critical (%s)", at, num(*t.Warn), num(*t.Critical))
					}
				}
			}
			checkField("fields.defaults", f.Defaults)
			for j, o := range f.Overrides {
				at := fmt.Sprintf("fields.overrides[%d]", j+1)
				if strings.TrimSpace(o.Match) == "" {
					pe("%s.match is required (a field name)", at)
				}
				checkField(at, o.FieldConfig)
				// min and max may come one from defaults, one from the override
				if m := f.Defaults.over(o.FieldConfig); (o.Min == nil) != (o.Max == nil) && m.Min != nil && m.Max != nil && *m.Min >= *m.Max {
					pe("%s: min (%s) must be less than max (%s), with fields.defaults", at, num(*m.Min), num(*m.Max))
				}
			}
		}
	}
	return errs
}

// num formats a number for an error message (5, 0.25, 1e+06).
func num(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// checkConnections checks a connections: map (a dashboard's or
// settings.yaml's), in name order.
func checkConnections(conns map[string]Connection) []error {
	var errs []error
	add := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	names := make([]string, 0, len(conns))
	for n := range conns {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := conns[n]
		ce := func(f string, a ...any) { add("connection %s: "+f, append([]any{n}, a...)...) }
		switch {
		case strings.TrimSpace(n) == "":
			add("connections: a connection needs a name")
		case c.Type == "":
			ce("type is required")
		case catalog != nil && !oneOf(c.Type, catalog.ConnectionTypes()):
			ce("type %q: use one of %s", c.Type, strings.Join(catalog.ConnectionTypes(), ", "))
		case catalog != nil:
			if err := catalog.CheckConnection(c); err != nil {
				ce("%v", err)
			}
		}
	}
	return errs
}

// placeholderRE matches a <placeholder> such as <subscription-id>: a name
// in angle brackets, so KQL comparisons (a < b and c > d) don't count.
var placeholderRE = regexp.MustCompile(`<[A-Za-z][A-Za-z0-9_-]*>`)

// Placeholder returns the first <placeholder> left in a pane's queries or
// in the settings of the connections they use ("" when there is none).
func (d *Dashboard) Placeholder(p Pane) string {
	for _, q := range p.AllQueries() {
		for _, prm := range q.Params {
			if prm.Key == LabelKey {
				continue // a label is never sent anywhere
			}
			if s := firstPlaceholder(prm.Value); s != "" {
				return s
			}
		}
		if c, ok := d.Connection(q.Connection); ok {
			if s := firstPlaceholder(c.Settings); s != "" {
				return s
			}
		}
	}
	return ""
}

func firstPlaceholder(v any) string {
	switch x := v.(type) {
	case string:
		return placeholderRE.FindString(x)
	case []any:
		for _, e := range x {
			if s := firstPlaceholder(e); s != "" {
				return s
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s := firstPlaceholder(x[k]); s != "" {
				return s
			}
		}
	}
	return ""
}

// Placeholders lists the panes that still have <placeholders> (as in the
// sample), so the UI can say what to fill in.
func Placeholders(d *Dashboard) []string {
	if r, err := d.Resolve(nil); err == nil {
		d = r // a parameter's default may be a <placeholder>
	}
	var out []string
	for _, p := range d.Panes {
		if d.Placeholder(p) != "" {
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
