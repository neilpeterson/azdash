# termetry

[![ci](https://github.com/neilpeterson/termetry/actions/workflows/ci.yml/badge.svg)](https://github.com/neilpeterson/termetry/actions/workflows/ci.yml) [![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/neilpeterson/termetry/badge)](https://scorecard.dev/viewer/?uri=github.com/neilpeterson/termetry)

Beautiful, fast terminal dashboards for Azure: smooth charts and tables for Azure Monitor metrics and Log Analytics KQL (a resource's logs, a whole workspace or Application Insights).

## Overview

termetry replaces Azure portal dashboards with a terminal UI. Run `termetry <dashboard>` and the dashboard renders in your terminal, using your existing `az login`. Line charts and log tables sit side by side and share one time range: drag across any chart to zoom them all, hover for a synced crosshair and exact values, and open any pane full screen. Cached data shows at once, then refreshes in the background.

Dashboards are YAML files you can keep in a repo, and every pane can have its own color theme. A built-in agent edits them for you: press `/` and ask for "a chart for my prod APIM". termetry, agent included, is read-only against Azure whatever your role allows; the only thing it writes is its own dashboard files.

Azure is where termetry starts. The aim is Grafana in the terminal: the same dashboards over other sources too (GitHub, Azure Data Explorer and SQL are being designed).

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

You need the Azure CLI signed in (`az login`) and a truecolor terminal at least 100×18 cells. The commands below run termetry from a clone of this repo with Go (`go run ./cmd/termetry`); with termetry installed, type `termetry` instead. Start a dashboard from a sample:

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
| `demo` | Every widget type but `text` (the demo dashboard) |

```bash
go run ./cmd/termetry new -from aks mydash
```

Fill in its `<placeholders>` with your resource IDs (`mydash.yaml`), then open it:

```bash
go run ./cmd/termetry mydash
```

Dashboard files hold real resource IDs, so `.gitignore` keeps `*.yaml` and `*.yml` out of git, except the placeholder samples and GitHub's own config.

To look around without Azure, run the demo: a dashboard with every chart and table widget, on built-in data that refreshes every 5 seconds. It needs no sign-in, makes no Azure calls and saves nothing; the agent's changes are kept in memory and dropped when you quit. Name a sample to see it on built-in data first:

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

The full format, with workspace and Application Insights queries, several queries, field settings, named and shared connections and placeholders, is in [docs/dashboards.md](docs/dashboards.md).

## Widget types

A pane's `type:` picks its widget. Each one below says what it shows, the data it takes and its options, with a whole dashboard you can paste. `termetry demo` shows every type but `text` with realistic data.

### `line`

Time series on one smooth chart: one line per series, with a legend of totals (or last values), the peak, a last-value tag and a crosshair on hover. Drag across it to zoom every pane.

- **Data**: time series: a `metrics` query, or a `logs` query that bins time by `_grain` (`summarize count() by bin(TimeGenerated, _grain), ResultCode`; see [Line charts from KQL](docs/dashboards.md#line-charts-from-kql)). A `split` (or a KQL text column) draws one line per value; HTTP status classes (2xx, 4xx, 5xx) get the theme's status colors. Several `queries:` share the chart on one time axis, each named by its `label:` (see [Several queries](docs/dashboards.md#several-queries)).
- **Options**: none yet. `style:` picks how it's drawn (see Chart styles); `fields:` sets units, and its `thresholds` draw as dotted warning and critical lines, coloring a series whose last value reaches them.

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
| `termetry <name or path>` | Open a dashboard: `<name>.yaml` from this folder, else from `~/.config/termetry/dashboards/` (Windows: `%APPDATA%\termetry\dashboards\`) |
| `termetry list` | Show the dashboards termetry can find |
| `termetry new [-from <sample>] <name>` | Write a starter dashboard in this folder, from a sample (`-from`, default `edge`; see Getting started). An unknown sample name lists the samples |
| `termetry edit <name>` | Open a dashboard in `$EDITOR`; an open dashboard reloads when you save |
| `termetry validate <name>` | Check a file without opening it (non-zero exit on errors, for CI) |
| `termetry login` | Sign termetry's agent in to GitHub Copilot |
| `termetry mcp <name>` | Serve the agent's tools over MCP on stdio, for an agent running elsewhere |
| `termetry demo [sample]` | Open the demo dashboard (every widget type but `text`), or a named sample, on built-in data: no Azure, no sign-in, nothing saved. An unknown sample name lists the samples |
| `termetry audit` | Print where the request audit log is |
| `termetry version` | Print the version, commit and build date (`-version` does the same) |

Flags when opening a dashboard (`termetry demo` takes them too):

| Flag | Default | Meaning |
|---|---|---|
| `-range` | the file's `range`, else `4h` | `15m`, `1h`, `4h`, `1d`, `7d` or `30d` |
| `-style` | `pixels` where supported, else `blocks` | Chart style (see below) |
| `-pixels` | `auto` | Kitty graphics: `auto` (detect), `on` (force) or `off` |
| `-model` | Copilot's default | The agent's model |
| `-param` | the file's defaults | A [parameter](docs/dashboards.md#parameters)'s starting value, `name=value`; repeat it for several |

## Keys

The main ones; press `?` in termetry, or see [docs/keys.md](docs/keys.md), for all of them.

| Key | What it does |
|---|---|
| `1`–`6`, `←` `→` | Time range: 15m, 1h, 4h, 1d, 7d, 30d |
| drag, `esc` | Zoom every pane to a window; step back out |
| hover, `i` | Crosshair and exact values; `i` turns them off |
| click, `tab` `shift+tab` | Select a pane; `enter` opens it full screen, `esc` backs out |
| `o` `O` | Sort the selected table; reverse |
| `/` | Agent chat |
| `u` `U`, `h` | Undo / redo a change; history |
| `s`, `c` | Cycle chart styles; next theme |
| `p` | Dashboard parameters: pick an environment, subscription or resource group |
| `r` | Refresh now (live ranges refresh every 60 seconds) |
| `q` | Quit (`esc` never quits) |

## Chart styles

Every style needs a truecolor terminal. `pixels` draws real anti-aliased images through the Kitty graphics protocol; where the terminal doesn't support it, panes fall back to `blocks`.

| Style | How it draws | Terminals |
|---|---|---|
| `pixels` | An image at the terminal's real pixel size: smooth stroke, glow, gradient fill | Ghostty, Kitty, WezTerm, Rex (detected automatically); not VS Code's terminal, Terminal.app, iTerm2, Windows Terminal or tmux |
| `hd` | Half-block pixels (`▀`) with anti-aliased lines | Any truecolor terminal |
| `glow` | Braille line with a soft halo | Any truecolor terminal |
| `blocks` | Eighth-block area chart (`▁▂▃▄▅▆▇█`) | Any truecolor terminal |
| `sextant` | 2×3 solid sub-cells | Terminals with Unicode 13 fonts |
| `braille` | 2×4 dots per cell | Any truecolor terminal |

## The agent

Press `/` and describe a change: "add a table of the last 5xx errors", "move the front door pane to the top", "use the lagoon theme". The agent runs on GitHub Copilot (sign in once with `termetry login`). It has only termetry's tools: it edits the dashboard file and reads Azure to find resources, metrics and log tables, never writes to Azure, and by default never sees your metric values or log rows. Each change applies at once and is saved as a version, so `u` undoes it. Setup, settings and the read-only guarantee are in [docs/agent.md](docs/agent.md).

## Documentation

- [docs/dashboards.md](docs/dashboards.md): the dashboard file format, by example.
- [docs/agent.md](docs/agent.md): the agent: setup, what it can do, read-only access, your data.
- [docs/keys.md](docs/keys.md): every key.
- [docs/spec.md](docs/spec.md): the full specification, the source of truth for how termetry behaves.
- [docs/architecture.md](docs/architecture.md): packages and interfaces, for contributors.
- [CONTRIBUTING.md](CONTRIBUTING.md): how to build, test and propose a change.
- [SECURITY.md](SECURITY.md): how to report a vulnerability privately.
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and [GOVERNANCE.md](GOVERNANCE.md): how we work together and how decisions are made.

## License

termetry is licensed under the [Apache License 2.0](LICENSE).
