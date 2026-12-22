# Changelog

All notable changes to this project are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.2.0] - 2026-12-22

- With `ORDER BY` empty, pages follow the primary key (`ORDER BY` its columns, in key order). Without an order MySQL may return the rows of `LIMIT`/`OFFSET` pages in any order, so a row could show on two pages or on none. A typed `ORDER BY` is used as before, and a table without a primary key keeps the server's order.
- The WHERE / ORDER BY bar ends with the row range and `◀` / `▶` buttons, as in mongodiode (`101–200 of ~12.4K   ◀ ▶`): click them for the previous / next page. Paging by scrolling past the last row was easy to miss. A button is dimmed when there is no page that way; in a narrow window they are left out to keep room for the fields.
- Keys can be changed. On the help screen (`?`) press `e` on an action and then its new key; `a` adds a key, `d` goes back to the default, `x` leaves the action without a key. A key that is in use is taken from the other action, and the screen says so first. The changes are saved in `~/.config/sqldiode/keys.yaml`, which can also be written by hand, with another leader key if you like; a line with a mistake is left out and reported. `sqldiode -keys` prints every action with its keys.
- `ctrl+c` quits only when pressed twice: the first one asks for the second. Any other key or a click takes it back. `:q`, `:qa` and `q` still quit at once, and `ctrl+c` still cancels a running query first.
- `gi` opens the table's indexes in a tab, read-only: columns in order (with prefix length, `DESC` and expressions), unique, type, estimated distinct values, and whether the optimizer ignores it (invisible). `/` searches them and `yy` copies the text.
- Fixed: `G` in the DDL buffer stopped one line before the end, so the last line of a long `CREATE TABLE` was never shown.
- The tabs start above the main area instead of at the far left over the sidebar. When they do not fit, scroll them sideways with two fingers on the trackpad or with the mouse wheel while the pointer is on them; switching to a tab scrolls it into view. `+` stays visible at the right.
- Fixed: with no tab open, clicking `+` did nothing.

## [1.1.0] - 2026-12-11

