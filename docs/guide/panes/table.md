# `table` panes

A `table` pane shows the rows of one query. Select it to scroll its rows; sort with `o` `O` or a header click, drag the line after a header to resize a column, and double-click a header to widen that column to its longest value (see [keys](../keys.md#table-while-a-table-is-selected)). Status codes are colored by class and durations draw as gradient meters; [field settings](../fields.md) format any column by unit (`3.4 MB`, `99.52%`), draw it as a meter on a fixed or fitted scale, and color values at warning or critical thresholds.

- **Data**: one frame, such as a `logs` query; a summarized one (`summarize … by`) works too. Give it two queries and it says so: `this table pane can't show this data: 2 queries; a table shows one`.
- **Options**: none. `fields:` sets how each column displays (`text`, `number`, `time`, `status`, `meter`), its header (`displayName`), `unit` and `decimals`, a meter's `min` and `max`, `thresholds`, and status colors (`mapping: http-status`).

```yaml
name: table-example
panes:
  - title: slowest operations
    type: table
    fields:
      overrides:
        - { match: p95_ms, unit: ms, display: meter, thresholds: { warn: 500, critical: 1000 } }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count(), failed = countif(not(Success)), p95_ms = percentile(DurationMs, 95) by OperationName
        | sort by p95_ms desc
```
