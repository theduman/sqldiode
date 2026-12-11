# MCP for AI agents

`sqldiode mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server. It lets an AI agent explore your databases and run read-only queries through the same connections and saved passwords you use in the app. The agent never sees a password.

## Setup

Turn **MCP** on for each connection the agent may use: open the connection form (`ctrl-e` in the connection picker) and set `MCP` to `on`, or add `mcp: true` to it in `connections.yaml`. Connections with MCP off are not exposed.

=== "Claude Code"

    ```sh
    claude mcp add -s user sqldiode -- sqldiode mcp
    ```

    `-s user` makes it available in every project. Check it with `claude mcp list`.

=== "Claude Desktop / Cursor / others"

    ```json
    {
      "mcpServers": {
        "sqldiode": {
          "command": "/usr/local/bin/sqldiode",
          "args": ["mcp"]
        }
      }
    }
    ```

    Use the full path to the binary; these apps do not always see your shell's `PATH`.

The connections file is read again on every tool call: a connection you add, change or turn MCP on for in the app is available to the agent right away, without registering the server again or restarting the agent.

To expose fixed connections instead, name them: `sqldiode mcp local prod-replica` exposes exactly those, whatever their MCP setting.

Options go before the connection names: `sqldiode mcp -timeout 60s`. `-config <file>` goes before `mcp`.

## Asking questions

When an agent connects, the server tells it what it is for, which connections exist and how far each one reaches. A plain question is enough:

> How many orders per status were placed last week?

The agent lists the tables, reads the schema of the ones it needs and writes the `SELECT` itself.

## Tools

| Tool | Input | Returns |
|------|-------|---------|
| `list_connections` | — | The exposed connections: name, host, port, user, database |
| `list_tables` | `connection`, optional `database` | Tables and views with estimated row counts |
| `describe_table` | `connection`, `table`, optional `database` | The `CREATE TABLE` (columns, keys, indexes, foreign keys) |
| `query` | `connection`, `sql`, optional `max_rows` | Columns and rows (values as text, `null` for SQL NULL, binary as hex), `truncated`, `truncated_reason`, `elapsed_ms` |

`query` accepts one `SELECT`, `SHOW CREATE TABLE`, `SHOW CREATE VIEW` or `SHOW GRANTS`. Everything else is refused before it reaches MySQL. All tools are marked read-only for the client.

## Skipping the permission prompt (Claude Code)

The tools cannot change anything, so you can let Claude Code use them without asking each time:

```json title="~/.claude/settings.json"
{ "permissions": { "allow": ["mcp__sqldiode"] } }
```

Or answer *Yes, and don't ask again* the first time each tool is used.

!!! note "Only for data that may reach the model"
    Without the prompt, every result goes to the model provider unseen. Do this only for connections whose data may leave your machine, and connect them with a read-only database user. To keep tables or columns out entirely, use a MySQL user without `SELECT` on them: the server enforces that, whatever the agent asks.

## Limits

- `query` returns 100 rows by default and at most 1000 (`max_rows`), and about 100 KB of values (about what an MCP client accepts as one result). When there is more, the result says `truncated: true` with `truncated_reason` `rows` or `size`, and the rest of the statement is stopped on the server instead of being read. The limits apply while rows are read, so a table with large `TEXT` / `BLOB` columns does not fill the memory first.
- Each call stops after 30 seconds (`-timeout`); the statement is stopped on the server with `KILL QUERY`. The server also stops any `SELECT` after the same time by itself (`max_execution_time`), in case the `KILL QUERY` does not get through.
- Values longer than 2000 characters are cut, with a note of their full size in bytes.
- A connection with a `database` stays inside it in every tool. `query` refuses any `other_db.table` name, including `mysql`, `information_schema`, `performance_schema` and `sys`, and `USE` is refused. An alias with the same name as a database is refused too; use another alias. `SHOW GRANTS` is refused, since it names other databases. A connection without a `database` reads everything its MySQL user can.

!!! note "The database scope is not an access control"
    It keeps the agent from wandering into other databases by mistake. A view or a stored function in the database can still return rows of another one: with `SQL SECURITY DEFINER` it runs with its creator's privileges, even when the connection's MySQL user has no access to the other database. To really keep data out of reach, use a MySQL user that can read only that database, and check its `DEFINER` views and functions.

!!! warning "Your data goes to the model provider"
    Everything the agent reads is sent to the company that runs the model. Expose only connections whose data may leave your machine, and prefer a connection limited to one database.
