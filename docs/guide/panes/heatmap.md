# `heatmap` panes

A `heatmap` pane draws a distribution over time, such as request latency: time runs across on the same axis as a line chart, buckets go up the side, and each cell's color says how many fell in that bucket at that time. It reads either kind of data:

- **A KQL count by time and bucket**: a `logs` query with a time column binned by `_grain`, a bucket column (a number or text) and a count, as in `summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)`. The first column after the time is the bucket and the next number column the count.
- **A metrics split**: each series is one bucket, labeled by its split value.

Numeric buckets go up from the bottom, with missing steps of a regular bin shown empty; text buckets are ordered by total, largest at the bottom. Gaps in time are 0. Several queries' buckets are joined. Data without a time, a bucket and a count shows `it needs a time, a bucket and a count`; a query that bins time by a literal (`5m`) shows `bin the time column by _grain`.

| Option | Default | Meaning |
|---|---|---|
| `color` | `log` | How counts map to color: `log` (small counts stay visible beside large ones) or `linear`. |
| `buckets` | `24` | The most bucket rows, 1 or more. Neighboring buckets are added together above it. |

Cells are half blocks, two buckets to a row; in a short pane buckets merge to fit (the pane needs 8 rows inside, 10 with borders). When there are more time buckets than columns, neighbors are added together. Color runs from the background (no count) through the theme's bottom color, faint, to its top color at the busiest cell; the legend shows the scale. The count field's `min` and `max` (`fields:`) pin the color range, and the bucket field's `unit` formats the labels on the left (`100ms`). Under 40 columns the labels drop. Thresholds don't apply. In the `pixels` style the cells are crisp rounded squares with a 1-pixel gap. Hover a cell for its time, bucket range and count; drag across to zoom, as on a line chart.

```yaml
name: heatmap-example
panes:
  - title: latency distribution
    type: heatmap
    height: 16
    options: { color: log, buckets: 20 }
    fields:
      overrides:
        - { match: bucket, unit: ms }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize count() by bin(TimeGenerated, _grain), bucket = bin(DurationMs, 100)
```
