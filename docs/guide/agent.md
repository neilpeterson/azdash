# With an AI agent

A dashboard is a YAML file that termetry reloads every time it's saved, so any AI agent that edits files can build one with you: Claude Code, GitHub Copilot, Codex and the like. termetry ships a skill that teaches an agent the file format, KQL that charts well, how to choose a pane, and to run `termetry check` after each edit so it sees what each pane would show instead of guessing. Install it where your agent reads skills:

```bash
termetry skills install -dir .claude/skills
```

That's Claude Code's folder for this project (`~/.claude/skills` for every project); GitHub Copilot reads `.github/skills`, and with no `-dir` it goes to `.agents/skills`, which Codex, Cursor, OpenCode and others read. Run it again after upgrading termetry. Then ask, for example: *add a pane for checkout p95 latency by region*. termetry itself only reads; the skill points the agent at read-only `az` commands, but what else it may run is up to your agent's own permissions.
