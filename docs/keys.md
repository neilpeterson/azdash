# Keys

Every key, grouped as termetry's `?` panel groups them. Press `?` in termetry for the same list.

The keys follow a few rules, so most can be guessed:
- One key per action. The only alias is a vim letter next to its arrow (`↑` `↓`, `j` `k`).
- Shift reverses: `g` `G`, `o` `O`, `u` `U`.
- `[` and `]` step back and forward through the panes.
- `esc` backs out one step at a time and never quits. `q` quits.

## Time

| Key | What it does |
|---|---|
| `1`–`6` | Range: 15m, 1h, 4h, 1d, 7d, 30d |
| `←` `→` | Previous / next range |
| drag across a chart | Zoom every pane to that window (an instant preview, then a refetch at a finer grain) |
| `esc` | Zoom back out one step |
| `r` | Refresh now, in full (preset ranges also refresh on their own, every 1 to 15 minutes by range; zooms don't) |

## Panes

| Key | What it does |
|---|---|
| `]` `[`, click | Select the next / previous pane (its border lights up). While full screen, flip to the next / previous pane |
| `enter`, double-click | Full screen the selected pane |
| `esc` | Back: show all of a line chart's series, leave full screen, then clear the selection |
| `↑` `↓`, `j` `k`, wheel | Scroll the dashboard |
| `pgup` `pgdn`, `space` | Page |
| `g` `G` | Top / bottom |

A selected table, bar or text pane takes the scroll keys for its own rows (the wheel passes to the page at either end).

## Line chart

| Key | What it does |
|---|---|
| click a legend name | Show only that series, on its own scale; click it again to show all |
| shift-click or ctrl-click a legend name | Add or remove that series (if your terminal keeps shift-click for selecting text, use ctrl-click) |
| `f` | While the chart is selected: show each series alone in turn, then all again |
| `esc` | Show all series again |

Hidden series stay in the legend, dimmed. It's only for this session: the file doesn't change.

## Table (while a table is selected)

| Key | What it does |
|---|---|
| `o` `O` | Sort by the next column; reverse the sort. After the last column, back to the query's order |
| click a header | Sort by that column; click again to reverse |
| double-click a header | Widen that column to its longest value (the others squeeze); double-click again to put it back. The sort doesn't change |
| drag the line after a header | Resize that column, to at least 4 characters (the line lights up under the pointer); the columns to its right give up room. Widths last until you quit, through refreshes and range changes, and reset if the query's columns change |
| double-click the line after a header | Fit that column to its longest value, so all its text shows; the columns to its right give up room |

## Text (while a text pane is selected)

| Key | What it does |
|---|---|
| cmd-click or ctrl-click a link | Your terminal opens it; termetry never opens URLs. termetry captures the mouse, so some terminals need shift-click too. Only `https:` links are links, and each shows its host. |

## History

| Key | What it does |
|---|---|
| `u` `U` | Undo / redo a change (as many steps as you like) |
| `h` | History: go back to any earlier version |

## View

| Key | What it does |
|---|---|
| `c` | Next theme, across the whole dashboard (doesn't change the file) |
| hover over a chart | Crosshair across every chart, markers and a tooltip with exact values |
| `i` | Inspect on / off |
| `d` | Disco: new random themes every 0.6 seconds |
| `.` | Header key hints on / off. They start off: the header shows only `? commands` until you press `.` |

## App

| Key | What it does |
|---|---|
| `p` | Dashboard parameters (when the file has them): pick a parameter, `enter` opens its choices, type to filter, `enter` applies, `esc` backs out. Choices last for this session; the file keeps its defaults |
| `l` | Switch dashboards: the ones `termetry list` finds (the samples, in demo mode). Type to filter, `↑` `↓` pick, `enter` opens, `esc` closes. Clicking the dashboard's name in the header opens it too, and `termetry` with no name starts with it open. The range carries over; zoom, selection and the `c` theme reset; a parameter with the same name keeps its value when the new dashboard accepts it. A file that can't load is listed, and choosing it shows why |
| `?` | The key list (scrolls with `↑` `↓` when it doesn't fit) |
| `q`, `ctrl+c` | Quit |
