# The agent

termetry has a built-in agent that edits your dashboard for you. Press `/`, ask for a change in plain words, and it applies it:

- "add a chart for my prod APIM"
- "add a table of the last 5xx errors"
- "show only 4xx and 5xx"
- "move the front door pane to the top"
- "use the lagoon theme"

It finds the resources, metrics and log tables it needs by reading Azure, and it can't change anything in Azure. The design is in [spec.md](spec.md), components 15 (agent) and 16 (read-only guarantee).

## Setup

The agent runs on GitHub Copilot through the Copilot CLI. You need:

1. A GitHub Copilot subscription.
2. The Copilot CLI (`copilot`) on your PATH, or its path in `COPILOT_CLI_PATH`.
3. termetry's own sign-in, once:

   ```bash
   termetry login
   ```

termetry keeps its own Copilot home, separate from your `~/.copilot`, so your Copilot hooks, plugins, skills, MCP servers and settings never load into termetry. `termetry login` signs that home in; the token goes to your system's credential store.

The agent uses Copilot's default model for your account. Pick another with `-model <name>` when opening a dashboard, or in the settings file:

```yaml
# ~/.config/termetry/settings.yaml (Windows: %APPDATA%\termetry\settings.yaml)
agent:
  model: <model name>
  sendData: false
```

The settings file takes an optional `version: 1`, like a dashboard file; a newer version is refused with a message to upgrade termetry.

## Using the chat

| Key | What it does |
|---|---|
| `/` | Open the chat beside the dashboard (the dashboard narrows to fit) |
| `enter` | Send |
| `tab` | Cycle example requests |
| `ctrl+f` | Chat full screen, and back to the side panel |
| drag | Select transcript text and copy it |
| `ctrl+y` | Copy the agent's last reply |
| `↑` `↓`, wheel | Scroll the transcript |
| `esc` | Stop the agent mid-turn; then drop a selection; then close the chat |

Each change is applied at once: the changed pane's border flashes, the chat shows the diff, and the change is saved as a version. Outside the chat, `u` undoes it (press again to go further back), `U` redoes, and `h` lists every version with who made it, so you can go back to any of them. Restoring a version saves it as a new one, so nothing is lost.

## What it can do

The agent has only termetry's tools. Copilot's own shell, file and web tools are switched off, and any tool call that isn't termetry's is refused.

- **Change the dashboard file:** read it, add, update, move or remove panes, and set the range or theme. Every change is checked against the file format before it's saved; a change that doesn't validate is refused and the file is left alone. It writes the current file format (see [dashboards.md](dashboards.md)).
- **Add, change or remove [parameters](dashboards.md#parameters)** (`add_parameter`, `update_parameter`, `remove_parameter`; one still used by a query, connection or title can't be removed). It sees each parameter's current value, and its lookups read `${name}` with those values, but it never changes what you picked with `p`.
- **Read Azure to find what to put in it.** To build a pane for something you didn't name exactly, it searches your resources with Azure Resource Graph (`find_resources`), checks the metric exists and how it can be split (`list_metrics`), and for log tables lists the tables and test-runs its KQL (`list_tables`, `test_query`; for a query that bins time by `_grain`, it also checks the result fits a line chart), against a resource, an Application Insights component or a whole Log Analytics workspace. When several resources match, it asks which one. It uses only resource and workspace IDs a tool returned or you gave it; when nothing matches, it leaves a `<placeholder>` and says so.

It can't run commands, read or write other files, reach URLs, or change anything in Azure.

## Read-only against Azure

termetry, agent included, is read-only against Azure whatever your Azure role allows:

- Every request goes through a guard that allows only reads (GET, plus a short list of known read-only queries) and refuses everything else before it's sent, including reads that return secrets (keys, connection strings, app settings).
- Every request is logged with its method and URL. `termetry audit` prints where the log is:

  | OS | Audit log |
  |---|---|
  | macOS, Linux | `~/.local/state/termetry/audit.log` (or `$XDG_STATE_HOME/termetry/audit.log`) |
  | Windows | `%LOCALAPPDATA%\termetry\state\audit.log` |

- A Reader-only Azure identity is still the best backstop.

## Your data

By default the model sees your dashboard file and what discovery finds (resource, metric, table and column names), but not metric values or log rows. Set `agent.sendData: true` in the settings file to let `test_query` include up to 5 sample rows, which helps the agent write KQL against your real data.

## Bring your own agent

```bash
termetry mcp <dashboard>
```

serves the same tools (dashboard edits and read-only discovery) over MCP on stdio, so an agent running elsewhere, such as Claude Code, can edit the dashboard. A dashboard open in termetry reloads as the file changes. The server talks only over stdio to the process that started it and never opens a network port.
