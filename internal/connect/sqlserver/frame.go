package sqlserver

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	mssql "github.com/microsoft/go-mssqldb"

	"github.com/neilpeterson/termetry/internal/frame"
)

// fieldType is the frame type of a SQL Server column type.
func fieldType(db string) frame.FieldType {
	switch strings.ToUpper(db) {
	case "DATETIME2", "DATETIME", "SMALLDATETIME", "DATE", "DATETIMEOFFSET":
		return frame.Time
	case "INT", "BIGINT", "SMALLINT", "TINYINT", "FLOAT", "REAL", "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY":
		return frame.Number
	case "BIT":
		return frame.Bool
	}
	return frame.String
}

// readFrame reads rows into a table frame, at most limit of them; when
// there are more, Meta.Capped is limit. Columns without a name are
// column1, column2…; a repeated name gets _2, _3….
func readFrame(rows *sql.Rows, limit int, now time.Time) (frame.Frame, error) {
	f := frame.Frame{Meta: frame.Meta{Type: frame.Table, Fetched: now}}
	cts, err := rows.ColumnTypes()
	if err != nil {
		return f, err
	}
	seen := map[string]int{}
	dbs := make([]string, len(cts))
	for i, ct := range cts {
		name := ct.Name()
		if name == "" {
			name = "column" + strconv.Itoa(i+1)
		}
		if seen[name]++; seen[name] > 1 {
			name += "_" + strconv.Itoa(seen[name])
		}
		dbs[i] = strings.ToUpper(ct.DatabaseTypeName())
		f.Fields = append(f.Fields, frame.Field{Name: name, Type: fieldType(dbs[i]), Values: []any{}})
	}
	raw := make([]any, len(cts))
	ptrs := make([]any, len(cts))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	for n := 0; rows.Next(); n++ {
		if n == limit {
			f.Meta.Capped = limit
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return f, err
		}
		for i := range raw {
			f.Fields[i].Values = append(f.Fields[i].Values, cell(dbs[i], f.Fields[i].Type, raw[i]))
		}
	}
	return f, rows.Err()
}

// cell converts one scanned value to its field's type: times in UTC,
// decimals and money (which the driver returns as text) as numbers, a
// uniqueidentifier as its usual text, a time of day as hh:mm:ss.
func cell(db string, t frame.FieldType, v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		if db == "UNIQUEIDENTIFIER" && len(x) == 16 {
			var u mssql.UniqueIdentifier
			if u.Scan(x) == nil {
				return u.String()
			}
		}
		if t == frame.String {
			return capCell(string(x))
		}
		return frame.Value(t, string(x))
	case time.Time:
		if db == "TIME" {
			return x.Format("15:04:05.999999999")
		}
		if t == frame.Time {
			return x.UTC()
		}
		return frame.Value(t, x.UTC().Format(time.RFC3339Nano))
	}
	if t == frame.String {
		return capCell(fmt.Sprint(v))
	}
	return frame.Value(t, v)
}

// MaxCell is the most characters a text cell keeps; past it the cell is cut
// and ends with …, so one huge value can't exhaust memory (#262).
const MaxCell = 4096

func capCell(s string) string {
	if len(s) <= MaxCell {
		return s
	}
	n := 0
	for i := range s {
		if n == MaxCell {
			return s[:i] + "…"
		}
		n++
	}
	return s
}
