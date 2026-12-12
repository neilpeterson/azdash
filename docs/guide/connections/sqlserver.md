# SQL Server

Query an Azure SQL Database, a SQL Managed Instance, or a SQL Server that uses Entra ID. Sign in with `az login`, then declare a connection:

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

| Setting | Meaning |
|---|---|
| `server` | The server's host name, ending in `.database.windows.net` (or `.sql.azuresynapse.net`, `.datawarehouse.fabric.microsoft.com`): termetry sends your Azure token only there. Add `,port` if it isn't the usual one (a Managed Instance's public endpoint uses `,3342`). |
| `database` | The database's name. |

For a database's CPU, DTU or connections, use an [Azure metric](azure.md#metrics) instead.

## One-time setup

Whoever manages the database does this once:

1. Give the server an Entra admin, on its Microsoft Entra ID page in the portal.
2. As that admin, add you to the database with read-only rights:

   ```sql
   CREATE USER [you@example.com] FROM EXTERNAL PROVIDER;
   ALTER ROLE db_datareader ADD MEMBER [you@example.com];
   ```

3. Let your computer through the server's firewall. A Managed Instance usually needs you inside its virtual network, or its public endpoint.

If a step is missing, the pane says so:

| The pane says | Missing |
|---|---|
| `no database user for <you> in <database>` | Step 2 |
| `can't open database <database>: check its name, and that <you> has a user in it` | The `database` name, or step 2 |
| `can't reach <server>` | Step 3 |
| `not signed in to Azure` | Run `az login` |

## Queries

Use `kind: sql`, with one `SELECT` in `sql:`. These stand for the dashboard's time range:

| Use | For |
|---|---|
| `@_start`, `@_end` | The start and end of the range, in UTC. Filter on them, as above, to read only that range. |
| `@_grain` | The size of each time step, in seconds. Use it with `DATE_BUCKET` to make a chart. |

A query that uses `@_grain` is a chart: return a time, numbers, and text columns to split by. Any other query is a table. A table shows up to 200 rows, and a chart reads up to 10,000. Comments start with `--`.

## Read-only

termetry runs only single `SELECT` statements; for anything else the pane says `only a single SELECT runs`. That check is a safety net, so **give the account you sign in with `db_datareader` and nothing more**. See [Security and privacy](../how-it-works/security.md#sql-queries).

`termetry demo` doesn't run SQL queries.
