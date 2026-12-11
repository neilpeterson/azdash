# Dashboard files

A dashboard is one YAML file. This page covers the file itself; each [pane type](panes/README.md) and [connection](connections/README.md) has its own page. The [JSON Schema](../../schema/dashboard.schema.json) gives editors with YAML support completion.

Every example in the guides is a whole dashboard that passes `termetry validate`. Resource IDs are `<placeholders>`: replace them with your own.

## Where files live

`termetry <name>` opens `<name>.yaml` from the current folder, or else from your dashboards folder:

| OS | Dashboards folder |
|---|---|
| macOS, Linux | `~/.config/termetry/dashboards/` (or `$XDG_CONFIG_HOME/termetry/dashboards/`) |
| Windows | `%APPDATA%\termetry\dashboards\` |

A path to a file works too, and so does a folder: `termetry team` opens the dashboard picker on the dashboards in `team`. (If a dashboard is also called `team`, it opens instead; `termetry team/` is always the folder.) `termetry list` shows what it can find.

### Your own folders

To find dashboards you keep anywhere else, such as a team repo, list their folders in your settings file. Then they open by name from any folder, and they're in the picker and `termetry list`:

```yaml
# ~/.config/termetry/settings.yaml (Windows: %APPDATA%\termetry\settings.yaml)
dashboards:
  - ~/code/team-dashboards
  - ~/work/dashboards
```

Give a full path, or one that starts with `~/`. termetry looks in the current folder first, then in these in order, then in your dashboards folder, and opens the first match. It doesn't look in subfolders.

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

- **A widget**, the pane's `type:`, which decides how the data is drawn: `line` (a time-series chart), `table` (rows), `stat` (one big value), `bar` (horizontal bars by category), `heatmap` (a distribution over time), `pie` (shares, as a donut or pie) or `text` (Markdown notes, with no query). See [Panes](panes/README.md).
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
| `parameters` | Values you pick while the dashboard is open, used as `${name}` (see [Parameters](parameters.md)). Optional. |
| `connections` | Named connections (see [Connections](connections/README.md)). Optional. |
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
| `queries` | Several queries (see [Several queries](queries.md#several-queries)). |
| `fields` | Field settings (see [Field settings](fields.md)). |
| `options` | The widget's own settings. `line` and `table` have none yet; see [`stat`](panes/stat.md), [`bar`](panes/bar.md), [`pie`](panes/pie.md), [`heatmap`](panes/heatmap.md) and [`text`](panes/text.md) panes for theirs. Unknown options are errors. |
| `width` | The pane's share of a row: `1/4`, `1/3`, `1/2` (the default), `2/3`, `3/4` or `full`. See [Layout](layout.md). |
| `height` | A fixed height in rows, borders and padding included, at least the widget's minimum (16 for `line` and `table`, 7 for `stat`, 10 for `bar`, `pie` and `heatmap`, 3 for `text`; the error names both). Every pane keeps a blank row under its title and above its caption, so a stat pane needs `height: 11` for big digits. Leave it out and the height comes from the layout (see [Layout](layout.md)). |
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
