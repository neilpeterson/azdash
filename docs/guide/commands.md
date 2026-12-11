# Commands

| Command | What it does |
|---|---|
| `termetry` | Pick a dashboard to open (the dashboard picker) |
| `termetry <name or path>` | Open a dashboard: `<name>.yaml` from this folder, your [own folders](dashboards.md#your-own-folders), or `~/.config/termetry/dashboards/` (Windows: `%APPDATA%\termetry\dashboards\`) |
| `termetry <folder>` | Pick from the dashboards in a folder |
| `termetry list [folder]` | Show the dashboards termetry can find, or a folder's |
| `termetry new [-from <sample>] <name>` | Write a starter dashboard in this folder, from a sample (`-from`, default `edge`; see [Getting started](getting-started.md)). An unknown sample name lists the samples |
| `termetry edit <name>` | Open a dashboard in `$EDITOR`; an open dashboard reloads when you save |
| `termetry validate <name>` | Check a file without opening it (non-zero exit on errors, for CI) |
| `termetry check <name>` | Run every pane's queries and report what each would show: rows, series, errors, no data, a row cap, slow queries. `-json` for scripts and AI agents; exit 1 on errors, and on warnings too with `-strict`. Takes `-range` and `-param` like opening |
| `termetry skills` | Show the AI agent skill; `termetry skills install` writes it where your agent reads skills (`-dir` picks the folder; see [With an AI agent](agent.md)) |
| `termetry demo [sample]` | Open the demo dashboard, or a named sample, on built-in data: no Azure, no sign-in, nothing saved. An unknown sample name lists the samples |
| `termetry audit` | Print where the request audit log is. Over 10 MB it becomes `audit.log.1` beside it, and a new one starts |
| `termetry cache` | Print the disk cache's folder, entries and size; `termetry cache clear` deletes what's in it (see [Cached data](connections/README.md#cached-data)) |
| `termetry version` | Print the version, commit and build date (`-version` does the same) |
| `termetry help` | Print the commands and flags |

## Flags

When opening a dashboard (`termetry demo` takes these too):

| Flag | Default | Meaning |
|---|---|---|
| `-range` | the file's `range`, else `4h` | `15m`, `1h`, `4h`, `1d`, `7d` or `30d` |
| `-pixels` | `auto` | Kitty graphics for charts: `auto` (detect), `on` (force) or `off` (text); see [How charts draw](#how-charts-draw) |
| `-param` | the file's defaults | A [parameter](parameters.md)'s starting value, `name=value`; repeat it for several |

## How charts draw

Charts need a truecolor terminal and draw one way, chosen by the terminal: real anti-aliased images (smooth stroke, glow, gradient fill) through the Kitty graphics protocol where it's supported (Ghostty, Kitty, WezTerm, Rex; detected automatically), and eighth-block text (`▁▂▃▄▅▆▇█`) everywhere else (VS Code's terminal, Terminal.app, iTerm2, Windows Terminal, tmux). `-pixels off` forces text; `-pixels on` forces images.
