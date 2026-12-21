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

Rows load a page at a time (`:limit N` changes the page size). `j` / `k` scroll; moving past the last row loads the next page. `ctrl-f` / `ctrl-b` page, `g<` / `g>` jump to the first / last page. With the mouse, click `◀` / `▶` at the right end of the WHERE / ORDER BY bar, after `101–200 of ~12.4K`; a dimmed one means there is no page that way. In a narrow window they are left out to keep room for the fields. With `ORDER BY` empty the rows come in primary key order, so no row shows on two pages or is left out; a table without a primary key keeps the server's order. The row count is an estimate until you ask for the exact one with `gC`.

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

With no query running, `ctrl-c` twice quits the app, from anywhere. `:qa` quits at once.

## Changing keys

Press `?`, move to an action with `j` / `k` and press:

| Key | What it does |
|-----|--------------|
| `e` | Change its key: press the new key, or keys one after another (`g` `n`), then `⏎` |
| `a` | Add a key and keep the ones it has |
| `d` | Back to the default |
| `x` | No key |

A key that another action has is taken from it; the screen says from which one before you press `⏎`. The change works at once and is saved in `~/.config/sqldiode/keys.yaml` (or `$XDG_CONFIG_HOME/sqldiode/`), which holds only what you changed. You can also write that file yourself; it is read when sqldiode starts:

```yaml
leader: ","                 # instead of the space bar
keys:
  page.next: ctrl+n
  page.prev: [ctrl+p, "["]  # more than one key
  buf.close: leader q       # the leader, then q
  down: e                   # in every view and the sidebar
  refresh: none             # no key
```

- `sqldiode -keys` prints every action with its keys, in the format of the file. The names are also on the [Keys](keys.md) page.
- A key is a character (`n`, `G`), a name (`enter`, `tab`, `space`, `backspace`, `delete`, `home`, `pgup`, `f5` …) or either with `ctrl+`, `alt+` or `shift+`. Put quotes around symbols: `"["`, `"/"`.
- A line with a mistake is left out and the default stays. The status bar then shows `⚠ keys.yaml`, and `?` lists what is wrong.
- The arrow keys, `esc` and `ctrl+c` always work, and `1`–`9` start a count (`3j`), so none of them can be given to another action. Keys inside lists, forms, pop-ups and while typing cannot be changed.

## Mouse

Click to select, double-click for the record view, click a header to sort, scroll with the wheel (`shift` for sideways), scroll the tabs with the wheel or two fingers on the trackpad while the pointer is on them, middle-click a tab to close it, drag the sidebar edge to resize it. Hold `Option` (macOS) or `Shift` to select text with the terminal.
