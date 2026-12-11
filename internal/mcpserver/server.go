// Package mcpserver exposes the configured connections to AI agents as an
// MCP server (stdio). Every statement goes through readonly.DB, so the same
// guard (CheckSQL) and read-only session apply as in the TUI.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
)

const (
	DefaultTimeout = 30 * time.Second
	defaultRows    = 100
	maxRows        = 1000
	maxCell        = 2000 // characters per value; longer values are cut
	// What a query reads is bounded while it reads: a value is kept up to
	// 4 bytes per character it can show, and a result stops after maxBytes
	// of values (about what an MCP client accepts as one tool result).
	maxCellBytes = 4 * maxCell
	maxBytes     = 100_000
)

type Options struct {
	// Conns returns the connections agents may use. It is called on every
	// tool call, so connections added or changed in the app are used
	// without restarting the server.
	Conns    func() ([]config.Connection, error)
	Password func(connName string) (string, error)
	Timeout  time.Duration // per tool call
	Version  string
}

type Server struct {
	opts Options
	mu   sync.Mutex // guards the maps, never held while connecting
	open map[string]*conn
	lock map[string]*sync.Mutex // one per connection, held while it opens
}

type conn struct {
	cfg    config.Connection // the settings it was opened with
	db     *readonly.DB
	loader *schema.Loader
}

// FromFile reads the connections from the config file on every call: the
// named ones, or with no names the ones marked for MCP. A missing file
// means no connections.
func FromFile(path string, names []string) func() ([]config.Connection, error) {
	return func() ([]config.Connection, error) {
		all, err := config.Load(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(all, func(c config.Connection) bool {
			if len(names) > 0 {
				return !slices.Contains(names, c.Name)
			}
			return !c.MCP
		}), nil
	}
}

func New(o Options) *Server {
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Password == nil {
		o.Password = config.Password
	}
	return &Server{opts: o, open: map[string]*conn{}, lock: map[string]*sync.Mutex{}}
}

// Run serves MCP on stdin/stdout until the client disconnects.
func (s *Server) Run(ctx context.Context) error {
	defer s.Close()
	return s.MCP().Run(ctx, &mcp.StdioTransport{})
}

func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, c := range s.open {
		_ = c.db.Close()
		delete(s.open, name)
	}
}

// MCP builds the protocol server with its tools.
func (s *Server) MCP() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: config.AppName, Version: s.opts.Version},
		&mcp.ServerOptions{Instructions: s.instructions()})
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_connections",
		Description: "List the MySQL connections you may use.",
		Annotations: ro,
	}, s.listConnections)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_tables",
		Description: "List the tables and views of a connection with their estimated row counts.",
		Annotations: ro,
	}, s.listTables)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "describe_table",
		Description: "Return the CREATE TABLE statement of a table or view (columns, types, keys, indexes, foreign keys).",
		Annotations: ro,
	}, s.describeTable)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "query",
		Description: "Run one read-only SQL statement: SELECT, or SHOW CREATE TABLE / SHOW CREATE VIEW / SHOW GRANTS. " +
			"Anything else (writes, SET, CALL, SLEEP, locks, comments, ';') is rejected and the session is read-only. " +
			fmt.Sprintf("At most max_rows rows are returned (default %d, up to %d) and about %d KB of values; ", defaultRows, maxRows, maxBytes/1000) +
			"truncated=true means more rows exist (truncated_reason says which limit), so add a WHERE/LIMIT or select fewer columns. " +
			"Unqualified table names refer to the connection's database, if it has one; " +
			"a connection with a database cannot name any other database, and SHOW GRANTS is refused there.",
		Annotations: ro,
	}, s.query)
	return srv
}

