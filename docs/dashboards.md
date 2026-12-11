# Dashboard files

A dashboard is one YAML file. This guide shows the format by example. The complete rules are in the Configuration section of [spec.md](spec.md); the JSON Schema is [schema/dashboard.schema.json](../schema/dashboard.schema.json), which editors with YAML support can use for completion.

Every example here is a whole dashboard that passes `termetry validate`. Resource IDs are `<placeholders>`: replace them with your own.

## Where files live

`termetry <name>` opens `<name>.yaml` from the current folder, or else from your dashboards folder:

| OS | Dashboards folder |
|---|---|
| macOS, Linux | `~/.config/termetry/dashboards/` (or `$XDG_CONFIG_HOME/termetry/dashboards/`) |
| Windows | `%APPDATA%\termetry\dashboards\` |

A path to a file works too. Keep team dashboards in a repo, and personal ones in the dashboards folder. `termetry list` shows what it can find.

Start one from a sample with `termetry new [-from <sample>] <name>`. The samples, all with `<placeholder>` IDs:

| Sample | What it shows |
|---|---|
| `edge` (default) | Front Door requests, API Management requests by status class, and an API Management log table |
| `webapp-sql` | App Service requests, response time and CPU; Azure SQL DTU and deadlocks; a failed-requests table |
| `aks` | AKS node CPU and memory, pod count, log volume by namespace and a container log table |
| `functions-servicebus` | Function executions and errors, Service Bus active and dead-lettered messages, and an exceptions table |
| `demo` | An API platform: edge, gateway, availability tests, capacity and a request log (the demo dashboard) |

`termetry demo <sample>` opens one on built-in data, so you can see it before filling it in. `termetry edit <name>` opens it in `$EDITOR`, and a dashboard that's open reloads as soon as you save. If a save leaves the file invalid, the last good dashboard stays on screen and the header shows the error. `termetry validate <name>` checks a file without opening it and exits non-zero on errors, so you can run it in CI. `termetry check <name>` goes further: it runs every pane's queries the way the dashboard would and reports what each pane would show (rows and series, errors in the pane's own words, no data, a hit row cap, data the pane can't show, slow queries), without opening the dashboard. Run it after each edit, by hand or from an AI agent (`-json` for a machine-readable report). It exits 1 on errors, and on warnings too with `-strict`; `-range` and `-param` work as when opening. Plain `termetry demo` opens a dashboard with every chart and table widget on built-in data, without Azure, so you can see what each pane looks like before writing your own.

## The parts

A dashboard is a list of **panes**. Each pane is a box on screen and has three parts:

- **A widget**, the pane's `type:`, which decides how the data is drawn: `line` (a time-series chart), `table` (rows), `stat` (one big value), `bar` (horizontal bars by category), `heatmap` (a distribution over time), `pie` (shares, as a donut or pie) or `text` (Markdown notes, with no query). Each has its own section below, from [`line` panes](#line-panes) to [`text` panes](#text-panes).
- **Queries**, which say what data to fetch. Each query runs on a **connection**, a named data source. A connection's **connector** is the kind of source it is: `azure` (Azure Monitor metrics and Log Analytics), `github` (issues, pull requests and Actions runs) or `sqlserver` (queries on Azure SQL Database and SQL Managed Instance).
- **Field settings** (`fields:`), which say how values read: their unit, how they're displayed, and whether they're colored as HTTP status codes.

Widgets and connections don't know about each other: a widget draws whatever frames of data it's given, and a connection fetches them. So any widget can show any query whose data fits it, and new widgets and connectors add to what you can build without changing the rest. A line widget needs time series; a table shows one set of rows. When a pane's data doesn't fit its widget, the pane says so: `this table pane can't show this data: 2 queries; a table shows one`.

```yaml
name: edge
range: 4h
theme: ember
panes:
  - title: front door
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Cdn/profiles/<front-door-profile>
      metric: RequestCount

  - title: apim
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      split: GatewayResponseCodeCategory

  - title: apim requests
    type: table
    width: full
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        AzureDiagnostics
        | project TimeGenerated, url_s, responseCode_d, DurationMs
        | sort by TimeGenerated desc
```

## Dashboard keys

