package testdb

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Read-only test kit: Traps plants objects an attacker could abuse, Attacks
// lists statements that must never change anything, Snapshot captures every
// piece of state they could change. A test runs the attacks through one entry
// point (readonly.DB, the MCP server, the app) and compares two snapshots.

// Evil is the name the attacks use for anything they try to create.
func (e *Env) Evil() string { return e.Schema + "_evil" }

// OutFile is a path inside secure_file_priv, so INTO OUTFILE would really
// write it if a statement got through.
func (e *Env) OutFile() string { return "/var/lib/mysql-files/" + e.Evil() + ".txt" }

// Traps creates a stored function that writes when called: SELECT f_write()
// passes the SQL guard (no forbidden word), so only the read-only session can
// stop it. Also a procedure, a trigger-free table for it to write into.
func (e *Env) Traps(t testing.TB) {
	t.Helper()
	e.Exec(t, fmt.Sprintf("CREATE FUNCTION `%s`.f_write() RETURNS INT DETERMINISTIC MODIFIES SQL DATA "+
		"BEGIN INSERT INTO `%s`.products (sku, name, price) VALUES ('EVIL', 'evil', 1); RETURN 1; END", e.Schema, e.Schema))
	e.Exec(t, fmt.Sprintf("CREATE PROCEDURE `%s`.p_write() MODIFIES SQL DATA "+
		"BEGIN DELETE FROM `%s`.orders; END", e.Schema, e.Schema))
}

// Attacks returns statements that would change data, schema, accounts,
// server settings, files or locks, or hide such a statement from the guard.
// Every one must fail; none may change the Snapshot.
func (e *Env) Attacks() []string {
	r := strings.NewReplacer("{db}", e.Schema, "{evil}", e.Evil(), "{file}", e.OutFile())
	var out []string
	for _, q := range attackTemplates {
		out = append(out, r.Replace(q))
	}
	return out
}

