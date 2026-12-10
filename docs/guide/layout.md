# Layout

Panes fill rows left to right, in the order they appear in the file. A row closes when the next pane wouldn't fit, and a row that isn't full stretches its panes to fill it. `full` always has a row of its own. For example, `2/3` followed by `1/2` puts each pane in its own row, and the `2/3` pane stretches to full width.

```yaml
name: layout
panes:
  - title: requests          # three in a row: three 1/3 panes
    type: line
    width: 1/3
    query: {kind: metrics, resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>, metric: Requests}
  - title: failures
    type: line
    width: 1/3
    query: {kind: metrics, resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>, metric: Http5xx}
  - title: response time
    type: line
    width: 1/3
    query: {kind: metrics, resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>, metric: HttpResponseTime, aggregation: avg}
  - title: cpu               # a wide chart beside a narrow one
    type: line
    width: 2/3
    query: {kind: metrics, resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/serverfarms/<plan>, metric: CpuPercentage, aggregation: avg}
  - title: memory
    type: line
    width: 1/3
    query: {kind: metrics, resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/serverfarms/<plan>, metric: MemoryPercentage, aggregation: avg}
  - title: recent requests
    type: table
    width: full
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      kql: AppServiceHTTPLogs | project TimeGenerated, CsUriStem, ScStatus, TimeTaken | sort by TimeGenerated desc
```

On a narrow screen, a pane that would be narrower than its widget's minimum widens a step at a time (`1/4`, `1/3`, `1/2`, `2/3`, `full`) until it fits. Line and table panes need 48 columns, so below 100 columns they take one row each. Your file isn't changed.

Heights: a row containing panes with `height:` takes the largest of them. A row of only short widgets (`stat`, `bar`, `pie`, `heatmap`, `text`) keeps its own height instead of sharing the screen: 9 rows for stat tiles, 12 for bars, pies and heatmaps, and for a text pane the height its content needs (at most half the screen). Other rows share the screen. A short widget in a taller row, such as a stat beside a line chart, keeps its own height and is centered. When a share would be shorter than a widget's minimum, the rows keep that minimum and the dashboard scrolls.
