# `bar` panes

A `bar` pane draws one horizontal bar per category: a dim label on the left, a gradient bar, and the value bright on the right. It reads either kind of data:

- **A table**: the first text column gives the labels and the first number column the values, one bar per row. A `summarize count() by ApiId` query is the usual shape. Rows with the same label are added up.
- **A time series**: each series is one bar, labeled by its split value, so a metrics query with a `split`, or a logs query that bins time by `_grain` and splits by a text column (`summarize count() by bin(TimeGenerated, _grain), ResultCode`), gives one bar per value. Sums and counts are totaled over the range; other aggregations show the last value.

Several queries' bars are shown together. Data with no number column shows `it has no number field`; a table with no text column shows `it needs a text column and a number column`.

| Option | Default | Meaning |
|---|---|---|
| `sort` | `value` | `value` (largest first), `name` (by label), or `query` (the query's own order). |
| `limit` | `10` | How many bars show, 1 to 50. The rest are added into one muted `other` bar. |

The scale starts at 0 with a round top; `fields:` `min` and `max` fix it, and negative values grow left from 0. With `thresholds`, a bar at warn or critical is drawn flat in the warn or critical color. Categories that read as HTTP status classes (`2xx`, `4xx`) take their status colors. When bars don't fit, the bottom border counts them (`+3 more`); select the pane and scroll with `↑↓`, `pgup`/`pgdn`, `g`/`G` or the wheel. Hover a bar for its exact value and share of the total.

## Names

A bar's label is its category's name. The [`displayName`](../fields.md) field setting changes it: `${value}` stands for the category's own name, so `displayName: "${value} api"` reads `orders api`, `users api`. For metrics fields (no split), an override renames each field: `{ match: Requests, displayName: all requests }`. Without `${value}`, every bar from a table query reads the same, and `termetry check` warns about it. `displayName: ""` hides the labels and the bars take the width; hover still shows the name. A renamed `2xx` keeps its status color.

```yaml
name: bar-example
panes:
  - title: slow apis
    type: bar
    options: { sort: value, limit: 8 }
    fields:
      defaults: { unit: ms, thresholds: { warn: 500, critical: 1000 } }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize p95 = percentile(TotalTime, 95) by ApiId
```
