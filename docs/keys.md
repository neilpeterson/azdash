# Keys

Every key, grouped as azdash's `?` panel groups them. Press `?` in azdash for the same list.

## Time

| Key | What it does |
|---|---|
| `1`–`6` | Range: 15m, 1h, 4h, 1d, 7d, 30d |
| `←` `→`, `h` `l` | Previous / next range |
| drag across a chart | Zoom every pane to that window (an instant preview, then a refetch at a finer grain) |
| `esc`, `z` | Back out one zoom |
| `r` | Refresh now (preset ranges also refresh every 60 seconds; zooms don't) |

## Move

| Key | What it does |
|---|---|
| `↑` `↓`, `j` `k` | Scroll the dashboard |
| wheel | Scroll the dashboard |
| `pgup` `pgdn` | Page |
| `g` `G` | Top / bottom |

## Panes

| Key | What it does |
|---|---|
| click, `[` `]` | Select a pane (its border lights up) |
| `enter`, `f`, double-click | Full screen; `[` `]` move to the next pane while full screen |
| `esc` | Back to the dashboard |

## Table (while a table is selected)

| Key | What it does |
|---|---|
| `↑` `↓`, `j` `k`, wheel | Scroll rows (the wheel passes to the page at either end) |
| `pgup` `pgdn`, `space`, `g` `G` | Page, top and bottom of the rows |
| `o` | Sort by the next column; after the last, back to the query's order |
| `O` | Reverse the sort |
| click a header | Sort by that column; click again to reverse |

## Text (while a text pane is selected)

| Key | What it does |
|---|---|
| `↑` `↓`, `j` `k`, wheel | Scroll notes that don't fit (the wheel passes to the page at either end) |
| `pgup` `pgdn`, `space`, `g` `G` | Page, top and bottom |
| cmd-click or ctrl-click a link | Your terminal opens it; azdash never opens URLs. azdash captures the mouse, so some terminals need shift-click too. Only `https:` links are links, and each shows its host. |

## Inspect

| Key | What it does |
|---|---|
| hover over a chart | Crosshair across every chart, markers and a tooltip with exact values |
| `i` | Inspect on / off |

## Agent

See [agent.md](agent.md).

| Key | What it does |
|---|---|
| `/` | Open the chat |
| `ctrl+f` | Chat full screen / side panel |
| drag | Select and copy chat text |
| `ctrl+y` | Copy the agent's last reply |
| `u` `U` | Undo / redo a change (as many steps as you like) |
| `H` | History: go back to any earlier version |
| `esc` | Stop the agent, then leave the chat |

## Colors

| Key | What it does |
|---|---|
| `s` | Cycle chart styles: as set, mixed, then each style everywhere |
| `C` | Next theme, across the whole dashboard (doesn't change the file) |
| `d` | Disco: new random themes every 0.6 seconds |

## App

| Key | What it does |
|---|---|
| `p` | Dashboard parameters (when the file has them): pick a parameter, `enter` opens its choices, type to filter, `enter` applies, `esc` backs out. Choices last for this session; the file keeps its defaults |
| `?` | The key list (scrolls with `↑` `↓` when it doesn't fit) |
| `.` | Header key hints on / off |
| `q`, `ctrl+c` | Quit (`esc` also quits from the plain dashboard) |
