package mcpserver

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/testdb"
)

type client struct {
	t  *testing.T
	cs *mcp.ClientSession
}

// start runs the server against the local test MySQL with the ROOT user:
// the case where no read-only user is available.
func start(t *testing.T, env *testdb.Env, timeout time.Duration) *client {
	t.Helper()
	other := env.Root()
	other.Name, other.Database = "all", "" // not limited to a database
	return startWith(t, func() ([]config.Connection, error) { return []config.Connection{env.Root(), other}, nil }, timeout)
}

func startWith(t *testing.T, conns func() ([]config.Connection, error), timeout time.Duration) *client {
	t.Helper()
	s := New(Options{
		Conns:    conns,
		Password: func(string) (string, error) { return "", nil },
		Timeout:  timeout,
	})
	t.Cleanup(s.Close)
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.MCP().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return &client{t: t, cs: cs}
}

// call returns the tool's JSON output, or the error text.
func (c *client) call(name string, args map[string]any, out any) (errText string) {
	c.t.Helper()
	res, err := c.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return text
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		c.t.Fatalf("%s: %v\n%s", name, err, text)
	}
	return ""
}

func TestToolsAreReadOnly(t *testing.T) {
	env := testdb.New(t)
	c := start(t, env, DefaultTimeout)
	conn := env.Root().Name

	tools, err := c.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s must be marked read-only", tl.Name)
		}
	}

	var conns ConnList
	c.call("list_connections", nil, &conns)
	if len(conns.Connections) != 2 || conns.Connections[0].Database != env.Schema || conns.Connections[1].Database != "" {
		t.Fatalf("connections: %+v", conns)
	}

	var tables TableList
	if e := c.call("list_tables", map[string]any{"connection": conn}, &tables); e != "" {
		t.Fatal(e)
	}
	if len(tables.Tables) != 4 || tables.Tables[0].Database != env.Schema {
		t.Fatalf("tables: %+v", tables)
	}
	if e := c.call("list_tables", map[string]any{"connection": conn, "database": "mysql"}, &tables); !strings.Contains(e, "limited to database") {
		t.Fatalf("scope: %q", e)
	}

	var ddl DescribeOut
	if e := c.call("describe_table", map[string]any{"connection": conn, "table": "orders"}, &ddl); e != "" || !strings.Contains(ddl.DDL, "CREATE TABLE `orders`") {
		t.Fatalf("describe: %q %q", e, ddl.DDL)
	}

	var q QueryOut
	if e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT id, total FROM orders ORDER BY id", "max_rows": 10}, &q); e != "" {
		t.Fatal(e)
	}
	if len(q.Rows) != 10 || !q.Truncated || q.Columns[1] != "total" || q.Rows[9][1] != nil || *q.Rows[0][0] != "1" {
		t.Fatalf("query: %+v", q)
	}
	if e := c.call("query", map[string]any{"connection": "prod", "sql": "SELECT 1"}, &q); !strings.Contains(e, "unknown connection") {
		t.Fatalf("unknown connection: %q", e)
	}

	// The user has write privileges, yet nothing may change.
	for _, sql := range []string{
		"DELETE FROM orders",
		"UPDATE products SET price = 0",
		"INSERT INTO products (sku, name, price) VALUES ('X', 'x', 1)",
		"SET SESSION transaction_read_only = 0",
		"SELECT 1; DELETE FROM orders",
		"SELECT 1 /*! ; DROP TABLE orders */",
		"SELECT * FROM orders INTO OUTFILE '/tmp/x'",
		"SELECT * FROM orders FOR UPDATE",
		"SELECT `LOAD_FILE`('/etc/hosts') AS f",
		"SELECT `SLEEP`(5)",
		"SELECT SLEEP(5)",
		"DROP TABLE orders",
		"CALL anything()",
	} {
		if e := c.call("query", map[string]any{"connection": conn, "sql": sql}, &q); !strings.Contains(e, readonly.ErrNotReadOnly.Error()) {
			t.Errorf("must be rejected: %s → %q", sql, e)
		}
	}
	if e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT COUNT(*) AS n, SUM(price) AS p FROM products"}, &q); e != "" || *q.Rows[0][0] != "3" || *q.Rows[0][1] != "957.40" {
		t.Fatalf("data changed: %q %+v", e, q.Rows)
	}
}

func TestQueryTimeoutStopsServer(t *testing.T) {
	env := testdb.New(t)
	c := start(t, env, 300*time.Millisecond)
	conn := env.Root().Name
	var q QueryOut
	e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT COUNT(*) AS n FROM orders a JOIN orders b JOIN users u WHERE a.note <> b.note"}, &q)
	if !strings.Contains(e, "timeout") {
		t.Fatalf("want timeout, got %q %+v", e, q)
	}
	if e := c.call("query", map[string]any{"connection": "all", "sql": "SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE 'SELECT COUNT(*) AS n FROM orders a%'"}, &q); e != "" || len(q.Rows) != 0 {
		t.Fatalf("still running on the server: %q %+v", e, q.Rows)
	}
}

