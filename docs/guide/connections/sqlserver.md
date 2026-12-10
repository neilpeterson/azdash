# SQL Server

A `sqlserver` connection queries the data in an Azure SQL Database, a SQL Managed Instance, or a SQL Server you sign in to with Entra ID: a table of recent orders, failed jobs per hour, a queue's depth. Declare one under `connections:` and name it in each query's `connection:`. There is no default sqlserver connection. (For a database's CPU, DTU or connection metrics, use an azure `metrics` query instead.)

```yaml
name: orders
connections:
  orders-db:
    type: sqlserver
    server: <server>.database.windows.net
    database: <database>
panes:
  - title: failed jobs
    type: line
    query:
      connection: orders-db
      kind: sql
      sql: |
        SELECT DATE_BUCKET(second, @_grain, FinishedAt) AS time, Status, COUNT(*) AS jobs
        FROM Jobs
        WHERE FinishedAt >= @_start AND FinishedAt < @_end AND Status <> 'ok'
        GROUP BY DATE_BUCKET(second, @_grain, FinishedAt), Status
  - title: recent orders
    type: table
    query:
      connection: orders-db
      kind: sql
      sql: |
        SELECT TOP 50 OrderId, Customer, Total, CreatedAt
        FROM Orders
        WHERE CreatedAt >= @_start AND CreatedAt < @_end
        ORDER BY CreatedAt DESC
```

The connection's settings:

| Key | Meaning |
|---|---|
| `server` | The server's host name: `<server>.database.windows.net`, or a Managed Instance's host. Add `,port` for another port (a Managed Instance's public endpoint is `,3342`). |
| `database` | The database's name. |

## Signing in

A sqlserver connection signs in with the Azure CLI: termetry asks `az` for an Entra token for Azure SQL, keeps it in memory only and never writes it anywhere. It never takes a user name, password or connection string. If `az` isn't signed in, the pane says `not signed in to Azure: run az login`.

## One-time setup

Whoever manages the database does this once, outside termetry:
- The server has an Entra admin (in the portal: the server's Microsoft Entra ID page).
- You have a user in the database, with read-only rights. As the Entra admin, in the database:

  ```sql
  CREATE USER [you@example.com] FROM EXTERNAL PROVIDER;
  ALTER ROLE db_datareader ADD MEMBER [you@example.com];
  ```
- The server's firewall or network lets your machine in. A Managed Instance is usually reached from inside its virtual network, or through its public endpoint.

When a piece is missing, the pane names it and termetry leaves the fix to you: `no database user for <you> in <database>: CREATE USER [<you>] FROM EXTERNAL PROVIDER`, or `can't reach <server>: check the firewall or network`.

## Queries

`kind: sql`, and `sql:` holds one `SELECT` (or `WITH … SELECT`). The dashboard's range is passed as parameters you use in the query yourself: `@_start` and `@_end` (UTC `datetime2`, the end excluded) and `@_grain` (the grain in whole seconds, as for KQL's `_grain`). Filter on `@_start` and `@_end` to read only the range. A query that uses `@_grain` is a time series: return a time column (bin it with `DATE_BUCKET(second, @_grain, <column>)`), the values as numbers, and text columns to split by, and it charts in `line`, `bar`, `stat`, `pie` and `heatmap` panes like a KQL series. Any other query is a table. Times are read as UTC. Comment out lines with `--`.

At most 200 rows come back for a table and 10000 for a series; the caption says when a query hit the cap.

## Read-only

SQL doesn't travel over HTTP, so termetry's request guard never sees it. Instead termetry refuses, before sending anything, every query that isn't a single `SELECT`: a second statement, `INSERT`, `UPDATE`, `DELETE`, `MERGE`, `TRUNCATE`, `CREATE`, `ALTER`, `DROP`, `EXEC`, `SELECT … INTO`, `GRANT`, the functions that reach another server (`OPENQUERY`, `OPENROWSET`, `OPENDATASOURCE`), and the words that start another statement (`DECLARE`, `SET`, `USE`, `WAITFOR`, …). Words inside strings, `[quoted]` names and comments don't count; a column named like one of these is written `[Update]`. The pane says `only a single SELECT runs: <what it found>`. Every query, sent or refused, is a line in the audit log (`termetry audit` prints its path).

This check reads the query's text, so it's a safety net, not a guarantee. **For SQL the guarantee is the database's permissions: give the identity you sign in with `db_datareader` and nothing more.**

`termetry demo` doesn't run SQL queries.
