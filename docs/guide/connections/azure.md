# Azure

The `azure` connection reads with your `az login`. It has two kinds of query.

**`kind: metrics`** reads an Azure Monitor platform metric:

| Key | Meaning |
|---|---|
| `resource` | The resource ID. |
| `metric` | The metric's name, as Azure Monitor knows it (`Requests`, `RequestCount`, `Http5xx`…). |
| `aggregation` | `sum` (the default), `avg`, `min`, `max` or `count`. |
| `split` | Optional: a dimension to split by, one line per value (`GatewayResponseCodeCategory`, `Location`…). |

Values are bucketed at a fixed grain per range, the same as the Azure portal (1 minute for 15m and 1h, 5 minutes for 4h, and so on), so they don't change with the window's width.

A split whose values are all status classes (`2xx`, `4XX`, `None`) is colored by class in the fixed status colors: 2xx green, 3xx cyan, 4xx amber, 5xx red (5xx also marked `!` in the legend and its last-value tag). Any other split draws its five largest values in the shared series palette, the same in every theme, and sums the rest into `other`; a series keeps its color while the dashboard is open.

**`kind: logs`** runs KQL in Log Analytics, against one resource's logs or a whole workspace:

| Key | Meaning |
|---|---|
| `resource` | A resource ID: the query reads that resource's logs (the workspace its diagnostic settings send to; you don't name the workspace). An Application Insights component's ID reads its telemetry. |
| `workspace` | Instead of `resource`: a Log Analytics workspace, by its resource ID or its Workspace ID (a GUID). The query reads the whole workspace: every table, from every resource that sends to it. |
| `kql` | The query. The dashboard's range is applied for you, so it needs no time filter. `let _start`, `let _end` and `let _grain` are put in front (see [Line charts from KQL](#line-charts-from-kql)) and `\| take 200` is appended (`\| take 10000` when the query uses `_grain`). |

Give `resource` or `workspace`, not both. A query with neither uses its connection's `workspace` (see [Connections](README.md)); with none at all it's an error: `a logs query needs resource or workspace (or a connection with workspace)`. A workspace ID is an address, not a credential: termetry still reads with your `az login`, and Log Analytics checks your access.

A table guesses how to show each column from its type and name: times in local time, columns named like `responseCode`, `statusCode` or `resultCode` colored by HTTP status class, columns named like `…duration…` or `…ms` drawn as a value plus a meter, other numbers right-aligned, and text left-aligned (URLs show only the path). Field settings override the guess.

```yaml
name: app service
panes:
  - title: latency
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      metric: HttpResponseTime
      aggregation: avg

  - title: slowest requests
    type: table
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      kql: |
        AppServiceHTTPLogs
        | project TimeGenerated, CsMethod, CsUriStem, ScStatus, TimeTaken
        | sort by TimeTaken desc
```

A workspace query sees every table in the workspace, so it can count across resources:

```yaml
name: workspace
panes:
  - title: errors by resource
    type: table
    width: full
    query:
      kind: logs
      workspace: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.OperationalInsights/workspaces/<workspace>
      kql: |
        AzureDiagnostics
        | where Level == "Error"
        | summarize errors = count() by Resource
        | sort by errors desc
```

`workspace: <workspace-id>` with the Workspace ID GUID from the workspace's overview page works the same way. KQL that names other workspaces (`workspace("…").AzureDiagnostics`) runs as written; Log Analytics checks your access to each.

## Application Insights

Pass a workspace-based Application Insights component as `resource`. Its tables are `AppRequests`, `AppDependencies`, `AppExceptions` and `AppTraces` (classic Application Insights isn't supported):

```yaml
name: app insights
panes:
  - title: failed requests
    type: table
    width: full
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | where Success == false
        | project TimeGenerated, Name, ResultCode, DurationMs
        | sort by TimeGenerated desc
```

A pane's title shows the resource's, component's or workspace's name (the first 8 characters of a Workspace ID). An empty workspace query says `no rows for this range`; an empty resource query also asks whether diagnostic logging is on for it.

## Line charts from KQL

A `line` pane can chart a `logs` query that bins time by `_grain`:

```yaml
name: kql line
panes:
  - title: requests by result
    type: line
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize count(), avg(DurationMs) by bin(TimeGenerated, _grain), ResultCode
```

- **`_grain`, `_start` and `_end`.** Before running any logs query, termetry puts three lets in front of it: `_start` and `_end`, the range's start and end (UTC datetimes), and `_grain`, the range's grain, the same as for metrics (1m for 15m and 1h, 5m for 4h, 15m for 1d, 1h for 7d, 6h for 30d), or a zoom's finer grain, so a zoom refetches at the right detail. The range already limits the query, so you rarely need `_start` and `_end`; use them for something like `make-series … from _start to _end step _grain` or comparing to the start. To paste the query into the portal, add the lets yourself (`let _grain = 5m;`). Your own `let` of the same name comes after termetry's, so it wins.
- **Only `_grain` makes a time series.** A query that bins by a literal (`bin(TimeGenerated, 5m)`) shows `this line pane can't show this data: it isn't a time series: bin the time column by _grain`. `make-series` output (a `dynamic` column) shows `use summarize … by bin(TimeGenerated, _grain)`.
- **Columns.** The first datetime column is time. Every number column is a series; every text column splits it (several are joined, `eastus, 200`). Bool columns are ignored. With more than one number column and a split, series are named `<column> · <value>`.
- **Aggregation from the name.** `count_` is a count, `sum_*` a sum, `avg_*`, `min_*` and `max_*` what they say, `percentile*` an average. Counts and sums show their total in the legend and fill missing buckets with 0; the others show their last value and carry it forward over missing buckets, so an average doesn't dive to 0. Any other name (`requests = count()`) shows its last value and its axis isn't forced to start at 0, so name aggregates the KQL way when you want totals. Units come from [field settings](../fields.md).
- **Rows.** Rows with the same time and split are summed, and buckets after the last row are trimmed. Up to 10,000 rows are read; when the cap is hit the caption ends `(truncated)`. No rows shows `no data for this range`.

A `table` pane over the same query shows the raw rows. `stat`, `bar` and `pie` panes read such a query the way a line does, one value per split (see [Panes](../panes/README.md)).
