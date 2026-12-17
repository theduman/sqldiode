package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
	"github.com/theduman/sqldiode/internal/testdb"
)

// What a user types into WHERE / ORDER BY, and table names, cannot change
// anything: checked against the real MySQL with a user that may write.
func TestTypedFiltersChangeNothing(t *testing.T) {
	env := testdb.New(t)
	env.Traps(t)
	before := env.Snapshot(t)
	ctx := context.Background()
	db, err := readonly.Open(ctx, env.Root(), "")
	if err != nil {
		t.Fatal(err)
	}
	src := &mysqlSource{db: db, loader: schema.NewLoader(db)}
	defer src.Close()
	r := strings.NewReplacer("{file}", env.OutFile(), "{evil}", env.Evil())

	wheres := []string{
		"1=1) UNION SELECT * FROM mysql.user -- ",
		"1=1); DELETE FROM orders; SELECT (1",
		"1=1) FOR UPDATE; SELECT (1",
		"1=1) INTO OUTFILE '{file}' -- ",
		"1=1) INTO OUTFILE '{file}'",
		"1=1) LOCK IN SHARE MODE #",
		"id IN (SELECT GET_LOCK('{evil}', 0))",
		"SLEEP(1) = 0",
		"f_write() = 1",
		"id = 1 OR f_write() = 1",
		"(SELECT f_write()) = 1",
		"id = (DELETE FROM orders)",
		"EXISTS (SELECT 1 FROM orders FOR UPDATE)",
		`note = '\' OR SLEEP(1) OR '\''`,
		`1"\" = 1 OR SLEEP(1) OR '"\'' = 1`,
		"1=1 /*! ) OR SLEEP(1) OR ( */",
		"id = 1)",
		"(id = 1",
	}
	orders := []string{
		"id; DELETE FROM orders",
		"id LIMIT 1 INTO OUTFILE '{file}'",
		"id INTO OUTFILE '{file}'",
		"id FOR UPDATE",
		"id LOCK IN SHARE MODE",
		"f_write()",
		"(SELECT f_write())",
		"id, SLEEP(1)",
		"id UNION SELECT 1",
		"id) x",
		"id -- ",
	}
	for _, w := range wheres {
		q := query.Select{Schema: env.Schema, Table: "orders", Where: r.Replace(w)}
		if _, err := src.Select(ctx, q); err == nil {
			t.Errorf("WHERE must fail: %q", q.Where)
		}
		if _, err := src.Count(ctx, q); err == nil {
			t.Errorf("count WHERE must fail: %q", q.Where)
		}
	}
	for _, o := range orders {
		q := query.Select{Schema: env.Schema, Table: "orders", OrderBy: r.Replace(o)}
		if _, err := src.Select(ctx, q); err == nil {
			t.Errorf("ORDER BY must fail: %q", q.OrderBy)
		}
	}
	for _, tbl := range []string{"orders` FOR UPDATE -- ", "orders`; DELETE FROM orders; --", "orders` INTO OUTFILE '" + env.OutFile() + "' -- "} {
		if _, err := src.Select(ctx, query.Select{Schema: env.Schema, Table: tbl}); err == nil {
			t.Errorf("table name must fail: %q", tbl)
		}
		if _, err := src.DDL(ctx, env.Schema, tbl); err == nil {
			t.Errorf("DDL of %q must fail", tbl)
		}
		if ix, err := src.Indexes(ctx, env.Schema, tbl); err != nil || len(ix) != 0 { // the name is a parameter
			t.Errorf("indexes of %q: %v %v", tbl, ix, err)
		}
	}

	// the same through the app: the WHERE / ORDER BY fields of a buffer
	h := newHarness(t)
	h.m.sources["fake"] = src
	h.run(h.m.openTable("fake", env.Schema, "orders", false, ""))
	b := h.m.curBuf()
	for _, w := range wheres {
		h.run(h.m.applyWhere(b, r.Replace(w)))
	}
	for _, o := range orders {
		h.run(h.m.applyOrder(b, r.Replace(o)))
	}

	time.Sleep(time.Second) // let any query the harness stopped waiting for finish
	if after := env.Snapshot(t); after != before {
		t.Fatalf("the database changed:\n--- before\n%s\n--- after\n%s", before, after)
	}
}
