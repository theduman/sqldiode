package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/tuikit/grid"
	"github.com/theduman/sqldiode/internal/tuikit/keys"
	"github.com/theduman/sqldiode/internal/tuikit/textinput"
)

func (m *Model) keyContext() string {
	if m.focusSide && m.sideVisible {
		return ctxSidebar
	}
	if b := m.curBuf(); b != nil && b.Kind != kindData {
		return ctxText
	}
	return ctxGrid
}

// whichKeyDelay is how long a started key sequence (␣, g, …) waits before
// the hint with the possible next keys appears. Short enough to feel
// instant, long enough not to flash while typing a sequence quickly.
const whichKeyDelay = 150 * time.Millisecond

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		if m.popup == nil && m.mode == modeNormal {
			if cmd, ok := m.cancelRunning(); ok {
				return cmd
			}
		}
		if m.quitAsked() {
			return tea.Quit
		}
		return m.askQuit()
	}
	m.forgetQuit()
	if m.popup != nil {
		return m.popupKey(key, msg.Text)
	}
	if m.mode != modeNormal {
		return m.inputKey(key, msg.Text)
	}
	action, count, st := m.keymap.Feed(&m.keyState, key, m.keyContext())
	switch st {
	case keys.Pending:
		m.keySeq++
		m.whichKey = false
		seq := m.keySeq
		return tea.Tick(whichKeyDelay, func(time.Time) tea.Msg { return whichKeyMsg{seq: seq} })
	case keys.NoMatch:
		m.whichKey = false
		return nil
	}
	m.whichKey = false
	return m.do(action, count)
}