// instructions tell the agent, when it connects, what this server is for,
// which connections it may use and how to work with them.
func (s *Server) instructions() string {
	var sb strings.Builder
	sb.WriteString("Read-only access to MySQL databases the user configured in sqldiode. " +
		"Use these tools whenever a question is about data, tables or schemas in these databases.\n\n" +
		"Connections (the user can add more while you work; list_connections shows the current ones):\n")
	conns, _ := s.opts.Conns()
	if len(conns) == 0 {
		sb.WriteString("- none yet: the user turns MCP on for a connection in sqldiode\n")
	}
	for _, c := range conns {
		scope := "every database the user can read; write tables as database.table"
		if c.Database != "" {
			scope = "only database " + c.Database + "; table names need no database"
		}
		fmt.Fprintf(&sb, "- %s: %s@%s:%d, %s\n", c.Name, c.User, c.Host, c.Port, scope)
	}
	fmt.Fprintf(&sb, "\nWorkflow: list_tables to find tables (with row estimates), describe_table for columns, keys and "+
		"foreign keys, then query with one SELECT. Let MySQL do the work (WHERE, GROUP BY, COUNT, LIMIT) instead of "+
		"reading many rows: at most %d rows come back per call and a call stops after %s. "+
		"Only SELECT, SHOW CREATE TABLE/VIEW and SHOW GRANTS are accepted; anything that writes, locks or sleeps is "+
		"rejected, so do not try. In strings, escape a quote by doubling it (''), not with a backslash.",
		maxRows, s.opts.Timeout)
	return sb.String()
}

// ---------------------------------------------------------------- tools

type ConnInfo struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Database string `json:"database,omitempty" jsonschema:"empty: every database of the server"`
}

type ConnList struct {
	Connections []ConnInfo `json:"connections"`
}

func (s *Server) listConnections(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ConnList, error) {
	out := ConnList{Connections: []ConnInfo{}}
	conns, err := s.opts.Conns()
	if err != nil {
		return nil, out, fmt.Errorf("cannot read the connections: %w", err)
	}
	for _, c := range conns {
		out.Connections = append(out.Connections, ConnInfo{Name: c.Name, Host: c.Host, Port: c.Port, User: c.User, Database: c.Database})
	}
	return nil, out, nil
}

type TablesIn struct {
	Connection string `json:"connection" jsonschema:"connection name from list_connections"`
	Database   string `json:"database,omitempty" jsonschema:"only this database; empty: all"`
}

type TableInfo struct {
	Database     string `json:"database"`
	Name         string `json:"name"`
	View         bool   `json:"view,omitempty"`
	RowsEstimate *int64 `json:"rows_estimate,omitempty"`
}

type TableList struct {
	Tables []TableInfo `json:"tables"`
}

func (s *Server) listTables(ctx context.Context, _ *mcp.CallToolRequest, in TablesIn) (*mcp.CallToolResult, TableList, error) {
	out := TableList{Tables: []TableInfo{}}
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	c, cfg, err := s.conn(ctx, in.Connection)
	if err != nil {
		return nil, out, err
	}
	db, err := scopedDB(cfg, in.Database)
	if err != nil {
		return nil, out, err
	}
	c.loader.Invalidate()
	tables, err := c.loader.Tables(ctx)
	if err != nil {
		return nil, out, err
	}
	for _, t := range tables {
		if db != "" && t.Schema != db {
			continue
		}
		ti := TableInfo{Database: t.Schema, Name: t.Name, View: t.IsView}
		if t.RowsEstimate >= 0 {
			n := t.RowsEstimate
			ti.RowsEstimate = &n
		}
		out.Tables = append(out.Tables, ti)
	}
	return nil, out, nil
}

type DescribeIn struct {
	Connection string `json:"connection" jsonschema:"connection name from list_connections"`
	Database   string `json:"database,omitempty" jsonschema:"database of the table; may be empty if the connection has one"`
	Table      string `json:"table" jsonschema:"table or view name"`
}

type DescribeOut struct {
	DDL string `json:"ddl"`
}

