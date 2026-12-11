# `line` panes

A `line` pane draws time series on one smooth chart: one line per series, a legend of each series' total (or last value), the peak, a last-value tag at the right edge and a crosshair with exact values on hover. Drag across it to zoom every pane on the dashboard; click a legend name to show that series alone (see [keys](../keys.md#line-chart)).

- **Data**: time series. A `metrics` query, or a `logs` query that bins time by `_grain` (see [Line charts from KQL](../connections/azure.md#line-charts-from-kql)). A `split` (or a KQL text column) draws one line per value; HTTP status classes (`2xx`, `4xx`, `5xx`) get their status colors. Several `queries:` share the chart on one time axis, each named by its `label:` (see [Several queries](../queries.md#several-queries)).
- **Options**: none yet. `fields:` sets units, and its `thresholds` draw as dotted warning and critical lines, coloring a series whose last value reaches them (see [Threshold lines](../queries.md#threshold-lines)).

```yaml
name: line-example
panes:
  - title: requests by status
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      aggregation: sum
      split: GatewayResponseCodeCategory
```
