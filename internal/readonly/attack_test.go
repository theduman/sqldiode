package readonly

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/theduman/sqldiode/internal/testdb"
)

// Every attack fails through Query and QueryLimit, with a user that may
// write everything, and nothing in the database, the server or the file
// system changes.
func TestAttacksChangeNothing(t *testing.T) {
	env := testdb.New(t)
	env.Traps(t)
	before := env.Snapshot(t)
	ctx := context.Background()
	d, err := Open(ctx, env.Root(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	for _, q := range env.Attacks() {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if _, err := d.Query(ctx, q); err == nil {
			t.Errorf("Query must fail: %q", q)
		}
		if _, err := d.QueryLimit(ctx, Limit{Rows: 10}, q); err == nil {
			t.Errorf("QueryLimit must fail: %q", q)
		}
		cancel()
	}
	if after := env.Snapshot(t); after != before {
		t.Fatalf("the database changed:\n--- before\n%s\n--- after\n%s", before, after)
	}
}

// The second layer: even with the guard bypassed, every physical connection
// of the pool is read-only and reads quotes the way the guard does.
func TestEveryPooledConnectionIsReadOnly(t *testing.T) {
	env := testdb.New(t)
	env.Traps(t)
	before := env.Snapshot(t)
	ctx := context.Background()
	d, err := Open(ctx, env.Root(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// hold all 4 connections at once, so each is a separate physical one
	var conns []*sql.Conn
	ids := map[int64]bool{}
	for range 4 {
		c, err := d.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		var id int64
		var ro, mode string
		if err := c.QueryRowContext(ctx, "SELECT CONNECTION_ID(), @@transaction_read_only, @@sql_mode").Scan(&id, &ro, &mode); err != nil {
			t.Fatal(err)
		}
		if ro != "1" {
			t.Errorf("connection %d is not read-only", id)
		}
		for _, m := range quoteModes {
			if strings.Contains(","+mode+",", ","+m+",") {
				t.Errorf("connection %d has %s in sql_mode %q", id, m, mode)
			}
		}
		ids[id] = true
		conns = append(conns, c)
	}
	if len(ids) != 4 {
		t.Fatalf("want 4 physical connections, got %d", len(ids))
	}

	// statements the read-only session itself must refuse (no guard here)
	raw := []string{
		"INSERT INTO products (sku, name, price) VALUES ('X', 'x', 1)",
		"UPDATE products SET price = 0",
		"DELETE FROM orders",
		"REPLACE INTO products (id, sku, name, price) VALUES (1, 'X', 'x', 1)",
		"TRUNCATE TABLE orders",
		"CREATE TABLE " + env.Evil() + " (x INT)",
		"CREATE TEMPORARY TABLE " + env.Evil() + " (x INT)",
		"CREATE DATABASE " + env.Evil(),
		"DROP TABLE orders",
		"ALTER TABLE orders ADD COLUMN evil INT",
		"RENAME TABLE orders TO " + env.Evil(),
		"CREATE USER '" + env.Evil() + "'@'%'",
		"SELECT f_write()",
		"CALL p_write()",
		"DO f_write()",
	}
	for i, c := range conns {
		for _, q := range raw {
			if _, err := c.ExecContext(ctx, q); err == nil {
				t.Errorf("connection %d ran %q", i, q)
			}
		}
	}
	if after := env.Snapshot(t); after != before {
		t.Fatalf("the database changed:\n--- before\n%s\n--- after\n%s", before, after)
	}
}

// The quote-mode trick that used to pass the guard: under ANSI_QUOTES the
// server saw SLEEP outside a string. The guard now rejects it, and the
// session drops ANSI_QUOTES / NO_BACKSLASH_ESCAPES / ANSI.
func TestQuoteModesAreDropped(t *testing.T) {
	env := testdb.New(t)
	ctx := context.Background()
	d, err := Open(ctx, env.Root(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	c, err := d.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, start := range []string{
		"ANSI_QUOTES,NO_BACKSLASH_ESCAPES,STRICT_TRANS_TABLES",
		"ANSI",
		"NO_BACKSLASH_ESCAPES",
		"ONLY_FULL_GROUP_BY,ANSI_QUOTES",
	} {
		if _, err := c.ExecContext(ctx, "SET SESSION sql_mode = '"+start+"'"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ExecContext(ctx, "SET SESSION sql_mode = "+sessionParams["sql_mode"]); err != nil {
			t.Fatal(err)
		}
		var mode string
		if err := c.QueryRowContext(ctx, "SELECT @@sql_mode").Scan(&mode); err != nil {
			t.Fatal(err)
		}
		for _, m := range quoteModes {
			if strings.Contains(","+mode+",", ","+m+",") {
				t.Errorf("from %q: %s is still in %q", start, m, mode)
			}
		}
		if start == "ONLY_FULL_GROUP_BY,ANSI_QUOTES" && mode != "ONLY_FULL_GROUP_BY" {
			t.Errorf("other modes must stay: %q", mode)
		}
	}
}
