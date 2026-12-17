# Using sqldiode

```sh
sqldiode               # opens the connection list (or the form, the first time)
sqldiode local         # connects straight to "local"
sqldiode -version
```

Press `?` at any time for every key; the same list is on the [Keys](keys.md) page. `␣` below means the space bar, the leader key.

## The screen

| Area | What it shows |
|------|---------------|
| Title bar | Active connection and database, TLS / RW badges, MySQL version |
| Tabs | One tab (buffer) per opened table, above the main area; a spinner (`⠹`) while a query runs |
| Sidebar | Every open connection as a tree: databases → tables (with estimated rows) → columns (type, PK / FK) |
| Main area | The rows of the current tab, with the `WHERE` / `ORDER BY` bar above |
| Status bar | Mode, tab, row range, query time, search term with `[current/total]` |

The mode in the bottom-left corner tells where your keys go: **NORMAL** (keys are commands), **COMMAND** (`:` line), **SEARCH** (`/`), **WHERE** / **ORDER BY** (typing a filter), **POPUP** (a list or help is open). `esc` always returns to NORMAL.

## Opening tables

- `␣␣` opens the table finder. It fuzzy-searches table names in every open connection; `⏎` opens the table in a **new tab**, so the same table can be open several times with different filters.
- In the sidebar, `⏎` on a table opens it, or switches to its tab if it is already open.
- `:e orders` opens a table by name.
- Move between tabs with `H` / `L`, `gt` / `gT`, or the list `␣b` (`␣b3` goes straight to buffer 3); close one with `␣x` or `q`.

## Filtering and sorting

- `␣f` edits the `WHERE` condition, with autocomplete for columns, keywords and enum values. `⏎` applies it.
- `␣o` edits `ORDER BY`; `s` on a column sorts by it.
- `=` on a cell adds `column = value` to the `WHERE`.
- `␣F` / `␣O` clear them.

What you type is checked before it is sent: only a condition or a sort list, no second statement, no comments, no writes. See the [security model](security.md).

## Moving around

Rows load a page at a time (`:limit N` changes the page size). `j` / `k` scroll; moving past the last row loads the next page. `ctrl-f` / `ctrl-b` page, `g<` / `g>` jump to the first / last page. The row count is an estimate until you ask for the exact one with `gC`.

## Looking closer

| Key | Does |
|-----|------|
| `⏎` | Record view: the current row as a vertical list |
| `K` | Column info (type, null, default, key) and the full value |
| `gf` | Follow the foreign key under the cursor to the referenced row, in a new tab |
| `gd` | The table's `CREATE TABLE` |
| `gi` | The table's indexes: columns (prefix length, `DESC`, expressions), unique, type, cardinality, invisible, comment |
| `yc` / `yy` | Copy the cell / the row as JSON |

## Search

`/` searches the loaded page, in the grid and in the `CREATE TABLE` and index views. Matches light up while you type; `n` / `N` jump to the next / previous one, and the status bar shows `/term [3/12]`. `esc` or `:noh` clears it.

## Long queries

A query runs until the server finishes it. `esc` (or `ctrl-c`) cancels it, and the statement is stopped on the server with `KILL QUERY`, not just abandoned.

## Mouse

Click to select, double-click for the record view, click a header to sort, scroll with the wheel (`shift` for sideways), scroll the tabs with the wheel or two fingers on the trackpad while the pointer is on them, middle-click a tab to close it, drag the sidebar edge to resize it. Hold `Option` (macOS) or `Shift` to select text with the terminal.
