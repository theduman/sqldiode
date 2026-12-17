package app

import "github.com/theduman/sqldiode/internal/tuikit/keys"

const (
	ctxGrid    = "grid"
	ctxSidebar = "sidebar"
	ctxText    = "text" // DDL and index buffers
)

// actionNames are the names in the keys file (keys.yaml) of the actions that
// are not called by their own name there. Actions that do the same in
// different places share one, and their keys change together. Renaming one
// breaks the files of users who changed it.
var actionNames = map[string]string{
	"picker.tables": "find", "picker.buffers": "buffers", "picker.conns": "connections", "tables.reload": "reload",
	"cmdline": "command", "esc": "cancel",
	"move.left": "left", "move.down": "down", "move.up": "up", "move.right": "right",
	"text.down": "down", "text.up": "up",
	"tree.down": "down", "tree.up": "up", "tree.expand": "expand", "tree.collapse": "collapse",
	"tree.open": "sidebar.open", "tree.disconnect": "disconnect",
	"row.first": "top", "text.top": "top", "tree.top": "top",
	"row.last": "bottom", "text.bottom": "bottom", "tree.bottom": "bottom",
	"text.halfdown": "half.down", "tree.halfdown": "half.down", "text.halfup": "half.up", "tree.halfup": "half.up",
	"col.next": "column.next", "col.prev": "column.prev", "col.first": "column.first", "col.last": "column.last",
	"sort": "sort.column", "filter.quick": "filter.value", "count.exact": "count",
	"fk.follow": "follow", "col.info": "value.info",
	"yank.cell": "copy.value", "yank.row": "copy.row", "yank.text": "copy.text",
}

// DefaultKeymap is the keymap without the user's changes.
func DefaultKeymap() *keys.Map {
	bs := defaultBindings()
	for i, b := range bs {
		if b.Name == "" {
			bs[i].Name = actionNames[b.Action]
		}
		// the arrows and esc always work, so that nobody locks themselves out
		switch b.Keys[0] {
		case "left", "right", "up", "down", "esc":
			bs[i].Fixed = true
		}
	}
	return keys.NewMap(bs...)
}

