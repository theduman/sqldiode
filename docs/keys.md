# Keys

<!-- Generated from the help screen by TestKeysDoc (internal/ui/app/keysdoc_test.go). Do not edit by hand. -->

The same list opens in sqldiode with `?`. `␣` is the space bar, the leader key: press it, and a hint shows the keys that can follow. Keys under a section such as *Sidebar* work while that part of the screen has the focus. Keys with a name in the last column can be changed, see [Changing keys](usage.md#changing-keys).

## ␣ Space (leader)

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `␣` | Leader key: starts the keys below | `leader` |
| `␣␣` | Find table | `find` |
| `␣b` | Buffer list (a digit goes to that buffer) | `buffers` |
| `␣c` | Choose connection | `connections` |
| `␣e` | Toggle sidebar | `sidebar.toggle` |
| `␣x` | Close buffer | `buf.close` |
| `␣f` | Edit WHERE (autocomplete) | `where.edit` |
| `␣o` | Edit ORDER BY | `order.edit` |
| `␣F` | Clear WHERE | `where.clear` |
| `␣O` | Clear ORDER BY | `order.clear` |
| `␣r` | Reload table list | `reload` |

## g

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `gt` | Next buffer (with a count: buffer N) | `buf.next` |
| `gT` | Previous buffer | `buf.prev` |
| `gg` | First row of page / Top | `top` |
| `g<` | First page | `page.first` |
| `g>` | Last page (counts rows first if needed) | `page.last` |
| `gf` | Follow FK (new buffer) | `follow` |
| `gd` | Table structure (DDL) | `ddl` |
| `gi` | Indexes | `indexes` |
| `gC` | Exact row count | `count` |

## y — copy

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `yc` | Copy cell | `copy.value` |
| `yy` | Copy row as JSON | `copy.row` |
| `yy` | Copy text | `copy.text` |

## ctrl-w — focus

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `<ctrl+w>h` | Focus: sidebar | `focus.sidebar` |
| `<ctrl+w>l` | Focus: main area | `focus.main` |
| `<ctrl+w>w` | Switch focus | `focus.toggle` |

## General

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `<ctrl+h>` | Focus: sidebar | `focus.sidebar` |
| `<ctrl+l>` | Focus: main area | `focus.main` |
| `L` | Next buffer | `buf.next` |
| `H` | Previous buffer | `buf.prev` |
| `:` | Command line | `command` |
| `?` | Help | `help` |
| `q` | Close buffer / quit | `quit` |
| `<esc>` | Cancel running query / clear search |  |

## Grid · Sidebar · DDL / index buffer

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `j ↓` | Down | `down` |
| `k ↑` | Up | `up` |
| `G` | Last row of page / Bottom | `bottom` |
| `<ctrl+d>` | Half screen down | `half.down` |
| `<ctrl+u>` | Half screen up | `half.up` |

## Grid · DDL / index buffer

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `/` | Search | `search` |
| `n` | Next match | `search.next` |
| `N` | Previous match | `search.prev` |

## Grid

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `h ←` | Left | `left` |
| `l →` | Right | `right` |
| `w` | Next column | `column.next` |
| `b` | Previous column | `column.prev` |
| `0` | First column | `column.first` |
| `$` | Last column | `column.last` |
| `<ctrl+f>` | Next page | `page.next` |
| `<ctrl+b>` | Previous page | `page.prev` |
| `⏎` | Record view | `record` |
| `s` | Sort by this column | `sort.column` |
| `=` | Add to WHERE: column = this value | `filter.value` |
| `K` | Column info + full value | `value.info` |
| `r` | Refresh | `refresh` |

## Sidebar

| Keys | Action | Name in `keys.yaml` |
|------|--------|------|
| `⏎ o` | Open (table → buffer) | `sidebar.open` |
| `l →` | Expand (columns) | `expand` |
| `h ←` | Collapse / parent | `collapse` |
| `x` | Disconnect (on a connection) | `disconnect` |

## Commands

| Keys | Action |
|------|--------|
| `:q` | Close the buffer (quit when none is open) |
| `:qa` | Quit |
| `ctrl-c ctrl-c` | Quit, from anywhere (once: cancel the running query) |
| `:bd` | Close the buffer |
| `:bn  :bp` | Next / previous buffer |
| `:b N` | Go to buffer N |
| `:e table` | Open a table by name |
| `:limit N` | Rows per page |
| `:count` | Exact row count |
| `:conn name` | Connect (without a name: connection list) |
| `:noh` | Clear the search highlight |
| `:h` | This help |

## Connections

| Keys | Action |
|------|--------|
| `␣c` | Connection list (⏎ connects or switches) |
| `ctrl-a` | New connection (in the list) |
| `ctrl-e` | Edit the selected connection (in the list) |
| `ctrl-r` | Delete the selected connection: press twice (in the list) |
| `ctrl-t` | Test the connection without saving (in the form) |
| `ctrl-x` | Disconnect the selected connection (in the list) |
| `esc  ctrl-c` | Cancel the running query (the server stops it too) |

## Mouse

| Keys | Action |
|------|--------|
| `click` | Select |
| `double click` | Record view |
| `click header` | Sort by the column |
| `click ◀ ▶` | Previous / next page |
| `wheel` | Scroll |
| `shift+wheel` | Scroll sideways |
| `middle click tab` | Close the tab |
| `drag sidebar edge` | Resize the sidebar |
| `Option/Shift+drag` | Select text (iTerm2, Ghostty …) |
