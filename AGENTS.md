# azdash

A terminal (TUI) replacement for Azure Dashboards. Run `azdash <dashboard>` and a dashboard renders in the terminal, fed by Log Analytics KQL queries and Azure Monitor metrics.

Before starting any work, read:
- [docs/spec.md](docs/spec.md): what azdash does. It is the source of truth; the code is rebuilt from it.
- [docs/architecture.md](docs/architecture.md): packages, interfaces, testing and the rules for working in parallel.
- [TASKS.md](TASKS.md): the work list. Claim a task there, stay inside the paths it owns, and mark it done when its checks pass.

Original design and rationale: [docs/design.md](docs/design.md). `prototype/` is throwaway ideation code, kept as a reference until the rebuild reaches parity; never import it.

## Stack (decided)

- **Go**, single static binary, installed with `go install` / `go build`.
- **Bubble Tea** (app loop), **Lip Gloss** (styling/layout). Charts are custom widgets, not a chart library.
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

## Conventions

- Never commit secrets, tokens, or subscription-specific IDs; example dashboards use placeholders.
- Commit or push only when the user asks.
- When behavior changes or a decision is made, update docs/spec.md in the same change, with enough detail to rebuild from.
- This file (AGENTS.md) is the single source of agent instructions. CLAUDE.md only imports it; edit here.
