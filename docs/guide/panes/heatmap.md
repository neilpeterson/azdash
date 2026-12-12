# `heatmap` panes

A `heatmap` pane shows how values spread out over time, such as how many requests were fast or slow. Brighter cells hold more.

```yaml
name: heatmap-example
connections:
  azure:
    type: azure
panes:
  - title: latency distribution
    type: heatmap
    height: 16
    options:
      color: log
      buckets: 20
    fields:
      overrides:
        - match: bucket
          unit: ms
    query:
      connection: azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)
```

**Data:** either of these.

- **A logs query** that counts by time and bucket, as above. The first column after the time is the bucket, and the next number is the count.
- **A metric with a split:** one row of cells per split value.

| Option | Default | Meaning |
|---|---|---|
| `color` | `log` | `log` keeps small counts visible beside large ones. `linear` doesn't. |
| `buckets` | `24` | The most rows of cells. Extra ones are merged. |

[Field settings](../fields.md) set the bucket labels' `unit`, and the count's `min` and `max` fix the color scale.

Hover a cell for its count, or drag to zoom every pane.
