# Getting started

## Install

| On | Command |
|---|---|
| macOS or Linux (Homebrew) | `brew install neilpeterson/tap/termetry` |
| Windows (Scoop) | `scoop bucket add neilpeterson https://github.com/neilpeterson/scoop-bucket` then `scoop install termetry` |
| Anywhere with Go | `go install github.com/neilpeterson/termetry/cmd/termetry@latest` |

Or download an archive for your platform from [Releases](https://github.com/neilpeterson/termetry/releases); [SECURITY.md](../../SECURITY.md#verifying-a-release) says how to check its signature. `termetry version` prints what you have.

You need a truecolor terminal at least 60×18 cells. Charts draw as real images in Ghostty, Kitty and WezTerm, and as text blocks everywhere else (see [How charts draw](commands.md#how-charts-draw)).

## See the demo

```bash
termetry demo
```

The demo is an API platform dashboard (edge, gateway, availability tests, capacity and a request log) on built-in data that refreshes every 5 seconds. It needs no sign-in, makes no Azure calls and saves nothing.

Hover a chart for exact values, drag across one to zoom every pane, select a pane with `]` and press `enter` for full screen, and press `?` for every [key](keys.md). `q` quits.

## Your first dashboard

Sign in to Azure with `az login`, then start a dashboard from a sample:

```bash
termetry new mydash
```

That writes the `edge` sample (Front Door and API Management) to `mydash.yaml`. `-from` starts from another one that fits your architecture, such as `termetry new -from aks mydash`:

| Sample | What it shows |
|---|---|
| `edge` (default) | Front Door requests, API Management requests by status class, and an API Management log table |
| `webapp-sql` | App Service requests, response time and CPU; Azure SQL DTU and deadlocks; a failed-requests table |
| `aks` | AKS node CPU and memory, pod count, log volume by namespace and a container log table |
| `functions-servicebus` | Function executions and errors, Service Bus active and dead-lettered messages, and an exceptions table |
| `demo` | An API platform: edge, gateway, availability tests, capacity and a request log (the demo dashboard) |

`termetry demo <sample>` opens any of them on built-in data first.

Fill in the file's `<placeholders>` with your resource IDs, then open it:

```bash
termetry mydash
```

Keep it open and edit the file in any editor (`termetry edit mydash`): the dashboard reloads each time you save. [Dashboard files](dashboards.md) covers the format, or have [an AI agent](agent.md) write it with you.

Dashboard files hold real resource IDs, so think before committing one to a public repo.

## Read-only

termetry only reads, whatever your role allows. Every HTTP request passes a read-only guard, an allowlist per source, and anything else is refused before it's sent: writes, and reads that return secrets (such as listing keys). SQL doesn't travel over HTTP, so termetry instead refuses any query that isn't a single `SELECT`; there the real guarantee is the database's permissions (see [SQL Server](connections/sqlserver.md#read-only)). Every request, allowed or refused, goes to a local audit log (`termetry audit` says where). The only things termetry writes are its own files: dashboards, their history and its cache (query results, which [a connection can keep off disk](connections/README.md#cached-data)).
