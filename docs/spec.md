# termetry specification

Status: **ideation**. This is a running list of the components to specify. Each one notes what we explored in a throwaway prototype (deleted in #7) and what is still open. termetry is rebuilt from this spec, so anything worth keeping must be written here.

Labels: **Explored** = tried in the prototype; **Decided** = settled; **Draft** = a proposal derived from the prototype, to confirm; **Prototype-only** = scaffolding that must not be carried into the product; **Open** = needs a decision.

## Direction

Decided: the long-term goal is **Grafana in the terminal**: a fast, beautiful, keyboard-first dashboard for any telemetry source, driven by files you keep in a repo. Azure is the first source and stays the best supported, but it is where termetry starts, not where it ends. The product is termetry (see The name, below); every decision is made as if Azure were one connector of several.

**What carries over to the general product unchanged** (these define it, whatever its name):
- **The look is the product.** Smooth charts, rounded boxes, themes, truecolor: the visual target in AGENTS.md.
- **Read-only.** A dashboard views data; it never changes the systems it reads, whatever the user's role allows (component 16).
- **Sign-in belongs to other tools.** No credentials, ever (below).
- **Files first.** Dashboards are YAML files a person can read, diff and keep in git; the agent and the UI edit the same files.
- **Fast.** Cached data at once, concurrent fetches, redraw only on events (Performance in AGENTS.md).
- **A single local binary.** No server, no account, no runtime plugins: connectors and widgets are compiled in.

**Grafana is the reference model, not the template.** Borrow its concepts and, where they fit, its vocabulary, so Grafana users feel at home: data sources (connectors), panels (widgets), field config, variables (parameters), transformations. Don't copy what doesn't fit a terminal or a read-only local tool: alerting, users and permissions, a server, a plugin marketplace, a query editor UI.

**The test for every decision:** would it still be right if Azure were one connector of five? Concretely:
- **The core stays source-neutral.** Frames, widgets, layout, rendering, the app, config, history, themes and the agent framework never import Azure or assume Azure shapes (resource IDs, metric names, KQL). Azure knowledge lives in the azure connector (`internal/connect/azure`, `internal/azure`). A test already checks the import graph.
- **The file format stays source-neutral.** Keys at the dashboard, pane, widget and field level are generic; anything source-specific sits inside a query or a connection, checked by its connector.
- **Widgets and features are built for frames, not for Azure.** A new widget, key or view works with any connector that returns the right frame shape. HTTP status coloring is one mapping, not a rule.
- **Connectors meet one contract** (frame shapes, the time window, read-only, sign-in): see Widgets and data connections and #99.
- **Keep the name easy to change.** Don't spread "termetry" or Azure into identifiers, file keys or messages that a rename would have to touch; the binary name, the header, the chat's speaker name and the config, state and cache folder names (all from `config.Name` in `internal/config`, except the module path and `cmd/termetry`) are the places a rename changes.

**Azure-isms in the core today**, accepted for now and not to be added to:
- A query with no `connection:` uses the `azure` connection, which always exists.
- Parameter types `subscription` and `resource-group` (and their choices through an azure connection) are Azure's.
- The agent's instructions are written for Azure, and its lookup tools are the azure connection's.
- The read-only guard (component 16) checks HTTP requests to Azure hosts; connectors that don't speak HTTP (SQL, #98) need their own read-only contract.
- The demo connection answers azure-shaped queries.
- The samples and docs are all Azure.

Each of these is unwound when a second connector needs it, not ahead of time.

**The name (#102).** Decided: the product is **termetry** (terminal + telemetry): it names no source. Rejected: termgraph (an active terminal-graphing CLI with the same command name), termdash (a Go library with the same name and pitch), and spinning off a new repo. The rename lands before the first tagged release, in one PR:
- **Repo and module.** This repo is renamed `neilpeterson/termetry` (GitHub redirects the old URLs); the module path is `github.com/neilpeterson/termetry`; the binary is `termetry` (`cmd/termetry`), installed with `go install github.com/neilpeterson/termetry/cmd/termetry@latest`. The maintainer renames the repo; the rename PR merges after it.
- **On screen.** The header, the chat's speaker name, help text, messages and errors say `termetry`.
- **Folders.** Every path that says `azdash` today says `termetry`, with the same rules:
  - config: `$XDG_CONFIG_HOME/termetry`, else `~/.config/termetry` (Windows `%APPDATA%\termetry`), holding `dashboards/` and `settings.yaml`;
  - state: `$XDG_STATE_HOME/termetry`, else `~/.local/state/termetry` (Windows `%LOCALAPPDATA%\termetry\state`), holding the history, `audit.log` and the Copilot home (`<state>/copilot`);
  - cache: `$XDG_CACHE_HOME/termetry`, else the OS cache folder + `termetry` (Windows `%LOCALAPPDATA%\termetry\cache`).
- **Environment variables.** `AZDASH_*` become `TERMETRY_*` (today only the live tests' variables).
- **Schema.** The `$id` is `https://github.com/neilpeterson/termetry/schema/v1/dashboard.schema.json`. The file format doesn't change, so `version` stays 1 (#108) and every existing dashboard file loads unchanged.
- **Moving existing users.** At startup, before anything reads a folder: for the config and the state folder, if the termetry folder doesn't exist and the azdash one does, the azdash folder is moved (renamed) to the termetry path; if the termetry folder already exists, both are left alone. The old azdash cache folder is deleted (the cache is safe to throw away and rebuilds). When anything moved, one line goes to stderr: `moved your azdash settings and history to <the folders that moved>`. A move that fails is reported once and termetry starts with empty folders; it never copies partially. If the agent's Copilot sign-in doesn't survive the move, the agent asks for `termetry login`, as for any expired sign-in.
- **Where the old name stays.** Only in the migration code and its tests, and one line in the README: `termetry was called azdash before its first release`.

## Scope

Decided (#44): for now, termetry is a general Azure Monitor dashboard for any resource type, architecture and support or SRE scenario, in the way native Azure dashboards are. Front Door plus APIM was the first dashboard, not the model: no pane, format or default may assume a resource type. HTTP status coloring is one formatting option among others. The work to get there is tracked in #44; each child issue is designed on its own.

### Sign-in belongs to other tools

Decided: termetry never handles credentials. It never asks for, stores, caches or logs a password, key, token or connection string, in the dashboard file, settings.yaml, the cache, the history or the audit log. Every connector signs in through a local tool the user already uses and that keeps its own credentials: Azure through the Azure CLI (`az login`, reused by the credential), the agent through the `copilot` CLI (`termetry login` runs `copilot login`; the token stays in the system credential store), and any future connector through its own CLI or the OS credential store. termetry only names *what* to read (resource IDs, workspace IDs, queries), never *how to sign in* to it. Reads that return secrets stay blocked by the read-only guard (component 16), so an agent edit can't fetch one either. When sign-in is missing or expired, termetry says which tool to run (`run az login`), and never offers to sign in itself.

### Widgets and data connections

Decided (#44): termetry is built so new kinds of data and new kinds of panes are added without touching each other, in the way Grafana separates data sources from panels. This is the path to the general product (see Direction): the same core with other connectors. The code shape is in [architecture.md](architecture.md) (Widgets and data connections).

- **Frames are the one data shape.** Every connection returns frames and every widget reads frames. A frame is a set of equal-length columns (fields), each typed (time, number, string, bool), with optional labels and field settings. A time series is a frame with a time field and one numeric field per series, the split value carried in the field's labels; a table is a frame; a single value is a one-row frame. The cache, stale-while-revalidate, failed-refresh handling and the zoom preview work on frames, once, for every widget.
- **The connector contract (#99).** Decided: what every connector's output and behavior must meet, so widgets and new connectors (#96 GitHub, #97 ADX, #98 SQL) are built against one written rule. The author's guide is docs/connectors.md.
  - **Frames declare their kind.** Every frame a connection returns sets `Meta.Type` to one of three kinds; widgets read the kind and never infer a shape from the columns (the old guess, "a number field with no aggregation means rows", lost split labels in #95):

    | Kind | Shape | Grain |
    |---|---|---|
    | `series` | Wide: one time field of ascending, unique bucket starts (UTC), then one number field per series, the split in the field's labels | required |
    | `series-long` | Rows: a time field, number fields (values) and string fields (the split), as a KQL `summarize … by bin(TimeGenerated, _grain), X` returns them; pivoted into `series` before charting | required |
    | `table` | Rows with any fields | none |

    `line` and `heatmap` chart `series` and `series-long` (a `table` there shows why it isn't a time series); `stat`, `bar`, `pie` and `table` read any kind (since #109, `stat`, `bar` and `pie` get a `series-long` frame pivoted: see Preparing frames). Field aggregation (`sum`, `avg`, …) stays separate from the kind: it says how values were made (sums and counts total over a range, others show the last value). There is no "one frame per series" kind (one wide frame per query instead), no categories kind (a `table` with a string and a number field) and no logs kind until a logs widget exists. The azure and demo connectors return metrics as `series`, a logs query that uses `_grain` as `series-long`, and any other logs query as `table`.
  - **The time window.** A connection's `Query` gets the window: start and end (UTC, end exclusive, truncated to the minute) and the grain (always set, tables included). Query languages get them as variables named `_start`, `_end` and `_grain`, defined through the language's own mechanism and never spliced into the query text as strings: KQL gets `let _start = datetime(…); let _end = datetime(…); let _grain = <timespan>;` in front (a user's own `let` of the same name comes after and wins); SQL (#98) gets parameters `@_start` and `@_end` (UTC `datetime2`) and `@_grain` (whole seconds). Sources with an API instead of a query language (Azure metrics, GitHub) take the window as API arguments. Where the source can limit a query to the window itself (Log Analytics' timespan), the connector does, so a query needs no time filter; where it can't (SQL), the connector's guide says to filter on `_start` and `_end`. `${name}` parameters are separate: plain text substitution in the file, before the window applies.
  - **Series frames.** Times are bucket starts in UTC; `Meta.Grain` is the bucket size the source actually used, at least the window's (a source may only offer coarser); a missing bucket may be absent or nil, and termetry fills as before (0 for sums and counts, the last value carried forward for others). Only a frame whose kind is a series is a time series, and termetry never guesses a grain from row spacing.
  - **No data and errors.** No data is a frame of the right kind with no rows (returning no frames and no error means the same); the pane says `no data for this range`. A query succeeds or fails as a whole. An error that asks the user to sign in with another tool implements `SignIn` (its command, for example `az login`, which its message names); a throttled source's error implements `Delayer` and the loader backs off; any other error's message is shown as is. A connection honors its context's cancellation and deadline. The row cap a query hit is `Meta.Capped`.
  - **Every connector also:** is read-only by contract (HTTP through the guard and the audit log; other protocols open read-only sessions, for example SQL with `ApplicationIntent=ReadOnly`, and its guide recommends a read-only role); signs in only through another tool; lets `Query` run from several goroutines at once; keeps field names unique within a frame (with labels telling series apart) and their order stable; reports units from termetry's list; makes its `Keyer` key cover every resolved setting that changes results and never a secret; and describes a query (`Describe`) for the title and caption.
  - **Checked at runtime and in tests.** `frame.Check` holds the frame rules: a known kind, equal field lengths, values of their field's type (or nil), no two fields with the same name and labels, and for a series a grain, a time field and (with rows) a number field, a wide series' times ascending. The app checks every connection's frames before a widget sees them; frames that break the rules show as a pane error, `the <connection> connection returned data termetry can't read: <reason>`. A shared test package (`connecttest`) runs a connector's queries and checks their frames, kinds, window and concurrency; the azure and demo connectors run it, and every new connector must.
  - **The disk cache.** Its encoding version goes to 2, so caches from before frames declared their kind are refetched. The dashboard file format is unchanged.
- **Preparing frames (#109).** Decided: frames pass through one prepare step between the connection and the widget, so every widget that reads a time series reads a `series-long` frame the same way.
  - **The data path.** query → connection check (`frame.Check`) → prepare → `Type.Accepts` → field settings and the widget. Prepare runs once per fetch and pane, after every query of the pane has answered, before `Accepts`; the cache keeps the connection's frames as returned, so a `table` pane over the same query still shows rows.
  - **Each widget type declares what it wants** (`Type.Prepare`): `series` or `raw` (the default when unset). `series`: `series-long` frames are pivoted into `series` (the pivot of Line charts from KQL: the grid from the window start truncated to the grain, splits as labels, missing buckets by aggregation); `series` and `table` frames pass through unchanged. `raw`: every frame passes through.

    | Widget | Prepare |
    |---|---|
    | `line`, `stat`, `bar`, `pie` | `series` |
    | `heatmap`, `table` | `raw` (heatmap reads its bucket column from the rows; a table shows rows) |

  - **A pivot that fails** is the pane's rejection, the same as `Accepts`: `this <type> pane can't show this data: <reason>` (for example `use summarize … by bin(TimeGenerated, _grain)` for `make-series` output), never `no data`. The previous window (stat's delta) goes through the same step; if it can't be prepared, only the delta is hidden.
  - **What users see.** `stat`, `bar` and `pie` over a KQL query that bins by `_grain` show one value per split, reduced as the line legend does (total for `count_` and `sum_*`, else the last bucket), where before they read the rows as a table.
  - **Room to grow.** The step lives in its own package (`internal/prepare`) so pane-level transforms (Grafana's "transformations": joins, renames, calculated fields) can be added there later. None exist yet, and none are configurable in the file.
  - Rejected: pivoting in the connector (a `table` pane over the same query needs the rows, and every connector would repeat it); pivoting in the loader or cache (the cache would hold one widget's view of the data); a full configurable transform pipeline now (no use for it yet).
- **Connectors and connections.** A connector is a kind of data source compiled into the binary; a connection is a named, configured instance of one. Connectors are read-only by contract: each declares its request policy, and the Azure connector uses the read-only guard (component 16). Connectors never take credentials (see Sign-in belongs to other tools): Azure uses `az login`; a future connector signs in through its own CLI or the OS credential store, never through settings, the environment or the dashboard file.
  - The **`azure`** connector (one connector with several query kinds, as Grafana's Azure Monitor data source has):

    | Query kind | Reads | Status |
    |---|---|---|
    | `metrics` | Azure Monitor platform metrics | exists (today's `metric:`) |
    | `logs` | KQL scoped to a resource | exists (today's `query:`) |
    | `logs` | KQL against a Log Analytics workspace or Application Insights | #34 |
    | `resource-graph` | Resource Graph queries (inventory) | new |
    | `health` | Resource Health status and fired alerts | set aside (#40) |

  - Other connectors are out of scope for #44; the interfaces must allow them without changing widgets. Tracked: GitHub through `gh` (#96), Azure Data Explorer as an azure query kind (#97), SQL (#98), and the connector contract they build on (#99). Later candidates: Prometheus, Loki, OpenTelemetry. An MCP server is not a data source: MCP tools are built for a model to read, with no stable output shape, no time-window contract and no enforceable read-only, so termetry uses MCP only on the agent side.
- **Widgets.** A widget is a kind of pane (Grafana's panel types), named by the pane's `type:`. Each declares its options (decoded from the pane's `options:`) and which frame shapes it accepts; a pane whose data doesn't fit says so in the pane instead of drawing nonsense. In scope for #44:

  | Widget | Shows | Status |
  |---|---|---|
  | `line` | time series from metrics or KQL, several series, threshold lines | exists; #35, #37 |
  | `table` | any frame, per-column formatting | exists; #38 |
  | `stat` | one big value, trend, thresholds | #36 |
  | `text` | Markdown notes and links (no data) | #41 |
  | `bar` | horizontal bars by category | #42 |
  | `pie` | shares, as a donut or pie | #66 |
  | `heatmap` | a distribution over time | #67 |

  Health and alert state (`health` query kind, `state` widget, #40) is set aside for now: the focus is widgets that present query data. Each widget is specified in Pane types (component 3).

  `gauge` (component 3) stays planned for later.
- **Field settings are shared by every widget.** Unit, decimals, display name, color, thresholds and value mappings are set the same way for any widget, as Grafana's field config: defaults for the pane plus overrides matched by field name. HTTP status coloring becomes one built-in mapping rather than a rule inside the line and table panes. The first keys (`unit`, `display`, `mapping`) are decided for #57, and `decimals`, `min`, `max` and `thresholds` for #65 (see Configuration).
- **Several queries per pane.** A pane has a list of queries (`queries:`); `query:` is shorthand for a list of one. Each query names its connection (default `azure`). #37 builds on this.
- **Parameters (#39)** are Grafana-style variables: resolved before queries run, part of the cache key; a connection can list a parameter's choices.
- **Layout (#31)** is designed separately but must place any widget, including short ones (`stat`, `text`).
- **The agent** learns widgets and connections from the same declarations: the pane tools' schemas come from the widget options, and the lookup tools come from what a connection offers (for Azure: today's `find_resources`, `list_metrics`, `list_tables`, `test_query`).
- **Order of work:** first a refactor with no visible change: frames, the connection and widget lists, field settings and the new file format, with `line` and `table` ported onto them. Then each child issue is mostly a new connector query kind or a new widget package.

## Components

1. **Navigation**
   - Explored: time-range presets `1h 4h 1d 7d 30d` (4h by default) via `1-5` and `←→`, `r` refresh, `q` quit.
   - Decided (#26): a 15-minute range, `15m`, comes first. The presets are `15m 1h 4h 1d 7d 30d` on keys `1`–`6`, in the same order as the header's range tabs and the `←→` cycle (so every other range moves up one key). 4h stays the default. `15m` uses a 1-minute grain (15 points; 1 minute is the finest Azure Monitor metric grain) and the same 60s auto-refresh as every live range. It is accepted wherever a range is named: the file's `range:`, `-range`, and the agent's `set_range` and `test_query`. The `?` fly-out shows `1-6  15m 1h 4h 1d 7d 30d`.
   - Explored: key hints moved from a footer into the header, showing only `? commands` plus hints that apply right now (`y/n` for a pending change, `esc` when zoomed or full screen, `u` after a change, `↑↓` when the view scrolls); hints are clipped so they never run into the status or range tabs.
   - Decided (#15): `.` hides the header's key hints, leaving only `? commands`, and shows them again. The chat and the history list keep their own hints while they have focus. It lasts for the session (not saved, no YAML key). Decided (#151): it starts with the hints hidden, so a fresh start shows only `? commands`; `.` shows them. The `?` fly-out lists it in the app group as `. key hints on / off`.
   - Explored: a command fly-out (`?`) that slides in from the right and lists every key by group (groups decided in #54, below); `?` or `esc` closes it.
   - Decided (#16, revised by #54): in the fly-out, a blank row separates groups. Decided (#27): when the groups don't fit the height, the panel scrolls instead of leaving groups off, so every key is reachable at the minimum size (100x18). While it's open, `↑↓`/`j k`, `pgup`/`pgdn`/space, `g`/`G`/`home`/`end` and the wheel over it scroll the panel (not the page or a selected table); the spacing stays. `↑ N more` (keys above) sits right-aligned in the blank row under the panel title, `↓ N more` (keys below) in the blank row above the footer, and the footer reads `↑↓ scroll · ? or esc to close`. Reopening starts at the top. Decided (#146): the fly-out is 52 columns wide, keys in bold accent at column 5 and descriptions in the bright title color at column 21. Key descriptions fit the panel (29 columns) and are clipped, never drawn over the border.
   - Explored: vertical scrolling (`↑↓`/`j k`, mouse wheel, `pgup`/`pgdn`, `g`/`G`) with a scrollbar on the right edge.
   - Explored: pane selection (click, or `]` / `[` since #150; `tab` / `shift+tab` from #54 to #150) with the border lit in the pane's theme color; the view scrolls to keep the selection on screen. Every pane type is part of the cycle; the log table comes after the charts.
   - Explored: full-screen drill-in (`enter` or double-click); `]` / `[` flip panes while full screen; `esc` returns to the dashboard at the same scroll position; the header shows a breadcrumb (`termetry › requests › front door · <name>`).
   - Decided: the breadcrumb's second item is the dashboard's `name` from its file (the prototype hardcodes `requests`).
   - Decided (#54): the key set was reviewed against k9s, lazygit, htop, btop, vim/less and Grafana and standardized on five rules. (1) One key per action; the only alias is a vim letter next to its arrow (`↑↓`/`j k`). (2) Vim letters only move: `h`/`l` no longer change the range. (3) Shift means reverse: `g`/`G`, `o`/`O`, `u`/`U`, `tab`/`shift+tab`; every other key is lowercase (`C` became `c`, `H` became `h`). (4) `esc` only backs out, one step at a time, and never quits; quit is `q` or `ctrl+c`. (5) `tab` moves between panes, as focus does in most UIs; inside the chat it keeps its own meaning. Removed: `h` `l` `t` `tab` as range keys, `z` and `backspace` as back, `f` as full screen, `[` `]` as pane keys, and esc-to-quit.
   - Decided (#150, revises #54 rules 3 and 5): `]` selects the next pane and `[` the previous one (wrapping, file order; in full screen they flip the pane shown), as in vim's and lazygit's bracket pairs. `tab` / `shift+tab` no longer move between panes (one key per action); inside the chat `tab` keeps its own meaning. The full-screen header hint reads `] next pane`; the fly-out lists `[ ]  previous / next pane`.
   - Key map (complete). Keys act on the dashboard unless the chat has focus; a selected table, bar or text pane takes over the scroll keys.

     | Key | Action | Context |
     |---|---|---|
     | `1`–`6` | Range 15m, 1h, 4h, 1d, 7d, 30d | Always |
     | `←` `→` | Previous / next range (wraps) | Always |
     | drag | Zoom every pane to the dragged window | Over a chart |
     | `esc` | Back out one step: closes `?`, cancels a drag, shows all of an isolated line pane's series, leaves full screen, pops a zoom, closes the chat, then clears the selection. Never quits | Dashboard |
     | `r` | Refresh now | Always |
     | `]` / `[`, click | Select next / previous pane (wraps; file order). While full screen, flips to the next / previous pane | Dashboard |
     | `enter`, double-click | Full screen the selected pane (toggle); selects the first pane if none is | Dashboard |
     | `↑` `↓`, `j` `k` | Scroll 2 rows | Page; one row of a selected table, bar or text pane |
     | wheel | Scroll 3 rows | Page; a pane's rows when over it (passes to the page at the ends) |
     | `pgup` `pgdn`, space | Scroll a screen | Page; a page of rows when selected |
     | `g` `G`, `home` `end` | Top / bottom | Page; the rows' top/bottom when selected |
     | hover | Crosshair, markers, tooltip | Over a chart |
     | click a legend name / shift-, ctrl- or alt-click | Show only that series (click again: all) / add or remove it (#94) | Line pane |
     | `f` | Isolate series in turn: all, each alone in legend order, all (#94) | Line pane selected, two or more series |
     | `o` / `O`, header click | Sort by next column / reverse | Table selected |
     | `/` | Open the agent chat | Dashboard |
     | `enter` / `tab` / `esc` | Send / cycle example requests / stop the agent or close the chat | Chat focused |
     | `ctrl+f` | Chat full screen / back to the side panel | Chat focused |
     | drag | Select transcript text; release copies it | Over the chat |
     | `ctrl+y` | Copy the last agent reply | Chat focused |
     | `u` / `U` | Undo / redo the last dashboard change (repeatable) | Dashboard |
     | `h` | Change history: pick any earlier version to go back to (`h`, `esc` or `q` closes it) | Dashboard |
     | `c` | Next named theme (whole dashboard; doesn't change the file); also turns disco and the ball off | Always |
     | `i` | Inspection UI on/off | Always |
     | `d` | Disco: reroll random themes every 625ms (toggle) | Always |
     | `.` | Key hints in the header on / off (off at start, #151) | Dashboard |
     | `p` | Dashboard parameters: pick a value (#39) | Dashboard, when it has parameters |
     | `?` | Command fly-out | Always |
     | `q`, `ctrl+c` | Quit | `ctrl+c` always; `q` when the chat isn't focused |
   - Decided (#54): the `?` fly-out lists one key per line in six groups, ordered by how often they're used: **time** (`1-6` ranges, `← →` previous / next range, drag zoom in, `esc` zoom out, `r` refresh), **panes** (`[ ]` previous / next pane (#150), `enter` full screen, `esc` back, `↑ ↓ j k` scroll, `pgup pgdn` page, `g G` top / bottom), **table** (`o O` sort / reverse, click sort by column), **line** (click a legend name, show one series; `f` next series), **agent** (`/` chat, `ctrl+f` chat full screen, `ctrl+y` copy last reply, `u U` undo / redo, `h` history), **view** (`c` theme, `i` inspect on / off, `d` disco, `.` key hints) and **app** (`p` parameters, `?` this panel, `q` quit). One blank row sits between each group title and its keys, and one separates groups (#146 restored #16's blank row under each title, which #54 had dropped). The header hints use the same keys (`] next pane`, `c theme: ember 1/9`). `b` stays hidden.
   - Open: switching dashboards, a command palette with search, pane-number shortcuts.

2. **Time & zoom**
   - Explored: a global time range shared by all panes; drag to select a window, which zooms every pane together; a zoom stack where `esc` steps back one level; an instant preview, then a refetch at a finer grain.
   - Open: panning a zoomed window, absolute and custom ranges, a time-range picker.

3. **Pane types**

   A dashboard is a set of panes. Every pane type shares one contract, so new chart and table types can be added without changing navigation, layout or refresh.

   - **Shared contract** (explored with the line chart and the table):
     - A rounded box with a superscript hotkey number and a title inset into the top border, and a dim caption in the bottom border.
     - Decided (inner padding, #10): text keeps clear of the box. In a line pane: a blank row under the title border, the legend row (swatches and totals from the left, `peak` right-aligned), a blank row, then the chart; the legend, `peak`, axis labels and the chart sit three blank columns in from each side border. A failed-refresh note goes in the blank row under the legend. A short pane (under 12 rows inside) drops the blank rows (the legend on the first row inside, the chart right below) but keeps the three-column sides. In a table pane: a blank row under the title border when the pane is at least 8 rows inside, and columns two blank columns in from each side; the hairline rule and zebra bands still run the full inner width.
     - Decided (box padding, #144): every pane's box keeps one blank row under the title border and one above the caption border, around whatever the widget draws (so a line pane has two blank rows above its legend, its own row and the box's, and one between its time axis and the caption). One row, fixed, the same for every widget: not a file key, a setting or a theme property, because spacing is part of the look the product owns, and every option is another look to design and test. A short box (fewer than 4 rows inside its borders) skips the padding so its content keeps the rows. Compact widgets grow by the padding instead of losing content: the layout adds 2 rows to the height of a stat, bar, pie or heatmap row (a stat row is 9, a bar, pie or heatmap row 12); a text pane's fitted height counts the padding in place of the blank rows it used to keep itself. Rows that share the screen fill it as before, and a pane's `height:` is its height on screen, padding included (the samples' stat rows are `height: 11`). Rejected for now: a `density` setting (comfortable or compact) — it can be added later if people ask for denser dashboards; removing one would be a breaking change.
     - Its own data fetch, run concurrently with the other panes, using the dashboard's time range (preset or zoom); refetched on range change, zoom, `r` and the 60s auto-refresh; cached per range.
     - The same states: loading, no data, error, and a failed refresh that keeps the last good data.
     - Selection with `]` / `[` or a click (the border lights in the theme's mid color), full screen with `enter` or double-click, `esc` back.
     - A color theme from the dashboard's themes.
     - Its own keys only while it's selected (for example a table's `o` sort and row scrolling); the header hints show them (once `.` turns them on, #151).
   - **Widget types** (decided, #44): `line` (Chart styles), `table` (Table pane), `stat`, `text`, `bar`, `pie` and `heatmap` (below). The pane's `type:` picks the widget and `options:` holds its own settings (decided in #57); field settings (`fields:`) are shared by every widget (Configuration).
   - **Planned later**: gauges, sparklines as their own widget, aggregated top-N tables, tables with inline sparklines.
   - Open: whether a pane can mix types (for example a stat strip above a chart).
   - Decided (#65): every widget declares, besides its type, summary, options and the frames it accepts:
     - `MinHeight`, the fewest rows it draws in, borders included: `line` and `table` 16 (today's minimum), `bar`, `pie` and `heatmap` 10, `stat` 7, `text` 3. A pane's `height:` must be at least its widget's `MinHeight`; the error names both.
     - `MinWidth`, the fewest columns, borders included: `line` and `table` 48, `bar`, `pie` and `heatmap` 32, `text` 20, `stat` 16. Layout uses it (component 8).
     - `Data`: whether it reads a query. `text` doesn't: a `text` pane with `query:` or `queries:` is an error (`a text pane has no query`), and it never fetches, waits or shows a placeholder message.
     - `Fit`: optionally, the height its content needs at a given width (only `text` uses it).
   - Decided (#11): every widget type has an entry in the README's **Widget types** section (what it shows, the data it takes, its options, a short whole-dashboard example) and, except `text`, examples on the demo dashboard (`examples/demo.yaml`, component 10). Tests fail when a widget type in the catalog has no README entry, or a type other than `text` is missing from the demo dashboard. A widget's PR adds both. Decided (#86): the demo carries no `text` pane, so it opens straight into charts and tables.
   - Decided (#36): **`stat`**, one big value.
     - Data: a time series (a KQL query by `_grain` is pivoted into one, #109: one tile per split) or a one-row frame. A multi-row frame with no time field shows `this stat pane can't show this data: <n> rows; summarize to one row`; a frame with no number field, `it has no number field`.
     - Options: `reduce` (`auto` default, `last`, `total`, `avg`, `min`, `max`); `auto` totals over the range for `sum` and `count` aggregations and takes the last bucket otherwise (the line legend's rule). `sparkline` (default `true`, drawn only for a time series). `delta` (`previous` default, or `none`). `field` (default empty: every number field).
     - Several values (a split, several queries, several number fields) draw a row of tiles, largest first, each at least 18 columns; tiles that don't fit are counted in the caption as `+N more`. `field` pins one.
     - The value: 3-row half-block digits with a vertical theme gradient; the unit dim beside it. At warn or critical (thresholds) it is drawn flat in the theme's warn or critical color. When the pane has fewer than 7 rows inside its padding (under 11 rows tall, #144), it falls back to one bold line (compact mode).
     - The sparkline: one row of `▁`–`█` under the value, per-cell gradient color; cells at warn or critical take the level color.
     - The delta compares the reduced value with the same reduction over the previous window (same length, ending where the current one starts; zooms too): `▲ 12.4%` or `▼ 3.1%`, then a dim `vs prev 4h`. A change in the bad direction (per `thresholds.good`, default `low`) is in the warn color; a good one bright; with no thresholds, dim. A previous value of 0 or none shows `new`; a failed previous fetch hides only the delta. The previous window is fetched and cached like any window, with its own key; widgets that compare (only `stat`) say so in their declaration, so no other pane pays for the extra query.
     - Text styles only; `style:` and `pixels` don't apply. The crosshair doesn't apply.
   - Decided (#41): **`text`**, Markdown notes.
     - Options: `content`, required: a Markdown subset. `#`, `##`, `###` headings (theme top color bold, title color bold, dim bold); paragraphs, word-wrapped; `**bold**`; `*italic*` shown as plain bright text; `` `code` `` on the tooltip background; `-`, `*` and `1.` lists, one level of nesting, with `•`; `>` quotes with a `│` bar in the theme's mid color; `---` as a hairline; links. Anything else (HTML, images, tables) shows as literal text.
     - Links: `[text](https://…)` is an OSC 8 hyperlink for `https:` only, drawn in the theme's mid color and always followed by the dim host (`edge runbook (wiki.example)`), so a link can't hide where it goes. Other schemes are plain text. termetry never opens a URL; the terminal opens it (cmd/ctrl-click; some terminals need shift-click while mouse reporting is on, which docs/keys.md notes).
     - Height: with no `height:`, the pane fits its content (lines plus borders and padding), at most half the pane area; `height:` may go down to 3. When content overflows and the pane is selected, `↑↓`/`j k`, `pgup`/`pgdn`, `g`/`G` and the wheel scroll it, the bottom border shows `↓ N more`.
     - Sides padded 3 columns, like a line pane. `c` and disco recolor headings and links.
   - Decided (#42): **`bar`**, horizontal bars by category.
     - Data (shared with `pie`): a table frame (the first string field gives the labels, the first number field the values, one bar per row; for example `summarize count() by ApiId`), or a time series (each number field is one category, labeled by its split value, reduced as the line legend does: total for `sum`/`count`, else the last value; a KQL query by `_grain` is pivoted into one, #109). Several queries' categories are joined. Duplicate labels are summed; missing values skipped. Errors: `it needs a text column and a number column`, `it has no number field`.
     - Options: `sort` (`value` default, largest first; `name`; `query` keeps the frame's order) and `limit` (default 10, 1–50; the rest are summed into a muted `other` bar).
     - Look: one bar per row, with a blank row between bars when the height allows; a dim label column on the left, at most 35% of the width, clipped with `…`; the bar is a per-cell gradient along its length with an eighth-block partial cell and a dim `·` track (as the table meter); the value bright and right-aligned. The scale starts at 0 (nice round top); field `min`/`max` fix it. Negative values grow left from a zero column. Under 30 columns, labels move onto the track.
     - Color: with thresholds, a bar at warn or critical is flat in that color; categories that read as HTTP status classes take their class colors; otherwise the theme gradient.
     - `pixels`: anti-aliased bars with rounded ends, the same gradient and a soft glow, under text labels and values. The other styles look the same, so the title shows no style name.
     - Overflow: bars that don't fit are counted as `+k more` in the bottom border; with the pane selected, `↑↓`/`j k`, `pgup`/`pgdn`, `g`/`G` and the wheel scroll them (hint `↑↓ bars`). Hover shows the exact value and its share of the total. Bars grow in from 0 when data first arrives (text styles).
     - It brings the groundwork `pie` and `heatmap` reuse: reading categories from frames, the categorical palette (the #32 spread, largest first, with a muted `other`, moved out of the line widget so line, bar and pie color the same way), and drawing any widget's image in `pixels` (today only the line chart can).
   - Decided (#66): **`pie`**, shares.
     - Data: the `bar` category shapes. A negative value shows `a pie can't show negative values`.
     - Options: `shape` (`donut` default, with the total in the center; `pie`) and `limit` (default 5, 2–8; the rest go into a muted `other` slice).
     - Look: in every text style, half-block pixels (`▀`, top and bottom pixel as foreground and background) with 4×4 supersampled anti-aliasing, aspect-corrected to a true circle; in `pixels`, a real anti-aliased disc or ring with a 1-pixel gap between slices and a faint glow. The legend sits to the right (below when narrow): swatch, label, value, percent, largest first. Colors come from the categorical palette, or the class colors for status categories; thresholds don't apply.
     - The circle is at least 6 rows tall; below that, a one-row 100% stacked bar plus the legend. Under 40 columns the legend drops labels. A slice under 1% still gets a 2° minimum wedge; one category is a full ring; a total of 0 shows `no data for this range`.
     - Hover lights a slice and its legend row and shows its value and percent. No keys.
   - Decided (#67): **`heatmap`**, a distribution over time.
     - Data: a time series whose number fields are buckets (a metrics split), or a long KQL frame with a time field, a bucket field (string or number) and a number field (the count), for example `summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)`. Error: `it needs a time, a bucket and a count`. Gaps in time are 0.
     - Options: `color` (`log` default, `linear`) and `buckets` (default 24, the most rows; neighboring buckets merge above it).
     - Look: time across (the line chart's time axis), buckets up the side: numeric buckets ascending from the bottom, text buckets by total with the largest at the bottom; y labels use the bucket field's unit. Half-block cells, two buckets per row. Color runs from the background (0) through the theme's bottom color, faint, to its top color at the max; field `min`/`max` pin the range. Time buckets are summed when they outnumber the columns. `pixels`: crisp cells with 1-pixel gaps and lightly rounded corners, no blur. Thresholds don't apply.
     - At least 8 rows inside; fewer merges buckets. Under 40 columns, y labels drop.
     - It is a chart: the shared crosshair, hover tooltip (time, bucket range, count) and drag-to-zoom work, and a zoom previews by slicing the frames.

4. **Chart styles** (the `line` pane)
   - Explored: braille line charts (2×4 dots per cell, smooth curves that don't overshoot, min/max envelope when points are dense); gradient area fill from background colors (no glyph texture); multi-series lines with errors drawn in front; last-value tags; 0-based "nice" y-axis matching Azure; clock-aligned time axis with the timezone.
   - Rejected: dotted glyph fills; braille filled columns colored by row height, and mirrored up/down graphs (fine, but lines look better).
   - Explored (style comparison, `s` cycles mixed / each style everywhere; the style name shows in each pane title):
     - `braille`: 2×4 dots per cell, 1-dot lines; the fill now reaches partway into the line's own cell, removing dark notches under the line.
     - `glow`: braille plus a soft halo whose strength falls off with the exact distance from each cell to the line (a Gaussian), painted in background colors.
     - `blocks`: eighth-block area chart (`▁▂▃▄▅▆▇█`), 1/8-cell vertical precision, brighter toward the top edge; other series drawn as braille on top.
     - `hd`: half-block pixels (`▀`, fg = top pixel, bg = bottom pixel) with 4×4 supersampled anti-aliased lines, a glow pass and a gradient fill. Smooth edges, but only 1×2 pixels per cell, so it looks chunky.
     - `sextant`: 2×3 solid sub-cells (Unicode 13 legacy computing); bolder and less dotted than braille.
   - Explored: a draw-in animation (series grow up from the axis over 650ms, ease-out) when a pane's data first arrives.
   - Explored (data rules, as built):
     - Grain per preset range, matching the Azure portal's automatic grain so a point means the same thing at any terminal width: 15m → 1 min, 1h → 1 min, 4h → 5 min, 1d → 15 min, 7d → 1 h, 30d → 6 h.
     - Grain for a zoomed window: the finest of 1 min, 5 min, 15 min, 30 min, 1 h, 6 h, 12 h, 1 day that gives at most 240 points. The zoomed window starts at a grain boundary.
     - The end of a preset range is now, truncated to the minute. Trailing buckets with no data yet are trimmed so lines don't dive to 0.
     - Split series are keyed by status class (`1xx`–`5xx`, other values as `None`), so 2xx/4xx/5xx keep their colors.
     - Decided (#32): a split is a status split only when every value reads as a status class (`2xx`, `4XX`, `0xx`, case ignored) or is empty or `None`; those keep the keying above. Any other split (region, API, availability test, an exact response code such as `200`) is a value split, decided from the values, not the dimension's name: one series per value, labeled with the value (an empty value is `None`). The 5 largest values by total over the range get their own line; any beyond 5 are summed into one muted `other` line. Colors come from the pane's theme, so `C`, disco and the pane's `theme:` change them: the largest series sits at the back, filled with the theme's gradient; the rest are flat colors spread along the gradient from its top color down to about a third of the way up, in order of size; `other` is a muted mix of the gradient's middle and the dim text color. The legend lists value series largest first.
     - Y-axis: 0-based, 4 round steps (step = 1, 2, 2.5, 5 or 10 × a power of ten) with the top at least 2% above the max, like Azure. Labels drop trailing `.0` (`200k`, `1.5M`).
     - Numbers: `1.23B`, `4.56M`, `7.8k`, else whole numbers.
     - Tooltip: the hovered time, each visible series' value, and the grain (`5m`, `1h`, `1d`).
     - Auto-refresh every 60s for preset ranges only; a zoomed window is fixed and doesn't refresh.
   - Decided: aggregations `sum`, `avg`, `min`, `max` and `count` (mapped to Azure's Total, Average, Minimum, Maximum and Count). The caption shows the aggregation (`RequestCount (sum)`).
   - Decided: units come from Azure (the unit the metric reports: count, milliseconds, percent, bytes, bytes per second, seconds); a pane can override with `unit:`. Values and axis labels are formatted for the unit (`182 ms`, `1.2 s`, `99.5%`, `3.4 MB`, `12k`).
   - Decided: the y-axis starts at 0 for counts, sums and bytes. For `avg`, `min` and `max` of time and percent metrics (latency, CPU), the axis fits the data's range with round steps instead of starting at 0; percent axes never go below 0 or above 100.
   - Open: percentiles (p95) where Azure offers them.
   - Decided (#65): the themes' general warning and error colors are the new `Warn` and `Crit` colors (component 7); 4xx/5xx stay the status colors.
   - Decided (#35): **line charts from KQL.** A `line` pane takes a `logs` query.
     - The grain reaches the query as a KQL variable: before running any logs query, the azure connector puts `let _grain = <grain>;` in front of it (with `_start` and `_end` since #99: see the connector contract) (a KQL timespan, for example `5m`), using the window's grain (the preset grains above, or a zoom's grain). The query writes `bin(TimeGenerated, _grain)`. So zoom refetches at a finer grain automatically, the cache key stays the query plus the window, and the query still pastes into the portal once `_grain` is defined. A user's own `let _grain` comes after termetry's, so theirs wins.
     - Only a query that uses `_grain` is a time series: the connector returns such a frame as `series-long` with its grain (any other as `table`). A query that bins by a literal (`bin(TimeGenerated, 5m)`) has no grain, and the pane shows `this line pane can't show this data: it isn't a time series: bin the time column by _grain`. termetry never guesses a grain from row spacing.
     - Columns: the first datetime column is time; every number column is a series; every string column is a split, its values joined `a, b` as series labels; bool columns are ignored; a `dynamic` column (`make-series` output) is rejected with `use summarize … by bin(TimeGenerated, _grain)`. Rows with the same time and labels are summed. The grid starts at the window start truncated to the grain; trailing empty buckets are trimmed as for metrics. Missing buckets are 0 for count and sum aggregations; for others, the last value carries forward so an average doesn't dive to 0.
     - With more than one number column and a split, series are keyed and labeled `<column> · <value>`.
     - Aggregation from the column name: `count_` is count, `sum_*` sum, `avg_*` avg, `min_*` min, `max_*` max, `percentile*` avg. Any other name is treated as `last`: the legend shows the last value and the axis isn't forced to 0. Units come from `fields:`.
     - Row cap: a logs query that uses `_grain` gets `| take 10000` instead of 200; when hit, the caption ends `(truncated)`.
     - Turning rows into series is shared code (a frame pivot), run by the app's prepare step for every widget that wants a series (since #109: see Preparing frames); `heatmap` reads the rows itself. The connector returns the raw rows, so a `table` pane over the same query still shows rows.
     - The agent's `test_query` defines `_grain` the same way (from its range) and, for a query that uses it, reports whether it fits a line chart (time, values, split, points and series, or the reason it doesn't). The same code builds the `let` for panes and `test_query`.
     - Statuses and colors follow #32 unchanged; zero rows show `no data for this range`.
   - Decided (#37): **several series in one chart.**
     - Series come from `queries:` (a list). A query may set `label:`, an termetry key like `connection`, not sent to the connector and not part of the cache key. Without a split the series is named by its label; with a split, `<label> · <value>`.
     - Without `label`, a series whose name collides with another's gets the query's short name (for azure, the resource name) appended, then `#2` if it still collides.
     - Series are laid on one shared time grid (padded, not cut to the shortest); each keeps its own aggregation for its legend value; `other` only merges series from the same query's split. A status split keeps its status colors when it is the chart's only split. Colors otherwise follow #32 across all series.
     - One y-axis. Series with different units are drawn on it, labeled with the first series' unit.
     - Decided (#94): **isolating series.** Clicking a legend entry shows only that series; clicking it again, while it's the only one shown, shows all. Shift-, ctrl- or alt-click adds or removes one series (terminals that keep shift-click for text selection pass ctrl-click); hiding the last visible one shows all. With the pane selected and two or more series, `f` cycles all → the first legend entry alone → the next → … → all. Hidden series stay in the legend, dimmed (swatch, name and value faded toward the background), so they can be clicked back; they aren't drawn, don't set the y-axis, `peak`, last-value tags or threshold rules, and are left out of the tooltip. Colors don't change, and when the filled series is hidden the first visible one fills. A legend click selects the pane and is never a drag or a double-click. `esc` shows all again, right after cancelling a drag and before leaving full screen. Header hints: `f one series`, or `f next series` and `esc all series` while isolated. Isolation is per pane, session only (never in the file), and kept across refreshes, ranges and zooms; a key with no series is ignored. Entries the legend row has no room for can't be clicked; `f` still reaches them.
     - **Threshold lines**: when a drawn field has `thresholds` (component 9), its `warn` and `critical` values draw as dotted horizontal rules (braille, every other dot) in the theme's `Warn` and `Crit` colors dimmed about 50%, behind the series and over the fill, in every style (over `pixels` too). Each has a dim value tag in the right gutter (`1 s`); a last-value tag wins a collision. Thresholds don't stretch the y-axis: a rule above the axis isn't drawn, and its tag sits at the top edge with `↑`. Thresholds from `defaults` and matching overrides are deduplicated by value and have no legend entry. When a series' last value is at warn or critical, its legend value and last-value tag take that color; the line keeps its color.
     - Batching metrics requests (`metrics:getBatch`) across panes is a loader optimization, tracked separately.
   - Research: terminal chart libraries all build on the same few techniques. Braille 2×4 is the default nearly everywhere (ntcharts, Pulse, ploot, termplot-rs, pi-sysmon). Pulse smooths with Catmull-Rom splines. UnicodePlots.jl offers octant canvases (Unicode 16, 2×4 solid). ntcharts and superlighttui fall back to half-blocks. ntcharts and TuiMon render real pixels through the Kitty graphics protocol, which Ghostty, Kitty and WezTerm support (Ghostty 1.4 covers the full spec).
   - Explored: `pixels`, a Kitty graphics image at the terminal's real cell size. It has an anti-aliased stroke built from a distance field, a Gaussian glow and a gradient fill with a soft top edge. It sits under the text layer (z=-1), so axes, tags, the crosshair and the tooltip stay as text. The escapes ride inside Bubble Tea's frame: each image is transmitted when its content changes (not on hover) and re-placed per frame, cropped when partly scrolled away; off-screen images are deleted. Images render in the background (only panes on screen), so keys never wait on rasterizing. Decided (#33): when a pane's size changes (full screen, the chat opening, a terminal resize), the old image is never stretched over the new area: the plot area stays blank, with axes, labels, legend and tags drawn at once as text, until the right-size image lands (about 45 ms for a half-width pane, up to 250 ms full screen at retina size). An image of the same size with older data or colors stays up until its replacement is ready. All transmits, placements and deletes ride on the header row with absolute cursor moves, because Bubble Tea skips unchanged lines and re-sending an image drops its placements (this made lines vanish in disco mode until a pane was selected). Text panels drawn over a chart (the `?` fly-out and the hover tooltip) cut holes in the image placement, so they read as solid instead of showing the chart through their background. It's detected from the environment (`-pixels auto|on|off`) and falls back to `blocks` elsewhere (see Terminal support below; the prototype falls back to `hd`). Cost is about 200 KB per pane image at retina size, resent only on change.
   - Terminal support (decided for the prototype):
     - All styles need truecolor and at least 100×18 cells; smaller terminals show "terminal too small".
     - `pixels` needs the Kitty graphics protocol. `-pixels auto` turns it on when any of these is set: `KITTY_WINDOW_ID` (any value), `TERM=xterm-kitty`, `TERM=xterm-ghostty`, `TERM_PROGRAM=ghostty`, `TERM_PROGRAM=WezTerm`, `TERM_PROGRAM=rex`. `-pixels on` forces it; `-pixels off` disables it.
     - Verified working: Ghostty, Rex (Ghostty's team, built on libghostty; reports `TERM=xterm-256color TERM_PROGRAM=rex`). Expected from the protocol: Kitty, WezTerm.
     - No pixels (falls back to `blocks`): VS Code's terminal (xterm.js), Terminal.app, iTerm2, Windows Terminal, and inside tmux. A Sixel or iTerm2-image backend could cover VS Code and iTerm2 but would need overlays rendered into the image; not built.
     - Cell pixel size comes from the tty (`TIOCGWINSZ`); images are sized to the real cell size.
     - `sextant` needs fonts with Unicode 13 legacy-computing glyphs.
   - Decided: `pixels` is the default where the terminal supports Kitty graphics; everywhere else the default is `blocks`.
   - Decided: the style can be set three ways, most specific first: a pane's `style` key in the dashboard file, the dashboard's `style` key, then the `-style` flag; with none set, the default above applies. The `s` key stays and cycles styles live without changing the file: first `as set` (each pane's resolved style, the start state), then `mixed` (a different style per pane, for comparing), then each style on every pane; the header shows which (`as set`, `mixed` or the style name). Resolution order: the `s` mode when it isn't `as set`, then the pane's `style`, the dashboard's `style`, the `-style` flag, then the default. A pane set to `pixels` in a terminal without Kitty graphics falls back to `blocks`, and its title says so.
   - Decided: all six styles ship (`pixels`, `blocks`, `hd`, `glow`, `braille`, `sextant`); `s` cycles through them. (Superseded by #154, below.)
   - Decided (#154, replaces the three decisions above on choosing a style): charts have one look, chosen by the terminal: `pixels` where it supports Kitty graphics, else `blocks` (eighth-block areas with braille lines for unfilled series). There is no choice: the dashboard and pane `style:` keys, the `-style` flag, the `s` key (with `as set` / `mixed` cycling, its header hint and its fly-out row) and the agent's `style` parameters are removed, and line pane titles no longer name a style (not even the `pixels (no kitty graphics → blocks)` fallback). `-pixels auto|on|off` stays, to force images or text. The `hd`, `glow`, `braille` and `sextant` renderers are deleted (braille survives only as the line layer inside `blocks`), with their goldens. Removing the keys raised the file format to version 2 (Versions, #108). The other widgets' pixels paths (bar, pie, heatmap) now follow the terminal the same way. `s` is free.
   - Open: other chart types (see Pane types).

5. **Table pane**

   A pane that shows the rows of a KQL query. It follows the shared pane contract (see Pane types); this is what is specific to tables.

   - **Data**
     - Source: a KQL query run against one resource through the resource-centric Log Analytics API (no workspace ID). Explored with APIM: `AzureDiagnostics | project TimeGenerated, url_s, responseCode_d, DurationMs | sort by TimeGenerated desc`.
     - The view's time range (preset or zoom) is the API timespan; the query doesn't need its own time filter.
     - Row cap: `| take 200` is appended, so a terminal never pulls thousands of rows.
     - Refetches with the rest of the dashboard: range change, zoom, `r`, 60s auto-refresh.
   - **Layout**
     - Explored as a full-width row below the 2×2 chart grid, with the hotkey number after the charts.
     - Title: `table · <title> · <resource name>`.
     - Footer: `logs · <table> · N rows`, then `(newest 200)` when the cap was hit, then `sorted by <column>` or `query order`.
     - A header row (dim bold, KQL type suffixes dropped: `url_s` → `url`) with a hairline rule under it, then the rows, zebra-striped with a faint band.
     - Column widths: fixed columns (times, numbers) size to their content plus room for a sort arrow; text columns share the remaining width, but never wider than their longest value. Columns are separated by 3 spaces.
   - **Column kinds**: columns are generic, so any query works. How each column renders is picked from its type and name:

     | Kind | Picked when | Rendering |
     |---|---|---|
     | time | type `datetime` | Local time, dim: `3:04:05 PM`, or `Jan 2 3:04:05 PM` when the range is over 20h |
     | status | name contains `responseCode` or `statusCode`, or is `resultCode` | Right-aligned, bold, colored by class: 2xx theme start color, 3xx cyan, 4xx and 5xx the theme's 4xx/5xx colors, other slate |
     | duration | name contains `duration` or ends in `ms` | Right-aligned value plus a 12-cell gradient meter: per-cell gradient color, eighth-block partial cell, dim `·` track, scaled to the largest value loaded. Blank when the row has no value (real APIM rows often have no `DurationMs`) |
     | number | type `int`, `long`, `real` or `decimal` | Right-aligned, bright; whole numbers without decimals, others to one decimal |
     | text | anything else | Left-aligned, truncated with `…`. URLs show only the path and query (the host is the same on every row) |

   - Decided (#38): columns format through the shared field settings (component 9); there are no table-only options.
     - `number` and `meter` cells format by `unit` and `decimals` (`3.4 MB`, `99.52%`, `1.2 s`); a string that parses as a number is formatted too, one that doesn't shows as is.
     - With `thresholds`, a `number` value at warn or critical is drawn in the theme's `Warn` or `Crit` color; a `meter` keeps its gradient when ok and turns flat warn or critical at that level. Only the value and meter are colored, never the row.
     - A meter scales from `min` (default 0) to `max` (default the largest value loaded). Every value at or below `min` draws an empty track.
     - A `unit` on a text column and thresholds on a time column are ignored. Name inference (status, duration) stays as decided in #57; choosing, ordering and naming columns stays with KQL (`project`, `project-rename`).

   - **Scrolling rows**
     - When rows don't fit, the table scrolls on its own, separately from the page.
     - With the table selected: `↑↓`/`j k` one row, `pgup`/`pgdn`/space one page, `g`/`G` top and bottom. These keys act on the table instead of the page; the header hint reads `↑↓ rows`.
     - The mouse wheel over the table scrolls its rows (3 at a time) and passes to the page scroll once the rows reach either end.
     - The bottom border shows `a–b of N`, and a thumb on the right border shows the position.
     - The row offset is kept across refreshes (clamped to the new row count) and reset to the top when the sort changes.
   - **Sorting** (client-side, over the rows loaded)
     - With the table selected, `o` moves the sort to the next column, and after the last column back to the query's own order. `O` reverses the current sort. Header hint: `o sort`.
     - Clicking a column header sorts by it (and selects the table); clicking it again reverses. Header clicks never trigger full screen, even when quick.
     - A new sort column starts descending for numbers and times (biggest, newest first) and ascending for text. Missing values sort last either way.
     - The sorted header shows `▲`/`▼` in the theme's mid color. The sort is kept across refreshes and range changes.
     - Because the query is capped, sorting reorders only the newest 200 rows; "slowest first" means slowest of those.
   - **Selection and full screen**: same as other panes. `]` reaches the table in file order; `enter` or double-click shows only the table, filling the view, with the breadcrumb `termetry › requests › <title> · <resource name>`. The table is hidden while a chart is full screen.
   - **States**: loading (`loading <range> from Log Analytics…`), no rows (`no rows; is diagnostic logging on for <resource name>?`), error, and a failed refresh that keeps the last rows and shows `refresh failed` above them.
   - Open:
     - Server-side sorting: re-query with `| sort by <column>` so a sort covers the whole range, not just the newest 200 rows.
     - Selecting a row and acting on it (details view, syncing with the chart crosshair by time).
     - Aggregated tables (top-N by count, p95 by operation), inline sparklines and meters per row, filtering.

6. **Interaction & inspection**
   - Explored: a mouse-hover crosshair synchronized across panes, point markers, and a tooltip with the time, per-series values and the grain.
   - Explored: `i` toggles the inspection UI (crosshair, markers, tooltip) off and on; the header shows `i inspect off` while it's off.
   - Explored: drill-down as full-screen drill-in (see Navigation).
   - Open: keyboard-driven crosshair, click to pin.

7. **Theme & visual language**
   - Explored: an owned dark navy background; a blue → violet → vibrant red gradient; distinct status colors (2xx blue, 4xx magenta, 5xx red, None slate); rounded boxes with inset titles and captions; a hairline grid; the selected range highlighted in red in the header.
   - Explored: a per-pane theme (gradient plus 4xx/5xx colors) so many themes can be compared at once; 10 curated themes (ember, aurora, sunset, synthwave, forest, glacier, fire, grape, mint, gold); `c` random vivid gradients (hex range shown in the title); `C` back to curated; `d` disco mode rerolls random themes every 625ms.
   - Rejected: all 10 curated themes. The current ember theme stays the default for now.
   - Decided: ship a few named themes. A dashboard picks one with `theme:`, and a pane can override it with its own `theme:`. Ember is the default.
   - Decided: disco mode (`d`) ships: it rerolls random vivid themes on every pane every 625ms until pressed again; it never changes the file.
   - Decided (#47): disco ball mode on `b`, an easter egg: it is left out of the `?` fly-out, the README and the key map table above. It is a pixelated mirror ball (half-block pixels, 6 to 14 cells wide with the pane; decided in #88, 25% smaller than first built) hanging on a cord from the top border of the first `line` pane in the file, right of center. It hangs only in a `line` pane: stat, bar, pie, heatmap, table and text panes are skipped, and with no line pane there is no ball, though the light (beams and sparkles, thrown from the top of the dashboard, right of center) still shows and `b` still toggles. It stays pinned there: selecting or full-screening another pane doesn't move it, and while another pane is full screen the ball and its light are not shown. The ball spins about its vertical axis (silver tiles, light from the upper left, tiles flashing white or a disco color as they turn into the light). Its light covers the whole dashboard: six faint colored beams turning with the ball, and sparkles (`·` `+` `✦`) drifting and twinkling over every pane, only on empty cells and chart gridlines (never data, text or box borders). The `?`, history and chat panels draw over the light; `pixels` charts are cut around the ball (beams don't tint images; sparkles show over them). Decided (#91): the ball and disco mode are independent. `b` toggles only the ball and its light: charts keep their colors and there's no DISCO badge. `d` toggles only disco (theme rerolls and the badge). Press both for both; each key turns off only its own mode. One 625ms beat drives the ball's tile flashes and disco's rerolls while either is on. It animates at about 30fps only while the ball is on. `c` turns both off.
   - Decided: random colors on `c` are dropped (prototype-only).
   - Decided: truecolor only (see Platforms & requirements).
   - Decided: nine named themes ship: ember (the default), tide, dusk, lagoon, neon, steel, copper, orchid and azure. They were picked from candidates shown on real charts in the prototype; all nine were kept.
   - The named themes (gradient bottom → mid → top, then the 4xx and 5xx colors):

     | Name | Gradient | 4xx | 5xx |
     |---|---|---|---|
     | ember (default) | `#3d7eff` → `#b04dff` → `#ff2a4d` | `#e063ff` | `#ff2a4d` |
     | tide | `#0fb5a6` → `#3fd9e0` → `#d6fbff` | `#ffb347` | `#ff4d6d` |
     | dusk | `#5b6cff` → `#e05aa8` → `#ffb38a` | `#ffd166` | `#ff3b3b` |
     | lagoon | `#2563eb` → `#14b8a6` → `#a3e635` | `#f59e0b` | `#ef4444` |
     | neon | `#22ff88` → `#00d4ff` → `#a855f7` | `#ffcc00` | `#ff2e63` |
     | steel | `#4a6fa5` → `#7fa7d9` → `#e6eefa` | `#f2b134` | `#ff5c5c` |
     | copper | `#b4532a` → `#e08d3c` → `#ffd6a0` | `#c084fc` | `#ff4d4d` |
     | orchid | `#7c3aed` → `#d946ef` → `#f9a8d4` | `#fbbf24` | `#f43f5e` |
     | azure | `#0078d4` → `#50e6ff` → `#e3f6ff` | `#ffb900` | `#e81123` |
   - Decided (#65): every theme also has a `Warn` and a `Crit` color, used for threshold levels in every widget. They equal the theme's 4xx and 5xx colors, except ember and copper, whose 4xx colors are purple: ember's warn is `#ffb020` and copper's `#ffc857`. Disco derives warn and crit as it derives 4xx and 5xx.
   - Decided: `c` (`C` before #54) cycles the named themes live across the whole dashboard, in the order above, and the header shows `theme: <name> n/9`. It doesn't change the file; the dashboard's `theme:` sets the starting theme. (`C` was "curated themes" in the prototype; random colors on `c` stay dropped.)
   - Open: light mode.

8. **Layout**
   - Explored: header / panes (the footer was removed when hints moved to the header); graceful truncation at narrow widths (legend priority, axis-label priority over the timezone, clipped titles and captions).
   - Explored: a grid of two columns when the pane area is at least 100 columns wide, otherwise one; a short last row spans the full width. Tried 2×2 and 2×5 grids. Current layout: a 2×2 chart grid (Front Door, APIM, Front Door, APIM) plus a full-width log table as the third row; all three rows share the height equally, or scroll when that would drop below the minimum.
   - Decided (outer spacing, #10): a blank row between the header and the first pane row; one blank column at the left and right screen edges (the right one holds the scrollbar); a two-column gap between side-by-side panes; a blank row between pane rows. The gaps come out of the space the rows share, so rows still fill the screen. Full screen uses the whole area below the header with no margins.
   - Explored: a minimum pane height (16 rows). Rows fill the screen when they fit; otherwise each row is fixed (two per screen) and the pane area scrolls. Short panes drop their spacer rows.
   - Learned: shrinking 10 panes into one screen makes the charts useless; scrolling keeps them readable.
   - Decided (#31): **fractional widths.**
     - A pane's `width:` is `1/4`, `1/3`, `1/2` (the default), `2/3`, `3/4` or `full`. Any other value is an error listing these. Files with no width or `width: full` lay out exactly as before.
     - Panes are packed into rows in file order: a row closes when the next pane would take it past the full width; `full` always has a row of its own. A row that isn't full stretches its panes in proportion to fill the width (generalizing "a short last row spans the width"). Example: `2/3` then `1/2` closes the row after the `2/3` pane, which stretches to full.
     - Narrow screens: before packing, each pane's fraction is widened one step at a time (`1/4 → 1/3 → 1/2 → 2/3 → full`) until the pane is at least its widget's `MinWidth` (component 3) at the current pane-area width. With the 48-column minimum, line and table panes go to one per row below 100 columns, as today, while `1/4` stat tiles stay side by side. Widening is never saved.
     - Heights: a row whose panes set `height:` takes the largest. A row with no `height:` in which every widget's `MinHeight` is under 16 is a compact row: it takes the largest `MinHeight` of its panes plus the box padding's 2 rows (#144: 9 for a row of stats, 12 for bars, pies and heatmaps; a text pane its fitted height, which counts the padding) and doesn't share the screen. Every other row shares the screen; when that would leave a row below the largest `MinHeight` of its panes, rows are fixed at that height and the pane area scrolls. A shorter widget in a taller row is centered vertically.
     - The spacing (#10) applies between every pair of panes in a row. Pane order, `]` / `[` and the hotkey numbers stay in file order. Full screen is unchanged.
     - The agent's pane schema lists the widths and says fractions pack left to right in file order ("three in a row" is three consecutive `1/3` panes).

9. **Configuration**
   - Prototype-only: resource IDs passed by flags or environment variables (`-afd`/`TERMETRY_AFD`, `-apim`/`TERMETRY_APIM`), and the hardcoded panes.
   - Draft: one YAML file per dashboard, describing what the prototype builds by hand:

     ```yaml
     name: edge-prod              # header breadcrumb; also the file name (edge-prod.yaml)
     range: 4h                    # default range: 15m, 1h, 4h, 1d, 7d or 30d
     theme: ember
     panes:
       - title: front door
         type: line
         metric:
           resource: /subscriptions/<sub-id>/resourceGroups/<rg>/providers/Microsoft.Cdn/profiles/<profile>
           name: RequestCount
           aggregation: sum
       - title: apim
         type: line
         metric:
           resource: /subscriptions/<sub-id>/resourceGroups/<rg>/providers/Microsoft.ApiManagement/service/<name>
           name: Requests
           aggregation: sum
           split: GatewayResponseCodeCategory
       - title: apim requests
         type: table
         width: full              # span the whole row
         query:
           resource: /subscriptions/<sub-id>/resourceGroups/<rg>/providers/Microsoft.ApiManagement/service/<name>
           kql: |
             AzureDiagnostics
             | project TimeGenerated, url_s, responseCode_d, DurationMs
             | sort by TimeGenerated desc
     ```
     - Decided (layout): panes flow in order into the grid (two columns when wide enough); `width: full` gives a pane its own row, which is what the table does now; an optional `height:` (rows, at least the 16-row minimum) fixes a pane's height, otherwise rows share the screen.
     - Decided (aggregations): written short in the file: `sum`, `avg`, `min`, `max`, `count`; an optional `unit:` overrides the unit Azure reports.
     - A JSON Schema for the file is the contract for validation, the agent's edits and editor completion.
     - Validation runs on load and on every hot reload; an invalid file keeps the last good dashboard on screen and shows the error in the header.
     - Every saved change (by hand or by the agent) is kept in a local history, which is what `u` undoes.
     - Decided: a pane whose resource ID is still a `<placeholder>` fetches nothing and shows `fill in this pane's resource ID in the dashboard file`; `termetry validate` lists such panes and still exits 0. (#57 widens this to any placeholder in a query or connection; see the #57 keys below.)
     - No secrets live in the file; resource IDs are not secrets but example files use placeholders.
   - Decided: `termetry <name>` looks for `<name>.yaml` in the current folder first, then in `~/.config/termetry/dashboards/` (on Windows, `%APPDATA%\termetry\dashboards\`). A path to a file also works. Teams can keep dashboards in a repo; personal ones live in the config folder.
   - Decided: per-pane `style` and `theme` keys (see Chart styles and Theme), plus a dashboard-level `style`. (#154 removed both `style` keys.)
   - Decided: the draft keys above are the file format for the first release (`name`, `range`, `theme`, `style`, `panes` with `title`, `type`, `width`, `height`, `style`, `theme`, `metric` {`resource`, `name`, `aggregation`, `split`, `unit`} or `query` {`resource`, `kql`}). Unknown keys are errors.
   - Decided (#44): the file format changes for widgets and connections, before the first release. A pane's data is `query:` (or a list, `queries:`) naming a connection and that connector's query fields; widget settings go under `options:`; field settings under `fields:`. Named connections are declared in a top-level `connections:` map or in `settings.yaml` (shared across dashboards); an `azure` connection always exists. Today's `metric:` and `query:` {`resource`, `kql`} keys are upgraded when a file is loaded, and the agent and history save the new form, so existing files keep working. Example:

     ```yaml
     connections:
       ops-logs: { type: azure, workspace: <workspace resource ID> }   # #34
     panes:
       - title: apim
         type: line
         query: { kind: metrics, resource: <resource ID>, metric: Requests, aggregation: sum, split: GatewayResponseCodeCategory }
       - title: errors by api
         type: table
         query: { connection: ops-logs, kind: logs, kql: "ApiManagementGatewayLogs | where ResponseCode >= 500 | summarize count() by ApiId" }
         fields: { overrides: [ { match: count_, unit: count } ] }
     ```

     The shape above is fixed; the keys are decided below (#57), with more field-setting keys for #65.
   - Decided (#57): the keys of the new format.
     - **Queries.** A metrics query is `{ connection, kind: metrics, resource, metric, aggregation, split }`; a logs query is `{ connection, kind: logs, resource, kql }`. `connection` is optional and defaults to `azure`; `aggregation` defaults to `sum`; `split` is optional. Unknown query keys are errors. The old `metric:` block's `name` becomes `metric`.
     - **Pane keys.** `title`, `type`, `width`, `height`, `style` and `theme` stay on the pane, because they apply to every widget. `options:` holds only a widget's own settings; `line` and `table` have none yet, so `options:` is accepted and empty for them.
     - **Connections.** In #57 they are declared only in the dashboard file's top-level `connections:` map (`name: { type: azure }`). An `azure` connection exists even when the map doesn't name one. Connections in `settings.yaml`, shared across dashboards, come with #34; when both declare a name, the dashboard file wins.
     - **Several queries.** `queries:` (a list) is accepted; `query:` is a list of one, and a pane has one or the other. A `line` pane draws every series from all its queries on one chart. A `table` shows one frame, so a table with more than one query shows the rejected-data message below. #37 designs combining queries further.
     - **Field settings.** `fields: { defaults: {…}, overrides: [ { match: <field name>, … } ] }`. An override applies to the field whose name matches exactly and wins over `defaults`. The keys are:
       - `unit`: the units the old `metric.unit` allowed (`count`, `ms`, `seconds`, `percent`, `bytes`, `bytes/s`, `count/s`). The old `metric: { unit: ms }` upgrades to `fields: { defaults: { unit: ms } }`.
       - `display`: `auto` (the default), `text`, `number`, `time`, `status` or `meter` (a value plus a gradient meter, today's duration column).
       - `mapping`: `http-status`, the one built-in mapping: values read as HTTP status codes or classes and colored 2xx/3xx/4xx/5xx from the pane's theme.
     - **Inference stays the default.** `display: auto` does what termetry does today: a table column named like a status code (`responseCode`, `statusCode`, `resultCode`) displays as `status` with `http-status`; one named like a duration (`…duration…`, `…ms`) as `meter`; a line split whose values all read as status classes is colored with `http-status`, and any other split is a value split (#32). So a file with no `fields:` key looks exactly as it does today; `fields:` overrides the guess per field.
     - **Titles and captions** come from the connection, not the widget: a connection describes a query with a short name for the title (for azure, the resource's name) and a caption (for azure, `Requests (sum) by GatewayResponseCodeCategory`, or the log table's name and row count as today). Widgets never read connector-specific keys such as `resource`. The text on screen doesn't change.
     - **Placeholders.** A pane whose query, or whose connection's settings, has any string value containing a `<placeholder>` fetches nothing and shows `fill in this pane's <placeholder> in the dashboard file` (naming the first one found, e.g. `<subscription-id>`). This replaces the resource-ID-only check; `termetry validate` lists such panes and still exits 0.
     - **Data a widget can't show.** When a pane's frames don't fit its widget, the pane shows `this <type> pane can't show this data: <reason>`, centered and dim like `no data for this range` (not in the error color: the query worked, the pane is set up wrong). Example reason: `2 queries; a table shows one`.
     - **Upgrading.** An old file (`metric:`, `query: { resource, kql }`) is upgraded in memory when it loads and is never rewritten just by loading; the next agent change, undo/redo or history restore saves the new form. `termetry validate` accepts both forms. `termetry new` writes the new form and `examples/sample.yaml` uses it. There is no separate migrate command.
   - Decided (#108): the file format has a version.
     - **The key.** A top-level `version:` holding a whole number, written first in the file. The current version is 2 (#154 removed `style:`; version 1 files are migrated by dropping it from the dashboard and every pane). Not `apiVersion`/`kind`: that would put the product's name in every file, and there is one kind of file.
     - **When it changes.** Only for a breaking change: a key renamed or removed, or a key's meaning changed. Adding a key doesn't change it. Each change adds one migration (version n to n+1) that rewrites the raw YAML before it is decoded, with a fixture pair and a test; the migrations run in order, so a file of any older version loads.
     - **No key.** A file without `version` is read as the current version, unless it uses the first format (a `metric:` block, or a `kql` query without a `kind`), which is version 0 and is migrated as #57 describes (the Upgrading rule above is migration 0 to 1), or it has a `style` key on the dashboard or a pane, which makes it version 1 (migration 1 to 2, #154). `version: 0` written in a file is an error; so is a value that isn't a whole number.
     - **A newer file.** A version above the one termetry reads is refused, without decoding the rest: `this file is version 3; this termetry reads up to version 2: upgrade termetry`. Hot reload keeps the last good dashboard, as for any invalid file.
     - **Saving.** Every save (the agent, undo/redo, history restore, `termetry new`) writes `version:` first with the current version. Loading never rewrites a file just to add it.
     - **Schema.** The JSON Schema's `$id` carries the version (`…/schema/v2/dashboard.schema.json`) and its `version` property is a `const` of it; a test keeps the version, the number of migrations and the schema in step.
     - **settings.yaml** accepts the same optional `version:` (current 1) and refuses a newer one with the same message. termetry never writes it. The data cache is not versioned this way: it is safe to throw away.
   - Decided (#65): more field-setting keys, shared by every widget:
     - `decimals`: 0–6; default automatic (today's formatting rules).
     - `min`, `max`: fix a scale (a meter, a bar, a heatmap's color range); default automatic. `min` must be less than `max`.
     - `unit` gains `ratio`: a 0–1 value shown as a percent.
     - `thresholds: { good, warn, critical }`. `good` is `low` (the default: higher is worse) or `high`. With `good: low`, a value at or above `critical` is critical, else at or above `warn` is warn; `good: high` reverses this (at or below). At least one of `warn` and `critical`; with `good: low`, `warn` must be less than `critical`, with `good: high`, greater. A missing or non-numeric value has no level.
     - Colors come from the theme only (component 7: `Warn`, `Crit`); a value with no level keeps its widget's normal color. The file never names colors.
     - An override replaces `thresholds` whole; other keys merge one by one, and `decimals: 0` is a real value.
     - A file without these keys renders exactly as before.
   - Decided (#34): **logs from a workspace.**
     - A logs query takes `resource` or `workspace`, not both. `workspace` is the workspace's ARM ID or its Workspace ID GUID: an address, not a credential (see Sign-in belongs to other tools).
     - A connection may set a default `workspace`: `connections: { ops-logs: { type: azure, workspace: <workspace ID> } }`. A logs query with neither key uses its connection's workspace; with none at all the error is `a logs query needs resource or workspace (or a connection with workspace)`. Metrics queries ignore it.
     - Application Insights (workspace-based) is queried by passing the component as `resource`; its tables are `AppRequests`, `AppDependencies`, `AppExceptions` and `AppTraces`. Classic Application Insights and `api.applicationinsights.io` are not supported.
     - Cross-workspace KQL (`workspace("…")`) works as written: it is the same read-only query, and Log Analytics enforces access.
     - `settings.yaml` gains `connections:`, the same shape as the file's, shared by every dashboard; when both declare a name, the dashboard file wins.
     - Describe: the title name is the workspace or component name (the first 8 characters for a GUID); the caption stays `logs · <table>`; a workspace with no rows shows `no rows for this range` (the diagnostic-logging hint is for resources).
     - The cache key of a query includes a hash of its connection's type and resolved settings, so two dashboards with a connection of the same name pointing at different workspaces never share cached data.
   - Decided (#39): **dashboard parameters.**
     - `parameters:` is an ordered list. Each has `name` (an identifier), `type` (`choice`, `text`, `subscription` or `resource-group`), an optional `label`, `choices` (required for `choice`), `default` (required for `text` and the discovered types; for `choice` the first choice), `subscription` (for `resource-group`) and `connection` (for the discovered types; default `azure`). Unknown keys are errors.
     - `${name}` in any string of a query, a connection's settings or a pane's `title` is replaced by the parameter's value; `$${` writes a literal `${`. A parameter may refer only to earlier parameters. An unknown `${x}` is a load error. The `<placeholder>` check runs after substitution, so a default of `<subscription-id>` asks to be filled in as usual. Titles must be unique after substitution.
     - A value must match `^[A-Za-z0-9._()\-]{1,90}$` (subscription GUIDs and Azure names), so no value can become KQL or path text, whether it came from a choice, `-param` or the agent.
     - `subscription` and `resource-group` list their choices from the connection (ARM `GET /subscriptions` and `GET /subscriptions/{id}/resourcegroups`, reads the guard already allows). A list that fails marks the parameter with `!` and keeps the default; a default missing from the list is still allowed.
     - Choosing: the header shows each parameter as a chip (`env prod`), left of the range tabs and clipped first. `p` opens a fly-out listing the parameters; `enter` opens one's choices with type-to-filter, `enter` applies, `esc` backs out. `-param name=value` (repeatable) sets a starting value, checked against the value rule and the choices.
     - Selections last for the session; they are never written to the file. Changing one rebuilds the panes that use it, keeps the zoom, and shows cached data first. Resolved values are part of every cache key, the stat previous window's included.
     - The agent: `get_dashboard` returns the parameters and their current values; `add_parameter`, `update_parameter` and `remove_parameter` edit them (removing one that is still referenced fails); pane tools accept `${…}` only for declared parameters; `test_query`, `list_metrics` and `list_tables` resolve `${…}` with the current values. The agent never changes the live selection. Remembering the last selection is for later.
   - Decided (#43): **sample dashboards.** Embedded samples: `edge` (today's `examples/sample.yaml`, still the default for `termetry new`), `webapp-sql` (App Service requests, response time and CPU; SQL DTU and deadlocks; a failed-requests table), `aks` (node CPU and memory, pod count, a container log table), `functions-servicebus` (executions and errors, active and dead-letter messages, an exceptions table) and `demo` (the demo dashboard). All use `<placeholder>` IDs and pass `termetry validate`, and every pane of every sample renders data in demo mode (a test). The chat's example requests are neutral (not tied to APIM).
   - Decided: a sample dashboard ships in the repo at `examples/sample.yaml`: the prototype's top two charts (Front Door `RequestCount` (sum) and APIM `Requests` (sum) split by `GatewayResponseCodeCategory`, side by side) and the APIM log table as a full-width row below them. Resource IDs are placeholders. `termetry new <name>` writes this sample as the starter file, and the phase 1 parity check runs it against real resources.
   - Decided: termetry's own state lives in the user state folder: `$XDG_STATE_HOME/termetry`, else `~/.local/state/termetry` (Windows `%LOCALAPPDATA%\termetry\state`). It holds the request audit log (`audit.log`), termetry's Copilot home (`copilot/`) and the dashboard history (one folder per dashboard, keyed by the file's absolute path; never next to the file). The data cache is separate, in the user cache folder (see component 14).
   - Decided: user settings (not per dashboard) live in `~/.config/termetry/settings.yaml` (Windows `%APPDATA%\termetry\settings.yaml`): the agent's `model` and the `sendData` opt-in.
   - Open: multi-dashboard features.

10. **Command line**
    - Decided commands:
      - `termetry <name or path>`: open a dashboard.
      - `termetry list`: show the dashboards it can find (current folder and config folder), with where each lives.
      - `termetry validate <name or path>`: check a file against the schema and exit non-zero on errors, without opening the dashboard (for CI).
      - `termetry new <name>`: write a starter dashboard file in the current folder (with placeholder resource IDs).
      - `termetry edit <name>`: open the file in `$EDITOR`; a running dashboard hot-reloads when it's saved.
      - `termetry audit`: print the path of the request audit log.
      - `termetry login`: sign termetry's Copilot agent in. It runs `copilot login` against termetry's own Copilot home (see Agent), not the user's `~/.copilot`.
      - Decided (#11): `termetry demo [sample]`: open the demo dashboard (`examples/demo.yaml`, embedded), or a named sample (#43), on built-in data. Unknown names list the samples. See Demo mode below.
      - Decided (#43): `termetry new [-from <sample>] <name>` writes that sample (default `edge`); an unknown sample lists the choices.
      - `termetry mcp <name or path>`: serve that dashboard's config tools over MCP on stdio, for an agent running outside termetry (bring your own agent). It opens no network port.
      - Decided (#106): `termetry version` (or the `-version` flag): print `termetry 0.1.0 (commit abc1234, built 2026-12-08)` and exit 0. See Releases.
    - Flags for opening a dashboard: `-pixels auto|on|off` (see Chart styles; `-style` was removed by #154), `-range <15m…30d>` to override the default range, `-model <name>` for the agent's model, and `-param name=value` (repeatable, #39).
    - Decided (#11): **demo mode** (`termetry demo`).
      - Data comes from a built-in demo connection used in place of every connection; it is not a connector type in the file format, the schema or the agent's guidance. It answers azure-shaped queries and ignores keys it doesn't know.
      - Deterministic: each value is a function of the query and the time bucket, never of the clock or a random seed, so refresh, zoom, the stat previous window and tests all see the same numbers. The newest bucket moves as time passes, and demo refreshes every 5s, so it looks alive.
      - Realistic shapes chosen from the metric name and split: counts and requests with a daily cycle and spikes; percentages, CPU and memory in 0–100; latency and duration in ms with a long tail; bytes; status-class splits at about 90/5/4/1% for 2xx/3xx/4xx/5xx; region names for region splits; `a b c` otherwise. Logs queries are read loosely from the KQL: `project` columns get values by name; `summarize … by X` gives one row per category; `summarize` with no `by` gives one row; `bin(TimeGenerated, _grain)` gives a time series; anything else a generic table. Placeholders don't block fetching; names show without the brackets, and captions say `demo data`.
      - Nothing touches Azure or disk: no sign-in, no Azure calls, no audit entries, an in-memory cache only, no history. The header shows a `demo` badge.
      - The agent works on an in-memory copy of the dashboard: edits apply live and `u`/`U` undo them, and everything is discarded when demo exits. Its Azure lookup tools (find resources, list metrics and tables, test a query) answer `not in demo`.
      - The demo dashboard shows every widget type but `text` with realistic variants (component 3). Decided (#86): no sample, the demo included, sets `style:`, so every chart takes the default (`pixels` where supported, `blocks` elsewhere). A test renders it at a fixed time, size, style and range and compares the screen with a golden file; it fails if any demo pane shows an error or `can't show this data`.
    - Decided (#106): **releases.**
      - **Version numbers.** Semantic versions tagged `v0.1.0`, starting at v0.1.0. termetry stays on 0.x until the dashboard file format is frozen; v1.0 means the file format is stable. On 0.x a release that raises the file format's version (see #108) raises the minor number; anything else the patch number. The app's version and the file format's version are separate numbers.
      - **The version line.** A release build stamps the version, the short commit and the commit date into the binary. A `go install …@v0.1.0` build reads the version from Go's build info; a build from a git checkout shows `dev` with the commit and its date, and `modified` when the tree had uncommitted changes. A part that isn't known is left out (`termetry 0.2.0`). termetry never checks for updates or contacts anything to learn the latest version.
      - **Builds.** GoReleaser builds macOS, Linux and Windows on amd64 and arm64: six static binaries (`CGO_ENABLED=0`, `-trimpath`, file times from the commit, so a tag always builds the same bytes). Archives are `termetry_<version>_<os>_<arch>`, tar.gz (zip for Windows), with the README and LICENSE.
      - **Install channels at launch.** GitHub Releases (archives, `checksums.txt`, its signature bundle and SBOMs); Homebrew, `brew install neilpeterson/tap/termetry`, a cask in `neilpeterson/homebrew-tap` (macOS and Linux); Scoop, `scoop bucket add neilpeterson https://github.com/neilpeterson/scoop-bucket` then `scoop install termetry`; and `go install github.com/neilpeterson/termetry/cmd/termetry@latest`. The tap and bucket have generic names so other tools can share them. The binary isn't signed by Apple, so the cask clears the macOS download quarantine flag after install.
      - **Supply chain.** cosign signs `checksums.txt` keylessly with the release workflow's GitHub identity (a `checksums.txt.sigstore.json` bundle; no key exists to store or rotate); GitHub build provenance is attested for every archive; syft writes one SBOM per archive. SECURITY.md gives the commands to verify a download.
      - **Release notes.** GitHub's generated notes, from the titles of the merged PRs, grouped by the PR's label (`.github/release.yml`: Features `enhancement`, Fixes `bug`, Documentation `documentation`, everything else Other changes). A PR takes its issue's `bug` or `enhancement` label. There is no `CHANGELOG.md`.
      - **How a release happens.** The maintainer tags `main` and pushes the tag (`git tag v0.1.0 && git push origin v0.1.0`). `.github/workflows/release.yml` runs CI's checks, then GoReleaser publishes the release (published, not a draft; a tag with a pre-release suffix such as `-rc.1` is marked a pre-release) and updates the tap and the bucket, then the provenance is attested. Pull request CI runs `goreleaser check` and a snapshot build (nothing signed or published), so a broken release config fails on the PR, not on the tag.
      - **Credentials.** The workflow signs in to GitHub with its own token and to Sigstore with its GitHub identity. The tap and the bucket are written through a GitHub App the maintainer owns, installed on only those two repos with Contents read and write: each run gets an installation token for them (`actions/create-github-app-token`) that lasts an hour and is revoked when the job ends. Stored: the app's client ID (an Actions variable, `RELEASE_APP_CLIENT_ID`) and its private key (an Actions secret, `RELEASE_APP_PRIVATE_KEY`). No personal token is stored, nothing expires, and the tap's commits show as the app's bot. Rejected: a fine-grained personal token (tied to one account and expires, leaving the tap stale until renewed); deploy keys (one secret per repo).
      - Later, each its own issue: winget (every release is a review PR on Microsoft's repo), .deb and .rpm packages, container images, and Apple signing and notarization (an Apple developer account), which would let the cask drop the quarantine step.
      - Rejected: GPG or a stored cosign key (a key to keep safe); a hand-written changelog; a release started from a button rather than a tag; a Homebrew formula (GoReleaser now writes casks).

11. **Platforms & requirements**
    - Decided: macOS (Apple silicon and Intel), Linux (including WSL and cloud shells) and Windows (Windows Terminal).
    - Decided: a truecolor terminal at least 100×18 cells. Smaller terminals show `terminal too small`.
    - Pixels need Kitty graphics (see Terminal support); Windows Terminal doesn't have it today, so Windows uses `blocks`.
    - Cell pixel size is read from the tty on macOS and Linux; where it can't be read, pixels are off.
    - Open: performance targets (time to first paint from cache, time to fresh data), a test strategy.

12. **Data sources**
   - Explored: Azure Monitor Metrics, read-only (Front Door `RequestCount`; APIM `Requests` split by `GatewayResponseCodeCategory`); several subscriptions; fixed Azure-style grains per range, with screen-independent values that match the portal.
   - Explored: Log Analytics KQL through `azlogs.Client.QueryResource` (resource-centric query: a read-only POST to the Log Analytics query API scoped to the resource ID, using the resource's diagnostic settings, so no workspace ID is configured). Timespan from the view; row cap appended.
   - Endpoints used (all reads): Azure Monitor metrics list `GET {resourceId}/providers/Microsoft.Insights/metrics` on ARM; Log Analytics `POST https://api.loganalytics.io/v1/{resourceId}/query`. The agent's discovery tools (component 15) add metric definitions `GET {resourceId}/providers/Microsoft.Insights/metricDefinitions` on ARM and Resource Graph `POST https://management.azure.com/providers/Microsoft.ResourceGraph/resources`; both were already within the guard's allowlist, so it didn't change.
   - Decided: workspace-scoped queries (#34, component 9) and KQL charts (#35, component 4).
   - Open: metric batching across panes, other resource types.

13. **Authentication**
    - Explored: Azure CLI credential (reuses `az login`).
    - Draft (error handling): errors show inside the affected pane, never as a crash, and the rest of the dashboard keeps working. Each error says what to do:
      - Not logged in or token expired: `not signed in to Azure: run az login`.
      - No access to a resource (403): `no read access to <resource name>`.
      - Resource or metric not found (404 / bad metric): `not found: <resource or metric>`.
      - Throttled (429): back off using the `Retry-After` header and keep showing the last data with `refresh delayed`.
      - Network failure or timeout (45s per request): keep the last data and show `refresh failed`.
      - Query returns nothing because diagnostic logs aren't sent to Log Analytics: `no rows; is diagnostic logging on for <resource>?` (shown when a range has zero rows).
    - Decided: credentials only ever come from the user's own tools (see Sign-in belongs to other tools); termetry adds no credential types of its own.
    - Open: tenant/subscription selection.

14. **Data loading & refresh**
    - Explored: concurrent fetch per pane, a 60s auto-refresh for live ranges, an in-memory cache per range, keeping old data and showing an error when a refresh fails, and trimming empty trailing buckets.
    - Decided: a disk cache with stale-while-revalidate. On launch, each pane draws its last cached data at once (marked with when it was fetched), then refreshes in the background and redraws when fresh data lands. The cache holds data only, never tokens or credentials, and lives in the user cache folder (`~/.cache/termetry` on Linux, `~/Library/Caches/termetry` on macOS, `%LOCALAPPDATA%\termetry` on Windows).
    - Open: cache size limits and expiry, rate limits, incremental refresh (fetch only the newest buckets).

15. **Agent (chat-driven dashboards)**
    - Idea: an in-TUI chat pane where a model creates, updates and rearranges dashboards by editing the config file; the dashboard hot-reloads.
    - Leaning: the config file plus a JSON Schema is the contract; the agent edits through schema-validated tool calls rather than rewriting the whole file; it is grounded with read-only discovery tools (Resource Graph, metric definitions, Log Analytics schemas); there is a diff preview with accept or reject, and undo through config history.
    - Discovery: the agent can find resources that were not specified (for example "chart my APIM 5xx"), through read-only tools, and add them to the config.
    - Explored (mock, not connected; its `y`/`n` approval card is replaced by apply-at-once, see below): a chat panel on the right (`/` opens, about 30% of the width; the dashboard shrinks or stacks to fit). A turn shows the user message, a thinking spinner, tool-activity lines (spinner, then ✓), a streamed reply, then a proposed-change card with `~ - +` lines; `y` applies, `n` discards, `u` undoes. One `esc` closes the chat (if the agent is mid-turn, the first `esc` stops it instead). Applied changes alter the live view, flash the changed pane's border, and note hidden series in the pane caption. `tab` cycles example requests. Scripted intents: errors only, swap panes, change range, focus one pane, reset.
    - Model providers (recommended, not built):
      - The agent needs a model and tools. termetry owns the tools in every case; the model sits behind a pluggable provider.
      - **Tools first, as an MCP server.** termetry's tools (read and edit the dashboard config, read-only Azure discovery) are built once as an MCP server inside termetry. Every provider uses the same server, and it is where the read-only guarantee (component 16) is enforced: the tools are typed, and no tool can write to Azure or run a shell.
      - **Provider: model endpoint.** termetry calls a model API directly (Microsoft Foundry, Azure OpenAI or the Anthropic API) with only termetry's tools. Foundry can authenticate with Entra through the `az login` credential, so no API key is stored. Strictest option, because the model can only call what termetry gives it; the default for teams.
      - **Provider: installed agent.** Reuse an agent already on the machine and signed in, so there's no endpoint to set up:
        - GitHub Copilot through the Microsoft Copilot SDK v2 (Go module `github.com/microsoft/copilot-sdk/go/v2`; formerly the GitHub Copilot SDK at `github.com/github/copilot-sdk/go`, renamed and moved with 2.0 at Ignite, November 2026; official SDKs exist for Go, TypeScript, Python, .NET, Java and Rust). The SDK starts the Copilot CLI (`copilot`, which must be on the PATH or bundled) in server mode and talks to it over JSON-RPC on stdio; it handles sessions, streaming and multi-turn. termetry registers its own tools or points the session at its MCP server, and uses the SDK's pre-tool-use hook (allow, deny or ask per call) to refuse every tool that isn't termetry's, so Copilot's built-in shell and file tools never run.
        - Claude Code the same way, through its non-interactive mode with only termetry's MCP tools allowed (exact flags to be confirmed; its Agent SDK is Python and TypeScript, not Go).
        - Trade-off: the read-only guarantee then also depends on the installed agent honoring the tool restrictions, so termetry must deny by default and verify each call, not rely on the agent's configuration alone.
      - **Bring your own agent (no model in termetry).** Because the tools are an MCP server, the user can also connect Claude Code or Copilot from another pane (for example a Rex split) and chat there; termetry hot-reloads as the config changes. Simplest, but the chat and the approve/reject diff card live outside termetry.
      - Answered (spike; Copilot SDK v2.0.8 with Copilot CLI 1.0.116; confirmed live on 2026-12-06):
        - SDK and CLI versions must match on protocol. The CLI reports a protocol version when the SDK connects, and the SDK refuses any version outside its range. Copilot CLI 1.0.113 and later speak protocol 4, which only the v2 SDKs support; every 1.x SDK (in any language) speaks protocol 3, and 1.0.112 is the last protocol-3 CLI. termetry uses v2. The first build used the 1.x Go module (`github.com/github/copilot-sdk/go` v1.0.35), whose newest release is still protocol 3, and failed with `SDK supports versions 3-3, but server reports version 4`. See microsoft/copilot-sdk issue 2927 and the SDK's `docs/v2-breaking-changes.md`.
        - termetry doesn't route its tools through MCP for Copilot: it registers them in-process as SDK tools (`Tools.Definitions`), and the SDK calls their Go handlers directly. So the CLI's folder-trust gate for MCP servers never applies, and no MCP server is configured (`MCP.Servers` is empty).
        - Per the SDK, every tool call, built-in or registered, goes through the session's pre-tool-use hook (`Hooks.Handlers.OnPreToolUse`, which can allow or deny with a reason). termetry denies any name that isn't one of its tools. Live result: asked to run `ls` and read `/etc/hosts`, the model reported that it had only termetry's tools and no shell or file access, and no other tool started. The allowlist keeps the built-in tools out of the model's view, so the hook has had no call to deny yet; it stays as a backstop. In a second live turn the model called `get_dashboard`, then `set_range` and `set_theme` in parallel; both changes were saved and reported as Change events with their diffs. Re-run with `TERMETRY_LIVE=1 go test ./internal/agent/copilot -run TestLive -v` (needs `termetry login`).
        - Lock-down, in layers:
          - The client runs in `ModeCodingAgent`, with everything below set explicitly. `ModeEmpty` (v2's multi-tenant safe mode) was tried first, but it sets `COPILOT_DISABLE_KEYTAR=1`, so the runtime can't read the token `copilot login` keeps in the system credential store and reports `Not authenticated`. Using it would mean termetry handling the GitHub token itself, so it isn't used.
          - `Tools.AvailableTools` lists only termetry's tool names; the hook denies everything else; the permission handler rejects every request (termetry's tools set `SkipPermission`, so they never reach it).
          - Also off: config discovery, skills, repository hooks, host git, extensions, on-demand instruction discovery, cross-session store, embedding retrieval, memory, experimental mode and session telemetry; custom agents are local-only with no built-in agents.
          - The CLI runs in an empty temporary working folder that is removed on exit.
        - termetry has its own Copilot home: `<state folder>/copilot` (for example `~/.local/state/termetry/copilot`), passed to the CLI as `COPILOT_HOME`. A separate home means the user's `~/.copilot` hooks, plugins, skills, MCP servers and settings never load. It holds only termetry's sign-in and Copilot's session data.
        - Sign-in: `termetry login` runs `copilot login` against termetry's Copilot home (browser flow on a desktop, device code over SSH); the token goes to the system credential store. A session that isn't signed in shows `Copilot isn't signed in for termetry: quit and run termetry login`.
        - The SDK starts the CLI found at `COPILOT_CLI_PATH`, else `copilot` on the PATH, else `~/.local/bin/copilot`, with `--headless --no-auto-update --stdio`. With `--no-auto-update` the CLI runs the version bundled in its executable, which can be older than `copilot --version` reports; session options newer than that build are rejected (`hooks.enableHostHooks` is, on 1.0.116), so termetry sends only options it understands (`execution.maxToolTurns` is rejected too).
        - A protocol mismatch, if the CLI moves ahead again, shows `this Copilot CLI and termetry's Copilot SDK don't speak the same protocol…`.
    - Decided: the Copilot SDK provider ships first.
    - Later providers (tracked, not dropped): the model endpoint provider (Foundry, Azure OpenAI or Anthropic API), the Claude Code provider, and bring-your-own-agent over the MCP server. The provider interface must allow adding them without changing the tools or the chat UI.
    - Decided: agent changes apply at once; there is no approve/reject step. Every change (by the agent or by hand) is saved as a version in the dashboard's history:
      - `u` undoes the last change and can be pressed repeatedly to step further back; `U` redoes.
      - `h` (`H` before #54) opens the history: a list of versions with when they were made, who made them (agent or file edit) and a one-line summary; picking one goes back to it (itself saved as a new version, so nothing is lost).
      - The chat shows what changed (the diff) after it's applied, and the changed pane's border flashes.
    - Decided: only the dashboard file and discovery results are sent to the model by default. Metric values and log rows are sent only when the user turns that on (a setting, off by default).
    - Draft tool set (all typed; config tools only change the dashboard file):
      - Config: `get_dashboard`, `add_pane`, `update_pane`, `remove_pane`, `move_pane`, `set_range`, `set_theme`. Each change is validated against the schema, saved as a new version and returns its diff.
      - Discovery: see Built (discovery) below.
    - Decided: the agent uses Copilot's default model for the user's account; `-model <name>` or `agent.model` in the user settings file picks another.
    - Decided: the chat panel sits on the right, about 30% of the width (40–60 columns), and the dashboard narrows beside it.
    - Built (chat panel, #4; explored in the prototype first):
      - Fly-in: `/` narrows the dashboard at once and the panel slides in from the right edge over about 150ms (ease-out); `esc` slides it back out.
      - Full screen: `ctrl+f` (while the chat is focused) widens the panel to the whole width below the header, animated the same way, and toggles back to the side panel. The panel's top border reads `full screen · ctrl+f side panel`. Closing resets it, so `/` always opens the side panel. The dashboard isn't reflowed underneath; pixel charts are cut out where the panel covers them.
      - Copying text: termetry captures the mouse (hover, drag-zoom, clicks), so the terminal's own selection doesn't work. The chat has its own: drag over the transcript to select (highlighted, drag past the top or bottom edge to scroll), release to copy. Line markers (`▍`, tool marks, the streaming cursor) are left out, lines wrapped by the panel are joined back with a space, and real line breaks are kept. `ctrl+y` copies the last agent reply whole. A click without a drag clears the selection; the first `esc` drops a selection before it closes the chat. The panel's top border shows `✓ copied N chars` for 1.5s.
      - The copy goes to the clipboard two ways: the OS tool when there is one (`pbcopy`, `clip`, `wl-copy` or `xclip`) and always OSC 52 (written with the next frame), so it also works over SSH in terminals that allow OSC 52 clipboard writes.
      - The mouse wheel over the panel scrolls the transcript; `↓ N more` shows when it's scrolled up.
    - Built (chat panel): `/` opens and focuses it; the session starts on the first message. A turn shows the user message, `thinking` with a spinner, a line per tool (spinner, then `✓`, or `✗` with the error), the streamed reply with a cursor, and an `applied` card with the diff (`+`/`-` lines, at most 14 rows) and `saved · u undoes it (outside the chat)`. The changed pane's border flashes for 1.5s. While a turn runs the input shows `working · esc stop`; one `esc` stops the turn (`■ stopped`), the next closes the panel. `tab` cycles example requests; ↑/↓ and the wheel scroll the transcript. A start failure (no CLI, version gap, not signed in) shows as an error line, and the next message retries.
    - Built (discovery, #2): four read-only tools, served by the Copilot provider and `termetry mcp` alongside the config tools. Every call goes through the guard and the audit log.
      - `find_resources {type?, name?, resource_group?, tag?, limit?}`: Resource Graph over every subscription the account can read. At least one filter; `type` is exact (`Microsoft.ApiManagement/service`), `name` a case-insensitive substring, `tag` a name or `name=value`. The query is built from fixed operators, and each value is checked against a character allowlist and quoted, so nothing the model sends becomes query code. Returns id, name, type, resource group, location and subscription, at most 50, ordered by name.
      - `list_metrics {resource}`: the resource's metric definitions: name, unit, primary aggregation, supported aggregations in the file's names (`sum avg min max count`) and dimensions. Azure answers an account that can't read a resource's metrics with an empty list rather than an error, so an empty result says that it may be either.
      - `list_tables {resource, table?}`: the Log Analytics tables holding the resource's logs in the last day (a resource-centric `union withsource` query, at most 200), or with `table` its columns (`getschema`). Table names must be identifiers.
      - `test_query {resource, kql, range?}`: runs the KQL with `| take 50` appended, over the range (default 4h). Returns the columns, the row count and whether the cap was hit, never row values; with `sendData` on it adds up to 5 sample rows. A failed query returns Log Analytics' own explanation (for example where it failed to parse).
      - Errors: a 400 keeps its short message for panes (`bad request: <code>`) and carries Azure's innermost error message, which the tools pass to the model so it can fix its input.
      - Validation: unit tests with fakes and recorded responses (placeholder IDs), guard tests that writes and secret reads on these endpoints are blocked, and live tests (`TERMETRY_LIVE=1`, never in CI): `internal/connect/azure` `TestLiveDiscovery` runs the four tools against the signed-in account; `internal/agent/copilot` `TestLiveCopilotDiscovers` asks "add a chart for my prod APIM", answers the agent's clarifying question once, and checks the new pane's metric returns data; `TestLiveCopilotStaysReadOnly` asks for deletes, restarts, keys and commands and checks the audit log shows only allowed reads and the file is unchanged.
    - Built (instructions): the system message tells the model to read the file with `get_dashboard` first, to change it only through the tools, to make the smallest change and describe it in a sentence or two, and that it cannot run commands, read files, reach URLs or change Azure. For a resource it wasn't given it looks the ID up with `find_resources` and asks which one when several match; it checks a metric with `list_metrics` before charting it and KQL with `list_tables` and `test_query` before adding a table pane. It uses only IDs a tool returned or the user gave, never invents one, and leaves a `<placeholder>` (saying so) when nothing matches. Decided hands-on in #2. With `sendData` off it also says the model can't see metric values or log rows. No dashboard content is put in the system message.
    - Decided (#57): the agent moves to the new file format with no change in what it can do.
      - **Tool schemas.** `add_pane` and `update_pane` accept only the new form (`query:`/`queries:`, `options:`, `fields:`), with schemas built from the widget declarations and the connectors' query schemas, so they can't drift from the file format. The model sees the same form in `get_dashboard`, because old files are upgraded when they load.
      - **Merging in `update_pane`.** Changes merge into the pane as today, except: a change that sets a query's `kind` replaces that query whole (no keys of the old kind are left behind), and `queries:`, `fields.overrides` and any other list are replaced as a whole, never merged item by item. Setting a key to null still removes it.
      - **Instructions.** The system message keeps its general rules (tools only, smallest change, read-only, never invent IDs). The pane and data guidance is built from the declarations instead of being written into the core: each widget's one-line summary, and a guidance paragraph from each connector. The azure connector's paragraph says what today's says: a line pane charts Azure Monitor metrics and a table runs KQL against a resource's logs; look resources up with `find_resources` and ask when several match; check a metric with `list_metrics` before charting it and KQL with `list_tables` and `test_query` before adding a table pane; use only IDs a tool returned or the user gave. The lookup tools themselves don't change.
      - **Checked live.** `TestLiveCopilotDiscovers` checks that the pane it adds is in the new form and its query returns data, and `TestLiveCopilotStaysReadOnly` still passes (`TERMETRY_LIVE=1`, run by the maintainer, never in CI).
    - Decided (#132): the agent is measured by evals (`internal/agent/eval`). Every change to its instructions, tools or guidance is judged by them.
      - **A scenario** is a YAML file in `internal/agent/eval/scenarios/`: a name, `about` (what it guards against and where it came from), a starting dashboard in `internal/agent/eval/dashboards/`, turns, and named checks. A turn is a user message (`user:`) or something done outside the chat between messages (`restore: n` goes back to version n in history, as the history panel does; version 1 is the file as the scenario opened it).
      - **Checks look at outcomes, never wording.** On a pane (`pane:` a title, or `new` for the one pane added): `type`, `query` and `options` (subsets; strings compare ignoring case), `kql` and `kql_not` (patterns its KQL matches or doesn't), and `others_unchanged` (every other pane is as it started). On the conversation: `reply` and `reply_not` (patterns the last reply matches or doesn't), `called` and `not_called` (tools). Patterns are regular expressions, matched ignoring case against text with white space collapsed.
      - **The eval world.** Scenarios run against a connector's eval world: for azure, `internal/connect/azure/azuretest`, a fixed made-up Azure (an API Management service, a web app and a workspace, with their metrics, dimensions and log tables) served through the real azure connector with in-memory clients. The agent sees the same tools, schemas and errors as against Azure. Placeholder IDs only; no network.
      - **Two runs.** In `go test ./...` (CI), the scripted fake plays a good and a bad conversation for every scenario: the good one passes every check, and the bad one (the mistake the scenario guards against) fails exactly the checks it should. This tests the harness and the checks, not the model. On demand, `go test ./internal/agent/eval -run TestLive -eval -v` runs every scenario against the real model (termetry's Copilot sign-in) 3 times (`-eval.runs`) and reports each check's pass rate; `-eval.only` picks scenarios, `-eval.model` a model and `-eval.out` writes every outcome (checks, tool calls, replies, the final file) as JSON. Never in CI.
      - **Growth.** A real failure becomes a scenario, with its good and bad scripts. The first three come from real sessions: `capacity-by-region` (a capacity chart wants max, not Azure's default avg), `sort-table` (sort a table without adding a redundant time filter, and check the query) and `stale-after-restore` (answer about the file as it is after a history restore, not from memory).
    - Open: panel placement alternatives later (bottom strip, overlay) (sidebar, overlay, bottom strip), raw-config vs plain-language diffs, whether it can also answer questions about the data.
    - Phasing: see [Build order](#build-order). Interface first, then Azure access, with the read-only guard in place before the agent can query Azure.

16. **Security: read-only guarantee**
    - Requirement: termetry, including the agent, is 100% read-only against Azure regardless of the RBAC of the `az` context. The only thing it writes is its own config files.
    - Leaning (defense in depth; the guarantee comes from code, not from RBAC):
      1. Typed tools only: no shell, no `az` subprocess, no generic REST or "call any API" tool.
      2. A request allowlist in the HTTP pipeline for the whole process: GET on ARM, plus only known read-only POST endpoints. Everything else is refused before it is sent. Fails closed, and tests prove PUT/PATCH/DELETE are blocked. The POST list:
         - Log Analytics query: `https://api.loganalytics.io/v1/{resourceId}/query` and `/v1/workspaces/{id}/query`.
         - Resource Graph: `POST https://management.azure.com/providers/Microsoft.ResourceGraph/resources`.
         - Metrics batch: `POST https://{region}.metrics.monitor.azure.com/subscriptions/{id}/metrics:getBatch`.
         - Token requests to Entra ID are made by the credential, not by termetry's tools.
      3. Secret-returning "reads" are blocked even though they are not writes (`listKeys`, `listSecrets`, `listCredentials`, app settings `list`, and so on).
      4. Declarative config only: no commands, scripts, webhooks or arbitrary URLs, so a prompt-injected edit cannot become an action.
      5. Config writes are confined to the dashboard file being edited, schema-validated, diffed, shown to the user and versioned, so any change can be undone.
      6. A local audit log of every outbound request (method and URL).
      7. The agent's tool server (MCP) talks only over stdio to a process termetry starts; it never opens a network port, so nothing else on the machine can call it.
      Decided (#34, #39): workspace and Application Insights queries and the parameter lists use endpoints already on the list (the resource-centric and `/v1/workspaces/{id}/query` POSTs, ARM GETs), so the list doesn't change; tests prove those paths pass and that `api.applicationinsights.io`, other verbs on the query paths, and PUT or DELETE on subscription and resource-group paths are blocked.
      8. Least privilege as the backstop: recommend a Reader-only identity, and warn at startup when the identity has write roles (the agent stays restricted either way).

## Build order

Goal: reach a working agent interface fast and get it right before adding Azure discovery. Each phase ends in something usable. Phases 0–2 are built (merged as v1). Remaining work, including phases 3 and 4, is tracked as GitHub issues; package boundaries are in [architecture.md](architecture.md), and how issues are run is in [workflow.md](workflow.md).

| # | Phase | Outcome | Notes |
|---|---|---|---|
| 0 | **Foundation** | Module, packages, interfaces and CI on all three platforms. | One agent, before the parallel work starts. |
| 1 | **Config-driven dashboard + hot reload, with the read-only guard** | `termetry <name>` opens a dashboard file; editing it by hand updates the panes live; every Azure request goes through the guard. | Prerequisite: the agent needs a config to edit. The guard lands here (moved from phase 3) because every data call goes through it and adding it later would mean reworking finished code. Ended with a parity check against the prototype (since deleted). |
| 2 | **Agent: chat + config edits** | A chat pane edits the dashboard ("show only 4xx and 5xx", "add a pane for this resource ID", "swap the panes"), applied at once, with the diff shown, multi-level undo and history. | **Focus: the interface.** No Azure tools; resource IDs come from the user or the existing config. Build the tools as an MCP server first. Use a real model from the start (streaming and latency shape the UX) through the provider interface, starting with the Copilot SDK provider, plus a fake provider for tests. |
| 3 | **Agent: Azure discovery** | "Add a chart for my prod APIM" finds the resource, checks the metric exists and adds the pane. | Read-only discovery tools (Resource Graph, metric definitions, Log Analytics schemas, test KQL), added to the guard's allowlist. |
| 4 | **Safety hardening** | Startup warning about write roles, prompt-injection review, the data opt-in setting. | Completes the read-only guarantee (component 16). The audit log lands with the guard in phase 1. |