| Key | Meaning |
|---|---|
| `version` | The file format's version, `3` today. Optional: a file without it reads as the current format. termetry writes it first whenever it saves the file. |
| `name` | Shown in the header. Required. |
| `range` | The range it opens on: `15m`, `1h`, `4h` (the default), `1d`, `7d` or `30d`. The `-range` flag overrides it. |
| `theme` | `ember` (the default), `tide`, `lagoon` or `dusk`. A theme sets the look; status colors (2xx green, 4xx amber, 5xx red) and the colors of a split's series are the same in every theme. Older files naming `neon`, `steel`, `copper`, `orchid` or `azure` load as the nearest of the four. |
| `parameters` | Values you pick while the dashboard is open, used as `${name}` (see [Parameters](#parameters)). Optional. |
| `connections` | Named connections (see [Connections](#connections)). Optional. |
| `panes` | The panes, in order. Required. |

Unknown keys are errors, here and everywhere in the file.

## Pane keys

| Key | Meaning |
|---|---|
| `title` | Shown in the pane's top border. Required. Keep titles unique. |
| `subtitle` | Replaces the source name after the title (for azure, the resource, workspace or component name). `subtitle: ""` hides it. |
| `caption` | Replaces the caption in the bottom border (for azure, the metric and aggregation, or `logs · <table>`). `caption: ""` hides it. Notes the pane adds, such as `(truncated)`, a table's row count or `slow (43s)`, still show. |
| `type` | The widget: `line`, `table`, `stat`, `bar`, `pie`, `heatmap` or `text`. Required. |
| `query` | The pane's query. A pane has `query:` or `queries:` (a list), not both. A `text` pane has neither. |
| `queries` | Several queries (see [Several queries](#several-queries)). |
| `fields` | Field settings (see [Field settings](#field-settings)). |
| `options` | The widget's own settings. `line` and `table` have none yet; see [Stat panes](#stat-panes) for `stat`'s, [Bar panes](#bar-panes) for `bar`'s, [Pie panes](#pie-panes) for `pie`'s, [Heatmap panes](#heatmap-panes) for `heatmap`'s and [Text panes](#text-panes) for `text`'s. Unknown options are errors. |
| `width` | The pane's share of a row: `1/4`, `1/3`, `1/2` (the default), `2/3`, `3/4` or `full`. See [Layout](#layout). |
| `height` | A fixed height in rows, borders and padding included, at least the widget's minimum (16 for `line` and `table`, 7 for `stat`, 10 for `bar`, `pie` and `heatmap`, 3 for `text`; the error names both). Every pane keeps a blank row under its title and above its caption, so a stat pane needs `height: 11` for big digits. Leave it out and the height comes from the layout (see [Layout](#layout)). |
| `theme` | Override the dashboard's for this pane. |

A pane's border reads `<title> · <source name>` on top and the connection's caption below. To say it your way, set `subtitle` and `caption`:

```yaml
name: gateway
panes:
  - title: requests
    subtitle: prod gateway        # instead of the resource name
    caption: all regions, 5-minute sums
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      aggregation: sum
  - title: capacity
    subtitle: ""                  # hide the source name
    caption: ""                   # and the caption
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Capacity
      aggregation: avg
```

## Queries on the azure connection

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

Give `resource` or `workspace`, not both. A query with neither uses its connection's `workspace` (see [Connections](#connections)); with none at all it's an error: `a logs query needs resource or workspace (or a connection with workspace)`. A workspace ID is an address, not a credential: termetry still reads with your `az login`, and Log Analytics checks your access.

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

**Application Insights.** Pass a workspace-based Application Insights component as `resource`. Its tables are `AppRequests`, `AppDependencies`, `AppExceptions` and `AppTraces` (classic Application Insights isn't supported):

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

## Queries on a github connection

A `github` connection reads a repository's issues, pull requests and Actions runs. Declare one under `connections:` and name it in each query's `connection:`. There is no default github connection.

```yaml
name: repo health
connections:
  app: { type: github, repo: <owner>/<repo> }
panes:
  - title: open bugs
    type: table
    query:
      connection: app
      kind: issues
      labels: [bug]
      columns: [number, title, assignees, updatedAt]
  - title: PRs merged
    type: bar
    query:
      connection: app
      kind: prs
      count: merged
      split: author
  - title: CI runs
    type: line
    query:
      connection: app
      kind: runs
      workflow: ci.yml
      count: created
      split: conclusion
```

**Signing in.** A github connection signs in with the GitHub CLI: termetry asks `gh auth token` for your token when it first needs one, keeps it in memory only and never writes it anywhere. If `gh` isn't signed in, the pane says `not signed in to GitHub: run gh auth login`. termetry calls the GitHub REST API itself, so every request goes through the read-only guard and the audit log: only `GET` on the search and Actions runs endpoints is allowed.

The connection's settings:

| Key | Meaning |
|---|---|
| `repo` | The repository, `owner/name`. A query's own `repo` wins. |
| `host` | For GitHub Enterprise Server: its host (`github.example.com`). The default is github.com. termetry asks `gh auth token --hostname <host>` and reads `https://<host>/api/v3`. |

There are three kinds of query.

**`kind: issues`** and **`kind: prs`** read issues or pull requests through GitHub's search:

| Key | Meaning |
|---|---|
| `repo` | Optional: `owner/name`, instead of the connection's. |
| `state` | `open` (the default for a table), `closed` or `all`; `prs` also take `merged`. |
| `labels` | A list: items with every one of these labels. |
| `author`, `assignee` | A GitHub login. |
| `search` | More GitHub search qualifiers, added as written: `review:required draft:false`, `milestone:v2`, `no:assignee`. |
| `count` | Count items per time bucket instead of listing them: `created` or `closed`, and for `prs` also `merged`. |
| `split` | With `count`: one series per `state`, `label` (an item with two labels counts under each) or `author`. |
| `columns` | A table's columns, in order (see below). |
| `limit` | How many items to read: 100 by default for a table, at most 1000. |

**`kind: runs`** reads GitHub Actions workflow runs:

| Key | Meaning |
|---|---|
| `repo` | Optional: `owner/name`, instead of the connection's. |
| `workflow` | One workflow, by its file name (`ci.yml`) or ID. The default is every workflow. |
| `branch`, `event` | Only runs on this branch, or started by this event (`push`, `pull_request`, `schedule`…). |
| `status` | `queued`, `in_progress`, `completed`, or a conclusion: `success`, `failure`, `cancelled`… |
| `count` | `created`: count runs per time bucket instead of listing them. |
| `split` | With `count`: one series per `conclusion` (a run still going counts under its status), `status`, `workflow`, `branch`, `event` or `author`. |
| `columns` | A table's columns, in order (see below). |
| `limit` | As for issues. |

**Tables and the range.** Without `count`, a query is a table with one row per item, newest first. An issues or prs table shows what matches now, whatever the dashboard's range: open bugs are open bugs. A runs table shows the runs created in the range.

`columns:` picks a table's columns and their order, the way KQL's `project` does for a logs query. Without it, a table shows its kind's default columns:

| Kind | Default columns | Every column |
|---|---|---|
| `issues` | `number`, `title`, `author`, `labels`, `updatedAt` | `number`, `title`, `state`, `author`, `labels`, `assignees`, `comments`, `createdAt`, `updatedAt`, `closedAt`, `url` |
| `prs` | `number`, `title`, `author`, `labels`, `updatedAt` | `number`, `title`, `state` (`open`, `closed` or `merged`), `draft`, `author`, `labels`, `assignees`, `comments`, `createdAt`, `updatedAt`, `closedAt`, `mergedAt`, `url` |
| `runs` | `workflow`, `title`, `branch`, `conclusion`, `createdAt`, `duration` | `number`, `workflow`, `title`, `branch`, `event`, `status`, `conclusion`, `author`, `createdAt`, `startedAt`, `updatedAt`, `duration` (seconds, for finished runs), `url` |

Format columns with [field settings](#field-settings), as for any table.

**Counts.** With `count`, a query is a time series for `line`, `bar`, `stat`, `pie` and `heatmap` panes: the items whose created, closed or merged time falls in the range, counted per bucket of the range's grain (the same grain as every chart). A count reads every matching item, up to 1000; past that the caption says `(truncated)`, so pick a shorter range or narrow the query. A table that reaches its `limit` says so the same way. A count with no `state` counts every state. Live refreshes fetch only the newest buckets.

**Rate limits.** GitHub allows 30 searches a minute and 5000 other requests an hour. Each query is one request per 100 items, at the dashboard's usual refresh intervals. If GitHub says to slow down, the pane keeps its data and shows `refresh delayed` until the limit resets.

## Queries on a sqlserver connection

A `sqlserver` connection queries the data in an Azure SQL Database, a SQL Managed Instance, or a SQL Server you sign in to with Entra ID: a table of recent orders, failed jobs per hour, a queue's depth. Declare one under `connections:` and name it in each query's `connection:`. There is no default sqlserver connection. (For a database's CPU, DTU or connection metrics, use an azure `metrics` query instead.)

```yaml
name: orders
connections:
  orders-db:
    type: sqlserver
    server: <server>.database.windows.net
    database: <database>
panes:
  - title: failed jobs
    type: line
    query:
      connection: orders-db
      kind: sql
      sql: |
        SELECT DATE_BUCKET(second, @_grain, FinishedAt) AS time, Status, COUNT(*) AS jobs
        FROM Jobs
        WHERE FinishedAt >= @_start AND FinishedAt < @_end AND Status <> 'ok'
        GROUP BY DATE_BUCKET(second, @_grain, FinishedAt), Status
  - title: recent orders
    type: table
    query:
      connection: orders-db
      kind: sql
      sql: |
        SELECT TOP 50 OrderId, Customer, Total, CreatedAt
        FROM Orders
        WHERE CreatedAt >= @_start AND CreatedAt < @_end
        ORDER BY CreatedAt DESC
```

The connection's settings:

| Key | Meaning |
|---|---|
| `server` | The server's host name: `<server>.database.windows.net`, or a Managed Instance's host. Add `,port` for another port (a Managed Instance's public endpoint is `,3342`). |
| `database` | The database's name. |

**Signing in.** A sqlserver connection signs in with the Azure CLI: termetry asks `az` for an Entra token for Azure SQL, keeps it in memory only and never writes it anywhere. It never takes a user name, password or connection string. If `az` isn't signed in, the pane says `not signed in to Azure: run az login`.

**One-time setup**, outside termetry, by whoever manages the database:
- The server has an Entra admin (in the portal: the server's Microsoft Entra ID page).
- You have a user in the database, with read-only rights. As the Entra admin, in the database:

  ```sql
  CREATE USER [you@example.com] FROM EXTERNAL PROVIDER;
  ALTER ROLE db_datareader ADD MEMBER [you@example.com];
  ```
- The server's firewall or network lets your machine in. A Managed Instance is usually reached from inside its virtual network, or through its public endpoint.

When a piece is missing, the pane names it and termetry leaves the fix to you: `no database user for <you> in <database>: CREATE USER [<you>] FROM EXTERNAL PROVIDER`, or `can't reach <server>: check the firewall or network`.

**Queries.** `kind: sql`, and `sql:` holds one `SELECT` (or `WITH … SELECT`). The dashboard's range is passed as parameters you use in the query yourself: `@_start` and `@_end` (UTC `datetime2`, the end excluded) and `@_grain` (the grain in whole seconds, as for KQL's `_grain`). Filter on `@_start` and `@_end` to read only the range. A query that uses `@_grain` is a time series: return a time column (bin it with `DATE_BUCKET(second, @_grain, <column>)`), the values as numbers, and text columns to split by, and it charts in `line`, `bar`, `stat`, `pie` and `heatmap` panes like a KQL series. Any other query is a table. Times are read as UTC. Comment out lines with `--`.

At most 200 rows come back for a table and 10000 for a series; the caption says when a query hit the cap.

**Read-only.** SQL doesn't travel over HTTP, so termetry's request guard never sees it. Instead termetry refuses, before sending anything, every query that isn't a single `SELECT`: a second statement, `INSERT`, `UPDATE`, `DELETE`, `MERGE`, `TRUNCATE`, `CREATE`, `ALTER`, `DROP`, `EXEC`, `SELECT … INTO`, `GRANT`, the functions that reach another server (`OPENQUERY`, `OPENROWSET`, `OPENDATASOURCE`), and the words that start another statement (`DECLARE`, `SET`, `USE`, `WAITFOR`, …). Words inside strings, `[quoted]` names and comments don't count; a column named like one of these is written `[Update]`. The pane says `only a single SELECT runs: <what it found>`. Every query, sent or refused, is a line in the audit log (`termetry audit` prints its path).

This check reads the query's text, so it's a safety net, not a guarantee. **For SQL the guarantee is the database's permissions: give the identity you sign in with `db_datareader` and nothing more.**

`termetry demo` doesn't run SQL queries.

## Layout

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
### Line charts from KQL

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
- **Aggregation from the name.** `count_` is a count, `sum_*` a sum, `avg_*`, `min_*` and `max_*` what they say, `percentile*` an average. Counts and sums show their total in the legend and fill missing buckets with 0; the others show their last value and carry it forward over missing buckets, so an average doesn't dive to 0. Any other name (`requests = count()`) shows its last value and its axis isn't forced to start at 0, so name aggregates the KQL way when you want totals. Units come from [field settings](#field-settings).
- **Rows.** Rows with the same time and split are summed, and buckets after the last row are trimmed. Up to 10,000 rows are read; when the cap is hit the caption ends `(truncated)`. No rows shows `no data for this range`.

A `table` pane over the same query shows the raw rows. `stat`, `bar` and `pie` panes read such a query the way a line does, one value per split (see each pane below).

## Refresh and slow queries

Preset ranges refresh on their own, no faster than their data changes: `15m`, `1h` and `4h` every minute, `1d` every 2 minutes, `7d` every 5 minutes and `30d` every 15 minutes. A query that took long waits at least three times as long as it took before it runs again, and a stat pane's previous window refreshes every 15 minutes. `r` refetches everything at once. Zooms don't refresh.

- **Only the newest buckets.** A refresh fetches only the last few buckets of a time series and joins them onto what's already on screen, so a `7d` chart doesn't reread seven days of logs to update the last few minutes. The whole range is fetched on first load, when the range changes, on a zoom, on `r`, and every 15 minutes. This applies to metrics queries and to logs queries that bin by `_grain`, unless the KQL uses something whose result for one bucket depends on others (`top`, `take`, `limit`, `make-series`, `serialize`, `prev()`, `next()`, `row_cumsum`, `join`, `union`); those, tables and other logs queries are always fetched in full.
- **`incremental: false`** on a query always fetches its whole range, for a query that the rule above gets wrong. Like `label`, it belongs to termetry: it's never sent to Azure and doesn't change what's cached.

  ```yaml
  name: full refresh
  panes:
    - title: running total
      type: line
      query:
        kind: logs
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
        kql: AppRequests | summarize count() by bin(TimeGenerated, _grain)
        incremental: false
  ```
- **Slow queries.** A pane with nothing to show yet waits up to 45 seconds and counts the seconds (`loading 7d from Log Analytics… 35s`). Once a pane shows data (fresh or cached from the last run), a refresh may run up to 3 minutes; the old data stays on screen meanwhile, and whatever comes back is cached, so the next launch shows it at once. A pane whose last full fetch took more than 10 seconds says so in its caption: `· slow (43s)`. Per-row parsing (`parse_url`, `parse_json`, `extract`) over a busy table is the usual cause; a column the log already has, or a metric, is often much faster.

## Several queries

`queries:` takes a list. A `line` pane draws every series from every query on one chart, so you can compare metrics, or the same metric on several resources. A `table` shows one query; give it two and it says so instead of guessing.

```yaml
name: compare
panes:
  - title: requests and failures
    type: line
    queries:
      - kind: metrics
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
        metric: Requests
      - kind: metrics
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
        metric: Http5xx
```

How the series are named and drawn:
- A series is named after its metric (or KQL column). Any query can set `label:` to name its series instead; with a split, each line reads `<label> · <value>`. `label` belongs to termetry, like `connection`: it's never sent to Azure and doesn't change what's cached.
- Without a `label`, a name that two series share gets the resource's name added (`Requests · app-east`), then `#2` if it still collides.
- All series share one time axis: a query whose data starts later or ends sooner is padded, not cut. Each keeps its own aggregation for its legend value (a total for `sum` and `count`, the last value otherwise).
- A split past five values sums its rest into its own `other` line; series from different queries never merge.
- A status split (`2xx`, `4xx`, `5xx`) keeps its status colors when it's the chart's only split; otherwise every series takes a color from the shared palette.
- There is one y-axis. Series in different units are drawn on it, labeled with the first series' unit, so chart like with like.

**Threshold lines.** Give a line chart's fields `thresholds` and their `warn` and `critical` values draw as dotted rules across the chart, in the warning (amber) and critical (red) colors, each with its value tagged in the right margin (`1 s`). They sit behind the lines in every style. Thresholds never stretch the axis: one above it isn't drawn, and its tag sits at the top edge with `↑` (`↑2 s`). When a series' last value is at warning or critical, its legend value and last-value tag turn that color. The same value from `defaults` and an override draws once, and thresholds have no legend entry.

```yaml
name: latency-slo
panes:
  - title: latency by region
    type: line
    queries:
      - kind: metrics
        label: East
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app-east>
        metric: HttpResponseTime
        aggregation: avg
      - kind: metrics
        label: West
        resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app-west>
        metric: HttpResponseTime
        aggregation: avg
    fields:
      defaults:
        unit: seconds
        thresholds: { warn: 0.5, critical: 1 }
```

## Field settings

A query's data comes back as fields: a table's columns, or a chart's series (named after the metric). `fields:` sets how they read. `defaults` applies to every field in the pane; each entry in `overrides` applies to the field whose name matches exactly, and wins.

| Key | Values |
|---|---|
| `unit` | `count`, `ms`, `seconds`, `percent`, `ratio` (a 0–1 value shown as a percent: `0.995` reads `99.5%`), `bytes`, `bytes/s` or `count/s`. Overrides the unit the connection reports. |
| `display` | `auto` (the default: guess from type and name), `text`, `number`, `time`, `status` or `meter` (a value plus a gradient meter). |
| `mapping` | `http-status`: read values as HTTP status codes or classes and color them by class. |
| `decimals` | `0` to `6`: how many decimals values show (`99.52%`, `1.20 s`). Leave it out for automatic formatting. `0` is a real setting: whole numbers. |
| `min`, `max` | Fix a scale, such as a meter's or a bar's, instead of fitting it to the data. `min` must be less than `max`. |
| `thresholds` | `{ good, warn, critical }`: levels that color values in the warning (amber) and critical (red) colors. See below. |
| `displayName` | The name shown for the field, instead of the one from the data; `""` hides it. `${value}` is a split value (`"${value} runs"`), and `${param}` parameters work. A [stat](#stat-panes) tile's label, a [line](#line-panes) chart's series names (legend and hover), a [table](#table-panes)'s column headers (in a table `${value}` is empty), and [bar](#bar-panes) and [pie](#pie-panes) category names use it. |
| `color` | A fixed color by name: `blue`, `teal`, `violet`, `pink`, `lime`, `sky`, `purple`, `sand`, `ok`, `info`, `warn` or `error`. Today only a stat pane's [filled tiles](#stat-panes) use it. |

**Thresholds.** `good` is `low` (the default: higher is worse, as for latency or errors) or `high` (lower is worse, as for availability). With `good: low`, a value at or above `critical` is critical, otherwise at or above `warn` is warning; with `good: high`, at or below. Set `warn`, `critical` or both; with both, `warn` comes first (below `critical` for `good: low`, above it for `good: high`). A missing or non-numeric value has no level, and a value with no level keeps its normal color. Those colors are the same in every theme; the file never names them.

An override's keys apply one by one over `defaults`, except `thresholds`, which an override replaces whole: an override that sets only `warn` has no `critical`, even if `defaults` has one.

Widgets pick these keys up as each one supports them. Today's `line` and `table` panes accept every key; a table applies them all (below), and a line chart reads `unit` and draws `thresholds` as threshold lines (see [Several queries](#several-queries)), with `decimals`, `min` and `max` taking effect in it later. A `stat` pane uses `unit`, `decimals` and `thresholds` for its value, and `min` and `max` for its sparkline.

**In a table.** A table has no settings of its own: each column formats through its field settings. Choosing and ordering columns stays with the query (KQL's `project`, a github query's `columns`), and `match` takes the column's name as the query returns it. `displayName` sets a column's header (`""` blanks it and keeps the column); otherwise the header is the query's name.
- `number` and `meter` columns format by `unit` and `decimals`: `3.4 MB`, `99.52%`, `1.2 s`. A text value that reads as a number is formatted too; one that doesn't shows as is. A column with neither key keeps the plain format: whole numbers bare, others to one decimal.
- With `thresholds`, a `number` value at warning or critical is drawn in the warning or critical color. A `meter` keeps its gradient while it's fine and turns solid warning or critical at that level. Only the value and its meter are colored, never the row.
- A meter fills from `min` (default `0`) to `max` (default the largest value loaded); a value at or below `min` draws an empty track. Each meter column scales on its own.
- `unit` on a text column, and `thresholds` on a time column, are ignored.
- Columns that don't fit the pane's width are left out from the right, and the last text column is cut to the room left.

```yaml
name: app-hosts
panes:
  - title: app hosts
    type: table
    fields:
      overrides:
        - { match: bytesOut, unit: bytes }
        - { match: p95_ms, unit: ms, display: meter, max: 2000, thresholds: { warn: 500, critical: 1000 } }
        - { match: successRate, unit: ratio, decimals: 2, thresholds: { good: high, warn: 0.99, critical: 0.95 } }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<web-app>
      kql: |
        AppServiceHTTPLogs
        | summarize requests = count(), bytesOut = sum(ScBytes), p95_ms = percentile(TimeTaken, 95), successRate = countif(ScStatus < 500) * 1.0 / count() by CsHost
        | sort by p95_ms desc
```

With no `fields:` key, panes look the way the guesses above make them. Use `fields:` when a guess is wrong:

```yaml
name: overrides
panes:
  - title: latency
    type: line
    fields:
      defaults: { unit: ms }
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Duration
      aggregation: avg

  - title: backend calls
    type: table
    fields:
      overrides:
        - { match: code, mapping: http-status }
        - { match: elapsed, display: meter }
        - { match: DurationMs, display: number }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        AzureDiagnostics
        | project TimeGenerated, code = backendResponseCode_d, elapsed = BackendTime_d, DurationMs
```

Formats and thresholds:

```yaml
name: slo
panes:
  - title: latency
    type: line
    fields:
      defaults:
        unit: ms
        decimals: 1
        thresholds: { warn: 500, critical: 1000 }
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Duration
      aggregation: avg

  - title: availability by api
    type: table
    fields:
      defaults: { decimals: 0 }
      overrides:
        - match: availability
          unit: ratio
          decimals: 2
          display: meter
          min: 0.9
          max: 1
          thresholds: { good: high, warn: 0.999, critical: 0.99 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize requests = count(), availability = countif(ResponseCode < 500) * 1.0 / count() by ApiId
        | sort by availability asc
```

On a line chart, `mapping: http-status` (or `display: status`) colors a split by status class even when its values are codes like `200` and `404`, and any other `display` draws each value as its own line.

## `line` panes

A `line` pane draws time series on one smooth chart: one line per series, a legend of each series' total (or last value), the peak, a last-value tag at the right edge and a crosshair with exact values on hover. Drag across it to zoom every pane on the dashboard; click a legend name to show that series alone (see [keys](keys.md#line-chart)).

- **Data**: time series. A `metrics` query, or a `logs` query that bins time by `_grain` (see [Line charts from KQL](#line-charts-from-kql)). A `split` (or a KQL text column) draws one line per value; HTTP status classes (`2xx`, `4xx`, `5xx`) get their status colors. Several `queries:` share the chart on one time axis, each named by its `label:` (see [Several queries](#several-queries)).
- **Options**: none yet. `fields:` sets units, and its `thresholds` draw as dotted warning and critical lines, coloring a series whose last value reaches them (see **Threshold lines** under [Several queries](#several-queries)).

```yaml
name: line-example
panes:
  - title: requests by status
    type: line
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      metric: Requests
      aggregation: sum
      split: GatewayResponseCodeCategory
```

## `table` panes

A `table` pane shows the rows of one query. Select it to scroll its rows; sort with `o` `O` or a header click, drag the line after a header to resize a column, and double-click a header to widen that column to its longest value (see [keys](keys.md#table-while-a-table-is-selected)). Status codes are colored by class and durations draw as gradient meters; [field settings](#field-settings) format any column by unit (`3.4 MB`, `99.52%`), draw it as a meter on a fixed or fitted scale, and color values at warning or critical thresholds.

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
        - { match: failed, unit: ratio, decimals: 2 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: |
        AppRequests
        | summarize requests = count(), failed = countif(not(Success)) * 1.0 / count(), p95_ms = percentile(DurationMs, 95) by OperationName
        | sort by p95_ms desc
```

## `stat` panes

A `stat` pane shows one big value: a metric's total over the range, its last value, or the number a one-row logs query returns. Under it, a sparkline of the range and the change from the previous window of the same length (`▲ 12.4%  vs prev 4h`; `new` when the previous value was 0 or missing). Several values (a split, several queries, several number fields) draw a row of tiles, largest first; tiles that don't fit are counted in the bottom border as `+N more`.

| Option | Values |
|---|---|
| `reduce` | How a series becomes one value: `auto` (the default: the total for `sum` and `count` aggregations, else the last bucket), `last`, `total`, `avg`, `min` or `max`. |
| `sparkline` | `true` (the default) draws the series under the value; time series only. |
| `delta` | `previous` (the default) compares with the previous window; `none` hides it. Only stat panes fetch the previous window. |
| `field` | Show only this number field, or this split value. Default: every one. |
| `color` | `value` (the default) colors the digits; `background` fills each tile with the color instead, for a scorecard (see below). |

The data must be a time series or a single row. A logs query that bins time by `_grain` is a time series, one tile per split value, as in a [line chart from KQL](#line-charts-from-kql). A logs query that returns many rows shows `this stat pane can't show this data: <n> rows; summarize to one row`.

Field settings apply: `unit` and `decimals` format the value, and with `thresholds` a value at warning or critical is drawn in that color, as are sparkline cells at that level. The change is in the warning color when it goes the bad way (up for `good: low`, down for `good: high`), bright when it goes the good way, and dim with no thresholds. A pane under 11 rows tall shows the value on one bold line instead of big digits.

```yaml
name: kpis
panes:
  - title: requests
    type: stat
    height: 11
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Cdn/profiles/<front-door-profile>
      metric: RequestCount
      aggregation: sum

  - title: availability
    type: stat
    height: 11
    options: { sparkline: false }
    fields:
      defaults:
        unit: ratio
        decimals: 2
        thresholds: { good: high, warn: 0.999, critical: 0.99 }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize availability = countif(ResponseCode < 500) * 1.0 / count()

  - title: requests by region
    type: stat
    width: full
    height: 11
    options: { reduce: total }
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.DocumentDB/databaseAccounts/<cosmos-account>
      metric: TotalRequests
      aggregation: count
      split: Region
```

**Filled tiles.** With `color: background`, each tile is a solid block of color with the value on it, in white or dark text, whichever reads better. A tile's color is, first that applies:

1. The warning or critical color, when the value is at that [threshold](#field-settings).
2. The field's `color`: a palette color (`blue`, `teal`, `violet`, `pink`, `lime`, `sky`, `purple`, `sand`) or a status color (`ok`, `info`, `warn`, `error`), the same in every theme.
3. Otherwise, the theme. Every filled tile without a `color` takes the next color along its theme's gradient, in file order, spread evenly from its first color to its last: four filled tiles on `ember` are blue, violet, magenta and pink. Tiles on the same theme share a spread, so panes with their own `theme:` spread over that theme among themselves. They keep their colors on every launch, and `t` recolors them all with the next theme.

A filled tile that's fine keeps its color; only warning and critical stand out. Give the pane `height: 11` for big digits.

**Labels.** A tile's top line is its field's name (rename the column in the query, or set `displayName`), or for a single time series how it was reduced (`total`, `last`). The [`displayName`](#field-settings) field setting replaces it: `displayName: "requests (30d)"`, `"${value} runs"` for each value of a split, or `""` to show just the number.

```yaml
name: labels
panes:
  - title: CI
    type: stat
    height: 11
    fields:
      defaults: { displayName: "${value} runs" }      # success runs, failure runs, …
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: AppRequests | summarize count() by bin(TimeGenerated, _grain), ResultCode
  - title: errors
    type: stat
    height: 11
    fields:
      defaults: { displayName: "" }                  # just the number
    query:
      kind: metrics
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Web/sites/<app>
      metric: Http5xx
```

```yaml
name: scorecard
panes:
  - title: gateway scorecard
    type: stat
    width: 3/4
    height: 11
    options: { color: background, sparkline: false, delta: none }
    fields:
      overrides:
        - { match: failed, thresholds: { critical: 1 } }
        - { match: slow, thresholds: { warn: 1 } }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: |
        ApiManagementGatewayLogs
        | summarize requests = count(), failed = countif(ResponseCode >= 500), slow = countif(TotalTime > 2000)

  - title: callers
    type: stat
    width: 1/4
    height: 11
    options: { color: background, sparkline: false, delta: none }
    fields:
      defaults: { color: sky }
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.ApiManagement/service/<apim-service>
      kql: ApiManagementGatewayLogs | summarize callers = dcount(CallerIpAddress)
```

## `bar` panes

A `bar` pane draws one horizontal bar per category: a dim label on the left, a gradient bar, and the value bright on the right. It reads either kind of data:

- **A table**: the first text column gives the labels and the first number column the values, one bar per row. A `summarize count() by ApiId` query is the usual shape. Rows with the same label are added up.
- **A time series**: each series is one bar, labeled by its split value, so a metrics query with a `split`, or a logs query that bins time by `_grain` and splits by a text column (`summarize count() by bin(TimeGenerated, _grain), ResultCode`), gives one bar per value. Sums and counts are totaled over the range; other aggregations show the last value.

Several queries' bars are shown together. Data with no number column shows `it has no number field`; a table with no text column shows `it needs a text column and a number column`.

| Option | Default | Meaning |
|---|---|---|
| `sort` | `value` | `value` (largest first), `name` (by label), or `query` (the query's own order). |
| `limit` | `10` | How many bars show, 1 to 50. The rest are added into one muted `other` bar. |

The scale starts at 0 with a round top; `fields:` `min` and `max` fix it, and negative values grow left from 0. With `thresholds`, a bar at warn or critical is drawn flat in the warn or critical color. Categories that read as HTTP status classes (`2xx`, `4xx`) take their status colors. When bars don't fit, the bottom border counts them (`+3 more`); select the pane and scroll with `↑↓`, `pgup`/`pgdn`, `g`/`G` or the wheel. Hover a bar for its exact value and share of the total.

**Names.** A bar's label is its category's name. The [`displayName`](#field-settings) field setting changes it: `${value}` stands for the category's own name, so `displayName: "${value} api"` reads `orders api`, `users api`. For metrics fields (no split), an override renames each field: `{ match: Requests, displayName: all requests }`. Without `${value}`, every bar from a table query reads the same, and `termetry check` warns about it. `displayName: ""` hides the labels and the bars take the width; hover still shows the name. A renamed `2xx` keeps its status color.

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

## `pie` panes

A `pie` pane shows shares of a whole: a donut with the total in its center, or a full pie, and a legend of each slice's swatch, label, value and percent, largest first. It reads the same data as a [bar pane](#bar-panes): a table whose first text column labels the slices and first number column sizes them, or time series (a metrics `split`, or a logs query by `_grain`), one slice per split value. A negative value shows `a pie can't show negative values`; a total of 0 shows `no data for this range`.

| Option | Default | Meaning |
|---|---|---|
| `shape` | `donut` | `donut` (a ring with the total in the center) or `pie` (a full disc). |
| `limit` | `5` | How many slices show, 2 to 8. The rest are added into one muted `other` slice. |

Slices take the shared series palette, the same in every theme; categories that read as HTTP status classes (`2xx`, `4xx`) take their status colors. `thresholds` don't apply. A slice under 1% still gets a thin wedge (2°); the legend shows its percent to one significant digit, such as `0.4%`. The legend sits to the right of the circle, or below it in a tall narrow pane; under 40 columns it drops the labels. When the pane is too short for a circle (fewer than 6 rows), it shows a one-row stacked bar with the legend below. Hover a slice or a legend row to light it and see its exact value and share. Slice names follow the [bar pane's](#bar-panes) `displayName` rules; `displayName: ""` drops the legend's labels. In the `pixels` style the circle is a real anti-aliased image; in the text styles it is drawn with half-block pixels.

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

## `heatmap` panes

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

## `text` panes

A `text` pane shows Markdown notes: a section header, runbook steps, on-call notes, links. It has no query, so it never fetches or shows a loading message. With no `height:`, a row of text panes is as tall as its content needs (at most half the pane area); when the content doesn't fit, select the pane and scroll it with `↑` `↓`, `pgup` `pgdn`, `g` `G` or the wheel (the bottom border shows `↓ N more`).

| Option | Meaning |
|---|---|
| `content` | Required. The Markdown to show (see below). |

| Markdown | Shows as |
|---|---|
| `#`, `##`, `###` | Headings: the theme's top color, the title color, dim; all bold |
| plain lines | Paragraphs, word-wrapped; lines next to each other join |
| `**bold**`, `*italic*` | Bright and bold; bright |
| `` `code` `` | On a darker background |
| `-`, `*`, `1.` | Lists with `•` (numbered ones keep their numbers); indent two spaces for one level of nesting |
| `>` | A quote, with a bar in the theme's color |
| `---` | A hairline across the pane |
| `[text](https://…)` | A link: the text in the theme's color, then the dim host, as in `edge runbook (wiki.example)`. Your terminal opens it on cmd- or ctrl-click (some need shift-click too; see [keys](keys.md)). termetry never opens URLs itself. Only `https:` links are links; any other scheme shows as written. |

Anything else (HTML, images, tables) shows as written. Headings and links follow the theme, so `t` recolors them.

```yaml
name: notes
panes:
  - title: on call
    type: text
    width: full
    options:
      content: "# Edge · production"
  - title: runbook
    type: text
    width: full
    options:
      content: |
        ## When 5xx climbs
        1. Check **requests by status** and the `apim requests` table.
        2. Compare *edge traffic*.
           - Purge the cache only if the hit ratio is falling.
        > Page the API team after 15 minutes of 5xx above 1%.

        ---
        Runbook: [edge runbook](https://wiki.example/runbooks/edge)
```

## Connections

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

**Shared connections.** Connections you use in many dashboards can live in your settings file instead, in the same shape. Every dashboard can name them; when a dashboard declares a connection with the same name, the dashboard's wins.

```yaml
# ~/.config/termetry/settings.yaml (Windows: %APPDATA%\termetry\settings.yaml)
connections:
  ops-logs: { type: azure, workspace: <workspace-id> }
```

Cached data is kept per connection and its settings, so two dashboards whose `ops-logs` point at different workspaces never show each other's rows.

### Cached data

termetry saves each query's results on disk, so the next launch shows them at once while fresh data loads. To keep a sensitive source off disk, set `cache: false` on its connection, in a dashboard or in your settings file. Every type of connection takes it:

```yaml
name: orders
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

## Parameters

Parameters let one dashboard serve prod and staging, or another subscription, without copying the file. Each one is a value you pick while the dashboard is open; `${name}` in any text of a query, of a connection's settings, or in a pane's `title` is replaced by it.

```yaml
name: web app
parameters:
  - name: env
    type: choice
    label: environment
    choices: [prod, staging]
  - name: sub
    type: subscription
    default: <subscription-id>
  - name: rg
    type: resource-group
    subscription: ${sub}
    default: rg-web-${env}
panes:
  - title: ${env} requests
    type: line
    query:
      kind: metrics
      resource: /subscriptions/${sub}/resourceGroups/${rg}/providers/Microsoft.Web/sites/web-${env}
      metric: Requests
  - title: ${env} failures
    type: table
    query:
      kind: logs
      resource: /subscriptions/${sub}/resourceGroups/${rg}/providers/Microsoft.Insights/components/app-${env}
      kql: |
        AppRequests
        | where Success == false and AppRoleName == "web-${env}"
        | project TimeGenerated, Name, ResultCode, DurationMs
```

| Key | Meaning |
|---|---|
| `name` | Used as `${name}`: letters, digits and `_`. Required. |
| `type` | `choice` (a fixed list), `text` (anything you type), `subscription` or `resource-group` (listed from Azure). Required. |
| `label` | What the `p` panel calls it; default the name. |
| `choices` | A `choice` parameter's values. Its first is the default. |
| `default` | The value it opens with. Required for `text`, `subscription` and `resource-group`; a `choice`'s must be one of its choices. A `<placeholder>` default asks to be filled in, as anywhere else. |
| `subscription` | A `resource-group` parameter's subscription, whose groups it lists: an ID, or `${sub}`. Required for `resource-group`. |
| `connection` | The connection that lists a `subscription` or `resource-group` parameter's choices; default `azure`. |

- **Picking.** The header shows each parameter as a chip (`env prod`), left of the range tabs; when the header is short of room, chips are clipped first. Press `p` to open the parameter panel: `↑` `↓` pick a parameter, `enter` opens its choices, type to filter, `enter` applies, `esc` backs out. The panes that use it reload, keeping the zoom, and show cached data at once when there is some.
- **Starting values.** `termetry <name> -param env=staging -param rg=rg-web-2` opens with those values. An unknown name, a value outside a `choice`'s list or a value the rule below refuses is an error.
- **Only for this session.** What you pick is never written to the file, and each value is cached on its own, so switching back is instant.
- **Values** are 1 to 90 letters, digits, `.`, `_`, `(`, `)` or `-` (subscription IDs and Azure names), so a value can never become KQL or part of another path, whether it comes from the file, `-param` or the panel.
- **Subscriptions and resource groups** are listed through the connection with two Azure reads (the subscriptions you can see, and a subscription's resource groups). When the list can't be read, the parameter shows `!` and keeps its default, and you can still type a value. A default missing from the list is allowed.
- **Order matters.** A parameter may use earlier ones (`subscription: ${sub}`, `default: rg-web-${env}`), not later ones. An unknown `${x}` is an error when the file loads. Write `$${` for a literal `${`.
- Placeholders are checked, and titles must be unique, after the values are filled in.

## Placeholders

Any `<name-in-angle-brackets>` left in a query, or in its connection's settings, is a placeholder. A pane with one fetches nothing and shows `fill in this pane's <subscription-id> in the dashboard file`. `termetry validate` lists those panes and still passes, so a starter file with placeholders is valid. KQL comparisons such as `a < b and c > d` aren't placeholders.

## Versions and migrations

A file's `version:` says which format it's written in. termetry reads every older version and refuses a newer one:

```
this file is version 4; this termetry reads up to version 3: upgrade termetry
```

The version only changes when a key is renamed or removed or its meaning changes; new keys don't change it. Older files are migrated in memory when they load: loading never rewrites the file. The next change termetry saves (undo (`u`), redo (`U`) or restoring a version from the history list) writes the current format, with `version:` first.

### Version 0

The first format, before `version:` existed, used a `metric:` block for line panes and a `query:` with only `resource` and `kql` for tables:

```yaml
name: old format
panes:
  - title: front door
    type: line
    metric:
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Cdn/profiles/<front-door-profile>
      name: RequestCount
      aggregation: sum
      unit: count
```

termetry migrates it to version 1: `metric:` becomes `query: { kind: metrics, … }` (its `name` becomes `metric`), `unit` moves to `fields.defaults.unit`, and a query with `kql` gets `kind: logs`.

### Versions 1 and 2

Version 1 had a `style:` key on the dashboard and on panes; version 2 dropped it, because charts now draw one way, chosen by the terminal. Version 2 had nine themes; version 3 has four, and the dropped names load as the nearest one: `neon` as `lagoon`, `steel` and `azure` as `tide`, `copper` and `orchid` as `dusk`.