// do executes a named action. count is the numeric prefix (0 = none).
func (m *Model) do(action string, count int) tea.Cmd {
	n := max(count, 1)
	b := m.curBuf()
	switch action {
	// ---- global
	case "picker.tables":
		return m.openTablePicker()
	case "picker.buffers":
		m.openBufferPicker()
	case "picker.conns":
		m.openConnPicker()
	case "sidebar.toggle":
		m.sideVisible = !m.sideVisible
		if !m.sideVisible {
			m.focusSide = false
		}
	case "focus.sidebar":
		if m.sideVisible {
			m.focusSide = true
		}
	case "focus.main":
		m.focusSide = false
	case "focus.toggle":
		m.focusSide = !m.focusSide && m.sideVisible
	case "buf.next":
		if len(m.buffers) > 0 {
			if count > 0 {
				m.switchTo(count - 1)
			} else {
				m.switchTo((m.cur + 1) % len(m.buffers))
			}
		}
	case "buf.prev":
		if len(m.buffers) > 0 {
			m.switchTo((m.cur - n%len(m.buffers) + len(m.buffers)) % len(m.buffers))
		}
	case "buf.close":
		m.closeBuffer(m.cur)
	case "quit":
		if len(m.buffers) == 0 {
			return tea.Quit
		}
		m.closeBuffer(m.cur)
	case "cmdline":
		m.mode = modeCommand
		m.input = newInput(":")
	case "help":
		m.openHelp()
	case "esc":
		if cmd, ok := m.cancelRunning(); ok {
			return cmd
		}
		m.search = ""
	case "tables.reload":
		return m.loadTables(m.active)
	case "where.edit":
		if b != nil && b.Kind == kindData {
			m.startEdit(b, modeWhere)
		}
	case "order.edit":
		if b != nil && b.Kind == kindData {
			m.startEdit(b, modeOrder)
		}
	case "where.clear":
		if b != nil && b.Kind == kindData && b.Where != "" {
			return m.applyWhere(b, "")
		}
	case "order.clear":
		if b != nil && b.Kind == kindData && b.OrderBy != "" {
			return m.applyOrder(b, "")
		}

	// ---- sidebar
	case "tree.down", "tree.up", "tree.top", "tree.bottom", "tree.halfdown", "tree.halfup",
		"tree.open", "tree.expand", "tree.collapse", "tree.disconnect":
		return m.treeAction(action, n)

	// ---- DDL / index buffer
	case "text.down", "text.up", "text.halfdown", "text.halfup", "text.top", "text.bottom":
		if b != nil {
			m.textScroll(b, action, n)
		}
	case "search", "search.next", "search.prev":
		if b != nil && b.Kind != kindData {
			switch action {
			case "search":
				m.mode, m.input = modeSearch, newInput("/")
			case "search.next":
				return m.searchNext(b, 1)
			default:
				return m.searchNext(b, -1)
			}
			return nil
		}
	case "yank.text":
		if b != nil && b.Kind != kindData {
			return m.copy(strings.Join(b.Lines, "\n"), "text copied")
		}
	}

	if b == nil || b.Kind != kindData {
		return nil
	}
	half := max(m.gridHeight()/2, 1)
	switch action {
	case "move.down":
		return m.moveRows(b, n)
	case "move.up":
		return m.moveRows(b, -n)
	case "move.left", "col.prev":
		b.CurCol = max(b.CurCol-n, 0)
	case "move.right", "col.next":
		b.CurCol = min(b.CurCol+n, max(len(b.Cols)-1, 0))
	case "col.first":
		b.CurCol = 0
	case "col.last":
		b.CurCol = max(len(b.Cols)-1, 0)
	case "row.first":
		b.CurRow = 0
	case "row.last":
		b.CurRow = max(len(b.Rows)-1, 0)
	case "half.down":
		b.Top += half * n // the view moves with the cursor, like Vim
		return m.moveRows(b, half*n)
	case "half.up":
		b.Top = max(b.Top-half*n, 0)
		return m.moveRows(b, -half*n)
	case "page.next":
		return m.page(b, n)
	case "page.prev":
		return m.page(b, -n)
	case "page.first":
		if b.Loading {
			return nil
		}
		if b.Offset == 0 {
			return m.setMsg("first page", false)
		}
		b.Offset = 0
		return m.loadBuffer(b, placeFirst)
	case "page.last":
		return m.lastPage(b)
	case "search":
		m.mode = modeSearch
		m.input = newInput("/")
	case "search.next":
		return m.searchNext(b, 1)
	case "search.prev":
		return m.searchNext(b, -1)
	case "record":
		if len(b.Rows) > 0 {
			m.popup = &recordPopup{bufID: b.ID}
		}
	case "sort":
		return m.toggleSort(b, b.CurCol)
	case "filter.quick":
		v, col, ok := b.curValue()
		if !ok {
			return nil
		}
		cond := query.Ident(col) + " IS NULL"
		if !v.Null {
			numeric := false
			if ci, ok := b.Info.Column(col); ok {
				numeric = numericTypes[ci.DataType]
			}
			cond = query.Ident(col) + " = " + query.Literal(v.S, numeric)
		}
		// A typed condition is always kept in parentheses: it may hold OR,
		// ||, XOR, … that AND would otherwise bind to only its last part.
		where := cond
		switch b.Where {
		case "":
		case b.quickWhere:
			where = b.Where + " AND " + cond
		default:
			where = "(" + b.Where + ") AND " + cond
		}
		cmd := m.applyWhere(b, where)
		if b.Where == where {
			b.quickWhere = where
		}
		return tea.Batch(cmd, m.setMsg("WHERE: "+where, false))
	case "fk.follow":
		return m.followFK(b)
	case "col.info":
		m.openColumnInfo(b)
	case "ddl":
		return m.openText(b, kindDDL)
	case "indexes":
		return m.openText(b, kindIndexes)
	case "yank.cell":
		if v, _, ok := b.curValue(); ok {
			if v.Null {
				return m.copy("NULL", "NULL copied")
			}
			return m.copy(v.S, "cell copied")
		}
	case "yank.row":
		if s, ok := rowJSON(b, b.CurRow); ok {
			return m.copy(s, "row copied as JSON")
		}
	case "refresh":
		return m.loadBuffer(b, placeKeep)
	case "count.exact":
		return m.countExact(b)
	}
	return nil
}

// cancelRunning stops the current buffer's running queries; ok is false when
// nothing was running.
func (m *Model) cancelRunning() (tea.Cmd, bool) {
	b := m.curBuf()
	if b == nil || !b.running() {
		return nil, false
	}
	b.cancelQueries()
	return m.setMsg("query cancelled", false), true
}

