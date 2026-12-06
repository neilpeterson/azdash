# azdash tasks

The work list for building azdash from [docs/spec.md](docs/spec.md), split along the package boundaries in [docs/architecture.md](docs/architecture.md). Several agents can work at once: each task owns its paths, and a task can start once everything in its **Needs** is done.

**How to use this file**
- Pick a task whose **Needs** are all `done` and whose status is `todo`.
- Set its status to `in progress (<branch>)` in your branch's first commit; work on branch `task/<id>-<short-name>`.
- Edit only the paths in **Owns** (see the working rules in the architecture doc for exceptions).
- When every check in **Done when** passes and CI is green, set the status to `done` in the same PR.
- New work outside the rebuild plan goes into a GitHub issue (see Tracking work in AGENTS.md), not into this file.

Status values: `todo`, `in progress (<branch>)`, `blocked (<reason>)`, `done`.

## Decisions

| ID | Decision | Status | Blocks |
|---|---|---|---|
| D1 | Named themes | Decided: nine ship (ember default, tide, dusk, lagoon, neon, steel, copper, orchid, azure); `C` cycles them live | — |
| D2 | Chart styles | Decided: all six ship (`pixels`, `blocks`, `hd`, `glow`, `braille`, `sextant`) | — |
| D3 | Dashboard file keys | Decided: the spec's draft keys, short aggregation names, flow layout with `width: full` and optional `height:`, user settings file | — |
| D4 | Aggregations and units | Decided: `sum`, `avg`, `min`, `max`, `count`; units from Azure with a `unit:` override; non-zero axes for latency and percent averages | — |
| D5 | Agent model and chat placement | Decided: Copilot's default model, overridable with `-model` or the settings file; chat on the right | — |

## Phase 0: foundation (one agent, before anything else)

### T0 Repo skeleton, interfaces and CI
- **Status:** done
- **Needs:** nothing
- **Owns:** `go.mod`, `go.sum`, `cmd/azdash/main.go` (stub), every package's interface file (`internal/*/doc.go` and the interface types listed in the architecture doc), `.github/workflows/`, `testdata/README.md`, `.gitignore`
- **Spec:** architecture doc (Packages, Interfaces, Testing)
- **Done when:**
  - The module `github.com/neilpeterson/azdash` builds; every package in the architecture doc exists with its interfaces and stub implementations that compile.
  - CI runs gofmt, vet, test and build on Ubuntu, macOS and Windows, and passes.
  - `cmd/azdash` runs and prints a placeholder.
  - A test fails if any Azure client is created without the guard's options (stubbed guard is fine).

## Phase 1: config-driven dashboard (parallel after T0)

### T1 Dashboard schema, loading and validation
- **Status:** done
- **Needs:** T0
- **Owns:** `internal/config/` (except `watch.go`), `schema/`, `testdata/dashboards/`, `examples/`
- **Spec:** 9 Configuration, 3 Pane types, 8 Layout
- **Done when:**
  - The draft YAML in the spec loads into the Go types; unknown keys and bad values give clear errors with line numbers.
  - `Find` looks in `./` then the config folder (Windows `%APPDATA%`), and accepts a path.
  - The JSON Schema matches the Go types (a test proves it).
  - `examples/sample.yaml` (already written: two charts plus the APIM table) loads and validates in a test.
  - Example dashboards in `testdata/` and `examples/` use placeholder resource IDs only.

### T2 Read-only guard and Azure clients
- **Status:** done
- **Needs:** T0
- **Owns:** `internal/guard/`, `internal/azure/`, `testdata/azure/`
- **Spec:** 16 Security (items 1–3, 6), 12 Data sources, 13 Authentication
- **Done when:**
  - The guard refuses PUT, PATCH, DELETE, unknown POSTs and secret reads (`listKeys`, `listSecrets`, …) before sending; tests prove each.
  - The allowlist covers metrics GET and the Log Analytics query POST (Resource Graph and metrics batch listed but unused until later).
  - Metrics and logs clients exist behind interfaces, built with the guard; fakes and recorded responses exist for tests.
  - Every outbound request is written to a local audit log (method and URL, no bodies or tokens).
  - Errors map to the spec's error messages (not signed in, 403, 404, 429 with `Retry-After`, timeout).

