# termetry

[![ci](https://github.com/neilpeterson/termetry/actions/workflows/ci.yml/badge.svg)](https://github.com/neilpeterson/termetry/actions/workflows/ci.yml) [![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/neilpeterson/termetry/badge)](https://scorecard.dev/viewer/?uri=github.com/neilpeterson/termetry)

Beautiful, fast terminal dashboards for your telemetry: smooth charts, tables and stats in any truecolor terminal. Today termetry reads Azure Monitor metrics and Log Analytics KQL (a resource's logs, a whole workspace or Application Insights), GitHub issues, pull requests and Actions runs, and SQL queries on Azure SQL Database and SQL Managed Instance.

## Quickstart

Install it (Homebrew; for Windows or Go see [Install](#install)):

```bash
brew install neilpeterson/tap/termetry
```

Open the demo, a live API platform dashboard on built-in data. It needs no sign-in and no dashboard file:

```bash
termetry demo
```

Then hover a chart for exact values, drag across one to zoom every pane, select a pane with `]` and press `enter` for full screen, and press `?` for every key. For your own data, see [Your first dashboard](#your-first-dashboard).

## Overview

Run `termetry <dashboard>` and the dashboard renders in your terminal. termetry handles no credentials of its own: for Azure it uses your existing `az login`, for GitHub your `gh auth login`. Dashboards are YAML files you can keep in a repo. Cached data shows at once, then refreshes in the background.

The aim is Grafana in the terminal: one dashboard format over many sources. Azure Monitor and Log Analytics came first, then GitHub and SQL Server; Azure Data Explorer is being designed.

termetry was called azdash before its first release.

It's a single Go binary built on [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

## What it does

### Look

Smooth line charts with a gradient fill that fades into the background, a hairline grid, last-value tags and dotted threshold lines, in rounded panes with their titles in the border. Where your terminal supports the Kitty graphics protocol (Ghostty, Kitty, WezTerm), charts are real anti-aliased images; everywhere else they draw in eighth-block text (see [How charts draw](#how-charts-draw)). Each theme (ember, tide, lagoon, dusk) has its own dark background: a dashboard picks one with `theme:`, a pane can take its own gradient, and `t` cycles them live. Status colors mean the same in every theme.

### Explore

- **Zoom:** drag across any chart and every pane zooms to that window, refetched at a finer grain; `esc` steps back out.
- **Crosshair:** hover a chart for a crosshair across every chart and a tooltip with exact values; `i` turns it off.
- **Full screen:** select a pane (click it, or `]` `[`) and `enter` opens it full screen.
- **Series:** click a line chart's legend to show one series alone, on its own scale.
- **Tables:** sort with `o` `O` or a header click, drag a column's edge to resize it, double-click a header to widen it to its longest value, and scroll the rows.
- **Time:** `1`–`6` pick 15m to 30d; preset ranges refresh on their own.

### Edit

- **Query editor:** `e` opens the selected pane's YAML beside a live preview. `ctrl+r` runs it without touching the file; `ctrl+s` saves just that pane, comments and all.
- **Hot reload:** edit the file in any editor (`termetry edit <name>`), and the open dashboard reloads on save. A save that leaves the file invalid keeps the last good dashboard on screen and shows the error.
- **History:** every change is a version. `u` `U` undo and redo, `h` goes back to any earlier one, up to 200 per dashboard.
- **Dashboard picker:** `l` switches dashboards (type to filter); plain `termetry` starts there.
- **Parameters:** `p` picks a dashboard's environment, subscription or resource group while it's open; `-param` sets one from the command line.
- **AI agent:** ask any agent that edits files (Claude Code, GitHub Copilot, Codex) to add or change panes. The termetry skill teaches it the file format and to run `termetry check` after each edit, and the open dashboard reloads as it saves (see [With an AI agent](#with-an-ai-agent)).

### Check and automate

- **`termetry check`** runs every pane's queries the way the dashboard would and reports what each would show: rows and series, errors, no data, a row cap, slow queries. `-json` for scripts and agents; it exits 1 on errors (and warnings, with `-strict`). `termetry validate` checks a file without running anything, for CI.
- **An agent skill:** `termetry skills install` teaches your AI agent the file format, KQL that charts well and to run `termetry check` after each edit (see [With an AI agent](#with-an-ai-agent)).

### Sources

- **Azure Monitor metrics:** any resource's platform metrics, with an aggregation and a split by dimension.
- **Log Analytics KQL:** a resource's logs, a whole workspace, or an Application Insights component's telemetry.
- **GitHub:** a repository's issues, pull requests and Actions runs, as tables or as counts over time.
- **SQL Server:** `SELECT` queries on Azure SQL Database and SQL Managed Instance, as tables or time series, signed in with `az login`.

A pane can chart several queries from different resources on one time axis. Sign-in belongs to the source's own tool (`az login`, `gh auth login`): termetry never takes a password.

### Read-only

termetry only reads, whatever your role allows. Every request passes a read-only guard, an allowlist per source, and anything else is refused before it's sent: writes, and reads that return secrets (such as listing keys). Every request, allowed or refused, goes to a local audit log (`termetry audit` says where; about 20 MB at most). SQL doesn't travel over HTTP, so termetry instead refuses any SQL query that isn't a single `SELECT` before sending it, and audits every one; there the real guarantee is the database's permissions, so sign in with an identity that has `db_datareader` only. A dashboard file is declarative, with no commands or URLs, so editing one can't turn it into an action. The only things termetry writes are its own files: dashboards, their history and its cache (query results, which [a connection can keep off disk](docs/dashboards.md#cached-data)). A Reader-only identity is still a good backstop.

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

Each pane on a dashboard combines a **widget**, which draws the data, with **queries** on a **connection**, which fetches it. The `azure` connection reads Azure Monitor metrics and Log Analytics logs: a resource's, a whole workspace's (`workspace:`) or an Application Insights component's. Neither side knows about the other, so a line can chart several metrics from different resources, a table can show any KQL, and new widgets and data sources slot in as they're added. **Field settings** (`fields:`) say how values read: units, display and HTTP status coloring.

**Widget types** (a pane's `type:`): [`line`](docs/dashboards.md#line-panes), [`table`](docs/dashboards.md#table-panes), [`stat`](docs/dashboards.md#stat-panes), [`bar`](docs/dashboards.md#bar-panes), [`pie`](docs/dashboards.md#pie-panes), [`heatmap`](docs/dashboards.md#heatmap-panes) and [`text`](docs/dashboards.md#text-panes). [docs/dashboards.md](docs/dashboards.md) says what each shows, the data it takes and its options, with a whole dashboard to paste.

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

The full format, with workspace and Application Insights queries, GitHub and SQL Server queries, several queries, field settings, named and shared connections and placeholders, is in [docs/dashboards.md](docs/dashboards.md).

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
| `termetry audit` | Print where the request audit log is. Over 10 MB it becomes `audit.log.1` beside it, and a new one starts |
| `termetry cache` | Print the disk cache's folder, entries and size; `termetry cache clear` deletes what's in it (see [Cached data](docs/dashboards.md#cached-data)) |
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

The most-used keys. Press `?` in termetry, or see [docs/keys.md](docs/keys.md), for all of them.

| Key | What it does |
|---|---|
| `1`–`6`, `←` `→` | Time range: 15m, 1h, 4h, 1d, 7d, 30d |
| drag, `esc` | Zoom every pane to a window; step back out |
| hover, `i` | Crosshair and exact values; `i` turns them off |
| click, `]` `[`, `enter` | Select a pane; open it full screen (`esc` backs out) |
| `e` | Edit the selected pane beside a live preview (`ctrl+r` runs, `ctrl+s` saves) |
| `u` `U`, `h` | Undo / redo a change; history |
| `l` | Switch dashboards |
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