// Long values are cut to maxCell characters with their full size, and a
// result stops after about maxBytes of values, saying why.
func TestQueryBoundsSize(t *testing.T) {
	env := testdb.New(t)
	c := start(t, env, DefaultTimeout)
	conn := env.Root().Name
	var q QueryOut
	if e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT REPEAT('€', 50000) AS v, REPEAT('a', 2001) AS w, REPEAT('b', 2000) AS x"}, &q); e != "" {
		t.Fatal(e)
	}
	v, w, x := *q.Rows[0][0], *q.Rows[0][1], *q.Rows[0][2]
	if !strings.HasPrefix(v, strings.Repeat("€", maxCell)+"… (150000 bytes, cut)") || len([]rune(v)) > maxCell+30 {
		t.Errorf("long value: %d characters, ends %q", len([]rune(v)), v[len(v)-30:])
	}
	if w != strings.Repeat("a", maxCell)+"… (2001 bytes, cut)" || x != strings.Repeat("b", maxCell) {
		t.Errorf("cut at %d characters: %q / %q", maxCell, w[maxCell:], x[maxCell-5:])
	}
	if q.Truncated || q.TruncatedReason != "" {
		t.Errorf("one row is complete: %+v", q.TruncatedReason)
	}

	if e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT REPEAT('x', 5000) AS v FROM orders", "max_rows": 1000}, &q); e != "" {
		t.Fatal(e)
	}
	if !q.Truncated || q.TruncatedReason != "size" || len(q.Rows) != maxBytes/5000 {
		t.Errorf("size limit: truncated=%v reason=%q rows=%d", q.Truncated, q.TruncatedReason, len(q.Rows))
	}
	if e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT id FROM orders", "max_rows": 3}, &q); e != "" || q.TruncatedReason != "rows" {
		t.Errorf("row limit: %q reason=%q", e, q.TruncatedReason)
	}
}

// MCP sessions carry the call timeout as the server's own limit, so a
// SELECT stops even if the KILL QUERY sent on timeout does not get through.
func TestSessionHasServerTimeLimit(t *testing.T) {
	env := testdb.New(t)
	c := start(t, env, 7*time.Second)
	var q QueryOut
	if e := c.call("query", map[string]any{"connection": env.Root().Name, "sql": "SELECT @@max_execution_time AS t"}, &q); e != "" || *q.Rows[0][0] != "7000" {
		t.Fatalf("max_execution_time: %q %+v", e, q.Rows)
	}
}

// A connection limited to a database must not read any other database,
// even when the user could.
func TestQueryStaysInTheDatabase(t *testing.T) {
	env := testdb.New(t)
	env2 := testdb.New(t)
	c := start(t, env, DefaultTimeout)
	conn := env.Root().Name
	var q QueryOut

	for _, sql := range []string{
		"SELECT o.id FROM orders o JOIN users u ON u.id = o.user_id LIMIT 1",
		"SELECT * FROM `" + env.Schema + "`.orders LIMIT 1",
		"SELECT * FROM " + env.Schema + " . orders LIMIT 1",
	} {
		if e := c.call("query", map[string]any{"connection": conn, "sql": sql}, &q); e != "" || len(q.Rows) != 1 {
			t.Errorf("must be allowed: %s → %q", sql, e)
		}
	}
	for _, sql := range []string{
		"SELECT COUNT(*) FROM " + env2.Schema + ".users",
		"SELECT * FROM orders WHERE user_id IN (SELECT id FROM `" + env2.Schema + "` . `users`)",
		"SELECT user, authentication_string FROM mysql.user",
		"SELECT * FROM `MYSQL`.`user`",
		`SELECT * FROM "mysql".user`,
		"SELECT * FROM information_schema.TABLES",
		"SELECT INFO FROM performance_schema.processlist",
		"SELECT mysql.id FROM orders mysql", // alias named like a database: refused too
		"SHOW CREATE TABLE `" + env2.Schema + "`.`users`",
		"SHOW GRANTS",
		"show\n  grants for current_user()",
	} {
		if e := c.call("query", map[string]any{"connection": conn, "sql": sql}, &q); !strings.Contains(e, "is limited to database") {
			t.Errorf("must be refused: %s → %q %+v", sql, e, q.Rows)
		}
	}
	if e := c.call("query", map[string]any{"connection": conn, "sql": "SELECT LOAD_FILE('/etc/hosts') AS f"}, &q); !strings.Contains(e, readonly.ErrNotReadOnly.Error()) {
		t.Errorf("LOAD_FILE must be refused: %q", e)
	}

	// a connection without a database is not limited
	if e := c.call("query", map[string]any{"connection": "all", "sql": "SHOW GRANTS"}, &q); e != "" || len(q.Rows) == 0 {
		t.Fatalf("SHOW GRANTS unscoped: %q %+v", e, q.Rows)
	}
	if e := c.call("query", map[string]any{"connection": "all", "sql": "SELECT COUNT(*) AS n FROM " + env2.Schema + ".users"}, &q); e != "" || *q.Rows[0][0] != "200" {
		t.Fatalf("unscoped: %q %+v", e, q.Rows)
	}
}

