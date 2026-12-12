# `pie` panes

A `pie` pane shows shares of a whole, as a donut with the total in the middle.

```yaml
name: pie-example
connections:
  azure:
    type: azure
panes:
  - title: requests by status
    type: pie
    options:
      shape: donut
      limit: 4
    query:
      connection: azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count() by StatusCodeCategory = strcat(substring(ResultCode, 0, 1), "xx")
```

**Data:** the same as a [bar pane](bar.md). Values can't be negative.

| Option | Default | Meaning |
|---|---|---|
| `shape` | `donut` | `donut` or `pie` (no hole). |
| `limit` | `5` | How many slices to show, 2 to 8. The rest become one `other` slice. |

Hover a slice for its exact value and share. Rename slices with `displayName`, as for [bars](bar.md#names).
