<h1 align="center"><img alt="sqldiode" src="docs/assets/logo.svg" height="80"></h1>

**Read-only MySQL browser for the terminal and AI agents. It can't write, even with a write-enabled user.** Like a data diode, which lets data flow in one direction only, sqldiode lets you and your agents read a database and never write to it.

📖 **Documentation: https://theduman.github.io/sqldiode/**

![sqldiode browsing a MySQL test database; a write attempt is rejected by the read-only guard](docs/assets/demo.gif)

A read-only terminal browser for MySQL 8+, with vim-style keys. It cannot write: every statement passes a SELECT/SHOW-only guard and runs in a read-only session. The same connections can be handed to AI agents through a built-in MCP server.

## Install

Runs on macOS, Linux and Windows. Passwords are kept in the OS keyring: the macOS Keychain, the Secret Service (GNOME Keyring, KWallet) on Linux, the Credential Manager on Windows. On a Linux machine without a Secret Service (servers, containers) only connections without a password work.

With Homebrew:

```sh
brew install theduman/tap/sqldiode
```

Prebuilt binaries for every platform are on the [releases page](https://github.com/theduman/sqldiode/releases).

From source (Go 1.26 or newer; the patched toolchain pinned in `go.mod` is fetched automatically):

```sh
git clone https://github.com/theduman/sqldiode && cd sqldiode
go build -o ~/go/bin/sqldiode ./cmd/sqldiode   # any directory on your PATH works
sqldiode -version
```

## Connections

`~/.config/sqldiode/connections.yaml`. Without this file the app connects nowhere: it starts in the new-connection form, and saving the form creates the file.

Example:

```yaml
connections:
  - name: local
    host: 127.0.0.1
    port: 3306
    user: reader
    database: shop          # optional: only this database is listed
  - name: prod-replica
    host: db-replica.example.com
    user: readonly_user
    tls: verify             # off | preferred (default) | verify | verify-ca
```

Passwords are never stored in the file:

```sh
sqldiode passwd prod-replica   # saves it to the OS keyring
```

Connections can also be added and edited in the app (`␣c`, then `ctrl-a` / `ctrl-e`).

Several connections can be open at once. Each one is a root of the sidebar tree, with its databases and tables under it. To disconnect, press `ctrl-x` on it in the `␣c` picker, or `x` on it in the sidebar; only its own tabs close. The table finder (`␣␣`) searches the names in every open connection (not the connection or database name).

## Usage

```sh
sqldiode                # pick a connection in the app
sqldiode prod-replica   # connect directly
```

Press `?` in the app for all keys.

## MCP server for AI agents

`sqldiode mcp` lets an AI agent (Claude Code, Claude Desktop, Cursor …) explore a database and run read-only queries, using the connections and saved passwords above. The agent never sees a password.

### Setup

Turn MCP on for each connection the agent may use (`MCP` in the connection form, or `mcp: true` in `connections.yaml`); the others are not exposed:

```sh
claude mcp add sqldiode -- ~/go/bin/sqldiode mcp
```

Other MCP clients (Claude Desktop, Cursor):

```json
{
  "mcpServers": {
    "sqldiode": {
      "command": "/Users/you/go/bin/sqldiode",
      "args": ["mcp"]
    }
  }
}
```

The connections file is read on every tool call, so connections you add or turn MCP on for in the app are available right away. `sqldiode mcp local prod-replica` exposes exactly the named connections instead.

Options go before the connection names: `sqldiode mcp -timeout 60s`. Use `-config <file>` before `mcp` for another connections file.

When an agent connects, the server tells it which connections exist and how to use the tools, so a plain question ("how many orders per status?") is enough; the agent does not need to be told to use sqldiode.

The tools are read-only, so you can let Claude Code use them without asking each time. Add this to `~/.claude/settings.json`:

```json
{ "permissions": { "allow": ["mcp__sqldiode"] } }
```

### Tools

| Tool | What it does |
|------|--------------|
| `list_connections` | The exposed connections (name, host, user, database) |
| `list_tables` | Tables and views with estimated row counts |
| `describe_table` | `SHOW CREATE TABLE` |
| `query` | One `SELECT` (or `SHOW CREATE TABLE/VIEW`, `SHOW GRANTS`) |

### Read-only, even with a user that can write

The agent can send any SQL text, so the server checks every statement before it reaches MySQL:

- Only a single `SELECT` or an allowed `SHOW` is accepted.
- These are rejected: writes, DDL, `SET`, `CALL`, `LOCK`, `FOR UPDATE`, `INTO OUTFILE`, `LOAD_FILE`, `SLEEP`, `;`, and comments.
- `SET SESSION transaction_read_only = 0` is rejected too, so the agent cannot turn off the read-only session.
- Underneath, every connection is opened with `transaction_read_only = 1`. That also stops stored functions that write (`SELECT f()`).
- A backslash right before a quote inside a string (`'it\'s'`) is rejected; write `'it''s'`. Servers with `ANSI_QUOTES` or `NO_BACKSLASH_ESCAPES` read such a string differently, which could hide a word from the check. Every connection also turns those two modes off for its own session.
- Tests run 133 hostile statements (writes, DDL, accounts, server settings, `INTO OUTFILE`, locks, comment and quote tricks) through every entry point against a real MySQL as root, and compare checksums of data, schema, users, settings, locks and files before and after.

A SELECT-only MySQL user is still the strongest protection when you can get one: for example, a loadable function (UDF) installed on the server could do anything when called, and only privileges can stop that.

### Limits

- `query` returns 100 rows by default and at most 1000 (`max_rows`), and about 100 KB of values. When there is more, the result says `truncated: true` (with `truncated_reason`: `rows` or `size`) and the rest of the statement is stopped on the server instead of being read.
- Each tool call times out after 30 s (`-timeout`). When it does, the statement is stopped on the server with `KILL QUERY`.
- Values longer than 2000 characters are cut.
- A connection with a `database` stays inside it in every tool. `query` refuses any `other_db.table` name, including `mysql`, `information_schema`, `performance_schema` and `sys`. Unqualified names always mean the connection's database, and `USE` is rejected. A table alias that has the same name as a database is refused too; use another alias. `SHOW GRANTS` is refused, since it names other databases. A connection without a `database` can read everything the MySQL user can. This keeps the agent from wandering into other databases by mistake; it is not an access control. A view or a stored function in the database can return rows of another one (with `SQL SECURITY DEFINER`, even when the MySQL user has no access to it). To really keep data out of reach, use a MySQL user that can read only that database, and check its `DEFINER` views and functions.
- Everything the agent reads is sent to its model provider. Expose only connections whose data may leave your machine.

## License

MIT, see [LICENSE](LICENSE). Contributions: [CONTRIBUTING.md](CONTRIBUTING.md). Security reports: [SECURITY.md](SECURITY.md).
