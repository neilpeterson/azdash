# `line` panes

A `line` pane draws values over time on a smooth chart.

```yaml
name: line-example
connections:
  azure:
    type: azure
panes:
  - title: requests by status
    type: line
    query:
      connection: azure
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      aggregation: sum
      split: GatewayResponseCodeCategory
```

**Data:** a metric, or a logs query that [bins time by `_grain`](../connections/azure.md#line-charts-from-kql). Use `split` to draw one line per value, or [several queries](../queries.md#several-queries) to compare.

**Options:** none. [Field settings](../fields.md) set units and [threshold lines](../queries.md#threshold-lines).

Hover for exact values, drag to zoom every pane, or click a legend name to show that series alone. See [Keys](../keys.md#line-chart).