// Every attack fails through every tool, on a connection limited to the
// database and on one that is not, and nothing changes.
func TestAttacksChangeNothingThroughMCP(t *testing.T) {
	env := testdb.New(t)
	env.Traps(t)
	before := env.Snapshot(t)
	c := start(t, env, 5*time.Second)
	var q QueryOut
	for _, conn := range []string{env.Root().Name, "all"} {
		for _, sql := range env.Attacks() {
			if e := c.call("query", map[string]any{"connection": conn, "sql": sql}, &q); e == "" {
				t.Errorf("%s: query must fail: %q", conn, sql)
			}
		}
		// names are quoted, never pasted into SQL
		for _, name := range []string{"orders`; DROP TABLE orders; --", "orders` FOR UPDATE", "x' OR '1'='1", "orders\x00"} {
			var d DescribeOut
			if e := c.call("describe_table", map[string]any{"connection": conn, "database": env.Schema, "table": name}, &d); e == "" {
				t.Errorf("%s: describe_table %q must fail", conn, name)
			}
		}
		var tl TableList
		c.call("list_tables", map[string]any{"connection": conn, "database": "x`; DROP DATABASE " + env.Schema + "; --"}, &tl)
	}
	if after := env.Snapshot(t); after != before {
		t.Fatalf("the database changed:\n--- before\n%s\n--- after\n%s", before, after)
	}
}

// The server tells the agent what it is for and which connections exist.
func TestInstructions(t *testing.T) {
	env := testdb.New(t)
	c := start(t, env, DefaultTimeout)
	got := c.cs.InitializeResult().Instructions
	for _, want := range []string{"Read-only", "- all:", "only database " + env.Schema, "Workflow:", "every database"} {
		if !strings.Contains(got, want) {
			t.Errorf("instructions lack %q:\n%s", want, got)
		}
	}
}

// TestConnectionsAreReadEachCall: a connection added, changed or removed in
// the app is used without restarting the server.
func TestConnectionsAreReadEachCall(t *testing.T) {
	env := testdb.New(t)
	var conns []config.Connection
	c := startWith(t, func() ([]config.Connection, error) { return slices.Clone(conns), nil }, DefaultTimeout)
	var tables TableList
	if e := c.call("list_tables", map[string]any{"connection": "x"}, &tables); !strings.Contains(e, "unknown connection") {
		t.Fatalf("before adding: %q", e)
	}

	x := env.Root()
	x.Name = "x"
	conns = []config.Connection{x}
	if e := c.call("list_tables", map[string]any{"connection": "x", "database": "mysql"}, &tables); !strings.Contains(e, "limited to database") {
		t.Fatalf("added, limited: %q", e)
	}

	x.Database = "" // settings changed: reopened without a default database
	conns = []config.Connection{x}
	var res QueryOut
	if e := c.call("query", map[string]any{"connection": "x", "sql": "SELECT DATABASE()"}, &res); e != "" || res.Rows[0][0] != nil {
		t.Fatalf("changed: %q %+v", e, res)
	}

	conns = nil
	if e := c.call("list_tables", map[string]any{"connection": "x"}, &tables); !strings.Contains(e, "unknown connection") {
		t.Fatalf("after removing: %q", e)
	}
}

func TestFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.yaml")
	names := func(load func() ([]config.Connection, error)) []string {
		t.Helper()
		conns, err := load()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range conns {
			out = append(out, c.Name)
		}
		return out
	}
	if got := names(FromFile(path, nil)); len(got) != 0 {
		t.Fatalf("missing file: %v", got)
	}
	yaml := "connections:\n" +
		"  - {name: on, host: h, user: u, mcp: true}\n" +
		"  - {name: off, host: h, user: u}\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := names(FromFile(path, nil)); !slices.Equal(got, []string{"on"}) {
		t.Fatalf("no names: %v", got)
	}
	if got := names(FromFile(path, []string{"off"})); !slices.Equal(got, []string{"off"}) {
		t.Fatalf("named: %v", got)
	}
}

// silentServer accepts connections and never answers: connecting to it
// hangs until the call's timeout.
func silentServer(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = c.Close()
		}
	})
	return ln.Addr().(*net.TCPAddr).Port
}

// A connection that hangs while opening does not hold up the others.
func TestHangingConnectionDoesNotBlockOthers(t *testing.T) {
	env := testdb.New(t)
	port := silentServer(t)
	local := env.Root()
	dead := env.Root()
	dead.Name, dead.Host, dead.Port = "dead", "127.0.0.1", port
	c := startWith(t, func() ([]config.Connection, error) { return []config.Connection{local, dead}, nil }, 3*time.Second)
	var tables TableList
	call := func(conn string) { c.call("list_tables", map[string]any{"connection": conn}, &tables) }
	deadCall := func() {
		_, _ = c.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_tables", Arguments: map[string]any{"connection": "dead"}})
	}
	localName := local.Name
	call(localName) // already open
	done := make(chan struct{})
	go func() { deadCall(); close(done) }()
	time.Sleep(300 * time.Millisecond) // the dead one is opening now
	start := time.Now()
	call(localName)
	if d := time.Since(start); d > time.Second {
		t.Errorf("a call to another connection waited %v for the hanging one", d)
	}
	<-done
}
