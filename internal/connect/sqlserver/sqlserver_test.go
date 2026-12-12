package sqlserver

import (
	"context"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mssql "github.com/microsoft/go-mssqldb"

	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/connect/connecttest"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/guard"
)

// ---------- a fake driver ----------

// result is what the fake database answers a query with.
type result struct {
	cols  []string
	types []string
	rows  [][]driver.Value
	err   error
}

// fakeDB records the queries it's sent and answers them with answer.
type fakeDB struct {
	answer func(sql string) result
	mu     sync.Mutex
	sent   []string
	args   [][]driver.NamedValue
	dsn    string
}

func (f *fakeDB) Connect(context.Context) (driver.Conn, error) { return &fakeConn{f}, nil }
func (f *fakeDB) Driver() driver.Driver                        { return nil }

type fakeConn struct{ db *fakeDB }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }

func (c *fakeConn) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.db.mu.Lock()
	c.db.sent = append(c.db.sent, q)
	c.db.args = append(c.db.args, args)
	c.db.mu.Unlock()
	r := c.db.answer(strings.TrimPrefix(q, prelude))
	if r.err != nil {
		return nil, r.err
	}
	return &fakeRows{r: r}, nil
}

type fakeRows struct {
	r result
	i int
}

func (r *fakeRows) Columns() []string                       { return r.r.cols }
func (r *fakeRows) ColumnTypeDatabaseTypeName(i int) string { return r.r.types[i] }
func (r *fakeRows) Close() error                            { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.i >= len(r.r.rows) {
		return io.EOF
	}
	copy(dest, r.r.rows[r.i])
	r.i++
	return nil
}

// jwt is a token whose claims name upn; termetry only reads its claims.
func jwt(upn string) string {
	b, _ := json.Marshal(map[string]any{"upn": upn})
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

var now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// open is a connection on a fake database, its token for ada.
func open(t *testing.T, db *fakeDB) *Connection {
	t.Helper()
	c := &Connector{
		Token: func(context.Context) (string, time.Time, error) {
			return jwt("ada@example.com"), now.Add(time.Hour), nil
		},
		Dial: func(dsn string, _ func(context.Context) (string, error)) (driver.Connector, error) {
			db.dsn = dsn
			return db, nil
		},
		Now: func() time.Time { return now },
	}
	conn, err := c.Open("orders-db", json.RawMessage(`{"server":"srv.database.windows.net,1433","database":"orders"}`), connect.Env{})
	if err != nil {
		t.Fatal(err)
	}
	return conn.(*Connection)
}

func sqlQuery(s string) connect.Query {
	b, _ := json.Marshal(map[string]string{"kind": "sql", "sql": s})
	return connect.Query{Connection: "orders-db", Fields: b}
}

// audit points the audit log at a temporary file and returns a reader of
// its lines.
func audit(t *testing.T) func() []string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "audit.log")
	guard.SetAuditPath(p)
	t.Cleanup(func() { guard.SetAuditPath("") })
	return func() []string {
		b, _ := os.ReadFile(p)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

var window = data.Window{Start: now.Add(-4 * time.Hour), End: now, Grain: 5 * time.Minute}

// ---------- settings and queries ----------

func TestSettings(t *testing.T) {
	c := New()
	for cfg, want := range map[string]string{
		`{"server":"srv.database.windows.net","database":"orders"}`:                "",
		`{"server":"<server>.database.windows.net","database":"<db>"}`:             "",
		`{"server":"mi.public.abc.database.windows.net,3342","database":"orders"}`: "",
		`{"server":"ws.sql.azuresynapse.net","database":"orders"}`:                 "",
		`{"server":"evil.example.com","database":"d"}`:                             `server "evil.example.com": termetry signs in to SQL Server with your Azure token, so only to *.database.windows.net`,
		`{"server":"database.windows.net.evil.example","database":"d"}`:            "termetry signs in to SQL Server with your Azure token",
		`{"database":"orders"}`:                                        "server is required",
		`{"server":"srv.database.windows.net"}`:                        "database is required",
		`{"server":"srv","database":"d","password":"x"}`:               `unknown setting "password": a sqlserver connection takes type, server and database`,
		`{"server":"https://srv.database.windows.net","database":"d"}`: `server "https://srv.database.windows.net": use the host name`,
		`{"server":"srv:1433","database":"d"}`:                         `server "srv:1433"`,
		`{"server":3,"database":"d"}`:                                  "server must be text",
	} {
		err := c.CheckConfig(json.RawMessage(cfg))
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("CheckConfig(%s) = %v, want %q", cfg, err, want)
		}
	}
	for fields, want := range map[string]string{
		`{"kind":"sql","sql":"SELECT 1"}`:           "",
		`{"kind":"sql","sql":"DELETE FROM t"}`:      "", // refused when it runs, in its pane
		`{"kind":"sql"}`:                            "sql is required",
		`{"kind":"sql","sql":"  "}`:                 "sql is required",
		`{"kind":"sql","sql":"SELECT 1","limit":5}`: `unknown key "limit"`,
		`{"kind":"logs","sql":"SELECT 1"}`:          `unknown sqlserver query kind "logs"`,
		`{"kind":"sql","sql":5}`:                    "sql must be text",
	} {
		err := c.CheckQuery(json.RawMessage(fields))
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("CheckQuery(%s) = %v, want %q", fields, err, want)
		}
	}
}

