package readonly

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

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
	if _, err := d.query(ctx, 0, "SELECT SLEEP(30) AS s"); !errors.Is(err, context.Canceled) {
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

	res, err := d.QueryLimit(ctx, 1000, "SELECT id FROM orders")
	if err != nil || len(res.Rows) != 1000 || res.Truncated {
		t.Fatalf("exactly maxRows is not truncated: rows=%d truncated=%v err=%v", len(res.Rows), res.Truncated, err)
	}

	start := time.Now()
	// 1000 × 1000 × 200 = 200M rows: reading all of them would take minutes.
	res, err = d.QueryLimit(ctx, 10, "SELECT a.id, b.id AS b, u.id AS u FROM orders a JOIN orders b JOIN users u")
	if err != nil || len(res.Rows) != 10 || !res.Truncated {
		t.Fatalf("rows=%d truncated=%v err=%v", len(res.Rows), res.Truncated, err)
	}
	if el := time.Since(start); el > 5*time.Second {
		t.Fatalf("limit took %v", el)
	}
	if _, err := d.QueryLimit(ctx, 5, "DELETE FROM orders"); !errors.Is(err, ErrNotReadOnly) {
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
