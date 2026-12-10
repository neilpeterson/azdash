# Connections

A connection is a named data source, and its connector is the kind of source it is. termetry handles no credentials of its own: each connector signs in with the source's own command-line tool.

| Connector | Reads | Signs in with |
|---|---|---|
| [`azure`](azure.md) | Azure Monitor metrics, and Log Analytics and Application Insights logs | `az login` |
| [`github`](github.md) | A repository's issues, pull requests and Actions runs | `gh auth login` |
| [`sqlserver`](sqlserver.md) | `SELECT` queries on Azure SQL Database and SQL Managed Instance | `az login` |

## Declaring connections

An `azure` connection always exists, and a query with no `connection:` key uses it. You can declare named connections under `connections:` and point queries at them by name:

```yaml
name: named connection
connections:
  prod: { type: azure }
panes:
  - title: front door
    type: line
    query:
      connection: prod
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Cdn/profiles/<front-door-profile>
      metric: RequestCount
```

An azure connection always signs in with `az login`; it never takes a key, token or password. It has one optional setting, `workspace`: the Log Analytics workspace (resource ID or Workspace ID GUID) that its logs queries read when they name neither `resource` nor `workspace`. Metrics queries ignore it.

```yaml
name: ops
connections:
  ops-logs: { type: azure, workspace: <workspace-id> }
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

## Shared connections

Connections you use in many dashboards can live in your settings file instead, in the same shape. Every dashboard can name them; when a dashboard declares a connection with the same name, the dashboard's wins.

```yaml
# ~/.config/termetry/settings.yaml (Windows: %APPDATA%\termetry\settings.yaml)
connections:
  ops-logs: { type: azure, workspace: <workspace-id> }
```

Cached data is kept per connection and its settings, so two dashboards whose `ops-logs` point at different workspaces never show each other's rows.
