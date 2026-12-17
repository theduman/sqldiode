package app

import (
	"github.com/theduman/sqldiode/internal/tuikit/spin"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
)

type nodeKind int

const (
	nodeConn nodeKind = iota
	nodeSchema
	nodeTable
	nodeColumn
	nodeNote
)

type node struct {
	kind   nodeKind
	depth  int
	conn   string
	schema string
	table  string
	label  string
	detail string
	tag    string
}

func (n node) expandable() bool {
	return n.kind == nodeConn || n.kind == nodeSchema || n.kind == nodeTable
}

func (n node) key() string {
	switch n.kind {
	case nodeConn:
		return connKey(n.conn)
	case nodeSchema:
		return schemaKey(n.conn, n.schema)
	}
	return tableKey(n.conn, n.schema, n.table)
}

// Keys of m.expanded. Each includes the connection, so the same schema on two
// connections opens and closes separately.
func connKey(conn string) string         { return "c:" + conn }
func schemaKey(conn, sc string) string   { return "s:" + conn + "\x00" + sc }
func tableKey(conn, sc, t string) string { return "t:" + conn + "\x00" + sc + "." + t }

// sideNodes flattens the visible tree: every open connection, in the order of
// the connections file, with its schemas, tables and columns.
func (m *Model) sideNodes() []node {
	var out []node
	for _, c := range m.opts.Conns {
		if _, ok := m.sources[c.Name]; ok {
			out = append(out, node{kind: nodeConn, conn: c.Name, label: c.Name, tag: c.Database})
			if m.expanded[connKey(c.Name)] {
				out = m.connNodes(out, c.Name)
			}
		}
	}
	if len(out) == 0 {
		return []node{{kind: nodeNote, label: "not connected — " + m.connHint()}}
	}
	return out
}

const loadingNote = "loading…"

// sideLoading reports whether the sidebar shows something still loading.
func (m *Model) sideLoading() bool {
	if !m.sideVisible {
		return false
	}
	for _, nd := range m.sideNodes() {
		if nd.kind == nodeNote && nd.label == loadingNote {
			return true
		}
	}
	return false
}

func (m *Model) connNodes(out []node, conn string) []node {
	tables := m.tables[conn]
	if tables == nil {
		return append(out, node{kind: nodeNote, depth: 1, conn: conn, label: loadingNote})
	}
	if len(tables) == 0 {
		return append(out, node{kind: nodeNote, depth: 1, conn: conn, label: "(no tables)"})
	}
	for _, sc := range schemasOf(tables) {
		out = append(out, node{kind: nodeSchema, depth: 1, conn: conn, schema: sc, label: termtext.Line(sc)})
		if !m.expanded[schemaKey(conn, sc)] {
			continue
		}
		for _, t := range tables {
			if t.Schema != sc {
				continue
			}
			n := node{kind: nodeTable, depth: 2, conn: conn, schema: sc, table: t.Name, label: termtext.Line(t.Name)}
			if t.IsView {
				n.tag = "view"
			} else if t.RowsEstimate >= 0 {
				n.tag = humanCount(t.RowsEstimate)
			}
			out = append(out, n)
			if !m.expanded[n.key()] {
				continue
			}
			ti := m.infos[infoKey(conn, sc, t.Name)]
			if ti == nil {
				out = append(out, node{kind: nodeNote, depth: 3, conn: conn, label: loadingNote})
				continue
			}
			for _, c := range ti.Columns {
				cn := node{kind: nodeColumn, depth: 3, conn: conn, schema: sc, table: t.Name, label: termtext.Line(c.Name), detail: termtext.Line(c.ColumnType)}
				switch {
				case c.Key == "PRI":
					cn.tag = "PK"
				default:
					if _, ok := ti.FK(c.Name); ok {
						cn.tag = "FK"
					}
				}
				out = append(out, cn)
			}
		}
	}
	return out
}

// revealConn puts the sidebar cursor on a connection's node.
func (m *Model) revealConn(conn string) {
	nodes := m.sideNodes()
	for i, n := range nodes {
		if n.kind == nodeConn && n.conn == conn {
			m.sideCursor = i
			break
		}
	}
	m.clampSide(nodes)
}

func (m *Model) sideHeight() int { return max(m.bodyHeight()-1, 1) }

func (m *Model) clampSide(nodes []node) {
	m.sideCursor = max(0, min(m.sideCursor, len(nodes)-1))
	h := max(m.sideHeight(), 1)
	if m.sideCursor < m.sideTop {
		m.sideTop = m.sideCursor
	}
	if m.sideCursor >= m.sideTop+h {
		m.sideTop = m.sideCursor - h + 1
	}
	m.sideTop = max(0, min(m.sideTop, max(len(nodes)-h, 0)))
}

