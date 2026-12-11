# `bar` panes

A `bar` pane draws one bar per category.

```yaml
name: bar-example
connections:
  azure:
    type: azure
panes:
  - title: slow apis
    type: bar
    options:
      sort: value
      limit: 8
    fields:
      defaults:
        unit: ms
        thresholds:
          warn: 500
          critical: 1000
    query:
      connection: azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize p95 = percentile(TotalTime, 95) by ApiId
```

**Data:** either of these.

- **A table:** the first text column names the bars, and the first number column sizes them.
- **Values over time, split:** one bar per split value. Sums and counts show the total; others show the last value.

Several queries share one set of bars.

| Option | Default | Meaning |
|---|---|---|
| `sort` | `value` | `value` (largest first), `name` or `query` (the query's own order). |
| `limit` | `10` | How many bars to show, up to 50. The rest become one `other` bar. |

Hover a bar for its exact value and share. If they don't all fit, select the pane and scroll.

## Names

Set `displayName` in [field settings](../fields.md) to rename bars. `${value}` is the bar's own name, so `"${value} api"` reads `orders api`. Use `""` to hide the names.

Without `${value}`, every bar from a table gets the same name.