// askQuit answers the first ctrl+c: it is easy to press by accident, so only
// a second one quits, while the question is still on the screen. Any other key
// or a click takes it back.
func (m *Model) askQuit() tea.Cmd {
	m.keyState.Reset()
	m.whichKey = false
	cmd := m.setMsg("press ctrl+c again to quit", false)
	m.quitSeq = m.msgSeq
	return cmd
}

func (m *Model) quitAsked() bool { return m.msg != "" && m.quitSeq == m.msgSeq }

func (m *Model) forgetQuit() {
	if m.quitAsked() {
		m.msg = ""
	}
}

func newInput(prompt string) textinput.Model { return textinput.New(prompt) }

// moveRows moves the cursor; crossing the page edge loads the next/previous page.
func (m *Model) moveRows(b *Buffer, d int) tea.Cmd {
	if len(b.Rows) == 0 {
		return nil
	}
	target := b.CurRow + d
	switch {
	case target >= len(b.Rows):
		if !b.LastPage && !b.Loading && b.CurRow == len(b.Rows)-1 {
			return m.page(b, 1)
		}
		b.CurRow = len(b.Rows) - 1
	case target < 0:
		if b.Offset > 0 && !b.Loading && b.CurRow == 0 {
			b.Offset = max(b.Offset-b.limit(), 0)
			return m.loadBuffer(b, placeLast)
		}
		b.CurRow = 0
	default:
		b.CurRow = target
	}
	return nil
}

func (b *Buffer) limit() int {
	if b.Limit <= 0 {
		return query.DefaultLimit
	}
	return b.Limit
}

func (m *Model) page(b *Buffer, d int) tea.Cmd {
	if b.Loading {
		return nil
	}
	if d > 0 {
		if b.LastPage {
			return m.setMsg("last page", false)
		}
		b.Offset += b.limit() * d
	} else {
		if b.Offset == 0 {
			return m.setMsg("first page", false)
		}
		b.Offset = max(b.Offset+b.limit()*d, 0)
	}
	return m.loadBuffer(b, placeFirst)
}

// lastPage jumps to the last page. The offset needs the exact row count, so
// without one it counts first and jumps when the count arrives.
func (m *Model) lastPage(b *Buffer) tea.Cmd {
	if b.Loading {
		return nil
	}
	if b.LastPage {
		return m.setMsg("last page", false)
	}
	if !b.Exact {
		b.gotoLast = true
		return m.countExact(b)
	}
	lim := b.limit()
	b.Offset = int(max(b.Total-1, 0)) / lim * lim
	return m.loadBuffer(b, placeFirst)
}

func (m *Model) toggleSort(b *Buffer, col int) tea.Cmd {
	if col < 0 || col >= len(b.Names) {
		return nil
	}
	name := b.Names[col]
	cur, _ := query.ParseOrder(b.OrderBy)
	var next []query.SortItem
	switch {
	case len(cur) == 1 && cur[0].Column == name && !cur[0].Desc:
		next = []query.SortItem{{Column: name, Desc: true}}
	case len(cur) == 1 && cur[0].Column == name && cur[0].Desc:
		next = nil
	default:
		next = []query.SortItem{{Column: name}}
	}
	b.CurCol = col
	return m.applyOrder(b, query.FormatOrder(next))
}

func (m *Model) countExact(b *Buffer) tea.Cmd {
	src := m.sources[b.Conn]
	if src == nil || b.Info == nil {
		return nil
	}
	q := b.selectQuery()
	seq, id := b.Seq, b.ID
	ctx := b.newCountCtx()
	return tea.Batch(m.setMsg("counting… (esc: cancel)", false), func() tea.Msg {
		n, err := src.Count(ctx, q)
		return countMsg{bufID: id, seq: seq, n: n, err: err}
	})
}

