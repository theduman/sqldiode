# Keys

<!-- Generated from the help screen by TestKeysDoc (internal/ui/app/keysdoc_test.go). Do not edit by hand. -->

The same list opens in sqldiode with `?`. `␣` is the space bar, the leader key: press it, and a hint shows the keys that can follow. Keys under a section such as *Sidebar* work while that part of the screen has the focus.

## ␣ Space (leader)

| Keys | Action |
|------|--------|
| `␣␣` | Find table |
| `␣b` | Buffer list (␣bN: buffer N) |
| `␣c` | Choose connection |
| `␣e` | Toggle sidebar |
| `␣x` | Close buffer |
| `␣f` | Edit WHERE (autocomplete) |
| `␣o` | Edit ORDER BY |
| `␣F` | Clear WHERE |
| `␣O` | Clear ORDER BY |
| `␣r` | Reload table list |

## g

| Keys | Action |
|------|--------|
| `gt` | Next buffer (Ngt: buffer N) |
| `gT` | Previous buffer |
| `gg` | First row of page / Top |
| `g<` | First page |
| `g>` | Last page (counts rows first if needed) |
| `gf` | Follow FK (new buffer) |
| `gd` | Table structure (DDL) |
| `gi` | Indexes |
| `gC` | Exact row count |

## y — copy

| Keys | Action |
|------|--------|
| `yc` | Copy cell |
| `yy` | Copy row as JSON / Copy text |

## ctrl-w — focus

| Keys | Action |
|------|--------|
| `<ctrl+w>h` | Focus: sidebar |
| `<ctrl+w>l` | Focus: main area |
| `<ctrl+w>w` | Switch focus |

## General

| Keys | Action |
|------|--------|
| `<ctrl+h>` | Focus: sidebar |
| `<ctrl+l>` | Focus: main area |
| `L` | Next buffer |
| `H` | Previous buffer |
| `:` | Command line |
| `?` | Help |
| `q` | Close buffer / quit |
| `<esc>` | Cancel running query / clear search |

## Grid · DDL / index buffer

| Keys | Action |
|------|--------|
| `/` | Search page |
| `n` | Next match |
| `N` | Previous match |

## Grid

| Keys | Action |
|------|--------|
| `h ←` | Left |
| `j ↓` | Down |
| `k ↑` | Up |
| `l →` | Right |
| `w` | Next column |
| `b` | Previous column |
| `0` | First column |
| `$` | Last column |
| `G` | Last row of page |
| `<ctrl+d>` | Half screen down |
| `<ctrl+u>` | Half screen up |
| `<ctrl+f>` | Next page |
| `<ctrl+b>` | Previous page |
| `⏎` | Record view |
| `s` | Sort by this column |
| `=` | Add to WHERE: column = this value |
| `K` | Column info + full value |
| `r` | Refresh |

## Sidebar

| Keys | Action |
|------|--------|
| `j ↓` | Down |
| `k ↑` | Up |
| `⏎` | Open (table → buffer) |
| `o` | Open |
| `l` | Expand (columns) |
| `→` | Expand |
| `h` | Collapse / parent |
| `←` | Collapse |
| `G` | Bottom |
| `<ctrl+d>` | Half screen down |
| `<ctrl+u>` | Half screen up |
| `x` | Disconnect (on a connection) |

## DDL / index buffer

| Keys | Action |
|------|--------|
| `j ↓` | Down |
| `k ↑` | Up |
| `<ctrl+d>` | Half screen down |
| `<ctrl+u>` | Half screen up |
| `G` | Bottom |

## Commands

| Keys | Action |
|------|--------|
| `:q` | Close the buffer (quit when none is open) |
| `:qa` | Quit |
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
| `wheel` | Scroll |
| `shift+wheel` | Scroll sideways |
| `middle click tab` | Close the tab |
| `drag sidebar edge` | Resize the sidebar |
| `Option/Shift+drag` | Select text (iTerm2, Ghostty …) |
