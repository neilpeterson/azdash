# Queries

A pane has one query or several. What goes inside each one depends on its connection: see [Connections](connections/README.md).

## Several queries

`queries:` takes a list. A `line` pane draws every series from every query on one chart, so you can compare metrics, or the same metric on several resources. A `table` shows one query; give it two and it says so instead of guessing.

```yaml
name: compare
panes:
  - title: requests and failures
    type: line
    queries:
      - kind: metrics
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
        metric: Requests
      - kind: metrics
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
        metric: Http5xx
```

How the series are named and drawn:
- A series is named after its metric (or KQL column). Any query can set `label:` to name its series instead; with a split, each line reads `<label> · <value>`. `label` belongs to termetry, like `connection`: it's never sent to Azure and doesn't change what's cached.
- Without a `label`, a name that two series share gets the resource's name added (`Requests · app-east`), then `#2` if it still collides.
- All series share one time axis: a query whose data starts later or ends sooner is padded, not cut. Each keeps its own aggregation for its legend value (a total for `sum` and `count`, the last value otherwise).
- A split past five values sums its rest into its own `other` line; series from different queries never merge.
- A status split (`2xx`, `4xx`, `5xx`) keeps its status colors when it's the chart's only split; otherwise every series takes a color from the shared palette.
- There is one y-axis. Series in different units are drawn on it, labeled with the first series' unit, so chart like with like.

## Threshold lines

Give a line chart's fields `thresholds` and their `warn` and `critical` values draw as dotted rules across the chart, in the warning (amber) and critical (red) colors, each with its value tagged in the right margin (`1 s`). They sit behind the lines in every style. Thresholds never stretch the axis: one above it isn't drawn, and its tag sits at the top edge with `↑` (`↑2 s`). When a series' last value is at warning or critical, its legend value and last-value tag turn that color. The same value from `defaults` and an override draws once, and thresholds have no legend entry.

```yaml
name: latency-slo
panes:
  - title: latency by region
    type: line
    queries:
      - kind: metrics
        label: East
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app-east>
        metric: HttpResponseTime
        aggregation: avg
      - kind: metrics
        label: West
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app-west>
        metric: HttpResponseTime
        aggregation: avg
    fields:
      defaults:
        unit: seconds
        thresholds: { warn: 0.5, critical: 1 }
```

## Refresh and slow queries

Preset ranges refresh on their own, no faster than their data changes: `15m`, `1h` and `4h` every minute, `1d` every 2 minutes, `7d` every 5 minutes and `30d` every 15 minutes. A query that took long waits at least three times as long as it took before it runs again, and a stat pane's previous window refreshes every 15 minutes. `r` refetches everything at once. Zooms don't refresh.

- **Only the newest buckets.** A refresh fetches only the last few buckets of a time series and joins them onto what's already on screen, so a `7d` chart doesn't reread seven days of logs to update the last few minutes. The whole range is fetched on first load, when the range changes, on a zoom, on `r`, and every 15 minutes. This applies to metrics queries and to logs queries that bin by `_grain`, unless the KQL uses something whose result for one bucket depends on others (`top`, `take`, `limit`, `make-series`, `serialize`, `prev()`, `next()`, `row_cumsum`, `join`, `union`); those, tables and other logs queries are always fetched in full.
- **`incremental: false`** on a query always fetches its whole range, for a query that the rule above gets wrong. Like `label`, it belongs to termetry: it's never sent to Azure and doesn't change what's cached.

  ```yaml
  name: full refresh
  panes:
    - title: running total
      type: line
      query:
        kind: logs
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
        kql: AppRequests | summarize count() by bin(TimeGenerated, _grain)
        incremental: false
  ```
- **Slow queries.** A pane with nothing to show yet waits up to 45 seconds and counts the seconds (`loading 7d from Log Analytics… 35s`). Once a pane shows data (fresh or cached from the last run), a refresh may run up to 3 minutes; the old data stays on screen meanwhile, and whatever comes back is cached, so the next launch shows it at once. A pane whose last full fetch took more than 10 seconds says so in its caption: `· slow (43s)`. Per-row parsing (`parse_url`, `parse_json`, `extract`) over a busy table is the usual cause; a column the log already has, or a metric, is often much faster.