func (s *Server) describeTable(ctx context.Context, _ *mcp.CallToolRequest, in DescribeIn) (*mcp.CallToolResult, DescribeOut, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	c, cfg, err := s.conn(ctx, in.Connection)
	if err != nil {
		return nil, DescribeOut{}, err
	}
	db, err := scopedDB(cfg, in.Database)
	if err != nil {
		return nil, DescribeOut{}, err
	}
	if db == "" {
		return nil, DescribeOut{}, errors.New("database is required: this connection has no default database")
	}
	ddl, err := c.loader.DDL(ctx, db, in.Table)
	return nil, DescribeOut{DDL: ddl}, err
}

type QueryIn struct {
	Connection string `json:"connection" jsonschema:"connection name from list_connections"`
	SQL        string `json:"sql" jsonschema:"one SELECT statement, without ';' or comments"`
	MaxRows    int    `json:"max_rows,omitempty" jsonschema:"rows to return (default 100, at most 1000)"`
}

type QueryOut struct {
	Columns         []string    `json:"columns"`
	Rows            [][]*string `json:"rows" jsonschema:"values as text; null = SQL NULL; binary data as 0x… hex"`
	Truncated       bool        `json:"truncated" jsonschema:"more rows exist than were returned"`
	TruncatedReason string      `json:"truncated_reason,omitempty" jsonschema:"rows: max_rows was reached; size: the values passed about 100 KB"`
	ElapsedMs       int64       `json:"elapsed_ms"`
}

func (s *Server) query(ctx context.Context, _ *mcp.CallToolRequest, in QueryIn) (*mcp.CallToolResult, QueryOut, error) {
	out := QueryOut{Columns: []string{}, Rows: [][]*string{}}
	n := in.MaxRows
	switch {
	case n <= 0:
		n = defaultRows
	case n > maxRows:
		n = maxRows
	}
	if err := readonly.CheckSQL(in.SQL); err != nil {
		return nil, out, err // before connecting: nothing reaches the server
	}
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	c, cfg, err := s.conn(ctx, in.Connection)
	if err != nil {
		return nil, out, err
	}
	if err := checkScope(ctx, c.db, cfg, in.SQL); err != nil {
		return nil, out, err
	}
	res, err := c.db.QueryLimit(ctx, readonly.Limit{Rows: n, CellBytes: maxCellBytes, Bytes: maxBytes}, in.SQL)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, readonly.ErrTimeLimit) {
		return nil, out, fmt.Errorf("stopped after %s (timeout); narrow the query", s.opts.Timeout)
	}
	if err != nil {
		return nil, out, err
	}
	for _, col := range res.Columns {
		out.Columns = append(out.Columns, col.Name)
	}
	for _, r := range res.Rows {
		row := make([]*string, len(r))
		for i, v := range r {
			if !v.Null {
				t := cut(v)
				row[i] = &t
			}
		}
		out.Rows = append(out.Rows, row)
	}
	out.Truncated = res.Truncated
	switch {
	case res.TooBig:
		out.TruncatedReason = "size"
	case res.Truncated:
		out.TruncatedReason = "rows"
	}
	out.ElapsedMs = res.Elapsed.Milliseconds()
	return nil, out, nil
}

// ---------------------------------------------------------------- helpers