// ---------- queries ----------

func TestQueryTable(t *testing.T) {
	lines := audit(t)
	guid := mssql.UniqueIdentifier{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	gb, _ := guid.Value()
	db := &fakeDB{answer: func(string) result {
		return result{
			cols:  []string{"FinishedAt", "Id", "Amount", "Ok", "Name", "Ref", "", "Name"},
			types: []string{"DATETIME2", "BIGINT", "DECIMAL", "BIT", "NVARCHAR", "UNIQUEIDENTIFIER", "INT", "VARCHAR"},
			rows: [][]driver.Value{
				{now.Add(-time.Hour).In(time.FixedZone("x", 3600)), int64(7), []byte("12.50"), true, "nightly", gb, int64(1), "a"},
				{nil, nil, nil, nil, nil, nil, nil, nil},
			},
		}
	}}
	c := open(t, db)
	fs, err := c.Query(context.Background(), sqlQuery("SELECT *\n  FROM Jobs"), window)
	if err != nil {
		t.Fatal(err)
	}
	connecttest.Frames(t, fs, window, frame.Table)
	f := fs[0]
	var names, types []string
	for _, fl := range f.Fields {
		names, types = append(names, fl.Name), append(types, string(fl.Type))
	}
	if got := strings.Join(names, ","); got != "FinishedAt,Id,Amount,Ok,Name,Ref,column7,Name_2" {
		t.Errorf("names = %s", got)
	}
	if got := strings.Join(types, ","); got != "time,number,number,bool,string,string,number,string" {
		t.Errorf("types = %s", got)
	}
	row := []any{}
	for _, fl := range f.Fields {
		row = append(row, fl.Values[0])
	}
	if got := fmt.Sprint(row); got != fmt.Sprint([]any{now.Add(-time.Hour), 7.0, 12.5, true, "nightly", guid.String(), 1.0, "a"}) {
		t.Errorf("row = %s", got)
	}
	if f.Fields[0].Values[0].(time.Time).Location() != time.UTC {
		t.Error("times must be UTC")
	}
	for _, fl := range f.Fields {
		if fl.Values[1] != nil {
			t.Errorf("%s: NULL read as %v", fl.Name, fl.Values[1])
		}
	}
	if f.Meta.Capped != 0 || !f.Meta.Fetched.Equal(now) {
		t.Errorf("meta = %+v", f.Meta)
	}

	// The window goes as parameters, declared on the query's first line.
	if !strings.HasPrefix(db.sent[0], prelude+"SELECT *") || strings.Count(db.sent[0], "\n") != 1 {
		t.Errorf("sent %q", db.sent[0])
	}
	a := db.args[0]
	if len(a) != 3 || a[0].Value != window.Start || a[1].Value != window.End || a[2].Value != int64(300) {
		t.Errorf("args = %+v", a)
	}
	if !strings.Contains(db.dsn, "sqlserver://srv.database.windows.net:1433?") || !strings.Contains(db.dsn, "database=orders") || strings.Contains(db.dsn, "password") {
		t.Errorf("dsn = %s", db.dsn)
	}
	l := lines()
	if len(l) != 1 || !strings.HasSuffix(l[0], " allow SQL srv.database.windows.net,1433/orders SELECT * FROM Jobs") {
		t.Errorf("audit = %q", l)
	}
}

func TestQueryCapped(t *testing.T) {
	audit(t)
	rows := func(n int) func(string) result {
		return func(string) result {
			r := result{cols: []string{"n"}, types: []string{"INT"}}
			for i := range n {
				r.rows = append(r.rows, []driver.Value{int64(i)})
			}
			return r
		}
	}
	for _, c := range []struct {
		sql             string
		n, rows, capped int
	}{
		{"SELECT n FROM t", 200, 200, 0},
		{"SELECT n FROM t", 201, 200, RowCap},
		{"SELECT n, @_grain FROM t", 10001, 10000, GrainRowCap},
	} {
		conn := open(t, &fakeDB{answer: rows(c.n)})
		fs, err := conn.Query(context.Background(), sqlQuery(c.sql), window)
		if err != nil {
			t.Fatal(err)
		}
		if fs[0].Len() != c.rows || fs[0].Meta.Capped != c.capped {
			t.Errorf("%s over %d rows: %d rows, capped %d; want %d, %d", c.sql, c.n, fs[0].Len(), fs[0].Meta.Capped, c.rows, c.capped)
		}
	}
}

func TestConformance(t *testing.T) {
	audit(t)
	db := &fakeDB{answer: func(q string) result {
		r := result{cols: []string{"time", "Status", "jobs"}, types: []string{"DATETIME2", "NVARCHAR", "INT"}}
		if strings.Contains(q, "WHERE 1 = 0") {
			return r
		}
		for i := range 4 {
			ts := window.Start.Add(time.Duration(i) * window.Grain)
			r.rows = append(r.rows, []driver.Value{ts, "failed", int64(i)}, []driver.Value{ts, "timeout", int64(1)})
		}
		return r
	}}
	c := open(t, db)
	series := "SELECT DATE_BUCKET(second, @_grain, FinishedAt) AS time, Status, COUNT(*) AS jobs FROM Jobs WHERE FinishedAt >= @_start AND FinishedAt < @_end GROUP BY DATE_BUCKET(second, @_grain, FinishedAt), Status"
	connecttest.Run(t, []connecttest.Case{
		{Name: "series", Conn: c, Query: sqlQuery(series), Window: window, Kind: frame.SeriesLong},
		{Name: "empty series", Conn: c, Query: sqlQuery(series + " HAVING 1 = 0 -- WHERE 1 = 0"), Window: window, Kind: frame.SeriesLong},
		{Name: "table", Conn: c, Query: sqlQuery("SELECT TOP 5 * FROM Jobs"), Window: window, Kind: frame.Table},
	})
	fs, _ := c.Query(context.Background(), sqlQuery(series), window)
	if fs[0].Meta.Grain != window.Grain {
		t.Errorf("grain = %v", fs[0].Meta.Grain)
	}
}

func TestRefusedIsAudited(t *testing.T) {
	lines := audit(t)
	db := &fakeDB{answer: func(string) result { return result{} }}
	c := open(t, db)
	_, err := c.Query(context.Background(), sqlQuery("DELETE FROM Jobs\nWHERE 1 = 1"), window)
	if !errors.Is(err, ErrNotSelect) || err.Error() != "only a single SELECT runs: it starts with DELETE" {
		t.Fatalf("err = %v", err)
	}
	if len(db.sent) != 0 {
		t.Errorf("a refused query was sent: %q", db.sent)
	}
	l := lines()
	if len(l) != 1 || !strings.HasSuffix(l[0], " BLOCK SQL srv.database.windows.net,1433/orders DELETE FROM Jobs WHERE 1 = 1 (only a single SELECT runs: it starts with DELETE)") {
		t.Errorf("audit = %q", l)
	}
	long := "SELECT " + strings.Repeat("a, ", 100) + "b FROM t"
	if got := guard.OneLine(long, 200); len([]rune(got)) != 201 || !strings.HasSuffix(got, "…") {
		t.Errorf("OneLine cut %d runes", len([]rune(got)))
	}
}

// ---------- errors ----------

func TestErrors(t *testing.T) {
	audit(t)
	ctx := context.Background()

	signedOut := &Connector{
		Token: func(context.Context) (string, time.Time, error) {
			return "", time.Time{}, errors.New("Please run 'az login' to set up an account")
		},
		Dial: func(string, func(context.Context) (string, error)) (driver.Connector, error) {
			t.Fatal("dialed without a token")
			return nil, nil
		},
	}
	conn, _ := signedOut.Open("db", json.RawMessage(`{"server":"srv.database.windows.net","database":"orders"}`), connect.Env{})
	_, err := conn.Query(ctx, sqlQuery("SELECT 1"), window)
	if connecttest.SignInCommand(err) != "az login" || err.Error() != "not signed in to Azure: run az login" {
		t.Errorf("signed out: %v", err)
	}
	connecttest.Error(t, err)

	for _, c := range []struct {
		err         error
		msg, detail string
	}{
		{mssql.Error{Number: 18456, Message: "Login failed for user '<token-identified principal>'."},
			"no database user for ada@example.com in orders: CREATE USER [ada@example.com] FROM EXTERNAL PROVIDER", "Login failed for user '<token-identified principal>'."},
		{mssql.Error{Number: 4060, Message: "Cannot open database \"orders\" requested by the login."},
			"can't open database orders: check its name, and that ada@example.com has a user in it", "Cannot open database \"orders\" requested by the login."},
		{mssql.Error{Number: 40615, Message: "Client with IP address '203.0.113.9' is not allowed to access the server."},
			"can't reach srv.database.windows.net,1433: check the firewall or network", "Client with IP address '203.0.113.9' is not allowed to access the server."},
		{fmt.Errorf("unable to open tcp connection with host 'srv:1433': dial tcp: i/o timeout"),
			"can't reach srv.database.windows.net,1433: check the firewall or network", "unable to open tcp connection with host 'srv:1433': dial tcp: i/o timeout"},
		{mssql.Error{Number: 207, LineNo: 2, Message: "Invalid column name 'Statu'."},
			"line 2: Invalid column name 'Statu'.", ""},
	} {
		c0 := c
		conn := open(t, &fakeDB{answer: func(string) result { return result{err: c0.err} }})
		_, err := conn.Query(ctx, sqlQuery("SELECT Statu\nFROM Jobs"), window)
		if err == nil || err.Error() != c.msg || connect.ErrorDetail(err) != c.detail {
			t.Errorf("%v: got %v (detail %q), want %q (detail %q)", c.err, err, connect.ErrorDetail(err), c.msg, c.detail)
		}
		connecttest.Error(t, err)
	}
}

func TestTokenCached(t *testing.T) {
	audit(t)
	calls := 0
	c := &Connector{
		Token: func(context.Context) (string, time.Time, error) {
			calls++
			return jwt("ada@example.com"), time.Now().Add(time.Hour), nil
		},
		Dial: func(string, func(context.Context) (string, error)) (driver.Connector, error) {
			return &fakeDB{answer: func(string) result { return result{cols: []string{"n"}, types: []string{"INT"}} }}, nil
		},
	}
	conn, _ := c.Open("db", json.RawMessage(`{"server":"srv.database.windows.net","database":"orders"}`), connect.Env{})
	for range 3 {
		if _, err := conn.Query(context.Background(), sqlQuery("SELECT 1 AS n"), window); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Errorf("asked az for a token %d times, want 1", calls)
	}
	d := conn.(connect.Describer).Describe(sqlQuery("SELECT 1"))
	if d.Name != "orders" || d.Caption != "sql · srv.database.windows.net" || d.From != "SQL Server" {
		t.Errorf("describe = %+v", d)
	}
}