func (m *Model) treeAction(action string, n int) tea.Cmd {
	nodes := m.sideNodes()
	if len(nodes) == 0 {
		return nil
	}
	m.clampSide(nodes)
	half := max(m.sideHeight()/2, 1)
	switch action {
	case "tree.down":
		m.sideCursor += n
	case "tree.up":
		m.sideCursor -= n
	case "tree.halfdown":
		m.sideCursor += half * n
		m.sideTop += half * n // the view moves with the cursor, like Vim
	case "tree.halfup":
		m.sideCursor -= half * n
		m.sideTop = max(m.sideTop-half*n, 0)
	case "tree.top":
		m.sideCursor = 0
	case "tree.bottom":
		m.sideCursor = len(nodes) - 1
	case "tree.open":
		return m.activateNode(nodes[m.sideCursor], false)
	case "tree.disconnect":
		if nd := nodes[m.sideCursor]; nd.kind == nodeConn {
			return m.disconnect(nd.conn)
		}
		return m.setMsg("x disconnects: move to a connection", true)
	case "tree.expand":
		nd := nodes[m.sideCursor]
		if nd.expandable() && !m.expanded[nd.key()] {
			return m.toggleNode(nd)
		}
		if nd.expandable() {
			m.sideCursor++ // already open: step into it
		}
	case "tree.collapse":
		nd := nodes[m.sideCursor]
		if nd.expandable() && m.expanded[nd.key()] {
			m.toggleNode(nd)
		} else {
			// go to parent
			for i := m.sideCursor - 1; i >= 0; i-- {
				if nodes[i].depth < nd.depth {
					m.sideCursor = i
					break
				}
			}
		}
	}
	m.clampSide(m.sideNodes())
	return nil
}

// toggleNode opens or closes a node; its connection becomes the active one.
func (m *Model) toggleNode(nd node) tea.Cmd {
	if nd.conn != "" {
		m.active = nd.conn
	}
	k := nd.key()
	m.expanded[k] = !m.expanded[k]
	if nd.kind == nodeTable && m.expanded[k] && m.infos[infoKey(nd.conn, nd.schema, nd.table)] == nil {
		return m.loadInfo(nd.conn, nd.schema, nd.table)
	}
	return nil
}

// activateNode: connection/schema → toggle, table → open buffer (existing-buffer rule).
func (m *Model) activateNode(nd node, forceNew bool) tea.Cmd {
	switch nd.kind {
	case nodeConn, nodeSchema:
		return m.toggleNode(nd)
	case nodeTable, nodeColumn:
		return m.openTable(nd.conn, nd.schema, nd.table, forceNew, "")
	}
	return nil
}

func (m *Model) renderSidebar(w, h int) []string {
	nodes := m.sideNodes()
	m.clampSide(nodes)
	lines := make([]string, 0, h)
	header := style.Title.Render(ansi.Truncate(" Connections", w, "…"))
	lines = append(lines, padTo(header, w))
	for i := 0; i < h-1; i++ {
		idx := m.sideTop + i
		if idx >= len(nodes) {
			lines = append(lines, strings.Repeat(" ", w))
			continue
		}
		lines = append(lines, m.renderNode(nodes[idx], w, idx == m.sideCursor))
	}
	return lines
}

func (m *Model) connTitle() string {
	if m.active == "" {
		return "not connected"
	}
	if c, ok := m.connByName(m.active); ok && c.Database != "" {
		return m.active + " · " + c.Database
	}
	return m.active
}

func (m *Model) renderNode(nd node, w int, sel bool) string {
	indent := strings.Repeat("  ", nd.depth)
	icon := "  "
	switch nd.kind {
	case nodeConn, nodeSchema, nodeTable:
		if m.expanded[nd.key()] {
			icon = "▾ "
		} else {
			icon = "▸ "
		}
	case nodeColumn:
		icon = "· "
	}
	label := nd.label
	if nd.kind == nodeNote && label == loadingNote {
		label = spin.Frame(m.opts.Now()) + " " + label
	}
	ls := style.Base
	switch nd.kind {
	case nodeConn:
		ls = style.Bold
		if nd.conn == m.active {
			ls = ls.Foreground(style.Accent)
		}
	case nodeSchema:
		ls = style.Bold
	case nodeColumn:
		ls = style.Muted
	case nodeNote:
		ls = style.Dim
	}
	if b := m.curBuf(); b != nil && nd.kind == nodeTable && b.Schema == nd.schema && b.Table == nd.table && b.Conn == nd.conn {
		ls = ls.Foreground(style.Accent)
	}
	tag := nd.tag
	tagS := style.Dim
	if tag == "PK" {
		tagS = lipglossFg(style.Yellow)
	} else if tag == "FK" {
		tagS = lipglossFg(style.Purple)
	}
	left := indent + icon + label
	detail := ""
	if nd.detail != "" {
		detail = " " + nd.detail
	}
	avail := w - 1 - ansi.StringWidth(tag)
	if tag != "" {
		avail--
	}
	plainLeft := left
	if ansi.StringWidth(plainLeft) > avail {
		plainLeft = ansi.Truncate(plainLeft, avail, "…")
		detail = ""
	} else if ansi.StringWidth(plainLeft+detail) > avail {
		detail = ansi.Truncate(detail, avail-ansi.StringWidth(plainLeft), "…")
	}
	bg := func(s lipglossStyle) lipglossStyle { return s }
	if sel {
		bg = style.Sel
		if m.focusSide {
			bg = style.Cur
		}
	}
	gap := w - ansi.StringWidth(plainLeft) - ansi.StringWidth(detail) - ansi.StringWidth(tag)
	out := bg(ls).Render(" "+strings.TrimPrefix(plainLeft, "")) + bg(style.Dim).Render(detail)
	gap-- // leading space
	if gap < 0 {
		gap = 0
	}
	out += bg(style.Base).Render(strings.Repeat(" ", gap)) + bg(tagS).Render(tag)
	return ansi.Truncate(out, w, "")
}
