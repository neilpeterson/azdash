# Getting started

## Install

| On | Command |
|---|---|
| macOS or Linux (Homebrew) | `brew install neilpeterson/tap/termetry` |
| Windows (Scoop) | `scoop bucket add neilpeterson https://github.com/neilpeterson/scoop-bucket` then `scoop install termetry` |
| Anywhere with Go | `go install github.com/neilpeterson/termetry/cmd/termetry@latest` |

You can also download it from [Releases](https://github.com/neilpeterson/termetry/releases) ([how to verify a download](../../SECURITY.md#verifying-a-release)). Run `termetry version` to see what you have.

You need a truecolor terminal, at least 60×18. Charts look sharpest in Ghostty, Kitty or WezTerm ([why](how-it-works/drawing.md#images-or-text)).

## See the demo

```bash
termetry demo
```

The demo runs on built-in data, so there's nothing to sign in to and nothing is saved. Try these:

| Do this | To |
|---|---|
| hover over a chart | read exact values |
| drag across a chart | zoom every pane |
| `]` then `enter` | open a pane full screen |
| `?` | see every [key](keys.md) |
| `q` | quit |

## Your first dashboard

1. Sign in to Azure with `az login`.
2. Create a dashboard from a sample:

   ```bash
   termetry new mydash
   ```

3. Open `mydash.yaml` and replace each `<placeholder>` with your own resource IDs.
4. Open the dashboard:

   ```bash
   termetry mydash
   ```

Keep it open while you edit the file: it reloads each time you save. Next, read [Dashboard files](dashboards.md), or have [an AI agent](agent.md) write it with you.

Dashboard files hold real resource IDs, so think before you commit one to a public repo.

## Samples

`termetry new -from aks mydash` starts from a different sample. `termetry demo aks` shows it first, on built-in data.

| Sample | What it shows |
|---|---|
| `edge` (default) | Front Door and API Management requests, and a request log |
| `webapp-sql` | App Service requests, response time and CPU; Azure SQL DTU and deadlocks; failed requests |
| `aks` | AKS node CPU and memory, pod count, log volume and container logs |
| `functions-servicebus` | Function runs and errors, Service Bus messages, and exceptions |
| `demo` | The demo: edge, gateway, availability tests, capacity and a request log |

## Read-only

termetry never changes what it reads, whatever your role allows. It writes only its own files: dashboards, their history and cached results. [Security and privacy](how-it-works/security.md) explains how that's enforced.
