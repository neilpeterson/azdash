# Field settings

A query's data comes back as fields: a table's columns, or a chart's series (named after the metric). `fields:` sets how they read. `defaults` applies to every field in the pane; each entry in `overrides` applies to the field whose name matches exactly, and wins.

| Key | Values |
|---|---|
| `unit` | `count`, `ms`, `seconds`, `percent`, `ratio` (a 0–1 value shown as a percent: `0.995` reads `99.5%`), `bytes`, `bytes/s` or `count/s`. Overrides the unit the connection reports. |
| `display` | `auto` (the default: guess from type and name), `text`, `number`, `time`, `status` or `meter` (a value plus a gradient meter). |
| `mapping` | `http-status`: read values as HTTP status codes or classes and color them by class. |
| `decimals` | `0` to `6`: how many decimals values show (`99.52%`, `1.20 s`). Leave it out for automatic formatting. `0` is a real setting: whole numbers. |
| `min`, `max` | Fix a scale, such as a meter's or a bar's, instead of fitting it to the data. `min` must be less than `max`. |
| `thresholds` | `{ good, warn, critical }`: levels that color values in the warning (amber) and critical (red) colors. See below. |
| `displayName` | The name shown for the field, instead of the one from the data; `""` hides it. `${value}` is a split value (`"${value} runs"`), and `${param}` parameters work. A [stat](panes/stat.md) tile's label, a [line](panes/line.md) chart's series names (legend and hover), a [table](panes/table.md)'s column headers (in a table `${value}` is empty), and [bar](panes/bar.md) and [pie](panes/pie.md) category names use it. |
| `color` | A fixed color by name: `blue`, `teal`, `violet`, `pink`, `lime`, `sky`, `purple`, `sand`, `ok`, `info`, `warn` or `error`. Today only a stat pane's [filled tiles](panes/stat.md) use it. |

## Thresholds

`good` is `low` (the default: higher is worse, as for latency or errors) or `high` (lower is worse, as for availability). With `good: low`, a value at or above `critical` is critical, otherwise at or above `warn` is warning; with `good: high`, at or below. Set `warn`, `critical` or both; with both, `warn` comes first (below `critical` for `good: low`, above it for `good: high`). A missing or non-numeric value has no level, and a value with no level keeps its normal color. Those colors are the same in every theme; the file never names them.

An override's keys apply one by one over `defaults`, except `thresholds`, which an override replaces whole: an override that sets only `warn` has no `critical`, even if `defaults` has one.

Widgets pick these keys up as each one supports them. Today's `line` and `table` panes accept every key; a table applies them all (below), and a line chart reads `unit` and draws `thresholds` as [threshold lines](queries.md#threshold-lines), with `decimals`, `min` and `max` taking effect in it later. A `stat` pane uses `unit`, `decimals` and `thresholds` for its value, and `min` and `max` for its sparkline.

## In a table

A table has no settings of its own: each column formats through its field settings. Choosing and ordering columns stays with the query (KQL's `project`, a github query's `columns`), and `match` takes the column's name as the query returns it. `displayName` sets a column's header (`""` blanks it and keeps the column); otherwise the header is the query's name.
- `number` and `meter` columns format by `unit` and `decimals`: `3.4 MB`, `99.52%`, `1.2 s`. A text value that reads as a number is formatted too; one that doesn't shows as is. A column with neither key keeps the plain format: whole numbers bare, others to one decimal.
- With `thresholds`, a `number` value at warning or critical is drawn in the warning or critical color. A `meter` keeps its gradient while it's fine and turns solid warning or critical at that level. Only the value and its meter are colored, never the row.
- A meter fills from `min` (default `0`) to `max` (default the largest value loaded); a value at or below `min` draws an empty track. Each meter column scales on its own.
- `unit` on a text column, and `thresholds` on a time column, are ignored.
- Columns that don't fit the pane's width are left out from the right, and the last text column is cut to the room left.

```yaml
name: app-hosts
panes:
  - title: app hosts
    type: table
    fields:
      overrides:
        - { match: bytesOut, unit: bytes }
        - { match: p95_ms, unit: ms, display: meter, max: 2000, thresholds: { warn: 500, critical: 1000 } }
        - { match: successRate, unit: ratio, decimals: 2, thresholds: { good: high, warn: 0.99, critical: 0.95 } }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<web-app>
      kql: |
        AppServiceHTTPLogs
        | summarize requests = count(), bytesOut = sum(ScBytes), p95_ms = percentile(TimeTaken, 95), successRate = countif(ScStatus < 500) * 1.0 / count() by CsHost
        | sort by p95_ms desc
```

## Examples

With no `fields:` key, panes look the way the guesses make them. Use `fields:` when a guess is wrong:

```yaml
name: overrides
panes:
  - title: latency
    type: line
    fields:
      defaults: { unit: ms }
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Duration
      aggregation: avg

  - title: backend calls
    type: table
    fields:
      overrides:
        - { match: code, mapping: http-status }
        - { match: elapsed, display: meter }
        - { match: DurationMs, display: number }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        AzureDiagnostics
        | project TimeGenerated, code = backendResponseCode_d, elapsed = BackendTime_d, DurationMs
```

Formats and thresholds:

```yaml
name: slo
panes:
  - title: latency
    type: line
    fields:
      defaults:
        unit: ms
        decimals: 1
        thresholds: { warn: 500, critical: 1000 }
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Duration
      aggregation: avg

  - title: availability by api
    type: table
    fields:
      defaults: { decimals: 0 }
      overrides:
        - match: availability
          unit: ratio
          decimals: 2
          display: meter
          min: 0.9
          max: 1
          thresholds: { good: high, warn: 0.999, critical: 0.99 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize requests = count(), availability = countif(ResponseCode < 500) * 1.0 / count() by ApiId
        | sort by availability asc
```

On a line chart, `mapping: http-status` (or `display: status`) colors a split by status class even when its values are codes like `200` and `404`, and any other `display` draws each value as its own line.
