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

## Cached data

termetry saves each query's results on disk, so the next launch shows them at once while fresh data loads. To keep a sensitive source off disk, set `cache: false` on its connection, in a dashboard or in your settings file. Every type of connection takes it:

```yaml
name: orders off disk
connections:
  orders-db: { type: sqlserver, server: <server>.database.windows.net, database: <database>, cache: false }
panes:
  - title: recent orders
    type: table
    query:
      connection: orders-db
      kind: sql
      sql: SELECT TOP 50 OrderId, Total, CreatedAt FROM Orders WHERE CreatedAt >= @_start ORDER BY CreatedAt DESC
```

- **What it does.** The connection's results stay in memory until you quit, so each launch shows `loading…` first. Opening, switching to or reloading the dashboard also deletes what the connection had on disk. `cache` is `true` by default; anything but `true` or `false` is an error.
- **Parameters.** Results saved under other values of a parameter in the connection's settings aren't found this way. They go after 30 days, or at once with `termetry cache clear`.
- **The default connection** opts out by being declared: `azure: { type: azure, cache: false }`. When your settings file and a dashboard declare the same connection, the dashboard's wins whole, so repeat `cache: false` there.
- **What's on disk.** Query results, column names and values, as plain JSON that only your user can read. Never a password, key or token.
- **Where.** `~/Library/Caches/termetry` (macOS), `~/.cache/termetry` (Linux) or `%LOCALAPPDATA%\termetry\cache` (Windows); `$XDG_CACHE_HOME/termetry` when that's set. `termetry cache` prints the folder, the number of entries and their size.
- **How long.** Results unused for 30 days are deleted, and past 200 MB in total the least recently used go first. `termetry cache clear` deletes everything now; it all rebuilds.
- **Not encrypted.** A key kept on the same machine would add little, so termetry relies on your system's file permissions and disk encryption (FileVault, BitLocker, LUKS), and on `cache: false`.
