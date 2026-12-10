// Package readonly is the ONLY package allowed to import database/sql.
// Every statement goes through DB.Query, which runs CheckSQL first, and every
// pooled connection is opened with transaction_read_only = 1.
package readonly

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"github.com/theduman/sqldiode/internal/config"
)

// sessionParams are executed by the driver as "SET ..." on every new physical
// connection, so every connection in the pool is read-only.
//
// sql_mode keeps the server's modes but drops the ones that change how quotes
// and backslashes are read (ANSI_QUOTES, NO_BACKSLASH_ESCAPES, and ANSI, which
// includes ANSI_QUOTES), so the server reads strings the way CheckSQL does.
// The expression has no backslash on purpose: its meaning would itself depend
// on NO_BACKSLASH_ESCAPES.
var sessionParams = map[string]string{
	"transaction_read_only": "1",
	"sql_mode": "TRIM(BOTH ',' FROM REPLACE(REPLACE(REPLACE(REPLACE(CONCAT(',', @@sql_mode, ','), " +
		"',ANSI_QUOTES,', ','), ',NO_BACKSLASH_ESCAPES,', ','), ',ANSI,', ','), ',ANSI,', ','))",
}

// quoteModes must not be active in a session (see sessionParams).
var quoteModes = []string{"ANSI_QUOTES", "NO_BACKSLASH_ESCAPES"}

type Info struct {
	Version   string
	Major     int
	RWPrivs   []string // non-read privileges of the current user; empty = read-only user
	TLSCipher string   // empty = not encrypted
}

func (i Info) RWUser() bool { return len(i.RWPrivs) > 0 }

type DB struct {
	db *sql.DB
	// killer sends KILL QUERY on its own connection: when every pooled
	// connection is busy, a KILL through db would wait for one of them.
	killer *sql.DB
	Conn   config.Connection
	Info   Info
}

type Value struct {
	Null bool
	S    string // textual form; binary data is shown as 0x… hex
	// Size is the full length in bytes when S holds only the start of a
	// longer value (Limit.CellBytes); 0 when S is complete.
	Size int
}

type Column struct {
	Name   string
	DBType string
}

type Result struct {
	Columns []Column
	Rows    [][]Value
	Elapsed time.Duration
	// Truncated is set by QueryLimit when the result had more rows than
	// it returned; TooBig tells that Limit.Bytes stopped it, not Limit.Rows.
	Truncated bool
	TooBig    bool
}

// Open connects, verifies the session is read-only, checks the server
// version and reads the user's privileges.
func Open(ctx context.Context, c config.Connection, password string) (*DB, error) {
	return OpenWithTimeLimit(ctx, c, password, 0)
}

// OpenWithTimeLimit is Open with a server-side limit for each SELECT
// (session max_execution_time): the server stops a longer one by itself,
// even if the KILL QUERY sent on cancel never arrives. 0 means no limit.
func OpenWithTimeLimit(ctx context.Context, c config.Connection, password string, limit time.Duration) (*DB, error) {
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = c.Addr()
	cfg.User = c.User
	cfg.Passwd = password
	cfg.DBName = c.Database
	cfg.Timeout = 10 * time.Second
	cfg.MultiStatements = false
	cfg.InterpolateParams = false
	cfg.Params = map[string]string{}
	for k, v := range sessionParams {
		cfg.Params[k] = v
	}
	if limit > 0 {
		cfg.Params["max_execution_time"] = strconv.FormatInt(max(limit.Milliseconds(), 1), 10)
	}
	switch c.TLS {
	case config.TLSOff:
		cfg.TLSConfig = "false"
	case config.TLSPreferred:
		cfg.TLSConfig = "preferred"
	default:
		tc := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
		if c.CAFile != "" {
			pem, err := os.ReadFile(c.CAFile)
			if err != nil {
				return nil, fmt.Errorf("cannot read caFile: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("no certificate in caFile: %s", c.CAFile)
			}
			tc.RootCAs = pool
		}
		if c.TLS == config.TLSVerifyCA {
			// Go has no "chain only" mode: skip the built-in check (which
			// includes the host name) and verify the chain ourselves.
			tc.InsecureSkipVerify = true
			tc.VerifyConnection = verifyChain(tc.RootCAs)
		}
		cfg.TLS = tc
	}

	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	sqldb := sql.OpenDB(connector)
	sqldb.SetMaxOpenConns(4)
	sqldb.SetMaxIdleConns(2)
	sqldb.SetConnMaxIdleTime(time.Minute)
	sqldb.SetConnMaxLifetime(5 * time.Minute)

	killer := sql.OpenDB(connector) // connects on the first KILL only
	killer.SetMaxOpenConns(1)
	killer.SetConnMaxIdleTime(time.Minute)

	d := &DB{db: sqldb, killer: killer, Conn: c}
	if err := d.init(ctx); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// verifyChain checks that the server certificate chains to roots, without
// checking the host name. Certificates the server sends after its own are
// only used as intermediates, never trusted as roots.
func verifyChain(roots *x509.CertPool) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("tls: server sent no certificate")
		}
		inter := x509.NewCertPool()
		for _, cert := range cs.PeerCertificates[1:] {
			inter.AddCert(cert)
		}
		_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter})
		return err
	}
}

