// Package testdb prepares throw-away test databases on the LOCAL dev MySQL
// (a local Docker container on 127.0.0.1:3306, root without password).
//
// It is the only code that writes to a database, it is only imported from
// _test.go files (enforced by imports_test.go), and it only ever touches
// databases named apptest_<random> plus a matching reader user, all of which
// are dropped in t.Cleanup.
package testdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/theduman/sqldiode/internal/config"
)

const (
	host = "127.0.0.1"
	port = 3306
)

type Env struct {
	Schema     string
	ReaderUser string
	ReaderPass string
	admin      *sql.DB
}

func adminConfig() *mysql.Config {
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(host, fmt.Sprint(port))
	cfg.User = "root"
	cfg.MultiStatements = true
	cfg.Timeout = 3 * time.Second
	cfg.TLSConfig = "preferred"
	return cfg
}

func mustLoopback(t testing.TB) {
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		t.Fatalf("testdb: test host must be loopback, got %s", host)
	}
}

func randSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// New creates apptest_<rand> with seed data and a SELECT-only user. If the
// local MySQL is not reachable the test is skipped with a clear message.
func New(t testing.TB) *Env {
	t.Helper()
	mustLoopback(t)
	connector, err := mysql.NewConnector(adminConfig())
	if err != nil {
		t.Fatal(err)
	}
	admin := sql.OpenDB(connector)
	admin.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := admin.PingContext(ctx); err != nil {
		admin.Close()
		if os.Getenv("SQLDIODE_REQUIRE_DB") != "" { // set in CI: a skip must not pass as green
			t.Fatalf("local MySQL (127.0.0.1:3306) is not reachable and SQLDIODE_REQUIRE_DB is set: %v", err)
		}
		t.Skipf("SKIPPED: local MySQL (127.0.0.1:3306) is not reachable: %v", err)
	}
	suffix := randSuffix()
	e := &Env{
		Schema:     "apptest_" + suffix,
		ReaderUser: "apptest_reader_" + suffix,
		ReaderPass: "pw_" + suffix,
		admin:      admin,
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.ExecContext(ctx, "DROP DATABASE IF EXISTS `"+e.Schema+"`")
		_, _ = admin.ExecContext(ctx, "DROP USER IF EXISTS '"+e.ReaderUser+"'@'%'")
		admin.Close()
	})
	e.Exec(t, fmt.Sprintf("CREATE DATABASE `%s`", e.Schema))
	e.Exec(t, fmt.Sprintf("CREATE USER '%s'@'%%' IDENTIFIED BY '%s'", e.ReaderUser, e.ReaderPass))
	e.Exec(t, fmt.Sprintf("GRANT SELECT ON `%s`.* TO '%s'@'%%'", e.Schema, e.ReaderUser))
	e.Exec(t, strings.ReplaceAll(seedSQL, "{db}", e.Schema))
	return e
}

// Exec runs admin SQL (seed / setup only).
func (e *Env) Exec(t testing.TB, q string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if _, err := e.admin.ExecContext(ctx, q); err != nil {
		t.Fatalf("testdb exec: %v\n%s", err, q)
	}
}

// Root returns a connection definition for root (has write privileges).
func (e *Env) Root() config.Connection {
	return config.Connection{Name: "test-root", Host: host, Port: port, User: "root", Database: e.Schema, TLS: config.TLSPreferred}
}

// Reader returns a connection definition for the SELECT-only user.
func (e *Env) Reader() config.Connection {
	return config.Connection{Name: "test-reader", Host: host, Port: port, User: e.ReaderUser, Database: e.Schema, TLS: config.TLSPreferred}
}

// SeedBig adds orders_big with n rows (used by -tags big tests).
func (e *Env) SeedBig(t testing.TB, n int) {
	t.Helper()
	e.Exec(t, fmt.Sprintf(`
SET SESSION cte_max_recursion_depth = %[2]d;
CREATE TABLE `+"`%[1]s`"+`.orders_big (
  id BIGINT PRIMARY KEY,
  user_id INT NOT NULL,
  status ENUM('new','paid','shipped','cancelled') NOT NULL,
  total DECIMAL(10,2) NULL,
  created_at DATETIME NOT NULL,
  KEY idx_status (status)
);
INSERT INTO `+"`%[1]s`"+`.orders_big
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < %[2]d)
SELECT n, 1 + n %% 200, ELT(1 + n %% 4, 'new','paid','shipped','cancelled'),
       IF(n %% 10 = 0, NULL, (n %% 5000) / 3), '2026-01-01' + INTERVAL n MINUTE
FROM seq;
ANALYZE TABLE `+"`%[1]s`"+`.orders_big;`, e.Schema, n))
}

const seedSQL = `
SET SESSION cte_max_recursion_depth = 100000;
USE ` + "`{db}`" + `;
CREATE TABLE users (
  id INT PRIMARY KEY AUTO_INCREMENT,
  email VARCHAR(200) NOT NULL UNIQUE,
  name VARCHAR(100) NOT NULL,
  bio TEXT NULL,
  avatar VARBINARY(16) NULL,
  created_at DATETIME NOT NULL
);
CREATE TABLE orders (
  id INT PRIMARY KEY AUTO_INCREMENT,
  user_id INT NOT NULL,
  status ENUM('new','paid','shipped','cancelled') NOT NULL,
  total DECIMAL(10,2) NULL,
  note VARCHAR(255) NULL,
  created_at DATETIME NOT NULL,
  KEY idx_status (status),
  CONSTRAINT fk_orders_user FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE TABLE products (
  id INT PRIMARY KEY AUTO_INCREMENT,
  sku VARCHAR(32) NOT NULL,
  name VARCHAR(100) NOT NULL,
  price DECIMAL(10,2) NOT NULL,
  meta JSON NULL
);
CREATE TABLE ` + "`weird table`" + ` (
  ` + "`select`" + ` INT PRIMARY KEY,
  ` + "`we``ird`" + ` VARCHAR(20) NULL
);
INSERT INTO users (email, name, bio, avatar, created_at)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < 200)
SELECT CONCAT('user', n, '@example.com'), CONCAT('User ', n),
       IF(n % 7 = 0, NULL, CONCAT('Line 1\nLine 2 — user ', n)),
       IF(n % 3 = 0, UNHEX('DEADBEEF00FF'), NULL),
       '2026-01-01 09:00:00' + INTERVAL n HOUR
FROM seq;
INSERT INTO orders (user_id, status, total, note, created_at)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < 1000)
SELECT 1 + n % 200, ELT(1 + n % 4, 'new','paid','shipped','cancelled'),
       IF(n % 10 = 0, NULL, (n * 37 % 2000) + 0.5),
       IF(n % 5 = 0, CONCAT('not ', n, ' — 50% discount_code'), NULL),
       '2026-03-01 00:00:00' + INTERVAL n MINUTE
FROM seq;
INSERT INTO products (sku, name, price, meta) VALUES
  ('ABC-1', 'Pen', 12.50, '{"color": "blue", "tags": ["office", "school"]}'),
  ('ABC-2', 'Notebook', 45.00, NULL),
  ('XYZ-9', 'Café bag', 899.90, '{"color": "black"}');
INSERT INTO ` + "`weird table`" + ` VALUES (1, 'a'), (2, NULL);
ANALYZE TABLE users, orders, products;
`
