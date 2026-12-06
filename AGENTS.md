# azdash

A terminal (TUI) replacement for Azure Dashboards. Run `azdash <dashboard>` and a dashboard renders in the terminal, fed by Log Analytics KQL queries and Azure Monitor metrics.

Before starting any work, read:
- [docs/spec.md](docs/spec.md): what azdash does. It is the source of truth; the code is rebuilt from it.
- [docs/architecture.md](docs/architecture.md): packages, interfaces, testing and the rules for working in parallel.
- [TASKS.md](TASKS.md): the rebuild plan (phases 0–2). Claim a task there, stay inside the paths it owns, and mark it done when its checks pass.
- [GitHub issues](https://github.com/neilpeterson/azdash/issues): every feature, bug and next step beyond the rebuild plan. See Tracking work below.

Original design and rationale: [docs/design.md](docs/design.md). `prototype/` is throwaway ideation code, kept as a reference until the rebuild reaches parity; never import it.

## Stack (decided)

- **Go**, single static binary, installed with `go install` / `go build`.
- **Bubble Tea** (app loop), **Lip Gloss** (styling/layout). Charts are custom widgets, not a chart library.
- **Microsoft Copilot SDK v2 for Go** (`github.com/microsoft/copilot-sdk/go/v2`) for the chat agent; not the old 1.x `github.com/github/copilot-sdk/go`, which can't talk to current Copilot CLIs.
- **Official Azure SDK for Go**: `azidentity` (`DefaultAzureCredential`, reuses `az login`), `azlogs` (KQL), `azmetrics` (batch metrics), `armresourcegraph`.
- Dashboards are **YAML files**.

Go was chosen over Rust because the Go Azure SDK is mature and covers Monitor query/metrics; the tool is network-bound, so rendering speed is not a differentiator.

## Visual target

The look is the product: slick, modern and smooth. See the Chart styles and Pane types sections of [docs/spec.md](docs/spec.md) for detail.
- Smooth line charts: monotone curves (no overshoot), a gradient area fill that fades into an owned dark background, errors drawn in front, last-value tags, a hairline grid.
- Text renderers work in any truecolor terminal (braille, half-block `hd`, glow and others); `pixels` draws real anti-aliased images through the Kitty graphics protocol where the terminal supports it and is the default where supported, with `blocks` as the default elsewhere.
- Rounded boxes (`╭╮╰╯`) with titles inset into the top border; superscript number = pane hotkey; a dim caption in the bottom border.
- Two text tones: dim labels, bright right-aligned values.
- Gradient meters (per-cell color along the bar) in tables.
- Truecolor only.
- Themes are first-class: panes reference a theme (a 3-stop gradient plus 4xx/5xx colors); the theme defines colors.

## Performance rules

- Fetch all tiles concurrently; render each tile as its data arrives.
- Use a fixed grain per range that matches the Azure portal (see the line pane in docs/spec.md), so values don't change with window width.
- Disk cache with stale-while-revalidate; show cached data instantly on launch.
- Batch metrics via `metrics:getBatch` (up to 50 resources/call).
- Redraw only on data, resize, or input events.

## Tracking work

Features, bugs and next steps live as issues in [neilpeterson/azdash](https://github.com/neilpeterson/azdash/issues); use the `gh` CLI to read and write them.
- New work found along the way, or asked for in chat, becomes an issue; don't leave it only in a conversation, a TODO comment or TASKS.md.
- An issue says what and why, with enough detail for an agent to pick it up cold: the behavior wanted, the spec section it touches, and how to tell it's done.
- One issue, one branch (`issue/<number>-<short-name>`), one PR that says `Fixes #<number>`. Keep PRs small.
- Decisions made while working an issue go into docs/spec.md in the same PR; the issue is the conversation, the spec is the record.

## Conventions

- Never commit secrets, tokens, or subscription-specific IDs; example dashboards use placeholders.
- Commit or push only when the user asks.
- When behavior changes or a decision is made, update docs/spec.md in the same change, with enough detail to rebuild from.
- This file (AGENTS.md) is the single source of agent instructions. CLAUDE.md only imports it; edit here.
