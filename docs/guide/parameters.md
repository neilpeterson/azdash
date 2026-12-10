# Parameters

Parameters let one dashboard serve prod and staging, or another subscription, without copying the file. Each one is a value you pick while the dashboard is open; `${name}` in any text of a query, of a connection's settings, or in a pane's `title` is replaced by it.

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

| Key | Meaning |
|---|---|
| `name` | Used as `${name}`: letters, digits and `_`. Required. |
| `type` | `choice` (a fixed list), `text` (anything you type), `subscription` or `resource-group` (listed from Azure). Required. |
| `label` | What the `p` panel calls it; default the name. |
| `choices` | A `choice` parameter's values. Its first is the default. |
| `default` | The value it opens with. Required for `text`, `subscription` and `resource-group`; a `choice`'s must be one of its choices. A `<placeholder>` default asks to be filled in, as anywhere else. |
| `subscription` | A `resource-group` parameter's subscription, whose groups it lists: an ID, or `${sub}`. Required for `resource-group`. |
| `connection` | The connection that lists a `subscription` or `resource-group` parameter's choices; default `azure`. |

- **Picking.** The header shows each parameter as a chip (`env prod`), left of the range tabs; when the header is short of room, chips are clipped first. Press `p` to open the parameter panel: `↑` `↓` pick a parameter, `enter` opens its choices, type to filter, `enter` applies, `esc` backs out. The panes that use it reload, keeping the zoom, and show cached data at once when there is some.
- **Starting values.** `termetry <name> -param env=staging -param rg=rg-web-2` opens with those values. An unknown name, a value outside a `choice`'s list or a value the rule below refuses is an error.
- **Only for this session.** What you pick is never written to the file, and each value is cached on its own, so switching back is instant.
- **Values** are 1 to 90 letters, digits, `.`, `_`, `(`, `)` or `-` (subscription IDs and Azure names), so a value can never become KQL or part of another path, whether it comes from the file, `-param` or the panel.
- **Subscriptions and resource groups** are listed through the connection with two Azure reads (the subscriptions you can see, and a subscription's resource groups). When the list can't be read, the parameter shows `!` and keeps its default, and you can still type a value. A default missing from the list is allowed.
- **Order matters.** A parameter may use earlier ones (`subscription: ${sub}`, `default: rg-web-${env}`), not later ones. An unknown `${x}` is an error when the file loads. Write `$${` for a literal `${`.
- Placeholders are checked, and titles must be unique, after the values are filled in.