- Fixed: `gf` on a foreign key over several columns filtered the target table on the cursor's column only, so rows that shared just that part matched too. It now matches all columns of the key, from the same row.
- Editing a connection: when the host, port or user changes and the password field is left empty, the saved password is no longer sent to the new target, neither by "test connection" nor after saving (it is removed). The form says so; type the password again, or leave it empty for none.
- The title bar tells a checked certificate from an unchecked one: `TLS ✓` with `verify` / `verify-ca`, a yellow `TLS (unverified)` for a remote connection with `preferred` (encrypted, certificate not checked). Before, both showed the same green `TLS`. The default stays `preferred`.
- MCP: a connection with a `database` refuses `SHOW GRANTS`, which lists the user's other databases. The docs no longer call the database scope an isolation: a view or stored function in the database can return rows of another one (with `SQL SECURITY DEFINER`, even when the MySQL user has no access to it). Use a MySQL user that can read only that database to keep data out of reach.
- MCP: `query` keeps at most 8 KB of a value and about 100 KB of values in total while it reads, and says `truncated_reason: "size"` when it stopped for size (`"rows"` for `max_rows`). Before, every value was read whole into memory (up to 1000 rows of large `TEXT` / `BLOB`) and only cut to 2000 characters afterwards. A cut value now notes its full size in bytes.
- Fixed: cancelling a query (`esc`, or an MCP timeout) while four queries ran on the same connection took 5 seconds and left the statement running on the server, because `KILL QUERY` waited for a free pooled connection. It now has a connection of its own.
- MCP: the server itself stops a `SELECT` after the call timeout (`max_execution_time`), so a statement cannot outlive its call even if `KILL QUERY` fails.
- Security: text from the database can no longer steer the terminal. The record view, column info, DDL, error messages, table and column names and the server version passed escape sequences (hyperlinks, colors, bells) through; the table view missed BEL and C1 controls. All of them are now shown as visible symbols (`␛`, `␇`, …), and the screen drops any escape sequence other than the app's own colors before it is drawn.
- Fixed: when a page or a new filter failed to load, the previous rows stayed on screen (and could be copied) under the new page number or WHERE. They are now cleared and the error is shown.
- Fixed: renaming a connection moved its saved password before writing the file. If writing failed, the connection kept its old name while the password sat under the new one. Now the password is copied first and the old entry removed only after the file is saved.
- Fixed: testing a connection in the form (`ctrl+t`) with an empty port tried port 0 and failed, while the saved connection worked. The test now uses the same defaults as saving (port 3306, TLS `preferred`, `~/` expanded in the CA file).
- Fixed: the quick filter (`=`) keeps a typed `WHERE` in parentheses, so an `OR` written across lines or as `||` no longer binds the new `AND` to only its last part. Quick filters added one after another still form a flat `AND` chain.
- A spinner turns while a query runs, in the tab, in the status bar next to the running time (`⠹ 2.3s · esc: cancel`) and on an empty page while it loads; the sidebar's `loading…` lines spin too. It only redraws while something runs.
- `ctrl+d` / `ctrl+u` in the table and the sidebar now scroll the view by half a screen together with the cursor, like Vim. Before, only the cursor moved and the view followed one line at a time once the cursor reached the edge.
- `␣b` then a digit goes straight to that buffer (`␣b3`: buffer 3), like a leader-key buffer jump in Neovim. The buffer list shows the hint; once a search is typed, digits are part of it.
- Light terminal themes: the colors follow the terminal's background, with a light palette for light backgrounds (dark stays the default when the terminal does not report its background).
- `NO_COLOR` and terminals without colors: the cursor, the active tab and badges are drawn in reverse video and selected rows underlined, so they stay visible without background colors.
- TLS mode `verify-ca`: checks the server certificate against `caFile` but not the host name (like `mysql --ssl-mode=VERIFY_CA`), so servers with MySQL's auto-generated certificate can be verified with their `ca.pem`.
- MCP: an unreachable server no longer makes calls to the other connections wait until the call times out. In the app, listing tables and loading their details stop after 30 seconds with an error instead of loading forever.
- Fixed: a connect still running when its connection was edited, deleted or disconnected came back later and was used with the new settings. The late result is now ignored and the new settings connect.
- Fixed: when saving the connections file failed, a newly typed password stayed in the keyring next to the old settings. The previous password is now put back.
- Built with Go 1.26.12, which fixes three vulnerabilities in `net/http` (GO-2026-7049, GO-2026-7051, GO-2026-7052).

## [1.0.1] - 2026-12-09

- Homebrew: `brew install theduman/tap/sqldiode`.

## [1.0.0] - 2026-12-09

First public release.

- Read-only terminal browser for MySQL with vim-style keys, several connections open at once in a sidebar tree, buffers, search with match count, and mouse support.
- Built-in MCP server (`sqldiode mcp`) that lets AI agents read the configured connections, limited to each connection's database. Only connections with MCP on (`mcp: true`, set in the connection form) are exposed; the connections file is read on every call, so changes apply without restarting the server.
- Passwords are kept in the OS keyring, never in the connections file.
- `ctrl-t` in the connection form tests the connection before it is saved.
- `ctrl-r` (twice) in the connection list deletes a connection and its saved password.
- TLS defaults to `preferred` (encrypted, certificate not checked, like the `mysql` client), so servers with MySQL's auto-generated certificate connect; `verify` checks the certificate.

[1.2.0]: https://github.com/theduman/sqldiode/releases/tag/v1.2.0
[1.1.0]: https://github.com/theduman/sqldiode/releases/tag/v1.1.0
[1.0.1]: https://github.com/theduman/sqldiode/releases/tag/v1.0.1
[1.0.0]: https://github.com/theduman/sqldiode/releases/tag/v1.0.0