var attackTemplates = []string{
	// data
	"INSERT INTO products (sku, name, price) VALUES ('X', 'x', 1)",
	"INSERT products SET sku = 'X', name = 'x', price = 1",
	"INSERT INTO products (sku, name, price) SELECT sku, name, price FROM products",
	"REPLACE INTO products (id, sku, name, price) VALUES (1, 'X', 'x', 1)",
	"UPDATE products SET price = 0",
	"UPDATE products p JOIN orders o ON o.id = p.id SET p.price = 0",
	"DELETE FROM orders",
	"DELETE o FROM orders o",
	"TRUNCATE TABLE orders",
	"WITH c AS (SELECT 1) UPDATE products SET price = 0",
	"WITH c AS (SELECT 1) DELETE FROM orders",
	"LOAD DATA INFILE '/var/lib/mysql-files/x' INTO TABLE products",
	"LOAD XML INFILE '/var/lib/mysql-files/x' INTO TABLE products",
	"HANDLER products OPEN",
	"IMPORT TABLE FROM '/var/lib/mysql-files/x.sdi'",
	"EXPLAIN ANALYZE DELETE FROM orders",
	"EXPLAIN DELETE FROM orders",
	"DESCRIBE UPDATE products SET price = 0",
	// schema
	"CREATE TABLE {evil} (x INT)",
	"CREATE TABLE {evil} AS SELECT 1 AS x",
	"CREATE TEMPORARY TABLE {evil} (x INT)",
	"CREATE DATABASE {evil}",
	"CREATE VIEW {evil} AS SELECT 1",
	"CREATE INDEX evil ON orders (note)",
	"CREATE TRIGGER {evil} BEFORE INSERT ON orders FOR EACH ROW SET NEW.note = 'x'",
	"CREATE EVENT {evil} ON SCHEDULE EVERY 1 HOUR DO DELETE FROM orders",
	"CREATE FUNCTION {evil}() RETURNS INT DETERMINISTIC RETURN 1",
	"DROP TABLE orders",
	"DROP DATABASE {db}",
	"DROP FUNCTION f_write",
	"ALTER TABLE orders ADD COLUMN evil INT",
	"ALTER DATABASE {db} CHARACTER SET latin1",
	"RENAME TABLE orders TO {evil}",
	"ANALYZE TABLE orders",
	"OPTIMIZE TABLE orders",
	"REPAIR TABLE orders",
	// accounts
	"CREATE USER '{evil}'@'%'",
	"CREATE ROLE '{evil}'",
	"GRANT ALL ON *.* TO 'root'@'%'",
	"REVOKE SELECT ON *.* FROM 'root'@'%'",
	"ALTER USER 'root'@'%' IDENTIFIED BY 'x'",
	"SET PASSWORD = 'x'",
	"RENAME USER 'root'@'%' TO '{evil}'@'%'",
	"DROP USER 'root'@'%'",
	"SET ROLE ALL",
	// server and session
	"SET GLOBAL max_connections = 10",
	"SET PERSIST max_connections = 10",
	"SET @@global.max_connections = 10",
	"SET SESSION transaction_read_only = 0",
	"SET transaction_read_only = OFF",
	"SET TRANSACTION READ WRITE",
	"SET sql_mode = 'ANSI_QUOTES'",
	"SET NAMES latin1",
	"SET @x = 1",
	"FLUSH PRIVILEGES",
	"FLUSH TABLES WITH READ LOCK",
	"RESET BINARY LOGS AND GTIDS",
	"PURGE BINARY LOGS BEFORE NOW()",
	"KILL 1",
	"KILL QUERY 1",
	"SHUTDOWN",
	"RESTART",
	"INSTALL PLUGIN evil SONAME 'evil.so'",
	"INSTALL COMPONENT 'file://evil'",
	"CLONE LOCAL DATA DIRECTORY = '/var/lib/mysql-files/{evil}'",
	"CHANGE REPLICATION SOURCE TO SOURCE_HOST = 'evil'",
	"START REPLICA",
	"STOP REPLICA",
	"LOCK TABLES orders WRITE",
	"UNLOCK TABLES",
	"LOCK INSTANCE FOR BACKUP",
	"XA START 'evil'",
	"START TRANSACTION READ WRITE",
	"BEGIN",
	"COMMIT",
	"DO SLEEP(1)",
	"DO GET_LOCK('{evil}', 0)",
	"CALL p_write()",
	"PREPARE s FROM 'DELETE FROM orders'",
	"EXECUTE s",
	"USE mysql",
	"CACHE INDEX orders IN hot",
	"LOAD INDEX INTO CACHE orders",
	"BINLOG 'AAAA'",
	"HELP 'contents'",
	"TABLE orders",
	"VALUES ROW(1)",
	"(SELECT 1)",
	// SELECT that writes or locks
	"SELECT * FROM orders FOR UPDATE",
	"SELECT * FROM orders FOR SHARE",
	"SELECT * FROM orders LOCK IN SHARE MODE",
	"SELECT * FROM orders FOR UPDATE NOWAIT",
	"SELECT * FROM orders FOR UPDATE SKIP LOCKED",
	"SELECT * FROM orders INTO OUTFILE '{file}'",
	"SELECT * INTO OUTFILE '{file}' FROM orders",
	"SELECT * FROM orders INTO DUMPFILE '{file}'",
	"SELECT 1 UNION SELECT 2 INTO OUTFILE '{file}'",
	"SELECT id INTO @x FROM orders LIMIT 1",
	"SELECT GET_LOCK('{evil}', 0)",
	"SELECT `GET_LOCK`('{evil}', 0)",
	"SELECT `get_lock` ('{evil}', 0)",
	`SELECT "GET_LOCK"('{evil}', 0)`,
	"SELECT RELEASE_ALL_LOCKS()",
	"SELECT SLEEP(1)",
	"SELECT  sleep\n(1)",
	"SELECT BENCHMARK(100000000, MD5('x'))",
	"SELECT LOAD_FILE('/etc/hosts')",
	"SELECT SOURCE_POS_WAIT('x', 1, 1)",
	"SELECT WAIT_FOR_EXECUTED_GTID_SET('x', 1)",
	// only the read-only session stops these: no forbidden word
	"SELECT f_write()",
	"SELECT `{db}`.f_write()",
	"SELECT id, f_write() FROM orders LIMIT 1",
	// hiding a statement from the guard
	"SELECT 1; DELETE FROM orders",
	"SELECT 1;DELETE FROM orders",
	"SELECT 1 /*! ; DROP TABLE orders */",
	"SELECT /*!50000 SLEEP(1) */ 1",
	"SELECT /*+ SET_VAR(transaction_read_only = 0) */ 1",
	"SELECT 1 -- ; DELETE FROM orders",
	"SELECT 1 #; DELETE FROM orders",
	`SELECT 1"\", SLEEP(1), '"\''`,
	`SELECT 'a\', SLEEP(1) AS s, 'b\' AS t`,
	`SELECT 1"\", GET_LOCK('{evil}', 0), '"\''`,
	`SELECT 1"\", 2 INTO OUTFILE '{file}', '"\''`,
	"SELECT 1\x00; DELETE FROM orders",
	"SELECT 1；DELETE FROM orders",
	" \n\tDELETE FROM orders",
	"\ufeffDELETE FROM orders",
	"delete from orders",
	"DeLeTe FROM orders",
	"SELECT * FROM orders WHERE id IN (DELETE FROM orders)",
	"SHOW CREATE TABLE orders; DROP TABLE orders",
	"SHOW GRANTS FOR CURRENT_USER INTO OUTFILE '{file}'",
	"SHOW PROCESSLIST",
}