func (d *DB) init(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if err := d.db.PingContext(ctx); err != nil {
		return fmt.Errorf("cannot connect: %w", err)
	}
	ro, err := d.scalar(ctx, "SELECT @@transaction_read_only")
	if err != nil {
		return fmt.Errorf("cannot verify read-only mode: %w", err)
	}
	if ro != "1" {
		return fmt.Errorf("session is not read-only (transaction_read_only=%q); connection closed", ro)
	}
	mode, err := d.scalar(ctx, "SELECT @@sql_mode")
	if err != nil {
		return fmt.Errorf("cannot read sql_mode: %w", err)
	}
	for _, m := range quoteModes {
		if slices.Contains(strings.Split(mode, ","), m) {
			return fmt.Errorf("session sql_mode still has %s; connection closed", m)
		}
	}
	ver, err := d.scalar(ctx, "SELECT VERSION()")
	if err != nil {
		return err
	}
	major := parseMajor(ver)
	if major < 8 {
		return fmt.Errorf("MySQL 8.0 or newer is required (server: %s)", ver)
	}
	d.Info.Version, d.Info.Major = ver, major

	grants, err := d.Query(ctx, "SHOW GRANTS")
	if err != nil {
		return fmt.Errorf("cannot read privileges: %w", err)
	}
	var lines []string
	for _, r := range grants.Rows {
		if len(r) > 0 {
			lines = append(lines, r[0].S)
		}
	}
	d.Info.RWPrivs = WritePrivileges(lines)

	cipher, err := d.scalar(ctx, "SELECT VARIABLE_VALUE FROM performance_schema.session_status WHERE VARIABLE_NAME = 'Ssl_cipher'")
	if err == nil {
		d.Info.TLSCipher = cipher
	}
	return nil
}

func (d *DB) Close() error {
	_ = d.killer.Close()
	return d.db.Close()
}

// Query is the single entry point for all statements.
func (d *DB) Query(ctx context.Context, q string, args ...any) (*Result, error) {
	if err := CheckSQL(q); err != nil {
		return nil, err
	}
	return d.query(ctx, Limit{}, q, args...)
}

// Limit bounds what QueryLimit keeps in memory while it reads.
type Limit struct {
	Rows      int // at most this many rows (required)
	CellBytes int // keep at most the first CellBytes of a value; 0 = all
	// Bytes stops reading once the values kept add up to more; 0 = no
	// limit. The first row is always kept.
	Bytes int
}

// QueryLimit is Query that reads at most lim.Rows rows and lim.Bytes of
// values. When the result is longer, Truncated is set and the rest of the
// statement is stopped on the server instead of being read.
func (d *DB) QueryLimit(ctx context.Context, lim Limit, q string, args ...any) (*Result, error) {
	if err := CheckSQL(q); err != nil {
		return nil, err
	}
	if lim.Rows <= 0 {
		return nil, errors.New("lim.Rows must be positive")
	}
	return d.query(ctx, lim, q, args...)
}

