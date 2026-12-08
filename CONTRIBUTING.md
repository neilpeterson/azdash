# Contributing to termetry

Thanks for your interest. termetry is maintainer-led and small on purpose: simplicity is a core value, so the best contributions are focused and fit the direction in [docs/spec.md](docs/spec.md) (Direction).

## Before you start

- **Every change starts from an issue.** Bugs and ideas are welcome as issues. A pull request needs an issue that is labeled `agent-ready` and has no assignee; comment on it to say you're taking it.
- **[docs/spec.md](docs/spec.md) is the source of truth.** It says what termetry does, and the code is rebuilt from it. If the spec looks wrong or is missing something, say so on the issue instead of changing the behavior in your PR.
- **[docs/architecture.md](docs/architecture.md)** says where each piece lives. Adding a widget is a package under `internal/widgets` plus one line in `internal/catalog`; adding a connector is a package under `internal/connect` plus one line in the same place.
- **Read-only, no credentials.** termetry never writes to the systems it reads and never handles passwords, keys or tokens; sign-in belongs to other tools (`az login`, `gh auth login`). Changes that weaken either won't be accepted.

## Labels

| Label | Meaning |
|---|---|
| `agent-ready` | Decided and ready to build: the issue has "done when" checks. |
| `needs-design` | The right behavior isn't decided yet. Discussion is welcome; pull requests aren't. |
| `needs-info` | Something is missing before anyone can act; the issue says what. |
| `good first issue` | Small and self-contained: a good way in. |

## Build and test

You need Go (the version in `go.mod`).

```bash
go build ./cmd/termetry
go test ./...
```

`termetry demo` runs every widget on built-in data, with no Azure account or sign-in:

```bash
go run ./cmd/termetry demo
```

Before you push, all three must pass (CI runs them on Linux, macOS and Windows):

```bash
gofmt -l cmd internal examples
go vet ./...
go test ./...
```

Some tests compare against saved output. When you change something on screen on purpose, regenerate it and check the diff:

```bash
go test ./cmd/termetry -run TestDemoGolden -update
```

## Pull requests

- One issue per branch and PR. Name the branch `issue-<n>-<slug>`.
- The PR body starts with `Closes #<n>` and copies the issue's "done when" checks, ticked.
- If you change something a user sees (a key, command, flag, file key or agent behavior), update the user guide in the same PR: [README.md](README.md), [docs/dashboards.md](docs/dashboards.md), [docs/agent.md](docs/agent.md) or [docs/keys.md](docs/keys.md). Tests check that every documented example is valid and every key, command and flag is listed.
- A change that breaks existing dashboard files (a key renamed or removed, or a key's meaning changed) raises `config.Version` and adds a migration from the previous version in `internal/config/version.go`, with a fixture pair in `internal/config/testdata/migrations/`. Adding a key doesn't. Tests fail if the version, the migrations and the schema disagree.
- Never commit secrets or real subscription, tenant or resource IDs. Example dashboards use `<placeholders>`; your own dashboards (`*.yaml` at the repo root) are gitignored.

## Reporting security issues

Don't open a public issue. See [SECURITY.md](SECURITY.md).

## Conduct

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md). How decisions are made is in [GOVERNANCE.md](GOVERNANCE.md).
