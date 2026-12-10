# GitHub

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

## Signing in

A github connection signs in with the GitHub CLI: termetry asks `gh auth token` for your token when it first needs one, keeps it in memory only and never writes it anywhere. If `gh` isn't signed in, the pane says `not signed in to GitHub: run gh auth login`. termetry calls the GitHub REST API itself, so every request goes through the read-only guard and the audit log: only `GET` on the search and Actions runs endpoints is allowed.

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

## Tables and the range

Without `count`, a query is a table with one row per item, newest first. An issues or prs table shows what matches now, whatever the dashboard's range: open bugs are open bugs. A runs table shows the runs created in the range.

`columns:` picks a table's columns and their order, the way KQL's `project` does for a logs query. Without it, a table shows its kind's default columns:

| Kind | Default columns | Every column |
|---|---|---|
| `issues` | `number`, `title`, `author`, `labels`, `updatedAt` | `number`, `title`, `state`, `author`, `labels`, `assignees`, `comments`, `createdAt`, `updatedAt`, `closedAt`, `url` |
| `prs` | `number`, `title`, `author`, `labels`, `updatedAt` | `number`, `title`, `state` (`open`, `closed` or `merged`), `draft`, `author`, `labels`, `assignees`, `comments`, `createdAt`, `updatedAt`, `closedAt`, `mergedAt`, `url` |
| `runs` | `workflow`, `title`, `branch`, `conclusion`, `createdAt`, `duration` | `number`, `workflow`, `title`, `branch`, `event`, `status`, `conclusion`, `author`, `createdAt`, `startedAt`, `updatedAt`, `duration` (seconds, for finished runs), `url` |

Format columns with [field settings](../fields.md), as for any table.

## Counts

With `count`, a query is a time series for `line`, `bar`, `stat`, `pie` and `heatmap` panes: the items whose created, closed or merged time falls in the range, counted per bucket of the range's grain (the same grain as every chart). A count reads every matching item, up to 1000; past that the caption says `(truncated)`, so pick a shorter range or narrow the query. A table that reaches its `limit` says so the same way. A count with no `state` counts every state. Live refreshes fetch only the newest buckets.

## Rate limits

GitHub allows 30 searches a minute and 5000 other requests an hour. Each query is one request per 100 items, at the dashboard's usual refresh intervals. If GitHub says to slow down, the pane keeps its data and shows `refresh delayed` until the limit resets.
