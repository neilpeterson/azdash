# `table` panes

A `table` pane shows a query's rows.

```yaml
name: table-example
connections:
  azure:
    type: azure
panes:
  - title: slowest operations
    type: table
    fields:
      overrides:
        - match: p95_ms
          unit: ms
          display: meter
          thresholds:
            warn: 500
            critical: 1000
    query:
      connection: azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count(), failed = countif(not(Success)), p95_ms = percentile(DurationMs, 95) by OperationName
        | sort by p95_ms desc
```

**Data:** one query. The query picks the columns and their order.

**Options:** none. [Field settings](../fields.md#in-a-table) set each column's units, colors, meter and header.

termetry picks a look for each column from its name and type: status codes get colors, durations get meters, and times show in your time zone. See [how it guesses](../how-it-works/drawing.md#table-columns).

Select the table to scroll and sort it. See [Keys](../keys.md#table-while-a-table-is-selected).
