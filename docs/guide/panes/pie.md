# `pie` panes

A `pie` pane shows shares of a whole: a donut with the total in its center, or a full pie, and a legend of each slice's swatch, label, value and percent, largest first. It reads the same data as a [bar pane](bar.md): a table whose first text column labels the slices and first number column sizes them, or time series (a metrics `split`, or a logs query by `_grain`), one slice per split value. A negative value shows `a pie can't show negative values`; a total of 0 shows `no data for this range`.

| Option | Default | Meaning |
|---|---|---|
| `shape` | `donut` | `donut` (a ring with the total in the center) or `pie` (a full disc). |
| `limit` | `5` | How many slices show, 2 to 8. The rest are added into one muted `other` slice. |

Slices take the shared series palette, the same in every theme; categories that read as HTTP status classes (`2xx`, `4xx`) take their status colors. `thresholds` don't apply. A slice under 1% still gets a thin wedge (2°); the legend shows its percent to one significant digit, such as `0.4%`. The legend sits to the right of the circle, or below it in a tall narrow pane; under 40 columns it drops the labels. When the pane is too short for a circle (fewer than 6 rows), it shows a one-row stacked bar with the legend below. Hover a slice or a legend row to light it and see its exact value and share. Slice names follow the [bar pane's](bar.md) `displayName` rules; `displayName: ""` drops the legend's labels. In the `pixels` style the circle is a real anti-aliased image; in the text styles it is drawn with half-block pixels.

```yaml
name: pie-example
panes:
  - title: requests by status
    type: pie
    options: { shape: donut, limit: 4 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count() by StatusCodeCategory = strcat(substring(ResultCode, 0, 1), "xx")
```