// conn returns the open connection, connecting on first use. Only the
// connections given in Options can be used. A connection whose settings
// changed since it was opened is reopened.
func (s *Server) conn(ctx context.Context, name string) (*conn, config.Connection, error) {
	conns, err := s.opts.Conns()
	if err != nil {
		return nil, config.Connection{}, fmt.Errorf("cannot read the connections: %w", err)
	}
	i := slices.IndexFunc(conns, func(c config.Connection) bool { return c.Name == name })
	if i < 0 {
		return nil, config.Connection{}, fmt.Errorf("unknown connection %q: call list_connections", name)
	}
	cfg := conns[i]
	// Opening holds only this connection's lock: an unreachable server
	// does not hold up calls to the other connections.
	l := s.connLock(name)
	l.Lock()
	defer l.Unlock()
	s.mu.Lock()
	c, ok := s.open[name]
	s.mu.Unlock()
	if ok {
		if c.cfg == cfg {
			return c, cfg, nil
		}
		_ = c.db.Close()
		s.mu.Lock()
		delete(s.open, name)
		s.mu.Unlock()
	}
	pw, err := s.opts.Password(name)
	if err != nil {
		return nil, cfg, fmt.Errorf("cannot read the password: %w", err)
	}
	// The server stops a SELECT after the call's timeout by itself too, in
	// case the KILL QUERY sent on cancel does not get through.
	db, err := readonly.OpenWithTimeLimit(ctx, cfg, pw, s.opts.Timeout)
	if err != nil {
		return nil, cfg, err
	}
	c = &conn{cfg: cfg, db: db, loader: schema.NewLoader(db)}
	s.mu.Lock()
	s.open[name] = c
	s.mu.Unlock()
	return c, cfg, nil
}

func (s *Server) connLock(name string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock[name] == nil {
		s.lock[name] = &sync.Mutex{}
	}
	return s.lock[name]
}

// scopedDB resolves the database to list/describe: a connection limited to
// one database only allows that one.
func scopedDB(c config.Connection, want string) (string, error) {
	switch {
	case c.Database == "":
		return want, nil
	case want == "" || want == c.Database:
		return c.Database, nil
	}
	return "", fmt.Errorf("connection %q is limited to database %q", c.Name, c.Database)
}

// systemSchemas are refused for a scoped connection even when the user
// cannot list them.
var systemSchemas = []string{"mysql", "sys", "information_schema", "performance_schema"}

// checkScope keeps a connection that is limited to one database inside it:
// any dotted name whose first part is another database is refused.
// Unqualified names always resolve to the connection's database (USE is
// rejected by the guard). An alias named like a database is refused too,
// and SHOW GRANTS, which lists the user's other databases.
//
// It only looks at names in the query: a view or stored function in the
// database can still read another one. It guards against mistakes; access
// control is the MySQL user's privileges.
func checkScope(ctx context.Context, db *readonly.DB, c config.Connection, sql string) error {
	if c.Database == "" {
		return nil
	}
	if w := strings.Fields(strings.ToUpper(sql)); len(w) >= 2 && w[0] == "SHOW" && w[1] == "GRANTS" {
		return fmt.Errorf("connection %q is limited to database %q; SHOW GRANTS lists other databases and is not available", c.Name, c.Database)
	}
	quals, err := readonly.Qualifiers(sql)
	if err != nil || len(quals) == 0 {
		return err
	}
	res, err := db.Query(ctx, "SELECT SCHEMA_NAME AS s FROM information_schema.SCHEMATA")
	if err != nil {
		return err
	}
	others := slices.Clone(systemSchemas)
	for _, r := range res.Rows {
		if r[0].S != c.Database {
			others = append(others, r[0].S)
		}
	}
	for _, q := range quals {
		if q == c.Database {
			continue
		}
		for _, o := range others {
			if strings.EqualFold(q, o) {
				return fmt.Errorf("connection %q is limited to database %q; %s is another database "+
					"(if it is a table alias, use another alias)", c.Name, c.Database, query.QuoteIdent(q))
			}
		}
	}
	return nil
}

// cut keeps the first maxCell characters of a value. The note gives the
// full size in bytes, also for a value readonly already cut to its start.
func cut(v readonly.Value) string {
	n := 0
	for i := range v.S {
		if n == maxCell {
			return v.S[:i] + fmt.Sprintf("… (%d bytes, cut)", max(v.Size, len(v.S)))
		}
		n++
	}
	if v.Size > 0 {
		return v.S + fmt.Sprintf("… (%d bytes, cut)", v.Size)
	}
	return v.S
}
