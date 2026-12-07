# azdash
Beautiful, fast terminal dashboards for Azure: smooth charts and tables for Log Analytics KQL and Azure Monitor metrics.

## Overview

azdash replaces Azure portal dashboards with a terminal UI. Run `azdash <dashboard>` and a dashboard renders in your terminal, fed by Azure Monitor metrics and Log Analytics queries, using your existing `az login`. Charts and log tables sit side by side: line charts of metrics, and tables of KQL results with colored status codes and inline duration meters. Panes share one time range: drag across any chart to zoom them all, hover for a synced crosshair and exact values, and drill any pane to full screen. Dashboards are YAML files, every pane can have its own color theme, and the whole thing is a single Go binary built on [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

azdash also has a built-in agent. Press `/` to open a chat beside your dashboard and describe what you want ("show only 4xx and 5xx", "add a pane for my prod APIM", "swap these two panes"). The agent finds the resources and metrics with read-only Azure discovery, applies the change and shows you the diff; every change is saved as a version, so you can undo as many steps as you like or jump back to any earlier version. azdash, agent included, is strictly read-only against Azure whatever your role allows. The only thing it ever writes is its own dashboard files. See [docs/design.md](docs/design.md) and [docs/spec.md](docs/spec.md) for details.

### Display modes and terminal requirements

Every mode needs a truecolor terminal at least 100×18 cells. The text modes work in any modern terminal. `pixels` draws real anti-aliased images through the Kitty graphics protocol, so it needs a terminal that supports it. Elsewhere it falls back to `blocks`.

| Style | How it draws | Terminals |
|---|---|---|
| `pixels` | Kitty graphics image at the terminal's real pixel size: smooth stroke, glow, gradient fill | Ghostty, Kitty, WezTerm, Rex (detected automatically) |
| `hd` | Half-block pixels (`▀`) with anti-aliased lines | Any truecolor terminal |
| `glow` | Braille line with a soft halo | Any truecolor terminal |
| `blocks` | Eighth-block area chart (`▁▂▃▄▅▆▇█`) | Any truecolor terminal |
| `sextant` | 2×3 solid sub-cells | Terminals with Unicode 13 fonts |
| `braille` | 2×4 dots per cell | Any truecolor terminal |

`pixels` doesn't work in VS Code's terminal, Terminal.app, iTerm2, Windows Terminal or inside tmux. In those terminals, panes fall back to `blocks`.

## Usage

```bash
azdash <dashboard>
```

| Flag | Default | Meaning |
|---|---|---|
| `-style` | `pixels` where supported, else `blocks` | Chart style: `pixels`, `hd`, `glow`, `blocks`, `sextant`, `braille` |
| `-pixels` | `auto` | Kitty graphics: `auto` (detect), `on` (force), `off` |

## Options and keys

Press `?` in azdash for the full list.

| Option | Key | What it does |
|---|---|---|
| Time range | `1`–`6`, `←` `→` | 15m, 1h, 4h, 1d, 7d, 30d |
| Zoom | drag, `esc` / `z` | Zoom all panes to a window; step back one level |
| Scroll | `↑` `↓` `j` `k`, wheel, `pgup` `pgdn`, `g` `G` | Move through the pane grid |
| Select pane | click, `[` `]` | Highlight a pane |
| Full screen | `enter` / `f`, double-click | Drill into the selected pane; `esc` returns |
| Inspect | hover, `i` | Crosshair, markers and tooltip; `i` turns them off and on |
| Chart style | `s` | Cycle styles: as set, mixed, then each style everywhere |
| Themes | `C` | Next named theme: ember, tide, dusk, lagoon, neon, steel, copper, orchid, azure |
| Disco mode | `d` | New random themes every 0.6 seconds |
| Agent chat | `/` | Open the agent chat; changes apply at once; `ctrl+f` full screen, drag to copy, `esc` closes |
| Undo / redo | `u` / `U` | Step back or forward through dashboard changes, as many times as you like |
| History | `H` | Pick any earlier version of the dashboard to go back to |
| Refresh | `r` | Refetch now (live ranges also refresh every 60 seconds) |
| Commands | `?` | Slide-out list of every key |
| Quit | `q`, `ctrl+c` | Exit |

## The agent

Press `/` and ask for a change in plain words: "add a chart for my prod APIM", "add a table of the last 5xx errors", "move the front door pane to the top", "use the lagoon theme". The agent runs on GitHub Copilot (sign in once with `azdash login`; `-model`, or `agent.model` in `~/.config/azdash/settings.yaml`, picks the model).

How it works:

- **It only has azdash's tools.** Copilot's own shell, file and web tools are switched off, and it runs with its own config, not yours. It can do two things: change the dashboard file, and read Azure to find what to put in it.
- **Changes go through the dashboard file.** Adding, changing, moving or removing a pane, or setting the range or theme, edits the YAML file. Each change is validated, applied at once, and saved as a version: the changed pane flashes, the chat shows the diff, `u` undoes it and `H` lists every version.
- **Discovery is read-only.** To build a pane for something you didn't give it, the agent searches your resources with Azure Resource Graph, checks the metric exists and how it can be split, and for log tables lists the tables and test-runs its KQL. When several resources match, it asks which one; it never invents a resource ID.
- **azdash can't write to Azure.** Every request goes through a guard that allows only reads (plus known read-only queries) and refuses anything that returns secrets, whatever your Azure role. Every request is logged with its method and URL in `~/.local/state/azdash/audit.log`.
- **Your data stays local by default.** The model sees your dashboard file and what discovery finds (resource, metric and column names), not metric values or log rows. Set `agent.sendData: true` in `~/.config/azdash/settings.yaml` to let it see sample rows.
- **Bring your own agent.** `azdash mcp <dashboard>` serves the same tools over MCP on stdio, so an agent running elsewhere (Claude Code, for example) can edit the dashboard; azdash reloads it live.

The full design is in [docs/spec.md](docs/spec.md) (components 15 and 16).

## Running from source

Sign in to Azure first (azdash reuses `az login`), and for the agent chat sign azdash's Copilot agent in once:

```bash
az login
```

```bash
go run ./cmd/azdash login
```

From the repo folder, start a dashboard from the sample, fill in its `<placeholders>` with your resource IDs, then open it:

```bash
go run ./cmd/azdash new mydash
```

```bash
go run ./cmd/azdash mydash
```

Dashboard files hold real resource IDs, so `.gitignore` keeps every `*.yaml` and `*.yml` out of git except the placeholder sample and GitHub's own config.

Pixel charts need a terminal with Kitty graphics (Ghostty, Kitty, WezTerm); elsewhere they fall back to block characters.