func defaultBindings() []keys.Binding {
	b := keys.B
	return []keys.Binding{
		// global
		b("space space", "picker.tables", "Find table", ""),
		b("space b", "picker.buffers", "Buffer list (a digit goes to that buffer)", ""),
		b("space c", "picker.conns", "Choose connection", ""),
		b("space e", "sidebar.toggle", "Toggle sidebar", ""),
		b("space x", "buf.close", "Close buffer", ""),
		b("space f", "where.edit", "Edit WHERE (autocomplete)", ""),
		b("space o", "order.edit", "Edit ORDER BY", ""),
		b("space F", "where.clear", "Clear WHERE", ""),
		b("space O", "order.clear", "Clear ORDER BY", ""),
		b("space r", "tables.reload", "Reload table list", ""),
		b("ctrl+w h", "focus.sidebar", "Focus: sidebar", ""),
		b("ctrl+w l", "focus.main", "Focus: main area", ""),
		b("ctrl+w w", "focus.toggle", "Switch focus", ""),
		b("ctrl+h", "focus.sidebar", "Focus: sidebar", ""),
		b("ctrl+l", "focus.main", "Focus: main area", ""),
		b("g t", "buf.next", "Next buffer (with a count: buffer N)", ""),
		b("g T", "buf.prev", "Previous buffer", ""),
		b("L", "buf.next", "Next buffer", ""),
		b("H", "buf.prev", "Previous buffer", ""),
		b(":", "cmdline", "Command line", ""),
		b("?", "help", "Help", ""),
		b("q", "quit", "Close buffer / quit", ""),
		b("esc", "esc", "Cancel running query / clear search", ""),

		// grid
		b("h", "move.left", "Left", ctxGrid),
		b("j", "move.down", "Down", ctxGrid),
		b("k", "move.up", "Up", ctxGrid),
		b("l", "move.right", "Right", ctxGrid),
		b("left", "move.left", "Left", ctxGrid),
		b("down", "move.down", "Down", ctxGrid),
		b("up", "move.up", "Up", ctxGrid),
		b("right", "move.right", "Right", ctxGrid),
		b("w", "col.next", "Next column", ctxGrid),
		b("b", "col.prev", "Previous column", ctxGrid),
		b("0", "col.first", "First column", ctxGrid),
		b("$", "col.last", "Last column", ctxGrid),
		b("g g", "row.first", "First row of page", ctxGrid),
		b("G", "row.last", "Last row of page", ctxGrid),
		b("ctrl+d", "half.down", "Half screen down", ctxGrid),
		b("ctrl+u", "half.up", "Half screen up", ctxGrid),
		b("ctrl+f", "page.next", "Next page", ctxGrid),
		b("ctrl+b", "page.prev", "Previous page", ctxGrid),
		b("g <", "page.first", "First page", ctxGrid),
		b("g >", "page.last", "Last page (counts rows first if needed)", ctxGrid),
		b("/", "search", "Search", ctxGrid),
		b("n", "search.next", "Next match", ctxGrid),
		b("N", "search.prev", "Previous match", ctxGrid),
		b("enter", "record", "Record view", ctxGrid),
		b("s", "sort", "Sort by this column", ctxGrid),
		b("=", "filter.quick", "Add to WHERE: column = this value", ctxGrid),
		b("g f", "fk.follow", "Follow FK (new buffer)", ctxGrid),
		b("K", "col.info", "Column info + full value", ctxGrid),
		b("g d", "ddl", "Table structure (DDL)", ctxGrid),
		b("g i", "indexes", "Indexes", ctxGrid),
		b("y c", "yank.cell", "Copy cell", ctxGrid),
		b("y y", "yank.row", "Copy row as JSON", ctxGrid),
		b("r", "refresh", "Refresh", ctxGrid),
		b("g C", "count.exact", "Exact row count", ctxGrid),

		// DDL / index buffer
		b("j", "text.down", "Down", ctxText),
		b("k", "text.up", "Up", ctxText),
		b("down", "text.down", "Down", ctxText),
		b("up", "text.up", "Up", ctxText),
		b("ctrl+d", "text.halfdown", "Half screen down", ctxText),
		b("ctrl+u", "text.halfup", "Half screen up", ctxText),
		b("g g", "text.top", "Top", ctxText),
		b("G", "text.bottom", "Bottom", ctxText),
		b("/", "search", "Search", ctxText),
		b("n", "search.next", "Next match", ctxText),
		b("N", "search.prev", "Previous match", ctxText),
		b("y y", "yank.text", "Copy text", ctxText),

		// sidebar
		b("j", "tree.down", "Down", ctxSidebar),
		b("k", "tree.up", "Up", ctxSidebar),
		b("down", "tree.down", "Down", ctxSidebar),
		b("up", "tree.up", "Up", ctxSidebar),
		b("enter", "tree.open", "Open (table → buffer)", ctxSidebar),
		b("o", "tree.open", "Open (table → buffer)", ctxSidebar),
		b("l", "tree.expand", "Expand (columns)", ctxSidebar),
		b("right", "tree.expand", "Expand (columns)", ctxSidebar),
		b("h", "tree.collapse", "Collapse / parent", ctxSidebar),
		b("left", "tree.collapse", "Collapse / parent", ctxSidebar),
		b("g g", "tree.top", "Top", ctxSidebar),
		b("G", "tree.bottom", "Bottom", ctxSidebar),
		b("ctrl+d", "tree.halfdown", "Half screen down", ctxSidebar),
		b("ctrl+u", "tree.halfup", "Half screen up", ctxSidebar),
		b("x", "tree.disconnect", "Disconnect (on a connection)", ctxSidebar),
	}
}
