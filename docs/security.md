# Security model

sqldiode promises one thing above all: **it cannot change a database**, from the app or through MCP, even when the MySQL user could. This page explains how, and where the limits are.

## Layers

1. **Statement guard.** Every statement passes `CheckSQL` before it is sent. It accepts a single `SELECT`, or `SHOW CREATE TABLE` / `SHOW CREATE VIEW` / `SHOW GRANTS`, and rejects:
    - any second statement (`;`) and every kind of comment, including MySQL's executable `/*! … */` comments and optimizer hints;
    - write and lock words anywhere outside a string: `INSERT`, `UPDATE`, `DELETE`, `REPLACE`, DDL, `SET`, `CALL`, `DO`, `LOCK`, `FOR UPDATE` / `FOR SHARE`, `INTO OUTFILE` / `DUMPFILE`, `PREPARE` / `EXECUTE`, transactions, `KILL`, `SHUTDOWN` …;
    - functions with side effects, also when written as a quoted name (`` `SLEEP`(5) ``): `SLEEP`, `BENCHMARK`, `GET_LOCK`, `RELEASE_LOCK`, `LOAD_FILE`, replication waits;
    - a backslash right before a quote inside a string (write `''` instead), because servers with `ANSI_QUOTES` or `NO_BACKSLASH_ESCAPES` read such strings differently from the guard.
2. **Typed filters.** What you type into `WHERE` / `ORDER BY` is checked on its own (balanced parentheses, no clause that could end the statement) and the full statement is checked again.
3. **Read-only session.** Every connection in the pool is opened with `transaction_read_only = 1`. MySQL itself then refuses writes, DDL and account changes, and stored functions that write (`SELECT f()` where `f` inserts rows). Each connection also drops `ANSI_QUOTES` and `NO_BACKSLASH_ESCAPES` from its session, so the server reads quotes exactly like the guard; sqldiode refuses to work if that did not happen.
4. **Database scope (MCP).** A connection with a `database` cannot name any other database in a query, and `SHOW GRANTS` is refused. This guards against mistakes, not against the data itself: a view or stored function in the database can return rows of another one (see Limits).
5. **One gate in the code.** Only one package can talk to MySQL, and every statement in it goes through the guard; tests check the code itself for this.
6. **Terminal safety.** Values, names, DDL and error messages come from the database and could hold escape sequences (colors, hyperlinks, clipboard writes, screen clears) or other control characters. The app shows them as visible symbols (`␛`, `␇`, …) instead of passing them to the terminal, and drops any escape sequence other than its own colors from the screen before it is drawn.

## Tested against a real server

The test suite runs 133 hostile statements (writes, DDL, accounts, server settings, files, locks, comment and quote tricks) through every entry point — the app, typed filters and every MCP tool — against a real MySQL as `root`. It compares a snapshot of data checksums, schema, routines, users, server settings, locks and files before and after. A second test bypasses the guard entirely and checks that each pooled connection still refuses to write.

## Limits

- The read-only session does not stop `SET GLOBAL`, `GET_LOCK`, `KILL` or `INTO OUTFILE`; only the guard does.
- A loadable function (UDF) installed on the server could do anything when called. Only privileges stop that.
- The database scope only looks at the names in a query. A view or stored function in the allowed database can read another database; with `SQL SECURITY DEFINER` it uses its creator's privileges, so even the connection's MySQL user does not need access. Keep data out of reach with the user's privileges and by checking `DEFINER` objects.
- So a **MySQL user with only `SELECT`** is still the strongest protection. sqldiode shows `⚠ RW user` when the user can write.
- Queries can still be heavy. In the app nothing stops a long query except you (`esc`) or the server's own limits; through MCP each call stops after 30 seconds.

## Reporting a problem

A way to write through sqldiode is a security bug. Please report it privately: **Security → Report a vulnerability** on the [repository](https://github.com/theduman/sqldiode/security). See [SECURITY.md](https://github.com/theduman/sqldiode/blob/main/SECURITY.md).