### T3 Render core and themes
- **Status:** done
- **Needs:** T0
- **Owns:** `internal/render/` (top-level files), `internal/theme/`
- **Spec:** 7 Theme & visual language, Visual target in AGENTS.md
- **Done when:**
  - Canvas with truecolor fg/bg, text, right-aligned text, boxes with superscript hotkeys and inset titles and captions, gradient meters, number/axis/time formatting as in the spec.
  - The nine named themes from the spec, `C` cycling, and the disco generator (random vivid themes).
  - Golden-frame tests for boxes, meters and formatting.

### T4 Text chart styles
- **Status:** done
- **Needs:** T3
- **Owns:** `internal/render/chart/`
- **Spec:** 4 Chart styles
- **Done when:**
  - `blocks` (the non-pixel default), `hd`, `glow`, `braille` and `sextant`, with monotone curves, min/max envelope, gradient fill, errors in front, last-value tags, 0-based nice axis, clock-aligned time axis, hover crosshair, markers and tooltip.
  - The draw-in animation.
  - Golden frames for each style at a few sizes, including the compact layout under 12 rows.

### T5 Pixels (Kitty graphics)
- **Status:** done
- **Needs:** T3
- **Owns:** `internal/render/pixels/`
- **Spec:** 4 Chart styles (pixels, Terminal support), 11 Platforms
- **Done when:**
  - Detection from the environment (including `TERM_PROGRAM=rex`) and `-pixels auto|on|off`; cell size from the tty; off where it can't be read.
  - Background rasterizer (anti-aliased stroke, glow, gradient fill) and a compositor that transmits on change, places every frame on the header row, crops when scrolled, cuts holes for overlays and deletes off-screen images.
  - Tests port the prototype's placement, replace and hole tests; a manual check in Ghostty or Rex is noted in the PR.

