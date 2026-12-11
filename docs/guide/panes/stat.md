# `stat` panes

A `stat` pane shows one big value: a metric's total over the range, its last value, or the number a one-row logs query returns. Under it, a sparkline of the range and the change from the previous window of the same length (`▲ 12.4%  vs prev 4h`; `new` when the previous value was 0 or missing). Several values (a split, several queries, several number fields) draw a row of tiles, largest first; tiles that don't fit are counted in the bottom border as `+N more`.

| Option | Values |
|---|---|
| `reduce` | How a series becomes one value: `auto` (the default: the total for `sum` and `count` aggregations, else the last bucket), `last`, `total`, `avg`, `min` or `max`. |
| `sparkline` | `true` (the default) draws the series under the value; time series only. |
| `delta` | `previous` (the default) compares with the previous window; `none` hides it. Only stat panes fetch the previous window. |
| `field` | Show only this number field, or this split value. Default: every one. |
| `color` | `value` (the default) colors the digits; `background` fills each tile with the color instead, for a scorecard (see below). |

The data must be a time series or a single row. A logs query that bins time by `_grain` is a time series, one tile per split value, as in a [line chart from KQL](../connections/azure.md#line-charts-from-kql). A logs query that returns many rows shows `this stat pane can't show this data: <n> rows; summarize to one row`.

Field settings apply: `unit` and `decimals` format the value, and with `thresholds` a value at warning or critical is drawn in that color, as are sparkline cells at that level. The change is in the warning color when it goes the bad way (up for `good: low`, down for `good: high`), bright when it goes the good way, and dim with no thresholds. A pane under 11 rows tall shows the value on one bold line instead of big digits.

```yaml
name: kpis
panes:
  - title: requests
    type: stat
    height: 11
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Cdn/profiles/<front-door-profile>
      metric: RequestCount
      aggregation: sum

  - title: availability
    type: stat
    height: 11
    options: { sparkline: false }
    fields:
      defaults:
        unit: ratio
        decimals: 2
        thresholds: { good: high, warn: 0.999, critical: 0.99 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize availability = countif(ResponseCode < 500) * 1.0 / count()

  - title: requests by region
    type: stat
    width: full
    height: 11
    options: { reduce: total }
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.DocumentDB/databaseAccounts/<cosmos-account>
      metric: TotalRequests
      aggregation: count
      split: Region
```

## Filled tiles

With `color: background`, each tile is a solid block of color with the value on it, in white or dark text, whichever reads better. A tile's color is, first that applies:

1. The warning or critical color, when the value is at that [threshold](../fields.md).
2. The field's `color`: a palette color (`blue`, `teal`, `violet`, `pink`, `lime`, `sky`, `purple`, `sand`) or a status color (`ok`, `info`, `warn`, `error`), the same in every theme.
3. Otherwise, the theme. Every filled tile without a `color` takes the next color along its theme's gradient, in file order, spread evenly from its first color to its last: four filled tiles on `ember` are blue, violet, magenta and pink. Tiles on the same theme share a spread, so panes with their own `theme:` spread over that theme among themselves. They keep their colors on every launch, and `t` recolors them all with the next theme.

A filled tile that's fine keeps its color; only warning and critical stand out. Give the pane `height: 11` for big digits.

## Labels

A tile's top line is its field's name (rename the column in the query, or set `displayName`), or for a single time series how it was reduced (`total`, `last`). The [`displayName`](../fields.md) field setting replaces it: `displayName: "requests (30d)"`, `"${value} runs"` for each value of a split, or `""` to show just the number.

```yaml
name: labels
panes:
  - title: CI
    type: stat
    height: 11
    fields:
      defaults: { displayName: "${value} runs" }      # success runs, failure runs, …
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: AppRequests | summarize count() by bin(TimeGenerated, _grain), ResultCode
  - title: errors
    type: stat
    height: 11
    fields:
      defaults: { displayName: "" }                  # just the number
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      metric: Http5xx
```

```yaml
name: scorecard
panes:
  - title: gateway scorecard
    type: stat
    width: 3/4
    height: 11
    options: { color: background, sparkline: false, delta: none }
    fields:
      overrides:
        - { match: failed, thresholds: { critical: 1 } }
        - { match: slow, thresholds: { warn: 1 } }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize requests = count(), failed = countif(ResponseCode >= 500), slow = countif(TotalTime > 2000)

  - title: callers
    type: stat
    width: 1/4
    height: 11
    options: { color: background, sparkline: false, delta: none }
    fields:
      defaults: { color: sky }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: ApiManagementGatewayLogs | summarize callers = dcount(CallerIpAddress)
```
