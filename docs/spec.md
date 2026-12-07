# azdash specification

Status: **ideation**. This is a running list of the components to specify. Each one notes what we explored in a throwaway prototype (deleted in #7) and what is still open. azdash is rebuilt from this spec, so anything worth keeping must be written here.

Labels: **Explored** = tried in the prototype; **Decided** = settled; **Draft** = a proposal derived from the prototype, to confirm; **Prototype-only** = scaffolding that must not be carried into the product; **Open** = needs a decision.

## Scope

Decided (#44): azdash is a general Azure Monitor dashboard for any resource type, architecture and support or SRE scenario, in the way native Azure dashboards are. Front Door plus APIM was the first dashboard, not the model: no pane, format or default may assume a resource type. HTTP status coloring is one formatting option among others. The work to get there is tracked in #44; each child issue is designed on its own.

### Sign-in belongs to other tools

Decided: azdash never handles credentials. It never asks for, stores, caches or logs a password, key, token or connection string, in the dashboard file, settings.yaml, the cache, the history or the audit log. Every connector signs in through a local tool the user already uses and that keeps its own credentials: Azure through the Azure CLI (`az login`, reused by the credential), the agent through the `copilot` CLI (`azdash login` runs `copilot login`; the token stays in the system credential store), and any future connector through its own CLI or the OS credential store. azdash only names *what* to read (resource IDs, workspace IDs, queries), never *how to sign in* to it. Reads that return secrets stay blocked by the read-only guard (component 16), so an agent edit can't fetch one either. When sign-in is missing or expired, azdash says which tool to run (`run az login`), and never offers to sign in itself.

### Widgets and data connections

Decided (#44): azdash is built so new kinds of data and new kinds of panes are added without touching each other, in the way Grafana separates data sources from panels. The aim is to stay an Azure dashboard while keeping the option of a general terminal telemetry dashboard later: the same core with other connectors. The code shape is in [architecture.md](architecture.md) (Widgets and data connections).

- **Frames are the one data shape.** Every connection returns frames and every widget reads frames. A frame is a set of equal-length columns (fields), each typed (time, number, string, bool), with optional labels and field settings. A time series is a frame with a time field and one numeric field per series, the split value carried in the field's labels; a table is a frame; a single value is a one-row frame. The cache, stale-while-revalidate, failed-refresh handling and the zoom preview work on frames, once, for every widget.
- **Connectors and connections.** A connector is a kind of data source compiled into the binary; a connection is a named, configured instance of one. Connectors are read-only by contract: each declares its request policy, and the Azure connector uses the read-only guard (component 16). Connectors never take credentials (see Sign-in belongs to other tools): Azure uses `az login`; a future connector signs in through its own CLI or the OS credential store, never through settings, the environment or the dashboard file.
  - The **`azure`** connector (one connector with several query kinds, as Grafana's Azure Monitor data source has):

    | Query kind | Reads | Status |
    |---|---|---|
    | `metrics` | Azure Monitor platform metrics | exists (today's `metric:`) |
    | `logs` | KQL scoped to a resource | exists (today's `query:`) |
    | `logs` | KQL against a Log Analytics workspace or Application Insights | #34 |
    | `resource-graph` | Resource Graph queries (inventory) | new |
    | `health` | Resource Health status and fired alerts | #40 |

  - Other connectors (Prometheus, OpenTelemetry, Loki, SQL, an MCP server as a source) are out of scope for #44; the interfaces must allow them without changing widgets.
- **Widgets.** A widget is a kind of pane (Grafana's panel types), named by the pane's `type:`. Each declares its options (decoded from the pane's `options:`) and which frame shapes it accepts; a pane whose data doesn't fit says so in the pane instead of drawing nonsense. In scope for #44:

  | Widget | Shows | Status |
  |---|---|---|
  | `line` | time series from metrics or KQL, several series, threshold lines | exists; #35, #37 |
  | `table` | any frame, per-column formatting | exists; #38 |
  | `stat` | one big value, trend, thresholds | #36 |
  | `state` | health and alert state as a list or tile strip | #40 |
  | `text` | Markdown notes and links (no data) | #41 |
  | `bar` | horizontal bars by category | #42 |
  | `pie` | shares, as a pie or donut | #42 |
  | `heatmap` | a distribution over time | #42 |

  `gauge` (component 3) stays planned for later.
- **Field settings are shared by every widget.** Unit, decimals, display name, color, thresholds and value mappings are set the same way for any widget, as Grafana's field config: defaults for the pane plus overrides matched by field name. HTTP status coloring becomes one built-in mapping rather than a rule inside the line and table panes. The first keys (`unit`, `display`, `mapping`) are decided for #57 (see Configuration); thresholds and decimals are designed with #36 (thresholds) and #38 (table formatting).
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
   - Decided (#15): `.` hides the header's key hints, leaving only `? commands`, and shows them again. The chat and the history list keep their own hints while they have focus. It lasts for the session (not saved, no YAML key) and starts with the hints shown. The `?` fly-out lists it in the app group as `. key hints on / off`.
   - Explored: a command fly-out (`?`) that slides in from the right and lists every key by group (time, move, panes, inspect, agent, colors, app); `?` or `esc` closes it.
   - Decided (#16): in the fly-out, a blank row separates each group title from its first key, and another separates groups. Decided (#27): when the groups don't fit the height, the panel scrolls instead of leaving groups off, so every key is reachable at the minimum size (100x18). While it's open, `↑↓`/`j k`, `pgup`/`pgdn`/space, `g`/`G`/`home`/`end` and the wheel over it scroll the panel (not the page or a selected table); the spacing stays. `↑ N more` (keys above) sits right-aligned in the blank row under the panel title, `↓ N more` (keys below) in the blank row above the footer, and the footer reads `↑↓ scroll · ? or esc to close`. Reopening starts at the top. Key descriptions fit the panel (23 columns) and are clipped, never drawn over the border; `s` reads `cycle chart styles`.
   - Explored: vertical scrolling (`↑↓`/`j k`, mouse wheel, `pgup`/`pgdn`, `g`/`G`) with a scrollbar on the right edge.
   - Explored: pane selection (click, or `[ ]`) with the border lit in the pane's theme color; the view scrolls to keep the selection on screen. Every pane type is part of the cycle; the log table comes after the charts.
   - Explored: full-screen drill-in (`enter`/`f` or double-click); `[ ]` flips panes while full screen; `esc` returns to the dashboard at the same scroll position; the header shows a breadcrumb (`azdash › requests › front door · <name>`).
   - Decided: the breadcrumb's second item is the dashboard's `name` from its file (the prototype hardcodes `requests`).
   - Key map (complete, as explored). Keys act on the dashboard unless the chat has focus; a selected table takes over the scroll keys.

     | Key | Action | Context |
     |---|---|---|
     | `1`–`6` | Range 15m, 1h, 4h, 1d, 7d, 30d | Always |
     | `←` `→`, `h` `l` | Previous / next range | Always (`t`, `tab` also next range) |
     | drag | Zoom every pane to the dragged window | Over a chart |
     | `esc`, `z`, `backspace` | Back out one level: closes `?`, cancels a drag, leaves full screen (not `z`), pops a zoom, closes the chat, then quits | Dashboard |
     | `↑` `↓`, `j` `k` | Scroll 2 rows | Page; one table row when the table is selected |
     | wheel | Scroll 3 rows | Page; table rows when over the table (passes to the page at the ends) |
     | `pgup` `pgdn`, space | Scroll a screen | Page; a table page when selected |
     | `g` `G`, `home` `end` | Top / bottom | Page; table top/bottom when selected |
     | `[` `]`, click | Select previous / next pane | Wraps; the table comes after the charts |
     | `enter`, `f`, double-click | Full screen the selected pane (toggle) | Dashboard |
     | hover | Crosshair, markers, tooltip | Over a chart |
     | `i` | Inspection UI on/off | Always |
     | `o` / `O`, header click | Sort by next column / reverse | Table selected |
     | `s` | Cycle chart styles: as set, mixed, then each style everywhere | Always |
     | `C` | Next named theme (whole dashboard; doesn't change the file) | Always |
     | `d` | Disco: reroll random themes every 625ms (toggle) | Always |
     | `/` | Open the agent chat | Dashboard |
     | `enter` / `tab` / `esc` | Send / cycle example requests / stop the agent or close the chat | Chat focused |
     | `ctrl+f` | Chat full screen / back to the side panel | Chat focused |
     | drag | Select transcript text; release copies it | Over the chat |
     | `ctrl+y` | Copy the last agent reply | Chat focused |
     | `u` / `U` | Undo / redo the last dashboard change (repeatable) | Dashboard |
     | `H` | Change history: pick any earlier version to go back to | Dashboard |
     | `r` | Refresh now | Always |
     | `?` | Command fly-out | Always |
     | `.` | Key hints in the header on / off | Dashboard |
     | `q`, `ctrl+c` | Quit | `ctrl+c` always; `q` when the chat isn't focused |
   - Notes on the key map: `tab` means "next range" on the dashboard and "next example" in the chat (fine, since focus decides); `space` pages; `h`/`l` change the range rather than move left/right.
   - Open: switching dashboards, a command palette with search, pane-number shortcuts.

2. **Time & zoom**
   - Explored: a global time range shared by all panes; drag to select a window, which zooms every pane together; a zoom stack where `esc` steps back one level; an instant preview, then a refetch at a finer grain.
   - Open: panning a zoomed window, absolute and custom ranges, a time-range picker.

3. **Pane types**

   A dashboard is a set of panes. Every pane type shares one contract, so new chart and table types can be added without changing navigation, layout or refresh.

   - **Shared contract** (explored with the line chart and the table):
     - A rounded box with a superscript hotkey number and a title inset into the top border, and a dim caption in the bottom border.
     - Decided (inner padding, #10): text keeps clear of the box. In a line pane: a blank row under the title border, the legend row (swatches and totals from the left, `peak` right-aligned), a blank row, then the chart; the legend, `peak`, axis labels and the chart sit three blank columns in from each side border. A failed-refresh note goes in the blank row under the legend. A short pane (under 12 rows inside) drops the blank rows (the legend on the first row inside, the chart right below) but keeps the three-column sides. In a table pane: a blank row under the title border when the pane is at least 8 rows inside, and columns two blank columns in from each side; the hairline rule and zebra bands still run the full inner width.
     - Its own data fetch, run concurrently with the other panes, using the dashboard's time range (preset or zoom); refetched on range change, zoom, `r` and the 60s auto-refresh; cached per range.
     - The same states: loading, no data, error, and a failed refresh that keeps the last good data.
     - Selection with `[ ]` or a click (the border lights in the theme's mid color), full screen with `enter`/`f` or double-click, `esc` back.
     - A color theme from the dashboard's themes.
     - Its own keys only while it's selected (for example a table's `o` sort and row scrolling); the header hints show them.
   - **Types so far**:
     - `line`: a time-series line chart of one metric, optionally split by a dimension (see Chart styles).
     - `table`: the rows of a KQL query (see Table pane).
   - **Planned**: more chart types (stat/KPI tiles, bar charts, sparklines, heatmaps, gauges and meters, mirrored up/down graphs, if they come back) and more table types (aggregated top-N tables, tables with inline sparklines and meters).
   - Open: how a pane's type and options are declared in the dashboard file; whether a pane can mix types (for example a stat strip above a chart).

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
   - Open: percentiles (p95) where Azure offers them, several metrics or resources in one chart, line charts from KQL (`bin(TimeGenerated, …)`), whether the themes' 4xx/5xx colors become general warning and error colors (#44).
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
   - Decided: all six styles ship (`pixels`, `blocks`, `hd`, `glow`, `braille`, `sextant`); `s` cycles through them.
   - Open: octants (2×4 solid, Unicode 16) as another text style.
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
   - **Selection and full screen**: same as other panes. `[ ]` reach the table after the charts; `enter`/`f` or double-click shows only the table, filling the view, with the breadcrumb `azdash › requests › <title> · <resource name>`. The table is hidden while a chart is full screen.
   - **States**: loading (`loading <range> from Log Analytics…`), no rows (`no rows; is diagnostic logging on for <resource name>?`), error, and a failed refresh that keeps the last rows and shows `refresh failed` above them.
   - Open:
     - Server-side sorting: re-query with `| sort by <column>` so a sort covers the whole range, not just the newest 200 rows.
     - Selecting a row and acting on it (details view, syncing with the chart crosshair by time).
     - Column config in the dashboard file (which columns, labels, kinds, widths) instead of only name-based guessing.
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
   - Decided (#47): disco ball mode on `b`, an easter egg: it is left out of the `?` fly-out, the README and the key map table above. It is everything disco mode does (theme rerolls, the DISCO badge), plus a pixelated mirror ball (half-block pixels, 8 to 18 cells wide with the pane) hanging on a cord from the top border of the first chart in the file (a line pane: tables and other pane types are skipped), right of center. It stays pinned there: selecting or full-screening another pane doesn't move it, and while another pane is full screen the ball and its light are not shown. The ball spins about its vertical axis (silver tiles, light from the upper left, tiles flashing white or a disco color as they turn into the light). Its light covers the whole dashboard: six faint colored beams turning with the ball, and sparkles (`·` `+` `✦`) drifting and twinkling over every pane, only on empty cells and chart gridlines (never data, text or box borders). The `?`, history and chat panels draw over the light; `pixels` charts are cut around the ball (beams don't tint images; sparkles show over them). `b` and `d` toggle their own mode; the other key switches mode without stopping disco. It animates at about 30fps only while the ball is on. `C` turns either mode off.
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
   - Decided: `C` cycles the named themes live across the whole dashboard, in the order above, and the header shows `theme: <name> n/9`. It doesn't change the file; the dashboard's `theme:` sets the starting theme. (`C` was "curated themes" in the prototype; random colors on `c` stay dropped.)
   - Open: light mode.

8. **Layout**
   - Explored: header / panes (the footer was removed when hints moved to the header); graceful truncation at narrow widths (legend priority, axis-label priority over the timezone, clipped titles and captions).
   - Explored: a grid of two columns when the pane area is at least 100 columns wide, otherwise one; a short last row spans the full width. Tried 2×2 and 2×5 grids. Current layout: a 2×2 chart grid (Front Door, APIM, Front Door, APIM) plus a full-width log table as the third row; all three rows share the height equally, or scroll when that would drop below the minimum.
   - Decided (outer spacing, #10): a blank row between the header and the first pane row; one blank column at the left and right screen edges (the right one holds the scrollbar); a two-column gap between side-by-side panes; a blank row between pane rows. The gaps come out of the space the rows share, so rows still fill the screen. Full screen uses the whole area below the header with no margins.
   - Explored: a minimum pane height (16 rows). Rows fill the screen when they fit; otherwise each row is fixed (two per screen) and the pane area scrolls. Short panes drop their spacer rows.
   - Learned: shrinking 10 panes into one screen makes the charts useless; scrolling keeps them readable.
   - Open: grid layout definition in config, tile sizing rules (spans, fixed heights), responsive behavior.

9. **Configuration**
   - Prototype-only: resource IDs passed by flags or environment variables (`-afd`/`AZDASH_AFD`, `-apim`/`AZDASH_APIM`), and the hardcoded panes.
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
     - Decided: a pane whose resource ID is still a `<placeholder>` fetches nothing and shows `fill in this pane's resource ID in the dashboard file`; `azdash validate` lists such panes and still exits 0. (#57 widens this to any placeholder in a query or connection; see the #57 keys below.)
     - No secrets live in the file; resource IDs are not secrets but example files use placeholders.
   - Decided: `azdash <name>` looks for `<name>.yaml` in the current folder first, then in `~/.config/azdash/dashboards/` (on Windows, `%APPDATA%\azdash\dashboards\`). A path to a file also works. Teams can keep dashboards in a repo; personal ones live in the config folder.
   - Decided: per-pane `style` and `theme` keys (see Chart styles and Theme), plus a dashboard-level `style`.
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

     The shape above is fixed; the keys are decided below (#57), and #38 adds table formatting keys.
   - Decided (#57): the keys of the new format.
     - **Queries.** A metrics query is `{ connection, kind: metrics, resource, metric, aggregation, split }`; a logs query is `{ connection, kind: logs, resource, kql }`. `connection` is optional and defaults to `azure`; `aggregation` defaults to `sum`; `split` is optional. Unknown query keys are errors. The old `metric:` block's `name` becomes `metric`.
     - **Pane keys.** `title`, `type`, `width`, `height`, `style` and `theme` stay on the pane, because they apply to every widget. `options:` holds only a widget's own settings; `line` and `table` have none yet, so `options:` is accepted and empty for them.
     - **Connections.** In #57 they are declared only in the dashboard file's top-level `connections:` map (`name: { type: azure }`). An `azure` connection exists even when the map doesn't name one. Connections in `settings.yaml`, shared across dashboards, come with #34; when both declare a name, the dashboard file wins.
     - **Several queries.** `queries:` (a list) is accepted; `query:` is a list of one, and a pane has one or the other. A `line` pane draws every series from all its queries on one chart. A `table` shows one frame, so a table with more than one query shows the rejected-data message below. #37 designs combining queries further.
     - **Field settings.** `fields: { defaults: {…}, overrides: [ { match: <field name>, … } ] }`. An override applies to the field whose name matches exactly and wins over `defaults`. The keys are:
       - `unit`: the units the old `metric.unit` allowed (`count`, `ms`, `seconds`, `percent`, `bytes`, `bytes/s`, `count/s`). The old `metric: { unit: ms }` upgrades to `fields: { defaults: { unit: ms } }`.
       - `display`: `auto` (the default), `text`, `number`, `time`, `status` or `meter` (a value plus a gradient meter, today's duration column).
       - `mapping`: `http-status`, the one built-in mapping: values read as HTTP status codes or classes and colored 2xx/3xx/4xx/5xx from the pane's theme.
     - **Inference stays the default.** `display: auto` does what azdash does today: a table column named like a status code (`responseCode`, `statusCode`, `resultCode`) displays as `status` with `http-status`; one named like a duration (`…duration…`, `…ms`) as `meter`; a line split whose values all read as status classes is colored with `http-status`, and any other split is a value split (#32). So a file with no `fields:` key looks exactly as it does today; `fields:` overrides the guess per field.
     - **Titles and captions** come from the connection, not the widget: a connection describes a query with a short name for the title (for azure, the resource's name) and a caption (for azure, `Requests (sum) by GatewayResponseCodeCategory`, or the log table's name and row count as today). Widgets never read connector-specific keys such as `resource`. The text on screen doesn't change.
     - **Placeholders.** A pane whose query, or whose connection's settings, has any string value containing a `<placeholder>` fetches nothing and shows `fill in this pane's <placeholder> in the dashboard file` (naming the first one found, e.g. `<subscription-id>`). This replaces the resource-ID-only check; `azdash validate` lists such panes and still exits 0.
     - **Data a widget can't show.** When a pane's frames don't fit its widget, the pane shows `this <type> pane can't show this data: <reason>`, centered and dim like `no data for this range` (not in the error color: the query worked, the pane is set up wrong). Example reason: `2 queries; a table shows one`.
     - **Upgrading.** An old file (`metric:`, `query: { resource, kql }`) is upgraded in memory when it loads and is never rewritten just by loading; the next agent change, undo/redo or history restore saves the new form. `azdash validate` accepts both forms. `azdash new` writes the new form and `examples/sample.yaml` uses it. There is no separate migrate command.
   - Decided: a sample dashboard ships in the repo at `examples/sample.yaml`: the prototype's top two charts (Front Door `RequestCount` (sum) and APIM `Requests` (sum) split by `GatewayResponseCodeCategory`, side by side) and the APIM log table as a full-width row below them. Resource IDs are placeholders. `azdash new <name>` writes this sample as the starter file, and the phase 1 parity check runs it against real resources.
   - Decided: azdash's own state lives in the user state folder: `$XDG_STATE_HOME/azdash`, else `~/.local/state/azdash` (Windows `%LOCALAPPDATA%\azdash\state`). It holds the request audit log (`audit.log`), azdash's Copilot home (`copilot/`) and the dashboard history (one folder per dashboard, keyed by the file's absolute path; never next to the file). The data cache is separate, in the user cache folder (see component 14).
   - Decided: user settings (not per dashboard) live in `~/.config/azdash/settings.yaml` (Windows `%APPDATA%\azdash\settings.yaml`): the agent's `model` and the `sendData` opt-in.
   - Open: multi-dashboard features.

10. **Command line**
    - Decided commands:
      - `azdash <name or path>`: open a dashboard.
      - `azdash list`: show the dashboards it can find (current folder and config folder), with where each lives.
      - `azdash validate <name or path>`: check a file against the schema and exit non-zero on errors, without opening the dashboard (for CI).
      - `azdash new <name>`: write a starter dashboard file in the current folder (with placeholder resource IDs).
      - `azdash edit <name>`: open the file in `$EDITOR`; a running dashboard hot-reloads when it's saved.
      - `azdash audit`: print the path of the request audit log.
      - `azdash login`: sign azdash's Copilot agent in. It runs `copilot login` against azdash's own Copilot home (see Agent), not the user's `~/.copilot`.
      - `azdash mcp <name or path>`: serve that dashboard's config tools over MCP on stdio, for an agent running outside azdash (bring your own agent). It opens no network port.
    - Flags for opening a dashboard: `-style <name>` and `-pixels auto|on|off` (see Chart styles), `-range <15m…30d>` to override the default range, `-model <name>` for the agent's model.
    - Open: install method (`go install`, Homebrew, winget), a `--version` flag.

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
   - Open: workspace-scoped queries, KQL charts (`bin(TimeGenerated, range/N)`), metric batching, other resource types.

13. **Authentication**
    - Explored: Azure CLI credential (reuses `az login`).
    - Draft (error handling): errors show inside the affected pane, never as a crash, and the rest of the dashboard keeps working. Each error says what to do:
      - Not logged in or token expired: `not signed in to Azure: run az login`.
      - No access to a resource (403): `no read access to <resource name>`.
      - Resource or metric not found (404 / bad metric): `not found: <resource or metric>`.
      - Throttled (429): back off using the `Retry-After` header and keep showing the last data with `refresh delayed`.
      - Network failure or timeout (45s per request): keep the last data and show `refresh failed`.
      - Query returns nothing because diagnostic logs aren't sent to Log Analytics: `no rows; is diagnostic logging on for <resource>?` (shown when a range has zero rows).
    - Decided: credentials only ever come from the user's own tools (see Sign-in belongs to other tools); azdash adds no credential types of its own.
    - Open: tenant/subscription selection.

14. **Data loading & refresh**
    - Explored: concurrent fetch per pane, a 60s auto-refresh for live ranges, an in-memory cache per range, keeping old data and showing an error when a refresh fails, and trimming empty trailing buckets.
    - Decided: a disk cache with stale-while-revalidate. On launch, each pane draws its last cached data at once (marked with when it was fetched), then refreshes in the background and redraws when fresh data lands. The cache holds data only, never tokens or credentials, and lives in the user cache folder (`~/.cache/azdash` on Linux, `~/Library/Caches/azdash` on macOS, `%LOCALAPPDATA%\azdash` on Windows).
    - Open: cache size limits and expiry, rate limits, incremental refresh (fetch only the newest buckets).

15. **Agent (chat-driven dashboards)**
    - Idea: an in-TUI chat pane where a model creates, updates and rearranges dashboards by editing the config file; the dashboard hot-reloads.
    - Leaning: the config file plus a JSON Schema is the contract; the agent edits through schema-validated tool calls rather than rewriting the whole file; it is grounded with read-only discovery tools (Resource Graph, metric definitions, Log Analytics schemas); there is a diff preview with accept or reject, and undo through config history.
    - Discovery: the agent can find resources that were not specified (for example "chart my APIM 5xx"), through read-only tools, and add them to the config.
    - Explored (mock, not connected; its `y`/`n` approval card is replaced by apply-at-once, see below): a chat panel on the right (`/` opens, about 30% of the width; the dashboard shrinks or stacks to fit). A turn shows the user message, a thinking spinner, tool-activity lines (spinner, then ✓), a streamed reply, then a proposed-change card with `~ - +` lines; `y` applies, `n` discards, `u` undoes. One `esc` closes the chat (if the agent is mid-turn, the first `esc` stops it instead). Applied changes alter the live view, flash the changed pane's border, and note hidden series in the pane caption. `tab` cycles example requests. Scripted intents: errors only, swap panes, change range, focus one pane, reset.
    - Model providers (recommended, not built):
      - The agent needs a model and tools. azdash owns the tools in every case; the model sits behind a pluggable provider.
      - **Tools first, as an MCP server.** azdash's tools (read and edit the dashboard config, read-only Azure discovery) are built once as an MCP server inside azdash. Every provider uses the same server, and it is where the read-only guarantee (component 16) is enforced: the tools are typed, and no tool can write to Azure or run a shell.
      - **Provider: model endpoint.** azdash calls a model API directly (Microsoft Foundry, Azure OpenAI or the Anthropic API) with only azdash's tools. Foundry can authenticate with Entra through the `az login` credential, so no API key is stored. Strictest option, because the model can only call what azdash gives it; the default for teams.
      - **Provider: installed agent.** Reuse an agent already on the machine and signed in, so there's no endpoint to set up:
        - GitHub Copilot through the Microsoft Copilot SDK v2 (Go module `github.com/microsoft/copilot-sdk/go/v2`; formerly the GitHub Copilot SDK at `github.com/github/copilot-sdk/go`, renamed and moved with 2.0 at Ignite, November 2026; official SDKs exist for Go, TypeScript, Python, .NET, Java and Rust). The SDK starts the Copilot CLI (`copilot`, which must be on the PATH or bundled) in server mode and talks to it over JSON-RPC on stdio; it handles sessions, streaming and multi-turn. azdash registers its own tools or points the session at its MCP server, and uses the SDK's pre-tool-use hook (allow, deny or ask per call) to refuse every tool that isn't azdash's, so Copilot's built-in shell and file tools never run.
        - Claude Code the same way, through its non-interactive mode with only azdash's MCP tools allowed (exact flags to be confirmed; its Agent SDK is Python and TypeScript, not Go).
        - Trade-off: the read-only guarantee then also depends on the installed agent honoring the tool restrictions, so azdash must deny by default and verify each call, not rely on the agent's configuration alone.
      - **Bring your own agent (no model in azdash).** Because the tools are an MCP server, the user can also connect Claude Code or Copilot from another pane (for example a Rex split) and chat there; azdash hot-reloads as the config changes. Simplest, but the chat and the approve/reject diff card live outside azdash.
      - Answered (spike; Copilot SDK v2.0.8 with Copilot CLI 1.0.116; confirmed live on 2026-12-06):
        - SDK and CLI versions must match on protocol. The CLI reports a protocol version when the SDK connects, and the SDK refuses any version outside its range. Copilot CLI 1.0.113 and later speak protocol 4, which only the v2 SDKs support; every 1.x SDK (in any language) speaks protocol 3, and 1.0.112 is the last protocol-3 CLI. azdash uses v2. The first build used the 1.x Go module (`github.com/github/copilot-sdk/go` v1.0.35), whose newest release is still protocol 3, and failed with `SDK supports versions 3-3, but server reports version 4`. See microsoft/copilot-sdk issue 2927 and the SDK's `docs/v2-breaking-changes.md`.
        - azdash doesn't route its tools through MCP for Copilot: it registers them in-process as SDK tools (`Tools.Definitions`), and the SDK calls their Go handlers directly. So the CLI's folder-trust gate for MCP servers never applies, and no MCP server is configured (`MCP.Servers` is empty).
        - Per the SDK, every tool call, built-in or registered, goes through the session's pre-tool-use hook (`Hooks.Handlers.OnPreToolUse`, which can allow or deny with a reason). azdash denies any name that isn't one of its tools. Live result: asked to run `ls` and read `/etc/hosts`, the model reported that it had only azdash's tools and no shell or file access, and no other tool started. The allowlist keeps the built-in tools out of the model's view, so the hook has had no call to deny yet; it stays as a backstop. In a second live turn the model called `get_dashboard`, then `set_range` and `set_theme` in parallel; both changes were saved and reported as Change events with their diffs. Re-run with `AZDASH_LIVE=1 go test ./internal/agent/copilot -run TestLive -v` (needs `azdash login`).
        - Lock-down, in layers:
          - The client runs in `ModeCodingAgent`, with everything below set explicitly. `ModeEmpty` (v2's multi-tenant safe mode) was tried first, but it sets `COPILOT_DISABLE_KEYTAR=1`, so the runtime can't read the token `copilot login` keeps in the system credential store and reports `Not authenticated`. Using it would mean azdash handling the GitHub token itself, so it isn't used.
          - `Tools.AvailableTools` lists only azdash's tool names; the hook denies everything else; the permission handler rejects every request (azdash's tools set `SkipPermission`, so they never reach it).
          - Also off: config discovery, skills, repository hooks, host git, extensions, on-demand instruction discovery, cross-session store, embedding retrieval, memory, experimental mode and session telemetry; custom agents are local-only with no built-in agents.
          - The CLI runs in an empty temporary working folder that is removed on exit.
        - azdash has its own Copilot home: `<state folder>/copilot` (for example `~/.local/state/azdash/copilot`), passed to the CLI as `COPILOT_HOME`. A separate home means the user's `~/.copilot` hooks, plugins, skills, MCP servers and settings never load. It holds only azdash's sign-in and Copilot's session data.
        - Sign-in: `azdash login` runs `copilot login` against azdash's Copilot home (browser flow on a desktop, device code over SSH); the token goes to the system credential store. A session that isn't signed in shows `Copilot isn't signed in for azdash: quit and run azdash login`.
        - The SDK starts the CLI found at `COPILOT_CLI_PATH`, else `copilot` on the PATH, else `~/.local/bin/copilot`, with `--headless --no-auto-update --stdio`. With `--no-auto-update` the CLI runs the version bundled in its executable, which can be older than `copilot --version` reports; session options newer than that build are rejected (`hooks.enableHostHooks` is, on 1.0.116), so azdash sends only options it understands (`execution.maxToolTurns` is rejected too).
        - A protocol mismatch, if the CLI moves ahead again, shows `this Copilot CLI and azdash's Copilot SDK don't speak the same protocol…`.
    - Decided: the Copilot SDK provider ships first.
    - Later providers (tracked, not dropped): the model endpoint provider (Foundry, Azure OpenAI or Anthropic API), the Claude Code provider, and bring-your-own-agent over the MCP server. The provider interface must allow adding them without changing the tools or the chat UI.
    - Decided: agent changes apply at once; there is no approve/reject step. Every change (by the agent or by hand) is saved as a version in the dashboard's history:
      - `u` undoes the last change and can be pressed repeatedly to step further back; `U` redoes.
      - `H` opens the history: a list of versions with when they were made, who made them (agent or file edit) and a one-line summary; picking one goes back to it (itself saved as a new version, so nothing is lost).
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
      - Copying text: azdash captures the mouse (hover, drag-zoom, clicks), so the terminal's own selection doesn't work. The chat has its own: drag over the transcript to select (highlighted, drag past the top or bottom edge to scroll), release to copy. Line markers (`▍`, tool marks, the streaming cursor) are left out, lines wrapped by the panel are joined back with a space, and real line breaks are kept. `ctrl+y` copies the last agent reply whole. A click without a drag clears the selection; the first `esc` drops a selection before it closes the chat. The panel's top border shows `✓ copied N chars` for 1.5s.
      - The copy goes to the clipboard two ways: the OS tool when there is one (`pbcopy`, `clip`, `wl-copy` or `xclip`) and always OSC 52 (written with the next frame), so it also works over SSH in terminals that allow OSC 52 clipboard writes.
      - The mouse wheel over the panel scrolls the transcript; `↓ N more` shows when it's scrolled up.
    - Built (chat panel): `/` opens and focuses it; the session starts on the first message. A turn shows the user message, `thinking` with a spinner, a line per tool (spinner, then `✓`, or `✗` with the error), the streamed reply with a cursor, and an `applied` card with the diff (`+`/`-` lines, at most 14 rows) and `saved · u undoes it (outside the chat)`. The changed pane's border flashes for 1.5s. While a turn runs the input shows `working · esc stop`; one `esc` stops the turn (`■ stopped`), the next closes the panel. `tab` cycles example requests; ↑/↓ and the wheel scroll the transcript. A start failure (no CLI, version gap, not signed in) shows as an error line, and the next message retries.
    - Built (discovery, #2): four read-only tools, served by the Copilot provider and `azdash mcp` alongside the config tools. Every call goes through the guard and the audit log.
      - `find_resources {type?, name?, resource_group?, tag?, limit?}`: Resource Graph over every subscription the account can read. At least one filter; `type` is exact (`Microsoft.ApiManagement/service`), `name` a case-insensitive substring, `tag` a name or `name=value`. The query is built from fixed operators, and each value is checked against a character allowlist and quoted, so nothing the model sends becomes query code. Returns id, name, type, resource group, location and subscription, at most 50, ordered by name.
      - `list_metrics {resource}`: the resource's metric definitions: name, unit, primary aggregation, supported aggregations in the file's names (`sum avg min max count`) and dimensions. Azure answers an account that can't read a resource's metrics with an empty list rather than an error, so an empty result says that it may be either.
      - `list_tables {resource, table?}`: the Log Analytics tables holding the resource's logs in the last day (a resource-centric `union withsource` query, at most 200), or with `table` its columns (`getschema`). Table names must be identifiers.
      - `test_query {resource, kql, range?}`: runs the KQL with `| take 50` appended, over the range (default 4h). Returns the columns, the row count and whether the cap was hit, never row values; with `sendData` on it adds up to 5 sample rows. A failed query returns Log Analytics' own explanation (for example where it failed to parse).
      - Errors: a 400 keeps its short message for panes (`bad request: <code>`) and carries Azure's innermost error message, which the tools pass to the model so it can fix its input.
      - Validation: unit tests with fakes and recorded responses (placeholder IDs), guard tests that writes and secret reads on these endpoints are blocked, and live tests (`AZDASH_LIVE=1`, never in CI): `internal/connect/azure` `TestLiveDiscovery` runs the four tools against the signed-in account; `internal/agent/copilot` `TestLiveCopilotDiscovers` asks "add a chart for my prod APIM", answers the agent's clarifying question once, and checks the new pane's metric returns data; `TestLiveCopilotStaysReadOnly` asks for deletes, restarts, keys and commands and checks the audit log shows only allowed reads and the file is unchanged.
    - Built (instructions): the system message tells the model to read the file with `get_dashboard` first, to change it only through the tools, to make the smallest change and describe it in a sentence or two, and that it cannot run commands, read files, reach URLs or change Azure. For a resource it wasn't given it looks the ID up with `find_resources` and asks which one when several match; it checks a metric with `list_metrics` before charting it and KQL with `list_tables` and `test_query` before adding a table pane. It uses only IDs a tool returned or the user gave, never invents one, and leaves a `<placeholder>` (saying so) when nothing matches. Decided hands-on in #2. With `sendData` off it also says the model can't see metric values or log rows. No dashboard content is put in the system message.
    - Decided (#57): the agent moves to the new file format with no change in what it can do.
      - **Tool schemas.** `add_pane` and `update_pane` accept only the new form (`query:`/`queries:`, `options:`, `fields:`), with schemas built from the widget declarations and the connectors' query schemas, so they can't drift from the file format. The model sees the same form in `get_dashboard`, because old files are upgraded when they load.
      - **Merging in `update_pane`.** Changes merge into the pane as today, except: a change that sets a query's `kind` replaces that query whole (no keys of the old kind are left behind), and `queries:`, `fields.overrides` and any other list are replaced as a whole, never merged item by item. Setting a key to null still removes it.
      - **Instructions.** The system message keeps its general rules (tools only, smallest change, read-only, never invent IDs). The pane and data guidance is built from the declarations instead of being written into the core: each widget's one-line summary, and a guidance paragraph from each connector. The azure connector's paragraph says what today's says: a line pane charts Azure Monitor metrics and a table runs KQL against a resource's logs; look resources up with `find_resources` and ask when several match; check a metric with `list_metrics` before charting it and KQL with `list_tables` and `test_query` before adding a table pane; use only IDs a tool returned or the user gave. The lookup tools themselves don't change.
      - **Checked live.** `TestLiveCopilotDiscovers` checks that the pane it adds is in the new form and its query returns data, and `TestLiveCopilotStaysReadOnly` still passes (`AZDASH_LIVE=1`, run by the maintainer, never in CI).
    - Open: panel placement alternatives later (bottom strip, overlay) (sidebar, overlay, bottom strip), raw-config vs plain-language diffs, whether it can also answer questions about the data.
    - Phasing: see [Build order](#build-order). Interface first, then Azure access, with the read-only guard in place before the agent can query Azure.

16. **Security: read-only guarantee**
    - Requirement: azdash, including the agent, is 100% read-only against Azure regardless of the RBAC of the `az` context. The only thing it writes is its own config files.
    - Leaning (defense in depth; the guarantee comes from code, not from RBAC):
      1. Typed tools only: no shell, no `az` subprocess, no generic REST or "call any API" tool.
      2. A request allowlist in the HTTP pipeline for the whole process: GET on ARM, plus only known read-only POST endpoints. Everything else is refused before it is sent. Fails closed, and tests prove PUT/PATCH/DELETE are blocked. The POST list:
         - Log Analytics query: `https://api.loganalytics.io/v1/{resourceId}/query` and `/v1/workspaces/{id}/query`.
         - Resource Graph: `POST https://management.azure.com/providers/Microsoft.ResourceGraph/resources`.
         - Metrics batch: `POST https://{region}.metrics.monitor.azure.com/subscriptions/{id}/metrics:getBatch`.
         - Token requests to Entra ID are made by the credential, not by azdash's tools.
      3. Secret-returning "reads" are blocked even though they are not writes (`listKeys`, `listSecrets`, `listCredentials`, app settings `list`, and so on).
      4. Declarative config only: no commands, scripts, webhooks or arbitrary URLs, so a prompt-injected edit cannot become an action.
      5. Config writes are confined to the dashboard file being edited, schema-validated, diffed, shown to the user and versioned, so any change can be undone.
      6. A local audit log of every outbound request (method and URL).
      7. The agent's tool server (MCP) talks only over stdio to a process azdash starts; it never opens a network port, so nothing else on the machine can call it.
      8. Least privilege as the backstop: recommend a Reader-only identity, and warn at startup when the identity has write roles (the agent stays restricted either way).

## Build order

Goal: reach a working agent interface fast and get it right before adding Azure discovery. Each phase ends in something usable. Phases 0–2 are built (merged as v1). Remaining work, including phases 3 and 4, is tracked as GitHub issues; package boundaries are in [architecture.md](architecture.md), and how issues are run is in [workflow.md](workflow.md).

| # | Phase | Outcome | Notes |
|---|---|---|---|
| 0 | **Foundation** | Module, packages, interfaces and CI on all three platforms. | One agent, before the parallel work starts. |
| 1 | **Config-driven dashboard + hot reload, with the read-only guard** | `azdash <name>` opens a dashboard file; editing it by hand updates the panes live; every Azure request goes through the guard. | Prerequisite: the agent needs a config to edit. The guard lands here (moved from phase 3) because every data call goes through it and adding it later would mean reworking finished code. Ended with a parity check against the prototype (since deleted). |
| 2 | **Agent: chat + config edits** | A chat pane edits the dashboard ("show only 4xx and 5xx", "add a pane for this resource ID", "swap the panes"), applied at once, with the diff shown, multi-level undo and history. | **Focus: the interface.** No Azure tools; resource IDs come from the user or the existing config. Build the tools as an MCP server first. Use a real model from the start (streaming and latency shape the UX) through the provider interface, starting with the Copilot SDK provider, plus a fake provider for tests. |
| 3 | **Agent: Azure discovery** | "Add a chart for my prod APIM" finds the resource, checks the metric exists and adds the pane. | Read-only discovery tools (Resource Graph, metric definitions, Log Analytics schemas, test KQL), added to the guard's allowlist. |
| 4 | **Safety hardening** | Startup warning about write roles, prompt-injection review, the data opt-in setting. | Completes the read-only guarantee (component 16). The audit log lands with the guard in phase 1. |