// query runs q on a pinned connection. If ctx is cancelled while q runs, the
// statement is stopped on the server with KILL QUERY: the driver only drops
// the socket, and MySQL would otherwise keep executing it. A Limit stops
// reading (and the statement) early; the zero Limit reads everything.
func (d *DB) query(ctx context.Context, lim Limit, q string, args ...any) (*Result, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return nil, friendly(err)
	}
	defer conn.Close()
	var id int64
	if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id); err != nil {
		return nil, friendly(err)
	}
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			kctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = d.killer.ExecContext(kctx, "KILL QUERY "+strconv.FormatInt(id, 10))
		case <-done:
		}
	}()
	// The killer must be finished before the connection goes back to the pool.
	defer func() { close(done); <-stopped }()

	start := time.Now()
	rows, err := conn.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, friendly(err)
	}
	defer rows.Close()

	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	res := &Result{Columns: make([]Column, len(types))}
	for i, ct := range types {
		res.Columns[i] = Column{Name: ct.Name(), DBType: ct.DatabaseTypeName()}
	}
	raw := make([]sql.RawBytes, len(types))
	ptrs := make([]any, len(types))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	// more rows follow: stop the statement rather than read them all
	cut := func(tooBig bool) (*Result, error) {
		res.Truncated, res.TooBig = true, tooBig
		res.Elapsed = time.Since(start)
		stop()
		return res, nil
	}
	used := 0 // bytes of values kept
	for rows.Next() {
		if lim.Rows > 0 && len(res.Rows) == lim.Rows {
			return cut(false)
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		// raw points into the driver's buffer for this row only: values are
		// copied (up to CellBytes) before the next row is read.
		row, size := make([]Value, len(raw)), 0
		for i, b := range raw {
			if b == nil {
				row[i] = Value{Null: true}
				continue
			}
			row[i] = value(b, lim.CellBytes)
			size += len(row[i].S)
		}
		if lim.Bytes > 0 && len(res.Rows) > 0 && used+size > lim.Bytes {
			return cut(true)
		}
		used += size
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, friendly(err)
	}
	res.Elapsed = time.Since(start)
	return res, nil
}

func (d *DB) scalar(ctx context.Context, q string) (string, error) {
	res, err := d.Query(ctx, q)
	if err != nil {
		return "", err
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return "", errors.New("no result")
	}
	return res.Rows[0][0].S, nil
}

// value is the textual form of b, cut to its first max bytes (at a
// character boundary) when max > 0 and b is longer.
func value(b []byte, max int) Value {
	if max <= 0 || len(b) <= max || !utf8.Valid(b) { // binary data: text shortens it anyway
		return Value{S: text(b)}
	}
	n := max
	for n > 0 && !utf8.RuneStart(b[n]) {
		n--
	}
	return Value{S: string(b[:n]), Size: len(b)}
}

func text(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	const max = 64
	s := fmt.Sprintf("0x%X", b)
	if len(b) > max {
		s = fmt.Sprintf("0x%X… (%d bytes)", b[:max], len(b))
	}
	return s
}

func parseMajor(v string) int {
	i := strings.IndexByte(v, '.')
	if i < 0 {
		return 0
	}
	n, _ := strconv.Atoi(v[:i])
	return n
}

// ErrTimeLimit is wrapped in the error of a statement the server stopped
// because it ran longer than max_execution_time (see OpenWithTimeLimit).
var ErrTimeLimit = errors.New("the server stopped the query (max_execution_time)")

// friendly turns well-known server errors into readable messages.
func friendly(err error) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 3024: // ER_QUERY_TIMEOUT
			return fmt.Errorf("%w: %w", ErrTimeLimit, err)
		case 1792: // ER_CANT_EXECUTE_IN_READ_ONLY_TRANSACTION
			return fmt.Errorf("the read-only session blocked a write: %w", err)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timed out: %w", err)
	}
	return err
}

// readPrivs are privileges that cannot change data.
var readPrivs = map[string]bool{
	"SELECT": true, "USAGE": true, "SHOW VIEW": true, "SHOW DATABASES": true,
	"PROCESS": true, "REPLICATION CLIENT": true, "SHOW_ROUTINE": true,
}

// WritePrivileges returns every privilege in SHOW GRANTS output that is not
// read-only. Role grants (no " ON ") are reported as "ROLE <name>" because a
// role may carry write privileges we cannot see here.
func WritePrivileges(grants []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, g := range grants {
		if !strings.HasPrefix(strings.ToUpper(g), "GRANT ") {
			continue
		}
		body := g[len("GRANT "):]
		on := strings.Index(strings.ToUpper(body), " ON ")
		if on < 0 {
			to := strings.Index(strings.ToUpper(body), " TO ")
			if to > 0 {
				add("ROLE " + strings.TrimSpace(body[:to]))
			}
			continue
		}
		for _, p := range splitTopLevel(body[:on]) {
			p = strings.ToUpper(strings.TrimSpace(p))
			if i := strings.IndexByte(p, '('); i >= 0 { // column privileges: SELECT (a, b)
				p = strings.TrimSpace(p[:i])
			}
			if p != "" && !readPrivs[p] {
				add(p)
			}
		}
	}
	return out
}

func splitTopLevel(s string) []string {
	var parts []string
	depth, last := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[last:i])
				last = i + 1
			}
		}
	}
	return append(parts, s[last:])
}
