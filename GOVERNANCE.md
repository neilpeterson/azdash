# Governance

termetry is maintainer-led. The maintainer is [@neilpeterson](https://github.com/neilpeterson).

## How decisions are made

- **The spec decides.** Behavior is settled in [docs/spec.md](docs/spec.md), and the code follows it. A decision isn't real until it's written there.
- **Open problems are discussed on issues** labeled `needs-design`. Anyone can propose options; the maintainer decides.
- **A decision lands as a pull request** that changes the spec, alone or together with the code. Merging it is the sign-off.
- **The maintainer merges pull requests,** applies the `needs-design` and `agent-ready` labels, and closes issues.
- **The direction** (Grafana in the terminal, read-only, no credentials, simplicity first) is in the spec's Direction section. Proposals that work against it are declined, however good they are on their own.

## Becoming a maintainer

Someone who has made several substantial, well-reviewed contributions over time and understands the direction may be invited by the maintainer to help maintain. Maintainers can merge pull requests and triage issues; new maintainers are added to this file.

## Changes to this document

Changes to governance go through a pull request like any other change, and the maintainer decides.
