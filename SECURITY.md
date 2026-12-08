# Security policy

## Reporting a vulnerability

Please report security problems privately, not in a public issue or pull request: use this repository's **Security** tab, then **Report a vulnerability**. Only the maintainer can read the report.

Include what you found, how to reproduce it, and what an attacker could do with it. You'll get a reply within a week. Once a fix is released, the advisory is published, with credit to you unless you'd rather not be named.

## What's in scope

azdash makes two promises, and anything that breaks either is a security issue:

- **Read-only.** azdash, its agent included, never changes the systems it reads, whatever the signed-in user's role allows. A way to make it write, delete or run an action against Azure (or any other source) is in scope. So is a way to make the agent run a tool other than azdash's own.
- **No credentials.** azdash never asks for, stores, caches or logs a password, key, token or connection string; sign-in belongs to other tools (`az login` and the like). A way to make azdash leak or persist one, in the dashboard file, settings, the cache, the history or the audit log, is in scope.

Also in scope: a dashboard file or query result that makes azdash run code or read files it shouldn't, and the agent's MCP server (`azdash mcp`) being reachable by anything but the process that started it.

Out of scope: problems in Azure, the Azure CLI, GitHub Copilot or other tools azdash relies on (report those to their owners), and what a signed-in user can already see with their own access.

## Supported versions

Fixes go into the latest release only.
