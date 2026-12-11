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

## Query editor

`e` on the selected pane opens it in the query editor: its live preview on top, and its YAML below exactly as the file has it (comments and `${parameters}` included). Edit the title, type, query, fields or options, and see the result before you save. Without a selected pane, the header says to select one.

| Key | What it does |
|---|---|
| `e` | Open the editor on the selected pane |
| `ctrl+r` | Run the text as a preview: the file isn't touched. An error in the text shows the file's own message; the data's outcome reads as `termetry check` says it (`ok · 1 query · 2 series · 48 rows`, `no data`, `this line pane can't show this data: …`) |
| `ctrl+s` | Save: only this pane's lines in the file change, comments and everything else stay as written. It's one version `u` undoes. If the pane changed in the file while you were editing, the save is refused |
| `ctrl+p`, click the preview | Switch between the query and the results (the bottom bar says which way: `ctrl+p results`, `back to the query`). On the results, the preview has the keys, as a selected pane on the dashboard has them (a table's `o` `O` sort, scroll keys, `shift+←` `shift+→` columns). Its mouse works either way: click a header to sort, drag a column edge, wheel its rows, swipe sideways through its columns. `ctrl+p`, `esc` or a click in the text gives the keys back. A table keeps its sort, column widths and sideways scroll when you run again |
| `esc` | Close (from the preview: back to the text); with unsaved changes, `y` discards them and `n` keeps editing |
| arrows, `home` `end` (`ctrl+a` `ctrl+e`), `pgup` `pgdn` | Move |
| `enter` | New line, indented like this one (one step more after a `key:` or `\|`) |
| `tab`, `shift+tab` | Indent two spaces; dedent the line |
| `ctrl+/` | Comment the line out, or back in: `//` inside a `kql: \|` block (KQL's comment), `#` elsewhere (YAML's), after the line's indent |
| `ctrl+k` | Delete to the end of the line |

In a `kql: |` block every line is query text, so `#` doesn't comment a line out there: use KQL's `//` (dimmed in the editor), which `ctrl+/` writes for you. The preview draws the way the dashboard does (images where the terminal supports them); a stat pane's change from the previous window isn't fetched there.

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
| `shift+←` `shift+→`, sideways swipe, shift+wheel | Scroll the columns one at a time, when they don't all fit. `←` `→` still change the time range. The bottom border shows `‹ N` / `N ›`, the columns hidden on the left / right. Sorting to a hidden column with `o`, or expanding one, scrolls it into view. The scroll lasts like the widths |

## Text (while a text pane is selected)

| Key | What it does |
|---|---|
| cmd-click or ctrl-click a link | Your terminal opens it; termetry never opens URLs. termetry captures the mouse, so some terminals need shift-click too. Only `https:` links are links, and each shows its host. |

## History

| Key | What it does |
|---|---|
| `u` `U` | Undo / redo a change (as many steps as history keeps) |
| `h` | History: go back to any earlier version |

termetry keeps each dashboard's newest 200 versions. If the file is deleted or moved, its history is deleted once the file has been missing for 30 days.

## View

| Key | What it does |
|---|---|
| `t` | Next theme, across the whole dashboard: its gradient and background (doesn't change the file) |
| hover over a chart | Crosshair across every chart, markers and a tooltip with exact values |
| `i` | Inspect on / off |
| `.` | Header key hints on / off. They start off: the header shows only `? commands` until you press `.` |

## App

| Key | What it does |
|---|---|
| `p` | Dashboard parameters (when the file has them): pick a parameter, `enter` opens its choices, type to filter, `enter` applies, `esc` backs out. Choices last for this session; the file keeps its defaults |
| `l` | Switch dashboards: the ones `termetry list` finds (the samples, in demo mode). Type to filter, `↑` `↓` pick, `enter` opens, `esc` closes. Clicking the dashboard's name in the header opens it too, and `termetry` with no name starts with it open. The range carries over; zoom, selection and the `t` theme reset; a parameter with the same name keeps its value when the new dashboard accepts it. A file that can't load is listed, and choosing it shows why |
| `?` | The key list (scrolls with `↑` `↓` when it doesn't fit) |
| `q`, `ctrl+c` | Quit |
