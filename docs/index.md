# sqldiode

**Read-only MySQL browser for the terminal and AI agents. It can't write, even with a write-enabled user.**

A *data diode* is a device that lets data flow in one direction only. sqldiode does the same for MySQL: you, and the AI agents you connect to it, can read a database, and nothing can be written back. Not by a typo, not by a confused agent, not even when the MySQL user is allowed to write.

![sqldiode browsing a MySQL test database; a write attempt is rejected by the read-only guard](assets/demo.gif)

## What you get

- **A fast terminal browser** with vim-style keys: a sidebar tree of connections, databases, tables and columns; tables in tabs; `WHERE` and `ORDER BY` with autocomplete; search with a match count; follow foreign keys; view the `CREATE TABLE`.
- **Several connections at once**, each limited to one database if you want.
- **An MCP server for AI agents** (`sqldiode mcp`): Claude Code, Claude Desktop, Cursor and other MCP clients can list tables, read the schema and run `SELECT`s on the connections you choose. The agent never sees a password.
- **Read-only by construction**: a statement guard, a read-only session on every connection, and tests that throw over a hundred hostile statements at a real MySQL. See the [security model](security.md).

## Quick start

```sh
sqldiode                  # opens the connection form the first time
sqldiode local            # connect straight to a saved connection
claude mcp add sqldiode -- sqldiode mcp         # give an agent read access
```

Next: [install](install.md), then [add a connection](connections.md).
