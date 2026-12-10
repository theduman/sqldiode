package readonly

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/testdb"
)

func TestOpenRootIsReadOnlyButFlaggedRW(t *testing.T) {
	env := testdb.New(t)
	ctx := context.Background()
	d, err := Open(ctx, env.Root(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if d.Info.Major < 8 {
		t.Errorf("version %q", d.Info.Version)
	}
	if !d.Info.RWUser() {
		t.Errorf("root should be flagged as RW user")
	}

	// Bypass the guard on purpose: the session itself must refuse writes, on
	// every pooled connection.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := d.db.ExecContext(ctx, "INSERT INTO `"+env.Schema+"`.products (sku, name, price) VALUES ('HACK', 'x', 1)")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		var me *mysql.MySQLError
		if !errors.As(err, &me) || me.Number != 1792 {
			t.Errorf("write must fail with 1792 (read-only transaction), got %v", err)
		}
	}
	for _, q := range []string{
		"UPDATE `" + env.Schema + "`.products SET price = 0",
		"DELETE FROM `" + env.Schema + "`.products",
		"CREATE TABLE `" + env.Schema + "`.hack (id INT)",
	} {
		if _, err := d.db.ExecContext(ctx, q); err == nil {
			t.Errorf("must fail: %s", q)
		}
	}
	// guard rejects before the server is reached
	if _, err := d.Query(ctx, "DELETE FROM `"+env.Schema+"`.products"); !errors.Is(err, ErrNotReadOnly) {
		t.Errorf("guard: %v", err)
	}
	// data is untouched
	res, err := d.Query(ctx, "SELECT COUNT(*) FROM `"+env.Schema+"`.products")
	if err != nil || res.Rows[0][0].S != "3" {
		t.Errorf("products changed: %v %v", res, err)
	}
}

func TestReaderUserNotFlagged(t *testing.T) {
	env := testdb.New(t)
	d, err := Open(context.Background(), env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.Info.RWUser() {
		t.Errorf("SELECT-only user flagged as RW: %v", d.Info.RWPrivs)
	}
}

func TestQueryValues(t *testing.T) {
	env := testdb.New(t)
	ctx := context.Background()
	d, err := Open(ctx, env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	res, err := d.Query(ctx, "SELECT id, bio, avatar FROM `"+env.Schema+"`.users WHERE id IN (?, ?) ORDER BY id", 3, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 || len(res.Columns) != 3 || res.Columns[1].Name != "bio" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !strings.HasPrefix(res.Rows[0][2].S, "0xDEADBEEF") {
		t.Errorf("binary should be hex: %q", res.Rows[0][2].S)
	}
	if !res.Rows[1][1].Null {
		t.Errorf("bio of user 7 should be NULL")
	}
}

func TestTLS(t *testing.T) {
	env := testdb.New(t)
	ctx := context.Background()
	d, err := Open(ctx, env.Root(), "")
	if err != nil {
		t.Fatal(err)
	}
	if d.Info.TLSCipher == "" {
		t.Errorf("preferred TLS to the local server should be encrypted")
	}
	d.Close()

	// verify mode against a self-signed server cert must be refused
	c := env.Root()
	c.TLS = config.TLSVerify
	if d, err := Open(ctx, c, ""); err == nil {
		d.Close()
		t.Errorf("verify must reject an untrusted certificate")
	} else if !strings.Contains(err.Error(), "certificate") {
		t.Errorf("expected certificate error, got %v", err)
	}
}

// verify-ca checks the certificate against caFile but not the host name, so
// a server with MySQL's auto-generated certificate connects once its CA is
// given, and is refused with any other CA.
func TestTLSVerifyCA(t *testing.T) {
	env := testdb.New(t)
	ctx := context.Background()
	dir := t.TempDir()

	serverCA := filepath.Join(dir, "server-ca.pem")
	writeCert(t, serverCA, serverCACert(t, env.Root()))
	c := env.Root()
	c.TLS, c.CAFile = config.TLSVerifyCA, serverCA
	d, err := Open(ctx, c, "")
	if err != nil {
		t.Fatalf("verify-ca with the server's CA must connect: %v", err)
	}
	if d.Info.TLSCipher == "" {
		t.Errorf("verify-ca connection should be encrypted")
	}
	d.Close()

	// verify (host name checked) still refuses the same CA: the
	// auto-generated certificate does not name the host.
	c.TLS = config.TLSVerify
	if d, err := Open(ctx, c, ""); err == nil {
		d.Close()
		t.Errorf("verify must check the host name")
	}

	otherCA := filepath.Join(dir, "other-ca.pem")
	writeCert(t, otherCA, selfSignedCA(t))
	c.TLS, c.CAFile = config.TLSVerifyCA, otherCA
	if d, err := Open(ctx, c, ""); err == nil {
		d.Close()
		t.Errorf("verify-ca must reject a certificate from another CA")
	} else if !strings.Contains(err.Error(), "certificate") {
		t.Errorf("expected certificate error, got %v", err)
	}
}

// serverCACert returns the CA the test server sends at the end of its chain
// (MySQL sends its auto-generated CA along with the server certificate).
func serverCACert(t *testing.T, c config.Connection) *x509.Certificate {
	var chain []*x509.Certificate
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = c.Addr()
	cfg.User = c.User
	cfg.TLS = &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		chain = cs.PeerCertificates
		return nil
	}}
	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(conn)
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	if len(chain) < 2 {
		t.Skipf("server sent %d certificates, no CA to test verify-ca with", len(chain))
	}
	return chain[len(chain)-1]
}

func selfSignedCA(t *testing.T) *x509.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "other CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func writeCert(t *testing.T, path string, cert *x509.Certificate) {
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenFailsFast(t *testing.T) {
	c := config.Connection{Name: "x", Host: "127.0.0.1", Port: 1, User: "root", TLS: config.TLSOff}
	if _, err := Open(context.Background(), c, ""); err == nil {
		t.Errorf("closed port must fail")
	}
}

// Cancelling the context must stop the statement on the server too, not only
// on the client (the driver just drops the socket).
func TestCancelKillsServerQuery(t *testing.T) {
	env := testdb.New(t)
	d, err := Open(context.Background(), env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	start := time.Now()
	// SLEEP is blocked by the guard, so call the unguarded runner directly.
	if _, err := d.query(ctx, Limit{}, "SELECT SLEEP(30) AS s"); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if el := time.Since(start); el > 5*time.Second {
		t.Fatalf("cancel took %v", el)
	}
	res, err := d.Query(context.Background(), "SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE 'SELECT SLEEP(30)%'")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 0 {
		t.Fatalf("query still running on the server: %v", res.Rows)
	}
}

// With every pooled connection busy, cancelling one statement must still
// stop it on the server at once: KILL QUERY has its own connection and does
// not wait for a pooled one.
func TestCancelKillsWithBusyPool(t *testing.T) {
	env := testdb.New(t)
	d, err := Open(context.Background(), env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	mon, err := Open(context.Background(), env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer mon.Close()
	running := func(alias string) int {
		res, err := mon.Query(context.Background(), "SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE 'SELECT SLEEP(30) AS "+alias+"%'")
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Rows)
	}

	others, stopOthers := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, alias := range []string{"busy1", "busy2", "busy3"} { // with the one below: the whole pool of 4
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = d.query(others, Limit{}, "SELECT SLEEP(30) AS "+alias) }()
	}
	defer func() { stopOthers(); wg.Wait() }()
	time.Sleep(300 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	start := time.Now()
	if _, err := d.query(ctx, Limit{}, "SELECT SLEEP(30) AS cancelled"); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Errorf("cancel with a busy pool took %v", el)
	}
	if n := running("cancelled"); n != 0 {
		t.Errorf("the cancelled statement still runs on the server")
	}
	if n := running("busy"); n != 3 {
		t.Errorf("the other statements must keep running: %d", n)
	}
}

// With a time limit the server stops a long SELECT by itself.
func TestTimeLimitStopsOnServer(t *testing.T) {
	env := testdb.New(t)
	d, err := OpenWithTimeLimit(context.Background(), env.Reader(), env.ReaderPass, 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	start := time.Now()
	_, err = d.Query(context.Background(), "SELECT COUNT(*) AS n FROM orders a JOIN orders b JOIN users u WHERE a.note <> b.note")
	if err == nil || !strings.Contains(err.Error(), "max_execution_time") {
		t.Fatalf("want the server's time limit error, got %v", err)
	}
	if el := time.Since(start); el > 5*time.Second {
		t.Errorf("stopped after %v", el)
	}
}

// Limit.CellBytes and Limit.Bytes bound what is kept while reading: a value
// is cut at a character boundary, and reading stops once the values kept
// pass the budget (the first row is always kept).
func TestQueryLimitBytes(t *testing.T) {
	env := testdb.New(t)
	d, err := Open(context.Background(), env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	// '€' is 3 bytes: 8000 is not a character boundary
	res, err := d.QueryLimit(ctx, Limit{Rows: 10, CellBytes: 8000}, "SELECT REPEAT('€', 10000) AS v, 'short' AS s")
	if err != nil {
		t.Fatal(err)
	}
	v, short := res.Rows[0][0], res.Rows[0][1]
	if len(v.S) != 7998 || !utf8.ValidString(v.S) || v.Size != 30000 || short.S != "short" || short.Size != 0 {
		t.Fatalf("cell cut: len=%d valid=%v size=%d, short=%+v", len(v.S), utf8.ValidString(v.S), v.Size, short)
	}

	res, err = d.QueryLimit(ctx, Limit{Rows: 1000, CellBytes: 8000, Bytes: 10_000}, "SELECT REPEAT('x', 1000) AS v FROM orders")
	if err != nil || len(res.Rows) != 10 || !res.Truncated || !res.TooBig {
		t.Fatalf("byte budget: rows=%d truncated=%v tooBig=%v err=%v", len(res.Rows), res.Truncated, res.TooBig, err)
	}
	res, err = d.QueryLimit(ctx, Limit{Rows: 5, Bytes: 10}, "SELECT REPEAT('x', 100) AS v FROM orders")
	if err != nil || len(res.Rows) != 1 || !res.TooBig {
		t.Fatalf("the first row is always kept: rows=%d tooBig=%v err=%v", len(res.Rows), res.TooBig, err)
	}
	res, err = d.QueryLimit(ctx, Limit{Rows: 5, Bytes: 1 << 20}, "SELECT id FROM orders")
	if err != nil || len(res.Rows) != 5 || !res.Truncated || res.TooBig {
		t.Fatalf("row limit: rows=%d truncated=%v tooBig=%v err=%v", len(res.Rows), res.Truncated, res.TooBig, err)
	}
}

// QueryLimit must return after maxRows rows and stop the rest of a huge
// result on the server instead of reading it.
func TestQueryLimitStopsEarly(t *testing.T) {
	env := testdb.New(t)
	d, err := Open(context.Background(), env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	res, err := d.QueryLimit(ctx, Limit{Rows: 1000}, "SELECT id FROM orders")
	if err != nil || len(res.Rows) != 1000 || res.Truncated {
		t.Fatalf("exactly maxRows is not truncated: rows=%d truncated=%v err=%v", len(res.Rows), res.Truncated, err)
	}

	start := time.Now()
	// 1000 × 1000 × 200 = 200M rows: reading all of them would take minutes.
	res, err = d.QueryLimit(ctx, Limit{Rows: 10}, "SELECT a.id, b.id AS b, u.id AS u FROM orders a JOIN orders b JOIN users u")
	if err != nil || len(res.Rows) != 10 || !res.Truncated {
		t.Fatalf("rows=%d truncated=%v err=%v", len(res.Rows), res.Truncated, err)
	}
	if el := time.Since(start); el > 5*time.Second {
		t.Fatalf("limit took %v", el)
	}
	if _, err := d.QueryLimit(ctx, Limit{Rows: 5}, "DELETE FROM orders"); !errors.Is(err, ErrNotReadOnly) {
		t.Fatalf("guard must run: %v", err)
	}
	res, err = d.Query(ctx, "SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE 'SELECT a.id, b.id%'")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 0 {
		t.Fatalf("query still running on the server: %v", res.Rows)
	}
}
