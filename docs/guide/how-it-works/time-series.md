# Time series

How termetry turns a query's results into chart lines.

## KQL

termetry adds three values in front of every logs query:

| Name | Value |
|---|---|
| `_grain` | The time [one point covers](refresh.md#how-often-data-refreshes) |
| `_start`, `_end` | The start and end of the range, in UTC |

The range is already applied, so you rarely need `_start` and `_end`. They're for things like `make-series … from _start to _end step _grain`.

If you set a `let` with the same name, yours is used. To run a query in the Azure portal, add the value yourself: `let _grain = 5m;`.

It also adds a row limit to the end: `| take 200`, or `| take 10000` when the query uses `_grain`.

### Columns

| Column | Becomes |
|---|---|
| The first date and time | The time |
| A number | A line |
| Text | A split: one line per value. Several are joined, as in `eastus, 200` |
| True or false | Nothing |

With a split and more than one number, lines are named `<column> · <value>`.

### Totals and averages

For Azure logs and SQL Server queries, termetry reads how to combine values from the column's name (in SQL, name the column with `AS`: `COUNT(*) AS count_`, `SUM(Bytes) AS sum_bytes`):

| Name | Legend shows | A missing point is |
|---|---|---|
| `count_`, `sum_…` | The total | 0 |
| `avg_…`, `min_…`, `max_…`, `percentile…` | The last value | The value before it |
| Anything else | The last value | The value before it |

With any other name, such as `requests = count()`, the axis doesn't have to start at 0 either.

Rows with the same time and split are added up. If a query reaches 10,000 rows, its caption ends `(truncated)`.

### If it won't chart

| The pane says | Do this |
|---|---|
| `bin the time column by _grain` | Use `_grain`, not a fixed time such as `5m` |
| `use summarize … by bin(TimeGenerated, _grain)` | `make-series` can't be charted. Use `summarize` |
| `a logs query needs resource or workspace` | Add one to the query, or a `workspace` to its connection |
| `<n> rows; summarize to one row` | A stat needs one row, or a query that uses `_grain` |
| `it needs a text column and a number column` | Return both, for a bar or pie |
| `it needs a time, a bucket and a count` | Return all three, for a heatmap |

## Names and colors

- A line is named after its metric or column, or the query's `label`. With a split, it's `<label> · <value>`.
- If two lines share a name, the resource's name is added, then `#2`.
- A split into more than five values keeps the five largest and adds up the rest as `other`.
- HTTP status classes (`2xx`, `4xx`) get status colors: green, cyan, amber and red, with `!` beside 5xx. That holds when it's the chart's only split.
- Everything else takes its color from one palette, the same in every theme. A line keeps its color while the dashboard is open.
- If one query's data starts later or ends sooner, the gap is filled; nothing is cut.
- With mixed units, the axis uses the first line's.

`label` and `incremental` are for termetry alone. They're never sent to the source, and don't affect what's cached.
