# FAQ

**Do I need a read-only MySQL user?**
No. sqldiode stays read-only with any user. A `SELECT`-only user is still recommended: it also covers what no client can block (see [limits](security.md#limits)).

**Why was my query refused?**
The status line says which rule refused it. The usual reasons: a `;` or a comment, a word like `SET` or `INTO` outside a string, or `\'` in a string (write `''`). Only `SELECT` and a few `SHOW` forms are allowed.

**Can I edit data?**
No, and that will not change. Use another client for writes.

**Why does the agent say a table is in another database?**
The connection has a `database`, and MCP keeps the agent inside it. Add a second connection without `database` (or for the other database) and expose it with `sqldiode mcp`.

**Where are my passwords?**
In the OS keyring (Keychain, Secret Service, Credential Manager), never in `connections.yaml`. `sqldiode passwd <name>` sets one.

**It does not connect on a Linux server.**
Without a Secret Service there is no keyring: connections without a password work, saved passwords do not. Use a passwordless local user or run sqldiode where a keyring exists.

**The colors look wrong.**
sqldiode asks the terminal for its background color at start and uses a dark or a light palette to match. Terminals that do not answer get the dark palette. With `NO_COLOR` set (or a terminal without colors) the cursor, the active tab and badges are drawn in reverse video and selected rows are underlined.

**Which MySQL versions work?**
8.0 and newer, including compatible managed services.
