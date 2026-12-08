---
name: triage
description: Turn a batch of rough notes from testing termetry into GitHub issues. Use when the maintainer asks to triage notes, file what they found, or create issues from a list.
---

# Triage a batch of notes

Follow the Capture and triage section of docs/workflow.md. The notes are everything the maintainer dumped into this conversation since the last triage (or the list they point to).

1. **Gather context.** Read the notes. Run `gh issue list --state open --limit 200 --json number,title,labels` to find duplicates. Read the spec sections each note touches (docs/spec.md).
2. **Sort each note.** Merge duplicates with each other and with open issues (a duplicate of an open issue becomes a comment on it, not a new issue). Then pick one of these:
   - `agent-ready`: expected vs actual behavior is clear and the spec says what's right (or the bug plainly contradicts it). Needs "done when" checks a reviewer can tick.
   - `needs-design`: the right behavior isn't decided ("what should this do?"). State the problem and known constraints, not an answer, and leave "done when" out.
   - `needs-info`: it can't be reproduced or acted on yet. Say exactly what's missing.
   Also add `bug` or `enhancement`.
3. **Show the draft and stop.** For each item show the title, labels, spec section, "done when" checks (agent-ready only), "Blocked by #n" if any, and which package it likely touches. Flag pairs that touch the same files. Create nothing until the maintainer approves; take their edits and drops in one pass.
4. **Create.** For each approved item, run `gh issue create --title ... --label ... --body-file -` with a body in the shape of .github/ISSUE_TEMPLATE (bug: What happens / What should happen / Done when / Notes; feature: Problem / Behavior / Done when / Notes). Leave new issues unassigned: assignment means someone has started. Post duplicate comments with `gh issue comment`.
5. **Report.** List the new issue URLs grouped by label, and point out any that need a screenshot dragged in on GitHub (`gh` can't attach images).

Never put subscription IDs, resource IDs, tenant names or secrets in an issue: the repo is public. Use placeholders.