func (m *Model) followFK(b *Buffer) tea.Cmd {
	v, col, ok := b.curValue()
	if !ok || b.Info == nil {
		return nil
	}
	fk, ok := b.Info.FK(col)
	if !ok {
		return m.setMsg(col+" is not a foreign key", true)
	}
	if v.Null {
		return m.setMsg("value is NULL, no row to follow", true)
	}
	// a composite key matches on all its columns, taken from the same row
	var conds []string
	for _, part := range b.Info.FKColumns(fk) {
		i := slices.Index(b.Names, part.Column)
		if i < 0 {
			return m.setMsg(part.Column+" (part of "+fk.Name+") is not loaded, no row to follow", true)
		}
		pv := b.Raw[b.CurRow][i]
		if pv.Null {
			return m.setMsg(part.Column+" (part of "+fk.Name+") is NULL, no row to follow", true)
		}
		numeric := false
		if ci, ok := b.Info.Column(part.Column); ok {
			numeric = numericTypes[ci.DataType]
		}
		conds = append(conds, query.Ident(part.RefColumn)+" = "+query.Literal(pv.S, numeric))
	}
	return m.openTable(b.Conn, fk.RefSchema, fk.RefTable, true, strings.Join(conds, " AND "))
}

// openText opens the table's DDL or index buffer, or switches to it.
func (m *Model) openText(b *Buffer, kind bufKind) tea.Cmd {
	src := m.sources[b.Conn]
	if src == nil {
		return nil
	}
	for i, x := range m.buffers {
		if x.Kind == kind && x.Conn == b.Conn && x.Schema == b.Schema && x.Table == b.Table {
			m.switchTo(i)
			return nil
		}
	}
	m.nextID++
	d := &Buffer{ID: m.nextID, Conn: b.Conn, Schema: b.Schema, Table: b.Table, Kind: kind, Loading: true, Total: -1}
	m.buffers = append(m.buffers, d)
	m.switchTo(len(m.buffers) - 1)
	id, sc, t := d.ID, d.Schema, d.Table
	return func() tea.Msg {
		if kind == kindIndexes {
			ixs, err := src.Indexes(context.Background(), sc, t)
			return textMsg{bufID: id, text: indexText(ixs), err: err}
		}
		text, err := src.DDL(context.Background(), sc, t)
		return textMsg{bufID: id, text: text, err: err}
	}
}

func (m *Model) textScroll(b *Buffer, action string, n int) {
	h := max(m.bodyHeight()-1, 1) // lines shown under the title
	maxScroll := max(len(b.Lines)-h, 0)
	switch action {
	case "text.down":
		b.Scroll += n
	case "text.up":
		b.Scroll -= n
	case "text.halfdown":
		b.Scroll += h / 2 * n
	case "text.halfup":
		b.Scroll -= h / 2 * n
	case "text.top":
		b.Scroll = 0
	case "text.bottom":
		b.Scroll = maxScroll
	}
	b.Scroll = max(0, min(b.Scroll, maxScroll))
	b.TextHit = 0 // n continues from the view, not from the last match
}

func (m *Model) copy(s, okMsg string) tea.Cmd {
	if err := m.opts.Clipboard(s); err != nil {
		return m.setMsg("copy failed: "+err.Error(), true)
	}
	return m.setMsg(okMsg, false)
}

// rowJSON renders a row as an ordered JSON object.
func rowJSON(b *Buffer, r int) (string, bool) {
	if r < 0 || r >= len(b.Raw) {
		return "", false
	}
	var sb strings.Builder
	sb.WriteString("{")
	for i, name := range b.Names {
		if i > 0 {
			sb.WriteString(", ")
		}
		k, _ := json.Marshal(name)
		sb.Write(k)
		sb.WriteString(": ")
		v := b.Raw[r][i]
		if v.Null {
			sb.WriteString("null")
			continue
		}
		val, _ := json.Marshal(v.S)
		sb.Write(val)
	}
	sb.WriteString("}")
	return sb.String(), true
}

// ---------------------------------------------------------------- search

func (m *Model) searchHit(b *Buffer) func(r, c int) bool {
	term := strings.ToLower(m.searchTerm())
	if term == "" {
		return nil
	}
	return func(r, c int) bool {
		if r >= len(b.Rows) || c >= len(b.Rows[r]) {
			return false
		}
		return strings.Contains(strings.ToLower(b.Rows[r][c].Text), term)
	}
}

