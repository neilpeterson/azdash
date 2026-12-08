---
name: decide
description: Record a design decision for a needs-design termetry issue and make the issue agent-ready. Use when the maintainer has settled how a needs-design issue should behave and asks to write it down, hand it off, or decide it.
---

# Close out a design decision

Follow step 3 of "needs-design, end to end" in docs/workflow.md. You need the issue number and the decision; if either is unclear from the conversation, ask.

1. **Restate the decision** in a few lines: the behavior chosen and the options rejected, with one line on why. Get the maintainer's yes before writing anything.
2. **Rewrite the issue.** Use `gh issue edit <n> --body-file -` to set the body to: Problem (kept), Behavior (the spec section it will live in), Done when (checks a reviewer can tick against the spec), Notes (packages it touches). Then use `gh issue comment` for one paragraph on what was decided and why.
3. **Relabel and leave it unassigned:** `gh issue edit <n> --remove-label needs-design --add-label agent-ready --remove-assignee @me` (drop `--remove-assignee` if nobody is assigned). Invoking this skill is the maintainer's say-so for the relabel. Leaving it unassigned is what makes it available for an agent to pick up.
4. **Spec PR.** From an up-to-date `main`, create branch `spec-<n>-<slug>`. Edit only docs/spec.md: write the decided behavior into the right component section, labeled **Decided:**, with enough detail to rebuild from (keys, defaults, edge cases, what it looks like). Commit, push, and open a PR titled `Spec: <decision>` whose body starts with `Refs #<n>` (not `Closes`: the issue stays open for the build). Then add "Blocked by #<spec PR>" to the issue's Notes so no one builds before the spec lands. The maintainer's merge is the sign-off; don't merge it.
5. **Report** the spec PR URL and the issue URL.
