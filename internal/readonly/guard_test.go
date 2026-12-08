package readonly

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckSQLAllows(t *testing.T) {
	ok := []string{
		"SELECT 1",
		"  select `id`, `name` FROM `shop`.`users` WHERE `id` = ? LIMIT 100 OFFSET 0",
		"SELECT `update`, `delete` FROM `t`",      // quoted identifiers named like keywords
		"SELECT * FROM `we;ird` WHERE `a` LIKE ?", // ';' inside an identifier
		"SELECT 'it''s; DROP TABLE x' AS s",       // ';' and keywords inside a string
		"SELECT `a``b` FROM t",                    // doubled backtick
		"SHOW GRANTS",
		"SHOW CREATE TABLE `shop`.`orders`",
		"SELECT @@transaction_read_only",
		"SELECT COUNT(*) FROM `t` WHERE `x` IS NULL",
		"SELECT `sleep`, `load_file` FROM t", // columns with those names, not calls
		"SELECT 'LOAD_FILE(x)' AS s",
		`SELECT 'a\\' AS s`,          // escaped backslash at the end of a string
		`SELECT 'a\nb', "c\td" AS s`, // backslash before another character
		`SELECT 'a\\''b' AS s`,       // escaped backslash, then a doubled quote
	}
	for _, q := range ok {
		if err := CheckSQL(q); err != nil {
			t.Errorf("should allow %q: %v", q, err)
		}
	}
}

func TestCheckSQLRejects(t *testing.T) {
	bad := []string{
		"",
		"INSERT INTO t VALUES (1)",
		"update t set a=1",
		"DELETE FROM t",
		"select 1; delete from t",
		"SELECT 1;",
		"/* x */ DELETE FROM t",
		"SELECT 1 -- x",
		"SELECT 1 # x",
		"SELECT /*+ MAX_EXECUTION_TIME(1) */ 1",
		"SELECT * FROM t FOR UPDATE",
		"SELECT LOAD_FILE('/etc/passwd')",
		"SELECT  load_file\n('/etc/passwd')",
		"SELECT `LOAD_FILE`('/etc/passwd')", // MySQL calls quoted built-ins too
		"SELECT `sleep` (5)",
		"SELECT `GET_LOCK`('x', 0)",
		`SELECT "BENCHMARK"(1000000, 1)`,
		"SELECT * FROM t LOCK IN SHARE MODE",
		"SELECT * FROM t FOR SHARE",
		"SELECT * INTO OUTFILE '/tmp/x' FROM t",
		"SELECT a INTO @v FROM t",
		"SELECT SLEEP(100)",
		"SELECT GET_LOCK('x', 10)",
		"SHOW DATABASES",
		"SHOW CREATE USER root",
		"EXPLAIN ANALYZE SELECT 1",
		"WITH x AS (SELECT 1) DELETE FROM t",
		"SELECT 'unterminated",
		"SELECT `unterminated",
		"SET SESSION transaction_read_only = 0",
		"CALL p()",
		"START TRANSACTION",
		"(SELECT 1)", // must start with the keyword itself
		// a backslash before the quote: read differently under ANSI_QUOTES / NO_BACKSLASH_ESCAPES
		`SELECT 1"\", SLEEP(1), '"\''`,
		`SELECT 'a\', SLEEP(1) AS s, 'b\' AS t`,
		`SELECT 1"\", 2 INTO OUTFILE '/tmp/x', '"\''`,
		`SELECT 'it\'s'`,
		// replication waits
		"SELECT SOURCE_POS_WAIT('x', 1, 1)",
		"SELECT `MASTER_POS_WAIT`('x', 1)",
		"SELECT WAIT_FOR_EXECUTED_GTID_SET('x', 1)",
	}
	for _, q := range bad {
		err := CheckSQL(q)
		if err == nil {
			t.Errorf("should reject %q", q)
			continue
		}
		if !errors.Is(err, ErrNotReadOnly) {
			t.Errorf("%q: error should wrap ErrNotReadOnly: %v", q, err)
		}
	}
}

func TestCheckFragment(t *testing.T) {
	okWhere := []string{
		"status = 'paid' AND total > 100",
		"name LIKE '%set%' OR note IS NULL",
		"`update` = 1",
		"user_id IN (SELECT id FROM users WHERE name LIKE 'a%')",
		"created_at > NOW() - INTERVAL 7 DAY",
		"note = 'a) OR (1'",
	}
	for _, f := range okWhere {
		if err := CheckFragment(f, false); err != nil {
			t.Errorf("WHERE should allow %q: %v", f, err)
		}
	}
	badWhere := []string{
		"1) UNION SELECT user FROM mysql.user WHERE (1",
		"1; DELETE FROM t",
		"1 -- x",
		"1 /* x */",
		"id = 1 FOR UPDATE",
		"(id = 1",
		"id = SLEEP(10)",
		"id = 'x",
		"id IN (SELECT 1 INTO @v)",
	}
	for _, f := range badWhere {
		if err := CheckFragment(f, false); err == nil {
			t.Errorf("WHERE should reject %q", f)
		}
	}
	if err := CheckFragment("status DESC, id", true); err != nil {
		t.Errorf("ORDER BY: %v", err)
	}
	for _, f := range []string{"id LIMIT 1", "id UNION SELECT 1", "(SELECT 1)", "id; DROP TABLE x"} {
		if err := CheckFragment(f, true); err == nil {
			t.Errorf("ORDER BY should reject %q", f)
		}
	}
}

func TestQualifiers(t *testing.T) {
	cases := map[string]string{
		"SELECT 1":                                           "",
		"SELECT * FROM orders":                               "",
		"SELECT * FROM shop.orders":                          "shop",
		"SELECT o.id FROM orders o":                          "o",
		"SELECT * FROM `my db` . `orders`":                   "my db",
		"SELECT * FROM `a``b`.t":                             "a`b",
		`SELECT * FROM "crm".leads`:                          "crm",
		"SELECT x FROM crm . leads JOIN shop.orders.id":      "crm,shop",
		"SELECT 'crm.leads', `col.name` FROM t":              "",
		"SELECT a.b.c FROM t":                                "a",
		"SELECT 1.5 FROM t":                                  "1",
		"SELECT * FROM t WHERE x IN (SELECT y FROM crm.z)":   "crm",
		"SELECT information_schema.TABLES.TABLE_NAME FROM t": "information_schema",
	}
	for q, want := range cases {
		got, err := Qualifiers(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if s := strings.Join(got, ","); s != want {
			t.Errorf("%s: got %q, want %q", q, s, want)
		}
	}
}
