# Parameters

Parameters let one dashboard serve several environments. You pick a value while it's open, and termetry puts it wherever the file says `${name}`.

```yaml
name: web app
parameters:
  - name: env
    type: choice
    label: environment
    choices: [prod, staging]
  - name: sub
    type: subscription
    default: <subscription-id>
  - name: rg
    type: resource-group
    subscription: ${sub}
    default: rg-web-${env}
panes:
  - title: ${env} requests
    type: line
    query:
      kind: metrics
      resource: /subscriptions/${sub}/resourceGroups/${rg}/providers/Microsoft.Web/sites/web-${env}
      metric: Requests
  - title: ${env} failures
    type: table
    query:
      kind: logs
      resource: /subscriptions/${sub}/resourceGroups/${rg}/providers/Microsoft.Insights/components/app-${env}
      kql: |
        AppRequests
        | where Success == false and AppRoleName == "web-${env}"
        | project TimeGenerated, Name, ResultCode, DurationMs
```

## Use them

Press `p` to pick values. The panes that use them reload.

To open with a value, use `-param`, once for each:

```bash
termetry web-app -param env=staging
```

Your picks last until you quit. The file never changes.

## Parameter keys

| Key | Meaning |
|---|---|
| `name` | Used as `${name}`. Letters, digits and `_`. Required. |
| `type` | `choice` (a list you write), `text` (anything you type), or `subscription` or `resource-group` (listed from Azure). Required. |
| `choices` | A `choice`'s values. The first is the default. |
| `default` | The value it opens with. Required, except for a `choice`. |
| `label` | The name to show. |
| `subscription` | For a `resource-group`: the subscription to list from, such as `${sub}`. Required. |
| `connection` | The connection to list from, if not `azure`. |

## Rules

- `${name}` works in queries, connection settings and pane titles.
- A parameter can use the ones above it, as `rg` uses `${sub}`, but not the ones below.
- Values can have letters, digits, `.`, `_`, `(`, `)` and `-`, up to 90 characters. This keeps a value from ever [becoming part of a query](how-it-works/security.md#parameter-values).
- Write `$${` for a literal `${`.
- If Azure's list can't be read, the parameter shows `!`. It keeps its default, and you can type a value.