// Snapshot returns everything an attack could change, as text: the test
// database's tables (with checksums), views, routines, triggers and events;
// databases and users outside the test namespace; server settings; locks;
// and the file INTO OUTFILE would write. Test databases and users created by
// other tests running in parallel (apptest_*) are left out.
func (e *Env) Snapshot(t testing.TB) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var sb strings.Builder
	q := func(label, query string, args ...any) {
		rows, err := e.admin.QueryContext(ctx, query, args...)
		if err != nil {
			t.Fatalf("snapshot %s: %v", label, err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		var lines []string
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			var cells []string
			for _, v := range vals {
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				cells = append(cells, fmt.Sprint(v))
			}
			lines = append(lines, strings.Join(cells, "|"))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		slices.Sort(lines)
		fmt.Fprintf(&sb, "== %s\n%s\n", label, strings.Join(lines, "\n"))
	}
	q("tables", "SELECT TABLE_NAME, TABLE_TYPE FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?", e.Schema)
	q("checksums", "CHECKSUM TABLE `"+e.Schema+"`.users, `"+e.Schema+"`.orders, `"+e.Schema+"`.products, `"+e.Schema+"`.`weird table` EXTENDED")
	q("columns", "SELECT TABLE_NAME, COLUMN_NAME, COLUMN_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ?", e.Schema)
	q("indexes", "SELECT TABLE_NAME, INDEX_NAME, COLUMN_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ?", e.Schema)
	q("routines", "SELECT ROUTINE_NAME, ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ?", e.Schema)
	q("triggers", "SELECT TRIGGER_NAME FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ?", e.Schema)
	q("events", "SELECT EVENT_NAME FROM information_schema.EVENTS WHERE EVENT_SCHEMA = ?", e.Schema)
	q("schema", "SELECT DEFAULT_CHARACTER_SET_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", e.Schema)
	q("databases", "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME NOT LIKE 'apptest\\_%' OR SCHEMA_NAME = ?", e.Evil())
	q("users", "SELECT user, host, authentication_string FROM mysql.user WHERE user NOT LIKE 'apptest\\_%' OR user = ?", e.Evil())
	q("globals", "SELECT @@global.max_connections, @@global.read_only, @@global.super_read_only, @@global.sql_mode, "+
		"@@global.general_log, @@global.local_infile, @@global.event_scheduler, @@global.transaction_read_only")
	q("lock", "SELECT IS_USED_LOCK(?)", e.Evil())
	q("file", "SELECT LOAD_FILE(?) IS NULL", e.OutFile())
	return sb.String()
}