func (m *Model) jumpSearch(b *Buffer, dir int) tea.Cmd {
	hit := m.searchHit(b)
	if hit == nil || len(b.Rows) == 0 || len(b.Cols) == 0 {
		return nil
	}
	cols := len(b.Cols)
	total := len(b.Rows) * cols
	pos := b.CurRow*cols + b.CurCol
	for i := 1; i <= total; i++ {
		p := ((pos+dir*i)%total + total) % total
		r, c := p/cols, p%cols
		if hit(r, c) {
			b.CurRow, b.CurCol = r, c
			return nil
		}
	}
	return m.setMsg("not found on this page: "+m.search, true)
}

// ---------------------------------------------------------------- command / search line

func (m *Model) inputKey(key, text string) tea.Cmd {
	if m.mode == modeWhere || m.mode == modeOrder {
		return m.editKey(key, text)
	}
	switch key {
	case "esc":
		m.mode = modeNormal
		return nil
	case "enter":
		line := m.input.String()
		md := m.mode
		m.mode = modeNormal
		if md == modeSearch {
			m.search = line
			if b := m.curBuf(); b != nil && line != "" {
				return m.searchNext(b, 1)
			}
			return nil
		}
		return m.runCommand(line)
	case "backspace":
		if len(m.input.Value) == 0 {
			m.mode = modeNormal
			return nil
		}
	}
	m.input.HandleKey(key, text)
	return nil
}

func (m *Model) runCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	arg := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
	switch fields[0] {
	case "q", "quit", "bd", "bdelete":
		if len(m.buffers) == 0 && (fields[0] == "q" || fields[0] == "quit") {
			return tea.Quit
		}
		m.closeBuffer(m.cur)
	case "qa", "qall", "q!", "qa!":
		return tea.Quit
	case "bn", "bnext":
		return m.do("buf.next", 0)
	case "bp", "bprevious":
		return m.do("buf.prev", 0)
	case "b", "buffer":
		var n int
		if _, err := fmt.Sscan(arg, &n); err == nil {
			m.switchTo(n - 1)
		}
	case "e", "edit", "open":
		return m.openByName(arg)
	case "limit":
		var n int
		if _, err := fmt.Sscan(arg, &n); err != nil || n <= 0 {
			return m.setMsg("usage: :limit 500", true)
		}
		if n > query.MaxLimit {
			n = query.MaxLimit
		}
		if b := m.curBuf(); b != nil && b.Kind == kindData {
			b.Limit = n
			b.Offset = 0
			return tea.Batch(m.loadBuffer(b, placeFirst), m.setMsg(fmt.Sprintf("page size: %d", n), false))
		}
	case "conn", "connect":
		if arg == "" {
			m.openConnPicker()
			return nil
		}
		return m.connect(arg)
	case "count":
		return m.do("count.exact", 0)
	case "noh", "nohlsearch":
		m.search = ""
	case "help", "h":
		m.openHelp()
	default:
		return m.setMsg("unknown command: "+fields[0], true)
	}
	return nil
}

// openByName opens "schema.table" or a unique table name on the active connection.
func (m *Model) openByName(name string) tea.Cmd {
	if name == "" {
		return m.openTablePicker()
	}
	var hits [][2]string
	for _, t := range m.tables[m.active] {
		if t.FullName() == name {
			return m.openTable(m.active, t.Schema, t.Name, false, "")
		}
		if t.Name == name {
			hits = append(hits, [2]string{t.Schema, t.Name})
		}
	}
	switch len(hits) {
	case 0:
		return m.setMsg("table not found: "+name, true)
	case 1:
		return m.openTable(m.active, hits[0][0], hits[0][1], false, "")
	}
	return m.setMsg(fmt.Sprintf("%q exists in more than one schema; type schema.table", name), true)
}

// gridHeight is the number of visible data rows in the grid.
func (m *Model) gridHeight() int {
	return max(m.bodyHeight()-1-grid.HeaderRows, 1)
}

// paste types pasted text (bracketed paste) into the active text field: a
// popup's input or form field, the query fields, the command line or search.
// Line breaks and tabs become spaces; the fields are single-line.
func (m *Model) paste(content string) tea.Cmd {
	s := pasteText(content)
	switch {
	case s == "":
		return nil
	case m.popup != nil:
		return m.popupKey("paste", s)
	case m.mode != modeNormal:
		return m.inputKey("paste", s)
	}
	return nil
}

func pasteText(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}
