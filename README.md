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
| Time range | `1`–`5`, `←` `→` | 1h, 4h, 1d, 7d, 30d |
| Zoom | drag, `esc` / `z` | Zoom all panes to a window; step back one level |
| Scroll | `↑` `↓` `j` `k`, wheel, `pgup` `pgdn`, `g` `G` | Move through the pane grid |
| Select pane | click, `[` `]` | Highlight a pane |
| Full screen | `enter` / `f`, double-click | Drill into the selected pane; `esc` returns |
| Inspect | hover, `i` | Crosshair, markers and tooltip; `i` turns them off and on |
| Chart style | `s` | Cycle styles: as set, mixed, then each style everywhere |
| Themes | `C` | Next named theme: ember, tide, dusk, lagoon, neon, steel, copper, orchid, azure |
| Disco mode | `d` | New random themes every 0.6 seconds |
| Agent chat | `/` | Open the agent chat; changes apply at once; `esc` closes |
| Undo / redo | `u` / `U` | Step back or forward through dashboard changes, as many times as you like |
| History | `H` | Pick any earlier version of the dashboard to go back to |
| Refresh | `r` | Refetch now (live ranges also refresh every 60 seconds) |
| Commands | `?` | Slide-out list of every key |
| Quit | `q`, `ctrl+c` | Exit |

## Running from source

Sign in to Azure first (azdash reuses `az login`), and for the agent chat sign azdash's Copilot agent in once:

```bash
az login
```

```bash
go run ./cmd/azdash login
```

**The real build.** From the repo folder, start a dashboard from the sample, fill in its `<placeholders>` with your resource IDs, then open it:

```bash
go run ./cmd/azdash new mydash
```

```bash
go run ./cmd/azdash mydash
```

Keep files with real resource IDs out of git; for one in the repo folder, add it to `.git/info/exclude`.

**The prototype** (throwaway reference in `prototype/`, its own Go module). Pass a Front Door profile and an APIM service resource ID, as flags or through `AZDASH_AFD` and `AZDASH_APIM`. This reads them from `mydash.yaml`:

```bash
cd prototype && AZDASH_AFD=$(grep -m1 'Microsoft.Cdn' ../mydash.yaml | awk '{print $2}') AZDASH_APIM=$(grep -m1 'ApiManagement' ../mydash.yaml | awk '{print $2}') go run ./live
```

Pixel charts need a terminal with Kitty graphics (Ghostty, Kitty, WezTerm); elsewhere both fall back to block characters.
