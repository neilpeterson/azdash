# azdash architecture

How the product is split into packages, the interfaces between them, and the rules that let several agents build in parallel without colliding. [spec.md](spec.md) says *what* azdash does; this says *where* each piece lives. Work is tracked as GitHub issues; [workflow.md](workflow.md) says how they're run in parallel along these boundaries.

Status: **draft**, written before the rebuild. Change it when a boundary turns out wrong, in the same change that moves the code.

## Principles

- **One module** at the repo root: `github.com/neilpeterson/azdash`, Go 1.27.
- **Dependencies point one way** (see the diagram). Rendering knows nothing about Azure; data knows nothing about drawing; only `app` sees everything.
- **Every Azure request goes through the read-only guard.** No package builds its own HTTP client or Azure client outside `internal/azure`.
- **The UI never blocks.** Fetches, rasterizing and agent turns run in goroutines and come back to Bubble Tea as messages. `View` only draws from state.
- **The core knows nothing about Azure** (#44). Frames, connections, widgets, data, rendering, layout, the app, config, history, themes and the agent framework never import `internal/azure`; only the Azure connector (`internal/connect/azure`) and `cmd/azdash` wiring do. A test checks the import graph. This keeps a general, non-Azure product possible later.
- **Each task owns folders.** Two tasks never edit the same file; shared types live in packages owned by the foundation task and change only through a small, reviewed edit.

## Packages

```
cmd/azdash/                 CLI: open, list, validate, new, edit; flags; the list of connectors
internal/config/            dashboard schema (Go types), YAML load, lookup paths, validation
internal/config/watch.go    hot reload (file watching)
internal/history/           saved versions of a dashboard: undo, redo, history list
internal/guard/             read-only request policy, audit log
internal/azure/             credential and guarded Azure clients (metrics, logs, Resource Graph, metric definitions)
internal/frame/             Frame, Field, FieldConfig, Meta: the one data shape; the disk cache encoding
internal/connect/           Connector, Connection, Query, Source, Validator/Discoverer, a fake for tests
internal/connect/azure/     the azure connector: metrics and resource logs queries, the agent's Azure lookups
internal/data/              windows and grains, fetch scheduling, backoff, memory + disk cache (of frames)
internal/render/            canvas, colors, gradients, box, text, meter, number and time formatting
internal/render/chart/      line chart styles: braille, glow, blocks, hd, sextant; curves, axes, tags, hover overlay
internal/render/pixels/     Kitty graphics: detection, cell size, rasterizer, image compositor
internal/theme/             named themes, disco generator
internal/panes/             the Pane interface and shared helpers
internal/panes/line/        the line chart pane (reads time-series frames)
internal/panes/table/       the table pane (reads a frame as rows)
internal/app/               Bubble Tea model: layout, header, keys, selection, full screen, scroll, zoom, help, disco, style cycling
internal/app/chat/          the agent chat panel (UI only)
internal/agent/             provider interface, events, the agent loop glue
internal/agent/tools/       the typed tools: config tools, and connections' lookups as tools
internal/agent/mcp/         the tools served over MCP on stdio
internal/agent/copilot/     the Copilot provider (Microsoft Copilot SDK v2, github.com/microsoft/copilot-sdk/go/v2)
internal/agent/fake/        a scripted provider for tests
schema/dashboard.schema.json
testdata/                   shared fixtures (dashboards, recorded Azure responses, golden frames)
```

```
cmd/azdash ─► app ─► panes/* ─► render/*, data
              │         │          ▲
              │         └► theme ──┘
              ├► config, history
              ├► app/chat ─► agent ─► agent/tools ─► config, history, (azure: discovery)
              └► data ─► azure ─► guard
```

## Interfaces

These are the contracts tasks build against. The foundation task (T0) writes them as Go code with stub implementations; later tasks fill them in. Names below are a sketch; T0 settles the exact signatures.

### Config (`internal/config`)

```go
type Dashboard struct {
    Name  string
    Range string // "15m" | "1h" | "4h" | "1d" | "7d" | "30d"
    Theme string
    Style string
    Panes []Pane
}

type Pane struct {
    Title  string
    Type   string // "line" | "table"
    Width  string // "" | "full"
    Height int    // 0 = share the screen; else rows (≥ 16)
    Style  string // overrides the dashboard
    Theme  string // overrides the dashboard
    Metric *MetricSpec
    Query  *QuerySpec
}

type MetricSpec struct{ Resource, Name, Aggregation, Split, Unit string } // Aggregation: sum|avg|min|max|count
type QuerySpec  struct{ Resource, KQL string }

func Find(name string) (path string, err error)       // ./<name>.yaml, then the config folder
func Load(path string) (*Dashboard, error)            // parse + validate
func Validate(d *Dashboard) []error                    // schema and semantic checks
```

The JSON Schema in `schema/` is generated from (or checked against) these types in a test, so they can't drift.

### Data (`internal/data`)

```go
type Window struct {
    Start, End time.Time
    Grain      time.Duration // charts; tables ignore it
    Key        string        // cache key: preset label or zoom id
    Live       bool          // preset ranges refresh; zooms don't
}

type Source interface {
    ID() string                                  // stable, for the cache
    Fetch(ctx context.Context, w Window) ([]frame.Frame, error)
}

type Delayer interface{ Delay() time.Duration } // a throttled source's error: back off this long

func PresetWindow(label string, now time.Time) Window  // fixed Azure-style grains
func ZoomWindow(start, end time.Time) Window           // finest grain with ≤ 240 points
```

`data` turns a `Source` and a `Window` into a `tea.Cmd`, serves the disk cache first (stale-while-revalidate) and keeps the last good result when a refresh fails. It knows nothing about where data comes from: a source is a connection and a query (`connect.Source`). A source error that implements `Delayer` (the azure connector's 429) makes the loader back off without asking again. The disk cache stores frames in `frame.Encode`'s versioned format; a file in any other format (from an older azdash) reads as a miss.

### Azure and the guard (`internal/azure`, `internal/guard`)

```go
func NewCredential() (azcore.TokenCredential, error)  // Azure CLI credential
func ClientOptions() *policy.ClientOptions            // always includes guard.Policy()

type MetricsAPI   interface { List(ctx, resource string, q MetricQuery) (MetricResponse, error) }
type LogsAPI      interface { QueryResource(ctx, resource, kql string, start, end time.Time) (LogResponse, error) }
type DiscoveryAPI interface { FindResources(ctx, q ResourceQuery) ([]Resource, error); MetricDefinitions(ctx, resource string) ([]MetricDefinition, error) }
```

Only the azure connector (`internal/connect/azure`) and `cmd/azdash` use these; everything else reads through a connection.

`guard.Policy()` is an azcore per-call policy that checks every request against the allowlist in spec component 16 and fails closed. Every client in `internal/azure` is built with `ClientOptions()`; a test walks the package and fails if any client is built without it.

### Rendering (`internal/render`, `chart`, `pixels`)

```go
type Canvas struct{ ... }                       // cells with rune, fg, bg, bold; String() → truecolor ANSI
func (c *Canvas) Box(r Rect, hotkey int, title, footer string) Rect
func (c *Canvas) Meter(x, y, w int, frac float64, g Gradient)

type Line struct { Key string; Vals []float64; Gradient Gradient; Fill bool }

type Style interface {
    Name() string
    Draw(c *Canvas, gr Rect, lines []Line, top float64) (tops [][]int) // tops feed the hover markers
}
```

`pixels` is a `Style` whose `Draw` reserves the graph area and returns an image request; the `pixels.Compositor`, owned by `app`, rasterizes in the background, then transmits and places images on the header row after each frame (see spec, Chart styles, for why).

### Panes (`internal/panes`)

```go
type Pane interface {
    Spec() config.Pane
    Sources() []data.Source
    SetResult(w data.Window, fs []frame.Frame, err error)
    Draw(c *render.Canvas, r render.Rect, ctx DrawContext)
    Key(k string) bool               // keys while selected (table: sort, rows); false = not handled
    Mouse(m tea.MouseMsg) bool       // e.g. table header click, wheel over rows
    Hints() []Hint                   // header hints while selected
}

type DrawContext struct {
    Window   data.Window
    Theme    theme.Theme
    Style    chart.Style
    Selected, Full bool
    Hover    float64   // shared crosshair position, < 0 = none
    Hotkey   int
}
```

New pane types (stat, bar, heatmap…) are new packages under `internal/panes/` that implement this; nothing else changes.

### Agent (`internal/agent`)

```go
type Provider interface {
    Name() string
    Start(ctx context.Context, tools []tools.Tool) (Session, error)
}

type Session interface {
    Send(ctx context.Context, text string) (<-chan Event, error)
    Stop()                                   // esc while a turn runs
}

type Event struct {
    Kind  EventKind // Thinking, ToolStart, ToolDone, Text, Change, Done, Error
    Text  string
    Tool  string
    Diff  []string  // for Change
    Err   error
}
```

```go
type Tool struct {
    Name   string
    Schema json.RawMessage                // input JSON Schema
    Run    func(ctx context.Context, args json.RawMessage) (any, error)
}
```

Config tools validate, write through `history` (which saves a version) and return the diff. The lookup tools (`find_resources`, `list_metrics`, `list_tables`, `test_query`) are each connection's `Discoverer` lookups, turned into tools by `tools.Lookups`; the azure connector implements them on the guarded clients. The Copilot provider registers these tools with the SDK (v2, locked-down session options, its own Copilot home) and denies every other tool in the pre-tool-use hook. `agent/mcp` serves the same `[]Tool` on stdio for later providers.

### History (`internal/history`)

```go
func Save(path string, d *config.Dashboard, who, summary string) (Version, error)
func Undo(path string) (*config.Dashboard, error)
func Redo(path string) (*config.Dashboard, error)
func List(path string) ([]Version, error)
func Restore(path string, v Version) (*config.Dashboard, error) // saved as a new version
```

Versions live in the user state folder, keyed by the dashboard file's absolute path, never next to the file (so repos don't fill with history).

## Widgets and data connections (decided, #44)

The target shape for adding data sources and pane types without either knowing about the other (see spec, Scope). The data side landed in #56 with no visible change: frames, connections and the azure connector exist, `data` caches frames, and the line and table panes read frames (they still live in `internal/panes` and read today's `metric:`/`query:` blocks through `connect.LegacyQuery`). The widget side (`internal/widgets`, `Kind`, the new file format) is #57.

```
internal/frame/             Frame, Field, FieldConfig; encoding for the disk cache
internal/connect/           Connector, Connection, Query; the list of connectors
internal/connect/azure/     the azure connector: metrics, logs, resource graph, health (uses internal/azure + guard)
internal/widgets/           Widget, Kind, DrawContext, shared helpers (today's internal/panes); the list of widgets
internal/widgets/line/      …and table, stat, state, text, bar, pie, heatmap
internal/data/              windows, grains, scheduling, cache (stores frames)
```

```go
// internal/frame
type Frame struct {
    Name   string
    Fields []Field
    Meta   Meta // fetched time, grain, the row cap hit
}
type Field struct {
    Name   string
    Type   FieldType         // Time, Number, String, Bool
    Values []any             // one per row: time.Time, float64, string or bool by Type; nil = missing
    Labels map[string]string // a split: {"Location": "East US"}
    Config FieldConfig       // unit now; decimals, display name, color, thresholds, mappings later
}
// Meta: Fetched, Grain (time series), Capped (the row cap hit, 0 = none).
// A time series is one frame: a time field, then a number field per series
// labeled with its split value. A table is one frame, a field per column.

// internal/connect
type Connector interface {
    Type() string                      // "azure"
    ConfigSchema() json.RawMessage     // the connection's settings
    QuerySchema() json.RawMessage      // one query's fields
    Open(name string, cfg json.RawMessage, env Env) (Connection, error) // env: empty today; later guarded HTTP and the audit log for connectors that make their own calls
}
type Connection interface {
    Name() string
    Query(ctx context.Context, q Query, w data.Window) ([]frame.Frame, error)
}
type Query struct {
    Connection string
    Fields     json.RawMessage // decoded by the connector
}
// Optional, found by type assertion:
type Validator interface {   // checks a query before it's saved (the agent's test_query)
    Validate(ctx context.Context, q Query, w data.Window, o LookupOptions) (map[string]any, error)
}
type Discoverer interface {  // lookups the agent can call (find_resources, list_metrics…)
    Lookups(o LookupOptions) []Lookup // Lookup{Name, Description, Schema, Run}; tools.Lookups adapts them
}
//   Choices    – a parameter's choices (#39)

// cmd/azdash/connectors.go (connect can't import its connectors: they import it)
func connectors() []connect.Connector { return []connect.Connector{&connazure.Connector{}} }

// internal/widgets
type Widget interface {
    SetData(w data.Window, frames []frame.Frame, err error) // err with no frames keeps the last good data, marked stale
    Draw(c *render.Canvas, r render.Rect, ctx DrawContext)
    Key(k string) bool
    Mouse(m tea.MouseMsg) bool
    Hints() []Hint
}
type Kind struct {
    Type    string                   // the pane's `type:`
    Summary string                   // one line, for the agent
    Options func() any               // a pointer to the options struct, decoded from `options:`
    Schema  json.RawMessage          // options schema; a test checks it against Options
    Accepts func([]frame.Frame) error
    New     func(spec config.Pane) (Widget, error)
}
var Kinds = []Kind{line.Kind, table.Kind}
```

Rules:
- **Explicit lists, no self-registration.** The connectors list (`cmd/azdash/connectors.go`) and `widgets.Kinds` are plain slices in one file each. Adding a connector or widget is a new package plus one line. No `init()` registration and no Go `plugin` package: the binary stays static and the set is visible in one place.
- **The app runs queries, widgets draw.** The app resolves each pane's queries through its connections (with parameters, #39), fetches through `data` (cache, refresh, backoff), checks `Kind.Accepts`, and hands frames to `Widget.SetData`. A widget never fetches.
- **One schema source.** `schema/dashboard.schema.json`, `config.Validate` and the agent's pane and query tool schemas are built from `Kind.Schema`, `ConfigSchema` and `QuerySchema`, so they can't drift.
- **Field settings are applied by shared code** in `internal/widgets` (units, thresholds, mappings, colors from the theme), so every widget formats and colors the same way.
- **Read-only per connector.** A connector that makes HTTP calls does so through a policy it declares and the audit log; the Azure connector keeps using `internal/azure` and the guard. When its clients can't be built (no Azure CLI), the azure connection still opens and every query fails with that error, so the dashboard opens and panes show it.
- **Until #57** every pane reads through one connection named `azure` (`connect.Default`), and the line pane does the status-class and value-split keying (#32) from the split label; field settings take that over later.

## Testing

- **Fakes, not Azure.** Panes, the app and the agent are tested against `connect.Fake`, a connection that returns frames. The azure connector is tested against `internal/azure`'s fakes and recorded responses in `testdata/azure/`. Nothing in `go test ./...` touches the network.
- **Import graph.** `internal/connect/imports_test.go` fails if any package other than `internal/azure`, `internal/connect/azure` and `cmd/azdash` (tests included) imports `internal/azure`.
- **Live smoke tests** run only with `AZDASH_LIVE=1` and resource IDs in `AZDASH_AFD` / `AZDASH_APIM`; never in CI.
- **Golden frames.** Panes and the app render to a `Canvas`; tests compare the ANSI-stripped text against `testdata/golden/*.txt`, refreshed with `go test ./... -update`. A PNG snapshot helper is optional for looking at changes.
- **App behavior** is tested by sending Bubble Tea messages (keys, mouse, window size, data) to the model and checking state and frames.
- **Guard tests** prove PUT, PATCH, DELETE, unknown POSTs and secret-returning reads are refused before they leave the process.
- **CI** (GitHub Actions) on Ubuntu, macOS and Windows: `gofmt` check, `go vet`, `go test ./...`, `go build ./cmd/azdash`.

## Working rules for parallel agents

- Read the spec, this file and your issue before starting. One issue per branch (`issue-<n>-<slug>`); the GitHub rules are in [AGENTS.md](../AGENTS.md).
- Stay inside the packages your issue is about. If you need a change elsewhere (usually an interface), make the smallest edit, say so in the PR, and keep it in its own commit.
- Build against interfaces and fakes, not against another issue's unfinished code.
- Done means: the issue's "done when" checks pass and `gofmt`/`go vet`/`go test ./...` are clean on all three platforms in CI. If behavior has to differ from the spec, stop and ask on the issue instead.
