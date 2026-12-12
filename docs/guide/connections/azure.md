# Azure

Sign in with `az login`, then declare a connection. An Azure query is either `metrics` or `logs`:

```yaml
name: app service
connections:
  my-azure:
    type: azure
panes:
  - title: latency
    type: line
    query:
      connection: my-azure
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      metric: HttpResponseTime
      aggregation: avg

  - title: slowest requests
    type: table
    query:
      connection: my-azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      kql: |
        AppServiceHTTPLogs
        | project TimeGenerated, CsMethod, CsUriStem, ScStatus, TimeTaken
        | sort by TimeTaken desc
```

## Metrics

`kind: metrics` reads an Azure Monitor metric.

| Key | Meaning |
|---|---|
| `resource` | The resource ID. |
| `metric` | The metric's name in Azure Monitor, such as `Requests`. |
| `aggregation` | `sum` (the default), `avg`, `min`, `max` or `count`. |
| `split` | Draw one line per value of a dimension, such as `Location`. |

## Logs

`kind: logs` runs a KQL query in Log Analytics.

| Key | Meaning |
|---|---|
| `resource` | A resource ID, to read that resource's logs. |
| `workspace` | Or a workspace, by resource ID or Workspace ID, to read everything in it. |
| `kql` | The query. |

The dashboard's time range is applied for you, so you don't need a time filter. A table shows up to 200 rows.

If a resource shows no rows, check that it sends its logs to Log Analytics (its diagnostic settings).

## Line charts from KQL

To chart a logs query, bin time by `_grain`:

```yaml
name: kql line
connections:
  azure:
    type: azure
panes:
  - title: requests by result
    type: line
    query:
      connection: azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize count(), avg(DurationMs) by bin(TimeGenerated, _grain), ResultCode
```

termetry sets `_grain` to suit the time range, such as 5 minutes for `4h`. Each number column becomes a line, and a text column (here, `ResultCode`) splits it into several.

Name your counts and sums the KQL way (`count_`, `sum_x`) to see totals in the legend. [Time series](../how-it-works/time-series.md) has the full rules.

## Application Insights

Use the Application Insights resource ID. The tables are `AppRequests`, `AppDependencies`, `AppExceptions` and `AppTraces`:

```yaml
name: app insights
connections:
  azure:
    type: azure
panes:
  - title: failed requests
    type: table
    width: full
    query:
      connection: azure
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | where Success == false
        | project TimeGenerated, Name, ResultCode, DurationMs
        | sort by TimeGenerated desc
```

Classic Application Insights isn't supported; it must be workspace-based.

## A whole workspace

Use `workspace` to query across resources. KQL that names other workspaces, such as `workspace("…").AzureDiagnostics`, works too:

```yaml
name: workspace
connections:
  azure:
    type: azure
panes:
  - title: errors by resource
    type: table
    width: full
    query:
      connection: azure
      kind: logs
      workspace: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.OperationalInsights/workspaces/<workspace>
      kql: |
        AzureDiagnostics
        | where Level == "Error"
        | summarize errors = count() by Resource
        | sort by errors desc
```

To skip repeating it, set the workspace on a connection. Queries on that connection use it when they name neither `resource` nor `workspace`:

```yaml
name: ops
connections:
  ops-logs:
    type: azure
    workspace: <workspace-id>
panes:
  - title: container errors
    type: table
    width: full
    query:
      connection: ops-logs
      kind: logs
      kql: |
        ContainerLogV2
        | where LogLevel == "error"
        | project TimeGenerated, PodName, LogMessage
```
