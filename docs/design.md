# termetry design

> The original design and rationale, written before the build. Parts are out of date: [spec.md](spec.md) is how termetry behaves now, and the user guides are linked from the [README](../README.md).

## Goal

A fast, beautiful terminal replacement for Azure Dashboards:

```bash
termetry frontdoor-prod
```

Requirements:
1. Custom Log Analytics (KQL) queries as tiles.
2. "Snap" items from Azure, e.g. the Azure Front Door **Monitoring** tab, into a dashboard.
3. Top-tier visual quality: slick, modern and smooth.
4. Feels instant.

## Data sources

| Source | API | Used for |
|---|---|---|
| Custom KQL | Log Analytics query API (`azquery` / `azlogs`) | Any workspace data, incl. Front Door access/WAF logs (`AzureDiagnostics` or resource-specific `FrontDoor*` tables) |
| Platform metrics | Azure Monitor Metrics (`azmetrics`, `metrics:getBatch`) | Front Door Monitoring tab and other resource charts |
| Resource Graph | ARG (`armresourcegraph`) | Inventory/health tiles, resource pickers |

Auth: `azidentity.DefaultAzureCredential` (reuses `az login`).

### Front Door Monitoring tab = platform metrics

On `Microsoft.Cdn/profiles`: `RequestCount`, `TotalLatency`, `OriginLatency`, `Percentage4XX`, `Percentage5XX`, `ByteHitRatio`, `OriginHealthPercentage`, `WebApplicationFirewallRequestCount`, with splits by endpoint / origin. No Log Analytics workspace required.

## "Snapping" from Azure

Portal dashboards are ARM resources (`Microsoft.Portal/dashboards`) with JSON definitions:
- `MonitorChartPart` tiles contain metric definitions (resource ID, metric, aggregation, splits).
- `LogsDashboardPart` tiles contain KQL + workspace.

Workflow: pin a chart to an Azure portal dashboard as usual, then `termetry import <dashboard-id>` converts its tiles to termetry YAML. Workbooks (`Microsoft.Insights/workbooks`) can be imported the same way.

## Dashboard format (YAML)

```yaml
name: frontdoor-prod
theme: default
refresh: 60s
timeRange: 24h
layout: grid            # 12-column grid
tiles:
  - title: requests
    type: timeseries
    pos: { x: 0, y: 0, w: 8, h: 6 }
    gradient: cpu
    metric:
      resource: /subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Cdn/profiles/<afd>
      name: RequestCount
      aggregation: Total
    mirror:                       # optional: plotted downward from the baseline
      metric: { name: Percentage5XX, aggregation: Average }
  - title: 5xx %
    type: stat
    pos: { x: 8, y: 0, w: 4, h: 3 }
    metric: { resource: <afd-id>, name: Percentage5XX, aggregation: Average }
    thresholds: [{ value: 1, color: amber }, { value: 5, color: red }]
  - title: waf
    type: bar
    pos: { x: 8, y: 3, w: 4, h: 3 }
    kql:
      workspace: <workspace-id>
      query: |
        AzureDiagnostics
        | where Category == "FrontDoorWebApplicationFirewallLog" and action_s == "Block"
        | summarize count() by ruleName_s | top 10 by count_
```

Tile types (initial): `timeseries`, `stat`, `bar`, `table`, `meter`, `sparkline`, `heatmap`.

## Rendering

> The original plan below (braille filled columns colored by row height, mirrored graphs) was explored and replaced by smooth line charts with gradient fills and an optional pixel renderer. See Chart styles in [spec.md](spec.md) for the current direction.

- **BrailleGraph** (custom widget): each cell = 2 data columns × 4 dot rows. For each cell, compute lit dots from the two column heights, OR into the braille code point, color by the cell's row via a 3-stop gradient. Supports mirrored mode (second series drawn downward from a center baseline).
- **Box**: rounded borders, title inset in the top border (`╭─¹requests───╮`), superscript focus number, accent-colored hotkey letters, optional right-side annotation (e.g. time range).
- **Stat / table**: dim label, bright right-aligned value, optional dotted leader.
- **Meter**: per-cell gradient bar with percentage.
- **Sparkline**: one-row BrailleGraph.
- **Theme**: background, text, dim text, accent, border, and named gradients (`cpu`, `mem`, `net`, `error`, …).

Example target layout:

```
╭─¹requests──────────────────────────── 24h ─╮╭─²latency─────────────╮
│    ⣿⣿⣷⣿⣿⣿⣷⣿⣿⣿   RequestCount (green→orange) ││ Total p95 ...  182 ms │
│ ───────────────────────────────────────────── ││ Origin p95 ... 141 ms │
│    ⠛⠛⠋⠛⠛⠙⠛   4xx+5xx mirrored (red)          ││ ⣀⣤⣶⣿⣶⣤⣀⣀⣤⣶        │
╰─────────────────────────────────────────────╯╰───────────────────────╯
╭─³origins──────────────────────────────╮╭─⁴waf──────────────────────╮
│ app-eastus   health ▇▇▇▇▇▇▇▇▇▇  100%    ││ Blocked ...........  1,204 │
│ app-westus   health ▇▇▇▇▇▇▇░░░   71%   ││ top rule  SQLi-942100  412 │
╰───────────────────────────────────────╯╰───────────────────────────╯
```

## Performance

- Concurrent tile fetches (goroutines); each tile renders independently when its data lands.
- Points requested = braille columns (tile width × 2); server-side binning.
- Disk cache (SQLite or bbolt) with stale-while-revalidate.
- Incremental refresh: fetch only the newest bin(s) and scroll left.
- Batch metrics calls (`metrics:getBatch`, ≤50 resources).
- Event-driven redraws only.

## Interaction

- `1`–`9` focus a tile; `Enter` zooms to full screen with crosshair + values.
- `t` time range, `r` refresh, `Tab` cycle focus.
- `e` opens the tile's KQL in `$EDITOR`, live reload.
- `o` opens the equivalent view in the Azure portal.
- Fuzzy switcher between dashboards.

## Roadmap

1. **Render prototype (fake data)**: BrailleGraph (incl. mirrored), Box, Meter, Stat, theme. Lock in the look.
2. Skeleton: auth, YAML loader, 12-col grid layout, one KQL `timeseries` tile.
3. Metrics API + `stat`/`bar`/`table`; rebuild the Front Door Monitoring tab as the first real dashboard.
4. Caching, screen-sized queries, tile zoom, incremental refresh.
5. `termetry import` for portal dashboards and workbooks.
