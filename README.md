# termetry

[![ci](https://github.com/neilpeterson/termetry/actions/workflows/ci.yml/badge.svg)](https://github.com/neilpeterson/termetry/actions/workflows/ci.yml) [![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/neilpeterson/termetry/badge)](https://scorecard.dev/viewer/?uri=github.com/neilpeterson/termetry)

Beautiful, fast terminal dashboards for your telemetry: smooth charts, tables and stats in any truecolor terminal. Today termetry reads Azure Monitor metrics and Log Analytics KQL (a resource's logs, a whole workspace or Application Insights), and GitHub issues, pull requests and Actions runs.

## Overview

Run `termetry <dashboard>` and the dashboard renders in your terminal. termetry handles no credentials of its own: for Azure it uses your existing `az login`, for GitHub your `gh auth login`. Line charts and log tables sit side by side and share one time range: drag across any chart to zoom them all, hover for a synced crosshair and exact values, and open any pane full screen. Cached data shows at once, then refreshes in the background.

Dashboards are YAML files you can keep in a repo, and every pane can have its own color theme. Edit them in any editor, or have your own AI agent edit them: an open dashboard reloads when the file is saved, and every change is kept as a version you can undo. termetry is read-only against your data sources whatever your role allows; the only thing it writes is its own dashboard files.

The aim is Grafana in the terminal: one dashboard format over many sources. Azure Monitor and Log Analytics came first, then GitHub; Azure Data Explorer and SQL are being designed.

termetry was called azdash before its first release.

It's a single Go binary built on [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

## Getting started

### Install

| On | Command |
|---|---|
| macOS or Linux (Homebrew) | `brew install neilpeterson/tap/termetry` |
| Windows (Scoop) | `scoop bucket add neilpeterson https://github.com/neilpeterson/scoop-bucket` then `scoop install termetry` |
| Anywhere with Go | `go install github.com/neilpeterson/termetry/cmd/termetry@latest` |

Or download an archive for your platform from [Releases](https://github.com/neilpeterson/termetry/releases); [SECURITY.md](SECURITY.md#verifying-a-release) says how to check its signature. `termetry version` prints what you have.

### Your first dashboard

You need the Azure CLI signed in (`az login`) and a truecolor terminal at least 60×18 cells. The commands below run termetry from a clone of this repo with Go (`go run ./cmd/termetry`); with termetry installed, type `termetry` instead. Start a dashboard from a sample:

```bash
go run ./cmd/termetry new mydash
```

That writes the `edge` sample (Front Door and API Management). `-from` starts from another one that fits your architecture:

| Sample | What it shows |
|---|---|
| `edge` (default) | Front Door requests, API Management requests by status class, and an API Management log table |
| `webapp-sql` | App Service requests, response time and CPU; Azure SQL DTU and deadlocks; a failed-requests table |
| `aks` | AKS node CPU and memory, pod count, log volume by namespace and a container log table |
| `functions-servicebus` | Function executions and errors, Service Bus active and dead-lettered messages, and an exceptions table |
| `demo` | An API platform: edge, gateway, availability tests, capacity and a request log (the demo dashboard) |

```bash
go run ./cmd/termetry new -from aks mydash
```

Fill in its `<placeholders>` with your resource IDs (`mydash.yaml`), then open it:

```bash
go run ./cmd/termetry mydash
```

Dashboard files hold real resource IDs, so `.gitignore` keeps `*.yaml` and `*.yml` out of git, except the placeholder samples and GitHub's own config.

To look around without Azure, run the demo: an API platform dashboard (edge, gateway, availability tests, capacity and a request log) on built-in data that refreshes every 5 seconds. It needs no sign-in, makes no Azure calls and saves nothing. Name a sample to see it on built-in data first:

```bash
go run ./cmd/termetry demo
```

```bash
go run ./cmd/termetry demo webapp-sql
```

## Dashboards: widgets and connections

Each pane on a dashboard combines a **widget**, which draws the data, with **queries** on a **connection**, which fetches it. Today's widgets are `line` (time series) and `table` (rows), and the `azure` connection reads Azure Monitor metrics and Log Analytics logs: a resource's, a whole workspace's (`workspace:`) or an Application Insights component's. Neither side knows about the other, so a line can chart several metrics from different resources, a table can show any KQL, and new widgets (stat tiles, bars, heatmaps) and data sources slot in as they're added. **Field settings** (`fields:`) say how values read: units, display and HTTP status coloring.

```yaml
name: edge
range: 4h
panes:
  - title: apim
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      split: GatewayResponseCodeCategory

  - title: apim requests
    type: table
    width: full
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        AzureDiagnostics
        | project TimeGenerated, url_s, responseCode_d, DurationMs
        | sort by TimeGenerated desc
```

A `github` connection reads a repository's issues, pull requests and Actions runs with your `gh auth login`, as tables or as counts over time:

```yaml
name: repo
connections:
  app: { type: github, repo: <owner>/<repo> }
panes:
  - title: open bugs
    type: table
    query: { connection: app, kind: issues, labels: [bug] }
  - title: CI runs
    type: line
    query: { connection: app, kind: runs, workflow: ci.yml, count: created, split: conclusion }
```

The full format, with workspace and Application Insights queries, GitHub queries, several queries, field settings, named and shared connections and placeholders, is in [docs/dashboards.md](docs/dashboards.md).

## Widget types

A pane's `type:` picks its widget. Each one below says what it shows, the data it takes and its options, with a whole dashboard you can paste.

### `line`

Time series on one smooth chart: one line per series, with a legend of totals (or last values), the peak, a last-value tag and a crosshair on hover. Drag across it to zoom every pane.

- **Data**: time series: a `metrics` query, or a `logs` query that bins time by `_grain` (`summarize count() by bin(TimeGenerated, _grain), ResultCode`; see [Line charts from KQL](docs/dashboards.md#line-charts-from-kql)). A `split` (or a KQL text column) draws one line per value; HTTP status classes (2xx, 4xx, 5xx) get the theme's status colors. Several `queries:` share the chart on one time axis, each named by its `label:` (see [Several queries](docs/dashboards.md#several-queries)).
- **Options**: none yet. `fields:` sets units, and its `thresholds` draw as dotted warning and critical lines, coloring a series whose last value reaches them.

```yaml
name: line-example
panes:
  - title: requests by status
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      aggregation: sum
      split: GatewayResponseCodeCategory
```

### `table`

Rows of one query, sortable with `o`/`O` or a header click, scrolling when selected. Status codes are colored by class and durations draw as gradient meters; field settings format any column by unit (`3.4 MB`, `99.52%`), draw it as a meter on a fixed or fitted scale, and color values at warning or critical thresholds.

- **Data**: one frame, such as a `logs` query; a summarized one (`summarize … by`) works too.
- **Options**: none. `fields:` sets how each column displays (`text`, `number`, `time`, `status`, `meter`), its `unit` and `decimals`, a meter's `min` and `max`, `thresholds`, and status colors (`mapping: http-status`).

```yaml
name: table-example
panes:
  - title: slowest operations
    type: table
    fields:
      overrides:
        - { match: p95_ms, unit: ms, display: meter, thresholds: { warn: 500, critical: 1000 } }
        - { match: failed, unit: ratio, decimals: 2 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count(), failed = countif(not(Success)) * 1.0 / count(), p95_ms = percentile(DurationMs, 95) by OperationName
        | sort by p95_ms desc
```

### `stat`

One big value per series, with a sparkline of the window under it and the change from the previous window of the same length (`▲ 12.4%  vs prev 4h`). A split, several queries or several number fields draw a row of tiles, largest first; tiles that don't fit are counted as `+N more`. With field `thresholds`, a value at warning or critical turns that color, and a change in the bad direction is in the warning color. A short pane (`height: 7`) shows the value on one bold line.

- **Data**: a time series (a `metrics` query, or a `logs` query that bins time by `_grain`, one tile per split value) or a one-row logs query (`summarize` with no `by`).
- **Options**: `reduce` (`auto`, the default: totals for `sum` and `count`, the last bucket otherwise; or `last`, `total`, `avg`, `min`, `max`), `sparkline` (`true` by default), `delta` (`previous`, the default, or `none`) and `field` (show only that field or split value). `fields:` sets the unit, decimals and thresholds.

```yaml
name: stat-example
panes:
  - title: p95 latency
    type: stat
    height: 11
    fields:
      defaults:
        unit: ms
        thresholds: { warn: 250, critical: 500 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize p95_ms = percentile(DurationMs, 95)
```

### `bar`

Horizontal bars by category, largest first: a dim label, a gradient bar and the value. Hover a bar for its exact value and share of the total; when bars overflow, select the pane and scroll them.

- **Data**: a table whose first text column labels the bars and first number column sizes them (a `logs` query with `summarize count() by ApiId`), or time series, one bar per split value (a `metrics` query with a `split`, or a `logs` query that bins time by `_grain` and splits by a text column, each split totaled over the range as the line legend does).
- **Options**: `sort` (`value`, the default; `name`; `query`) and `limit` (default 10, 1–50; the rest are added into an `other` bar). `fields:` `thresholds` color bars at warn or critical; `min`/`max` fix the scale.

```yaml
name: bar-example
panes:
  - title: requests by api
    type: bar
    options: { limit: 8 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize requests = count() by ApiId
```

### `pie`

Shares of a whole, as a donut with the total in its center (or a full pie), with a legend of values and percents beside it. Hover a slice or a legend row for its exact value and share.

- **Data**: the same as `bar`: a table whose first text column labels the slices and first number column sizes them (a `logs` query with `summarize count() by StatusCodeCategory`), or time series, one slice per split value. Negative values can't be shown.
- **Options**: `shape` (`donut`, the default; `pie`) and `limit` (default 5, 2–8; the rest are added into an `other` slice). Status classes (`2xx`, `5xx`) take their status colors.

```yaml
name: pie-example
panes:
  - title: requests by status
    type: pie
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count() by StatusCodeCategory = strcat(substring(ResultCode, 0, 1), "xx")
```

### `heatmap`

A distribution over time, such as request latency: time runs across, buckets go up the side, and each cell's color says how many fell in that bucket then, from the background (none) through the theme's bottom color to its top color at the busiest cell. Hover a cell for its time, bucket range and count; the crosshair and drag-to-zoom work as on a line chart.

- **Data**: a `logs` query that counts by time and a bucket, `summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)` (a number bucket or a text one), or a `metrics` query with a `split` (one row per value). Numeric buckets go up from the bottom; text buckets are ordered by total, largest at the bottom. Gaps in time are 0.
- **Options**: `color` (`log`, the default, or `linear`) and `buckets` (default 24, the most rows; neighboring buckets merge above it, and in a short pane). `fields:` sets the bucket field's unit for the labels; the count field's `min`/`max` pin the color range.

```yaml
name: heatmap-example
panes:
  - title: latency distribution
    type: heatmap
    fields:
      overrides:
        - { match: bucket, unit: ms }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)
```

### `text`

Markdown notes with no query: section headers, runbook and on-call notes, links. The pane fits its content (at most half the screen) and scrolls when selected if it overflows.

- **Data**: none. A `text` pane has no `query:`; it never fetches or waits.
- **Options**: `content` (required), Markdown: `#`, `##`, `###` headings, paragraphs, `**bold**`, `*italic*`, `` `code` ``, `-`/`*`/`1.` lists (one level of nesting), `>` quotes, `---` rules and links. Only `https:` links are clickable (cmd/ctrl-click in your terminal), and each shows its host, as in `edge runbook (wiki.example)`; other links stay as written. Anything else shows as written. `height:` may go down to 3.

```yaml
name: text-example
panes:
  - title: runbook
    type: text
    width: full
    options:
      content: |
        ## When 5xx climbs
        1. Check **requests by status** for the failing API.
        2. Page the API team after 15 minutes.

        Runbook: [edge runbook](https://wiki.example/runbooks/edge)
```

## Commands

| Command | What it does |
|---|---|
| `termetry` | Pick a dashboard to open (the dashboard picker) |
| `termetry <name or path>` | Open a dashboard: `<name>.yaml` from this folder, else from `~/.config/termetry/dashboards/` (Windows: `%APPDATA%\termetry\dashboards\`) |
| `termetry list` | Show the dashboards termetry can find |
| `termetry new [-from <sample>] <name>` | Write a starter dashboard in this folder, from a sample (`-from`, default `edge`; see Getting started). An unknown sample name lists the samples |
| `termetry edit <name>` | Open a dashboard in `$EDITOR`; an open dashboard reloads when you save |
| `termetry validate <name>` | Check a file without opening it (non-zero exit on errors, for CI) |
| `termetry check <name>` | Run every pane's queries and report what each would show: rows, series, errors, no data, a row cap, slow queries. `-json` for scripts and AI agents; exit 1 on errors, and on warnings too with `-strict`. Takes `-range` and `-param` like opening |
| `termetry skills` | Show the AI agent skill; `termetry skills install` writes it where your agent reads skills (`-dir` picks the folder; see [With an AI agent](#with-an-ai-agent)) |
| `termetry demo [sample]` | Open the demo dashboard, or a named sample, on built-in data: no Azure, no sign-in, nothing saved. An unknown sample name lists the samples |
| `termetry audit` | Print where the request audit log is |
| `termetry version` | Print the version, commit and build date (`-version` does the same) |
| `termetry help` | Print the commands and flags |

Flags when opening a dashboard (`termetry demo` takes them too):

| Flag | Default | Meaning |
|---|---|---|
| `-range` | the file's `range`, else `4h` | `15m`, `1h`, `4h`, `1d`, `7d` or `30d` |
| `-pixels` | `auto` | Kitty graphics for charts: `auto` (detect), `on` (force) or `off` (text); see How charts draw |
| `-param` | the file's defaults | A [parameter](docs/dashboards.md#parameters)'s starting value, `name=value`; repeat it for several |

## With an AI agent

A dashboard is a YAML file that termetry reloads every time it's saved, so any AI agent that edits files can build one with you: Claude Code, GitHub Copilot, Codex and the like. termetry ships a skill that teaches an agent the file format, KQL that charts well, how to choose a pane, and to run `termetry check` after each edit so it sees what each pane would show instead of guessing. Install it where your agent reads skills:

```bash
termetry skills install -dir .claude/skills
```

That's Claude Code's folder for this project (`~/.claude/skills` for every project); GitHub Copilot reads `.github/skills`, and with no `-dir` it goes to `.agents/skills`, which Codex, Cursor, OpenCode and others read. Run it again after upgrading termetry. Then ask, for example: *add a pane for checkout p95 latency by region*. termetry itself only reads; the skill points the agent at read-only `az` commands, but what else it may run is up to your agent's own permissions.

## Keys

The main ones; press `?` in termetry, or see [docs/keys.md](docs/keys.md), for all of them.

| Key | What it does |
|---|---|
| `1`–`6`, `←` `→` | Time range: 15m, 1h, 4h, 1d, 7d, 30d |
| drag, `esc` | Zoom every pane to a window; step back out |
| hover, `i` | Crosshair and exact values; `i` turns them off |
| click, `]` `[` | Select a pane; `enter` opens it full screen, `esc` backs out |
| `e` | Edit the selected pane's YAML beside a live preview: `ctrl+r` runs it, `ctrl+s` saves just that pane to the file (`u` undoes) |
| `o` `O` | Sort the selected table; reverse |
| `u` `U`, `h` | Undo / redo a change; history |
| `t` | Next theme |
| `l` | Switch dashboards: type to filter, `enter` opens (or click the dashboard's name in the header) |
| `p` | Dashboard parameters: pick an environment, subscription or resource group |
| `r` | Refresh now, in full (preset ranges also refresh on their own, every 1 to 15 minutes by range) |
| `q` | Quit (`esc` never quits) |

## How charts draw

Charts need a truecolor terminal and draw one way, chosen by the terminal: real anti-aliased images (smooth stroke, glow, gradient fill) through the Kitty graphics protocol where it's supported (Ghostty, Kitty, WezTerm, Rex; detected automatically), and eighth-block text (`▁▂▃▄▅▆▇█`) everywhere else (VS Code's terminal, Terminal.app, iTerm2, Windows Terminal, tmux). `-pixels off` forces text; `-pixels on` forces images.

## Documentation

- [docs/dashboards.md](docs/dashboards.md): the dashboard file format, by example.
- [docs/keys.md](docs/keys.md): every key.
- [docs/spec.md](docs/spec.md): the full specification, the source of truth for how termetry behaves.
- [docs/architecture.md](docs/architecture.md): packages and interfaces, for contributors.
- [CONTRIBUTING.md](CONTRIBUTING.md): how to build, test and propose a change.
- [SECURITY.md](SECURITY.md): how to report a vulnerability privately.
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and [GOVERNANCE.md](GOVERNANCE.md): how we work together and how decisions are made.

## License

termetry is licensed under the [Apache License 2.0](LICENSE).
