# Refresh and caching

## How often data refreshes

Each time range has a fixed step, so values match the Azure portal and don't change with the window's width.

| Range | One point covers | Refreshes every |
|---|---|---|
| `15m`, `1h` | 1 minute | 1 minute |
| `4h` | 5 minutes | 1 minute |
| `1d` | 15 minutes | 2 minutes |
| `7d` | 1 hour | 5 minutes |
| `30d` | 6 hours | 15 minutes |

- A slow query waits at least three times as long as it took before it runs again.
- A stat pane's previous period refreshes every 15 minutes.
- A zoom uses a finer step, and doesn't refresh.
- `r` fetches everything again, in full.

## Only new data is fetched

A refresh fetches the last few points and joins them to what's on screen, so a `7d` chart doesn't read seven days of logs every time. This covers metrics, GitHub counts, and logs queries that bin by `_grain`.

The whole range is fetched when you open a dashboard, change the range, zoom or press `r`, and every 15 minutes. Tables and other logs queries are always fetched whole. So is KQL where one point depends on others: `top`, `take`, `limit`, `make-series`, `serialize`, `prev()`, `next()`, `row_cumsum`, `join` and `union`.

If termetry gets that wrong for a query, turn it off with `incremental: false`:

```yaml
name: full refresh
panes:
  - title: running total
    type: line
    query:
      kind: logs
      resource: /subscriptions/<subscription-id>/resourceGroups/<resource-group>/providers/Microsoft.Insights/components/<app-insights>
      kql: AppRequests | summarize count() by bin(TimeGenerated, _grain)
      incremental: false
```

## Slow queries

A pane with nothing to show waits up to 45 seconds. Once it has data, a refresh can take up to 3 minutes, and the old data stays on screen meanwhile. A pane whose last full fetch took over 10 seconds says so in its caption, such as `slow (43s)`.

## Cached data

Results are saved on your disk, so the next launch shows them at once while new data loads.

| | |
|---|---|
| What's saved | Query results: column names and values. Never a password, key or token |
| How | Plain JSON that only your user can read. Not encrypted |
| For how long | Until unused for 30 days. Over 200 MB, the least recently used go first |
| macOS | `~/Library/Caches/termetry` |
| Linux | `~/.cache/termetry` |
| Windows | `%LOCALAPPDATA%\termetry\cache` |

`$XDG_CACHE_HOME/termetry` is used instead when that's set. `termetry cache` shows the folder and its size, and `termetry cache clear` empties it.

It isn't encrypted because the key would sit on the same machine. Your disk's encryption (FileVault, BitLocker, LUKS) protects it.

Results are kept per connection, its settings and parameter values, so dashboards never show each other's data.

### Turn it off

Set `cache: false` on a [connection](../connections/README.md#cached-data). Its results then stay in memory until you quit, and what it had on disk is deleted.

- For the default Azure connection, declare one named `azure`, with `type: azure` and `cache: false`.
- If your settings file and a dashboard both declare the connection, repeat `cache: false` in the dashboard.
- Results saved under other parameter values aren't found. They expire after 30 days, or run `termetry cache clear`.