### T6 Data layer and cache
- **Status:** done
- **Needs:** T0 (uses T2's interfaces; fakes until T2 is done)
- **Owns:** `internal/data/`
- **Spec:** 4 Chart styles (data rules), 14 Data loading & refresh, 2 Time & zoom
- **Done when:**
  - Preset and zoom windows with the spec's grains; metric and log sources; trailing empty buckets trimmed; status-class keys for splits; table row cap appended.
  - Concurrent fetches as Bubble Tea commands; 60s refresh for preset ranges only; last good data kept on failure.
  - Disk cache with stale-while-revalidate in the user cache folder (data only, never tokens).

### T7 Line pane
- **Status:** done
- **Needs:** T4, T6 (T5 optional)
- **Owns:** `internal/panes/line/`, `internal/panes/` (shared helpers)
- **Spec:** 3 Pane types, 4 Chart styles, 6 Interaction & inspection
- **Done when:**
  - Implements `Pane`: title, caption, legend, hidden-series caption, loading/empty/error states, style per pane with fallback note.
  - Hover crosshair synced across panes; `i` hides it.
  - Aggregations (`sum`, `avg`, `min`, `max`, `count`), units from Azure with the `unit:` override, and the axis rules in the spec.

### T8 Table pane
- **Status:** done
- **Needs:** T3, T6
- **Owns:** `internal/panes/table/`
- **Spec:** 5 Table pane
- **Done when:** everything in spec component 5: column kinds, widths, zebra rows, row scrolling (keys and wheel with pass-through), position on the border, sorting (`o`, `O`, header click), states. Port the prototype's table tests.

### T9 App shell
- **Status:** done
- **Needs:** T1, T3, T6 (works with fake panes until T7 and T8 land)
- **Owns:** `internal/app/` (except `chat/` and `history.go`)
- **Spec:** 1 Navigation, 2 Time & zoom, 6 Interaction, 8 Layout, 7 Theme (disco), 4 Chart styles (`s` cycling)
- **Done when:**
  - Layout: two-column grid when wide enough, `width: full` rows, minimum pane height and scrolling, too-small message.
  - Header: breadcrumb with the dashboard name, context hints, status, range tabs, zoom badge, disco badge.
  - Every key in the spec's key map except agent and history keys; selection, full screen, drag-to-zoom and the zoom stack, `?` fly-out.
  - The pixels compositor wired in after each frame.
  - App tests drive it with messages, as the prototype's tests do.

### T10 CLI and hot reload
- **Status:** done
- **Needs:** T1, T9
- **Owns:** `cmd/azdash/`, `internal/config/watch.go`
- **Spec:** 10 Command line, 9 Configuration (hot reload, invalid files)
- **Done when:**
  - `azdash <name or path>`, `list`, `validate` (non-zero exit on errors), `new` (writes `examples/sample.yaml` as the starter, embedded in the binary), `edit`; flags `-style`, `-pixels`, `-range`, `-model`; the user settings file.
  - Saving the file updates the running dashboard; an invalid save keeps the last good dashboard and shows the error in the header.

### T11 Phase 1 integration and parity check
- **Status:** done
- **Needs:** T1–T10
- **Owns:** `testdata/` additions, small wiring fixes anywhere (each called out in the PR)
- **Done when:**
  - `examples/sample.yaml`, with its placeholders filled from `AZDASH_AFD` and `AZDASH_APIM`, runs against real Azure in a live smoke test (both charts and the table show data).
  - A side-by-side check against `prototype/live` finds no missing behavior that the spec keeps; gaps become new tasks.

## Phase 2: agent with config edits (parallel after T11)

### T12 Dashboard history
- **Status:** done
- **Needs:** T1, T9
- **Owns:** `internal/history/`, `internal/app/history.go`
- **Spec:** 15 Agent (apply at once, undo, history), 9 Configuration
- **Done when:** every save (by hand or by the agent) is a version in the state folder; `u` steps back repeatedly, `U` redoes, `H` lists versions (when, who, summary) and restoring one saves it as a new version.

### T13 Agent tools and MCP server
- **Status:** done
- **Needs:** T1, T12
- **Owns:** `internal/agent/tools/`, `internal/agent/mcp/`
- **Spec:** 15 Agent (tool set), 16 Security (items 1, 4, 5, 7)
- **Done when:** `get_dashboard`, `add_pane`, `update_pane`, `remove_pane`, `move_pane`, `set_range`, `set_theme` validate, save through history and return a diff; the MCP server serves them on stdio only; tests cover invalid edits and prompt-injection-shaped inputs (no tool can run commands or reach URLs).

### T14 Provider interface and Copilot provider
- **Status:** done
- **Needs:** T13
- **Owns:** `internal/agent/` (top-level), `internal/agent/copilot/`, `internal/agent/fake/`
- **Spec:** 15 Agent (model providers)
- **Done when:**
  - The fake provider scripts turns for tests.
  - The Copilot SDK provider starts the CLI, streams events, registers azdash's tools and denies every other tool in the pre-tool-use hook.
  - First, a short spike answers the spec's two "verify before building" questions (MCP calls through the hook, folder trust); the answers go into the spec.
  - Only the dashboard file and tool results are sent unless the data opt-in setting is on.

### T15 Chat panel
- **Status:** done
- **Needs:** T9, T14 (fake provider is enough to start)
- **Owns:** `internal/app/chat/`
- **Spec:** 15 Agent (explored chat UX, apply at once)
- **Done when:** `/` opens the panel; streaming reply, thinking spinner, tool lines, the applied diff and the pane border flash; one `esc` closes (first stops a running turn); `tab` cycles examples; the dashboard reflows while it's open.

## Phase 3: agent Azure discovery

### T16 Discovery tools
- **Status:** todo
- **Needs:** T2, T13
- **Owns:** `internal/agent/tools/discovery*.go`, `internal/azure/` additions (Resource Graph, metric definitions), guard allowlist additions
- **Spec:** 15 Agent (discovery), 12 Data sources, 16 Security
- **Done when:** `find_resources`, `list_metrics`, `list_tables`, `test_query` work read-only through the guard; "add a chart for my prod APIM" finds the resource and adds a working pane in a live test.

## Phase 4: safety hardening

### T17 Hardening
- **Status:** todo
- **Needs:** T14, T16
- **Owns:** as listed in the PR (mostly `internal/guard/`, `internal/agent/`, `internal/app/`)
- **Spec:** 16 Security (all items), 15 Agent (data opt-in)
- **Done when:** a startup warning when the identity has write roles; a prompt-injection review of every tool and of data shown to the model, with findings fixed or filed; the data opt-in setting is documented and off by default; the audit log is easy to find (`azdash` prints its path on request).

## After phase 1 parity

- Delete `prototype/` once T11 is done and nothing in it is still needed as a reference.
