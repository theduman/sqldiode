package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/tuikit/keys"
	"github.com/theduman/sqldiode/internal/tuikit/picker"
	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
)

type pickerKind int

const (
	pkTables pickerKind = iota
	pkBuffers
	pkConns
	pkFormDB // database list of the connection form
)

type pickerPopup struct {
	kind pickerKind
	p    *picker.Model
	form *connForm // pkFormDB: the form to return to
	del  string    // pkConns: connection waiting for a second ctrl-r to be deleted
}

type tableRef struct{ conn, schema, table string }

type recordPopup struct {
	bufID  int
	scroll int
}

type textPopup struct {
	title  string
	lines  []string
	scroll int
}

// ---------------------------------------------------------------- open

// openTablePicker searches the tables of every open connection; the active
// connection's tables come first. With more than one connection open, each
// item starts with its connection's name.
func (m *Model) openTablePicker() tea.Cmd {
	conns := m.openConns()
	if len(conns) == 0 {
		m.openConnPicker()
		return nil
	}
	var items []picker.Item
	for _, conn := range conns {
		tables, ok := m.tables[conn]
		if !ok {
			continue
		}
		for _, t := range tables {
			label := termtext.Line(t.FullName())
			if len(conns) > 1 {
				label = conn + " · " + label
			}
			// only the table name is searched, not the connection or schema
			it := picker.Item{Label: label, MatchFrom: len(label) - len(termtext.Line(t.Name)), Value: tableRef{conn, t.Schema, t.Name}}
			switch {
			case t.IsView:
				it.Detail = "view"
			case t.RowsEstimate >= 0:
				it.Detail = "~" + humanCount(t.RowsEstimate)
			}
			if i := m.existingBuffer(conn, t.Schema, t.Name); i >= 0 {
				it.Tag = fmt.Sprintf("[%d]", i+1)
			}
			items = append(items, it)
		}
	}
	if items == nil {
		return m.setMsg("tables are not loaded yet", true)
	}
	title := "Find table"
	if len(conns) == 1 {
		title += " — " + conns[0]
	}
	m.popup = &pickerPopup{kind: pkTables, p: picker.New(title, items)}
	return nil
}

// openConns returns the open connections: the active one first, then the
// others in the order of the connections file.
func (m *Model) openConns() []string {
	var out []string
	if _, ok := m.sources[m.active]; ok {
		out = append(out, m.active)
	}
	for _, c := range m.opts.Conns {
		if _, ok := m.sources[c.Name]; ok && c.Name != m.active {
			out = append(out, c.Name)
		}
	}
	return out
}

func (m *Model) openBufferPicker() {
	var items []picker.Item
	order := append([]int(nil), m.mru...)
	for _, id := range order {
		b, i := m.bufByID(id)
		if b == nil {
			continue
		}
		it := picker.Item{Label: fmt.Sprintf("%d %s", i+1, b.Title()), Detail: b.Conn + " · " + b.FullName(), Value: b.ID}
		if b.Where != "" {
			it.Detail += " · WHERE " + b.Where
		}
		if i == m.cur {
			it.Tag = "●"
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		m.setMsg("no open buffers", false)
		return
	}
	p := picker.New("Buffers", items)
	if len(items) > 1 {
		p.Move(1) // like <C-^>: preselect the previous buffer
	}
	p.Hint = "1-9 go to buffer · ⏎ open · esc close"
	m.popup = &pickerPopup{kind: pkBuffers, p: p}
}

const connPickerHint = "⏎ connect · ctrl-a new · ctrl-e edit · ctrl-r delete · ctrl-x disconnect"

func (m *Model) openConnPicker() {
	var items []picker.Item
	for _, c := range m.opts.Conns {
		it := picker.Item{Label: c.Name, Detail: fmt.Sprintf("%s@%s", c.User, c.Addr()), Value: c.Name}
		if c.Database != "" {
			it.Detail += "/" + c.Database
		}
		if _, ok := m.sources[c.Name]; ok {
			it.Tag = "● connected"
		}
		items = append(items, it)
	}
	p := picker.New("Choose connection", items)
	p.Hint = connPickerHint
	m.popup = &pickerPopup{kind: pkConns, p: p}
}

// helpGroups is everything the help screen lists. docs/keys.md is generated
// from it (TestKeysDoc), so the two cannot drift apart.
func (m *Model) helpGroups() []keys.HelpGroup {
	groups := m.keymap.Help(
		[]keys.Section{{Key: "space", Title: "␣ Space (leader)"}, {Key: "g", Title: "g"}, {Key: "y", Title: "y — copy"}, {Key: "ctrl+w", Title: "ctrl-w — focus"}},
		[]keys.Section{{Key: "", Title: "General"}, {Key: ctxGrid, Title: "Grid"}, {Key: ctxSidebar, Title: "Sidebar"}, {Key: ctxText, Title: "DDL / index buffer"}},
	)
	groups = append(groups,
		keys.HelpGroup{Title: "Commands", Rows: []keys.HelpRow{
			{Keys: ":q", Desc: "Close the buffer (quit when none is open)"},
			{Keys: ":qa", Desc: "Quit"},
			{Keys: ":bd", Desc: "Close the buffer"},
			{Keys: ":bn  :bp", Desc: "Next / previous buffer"},
			{Keys: ":b N", Desc: "Go to buffer N"},
			{Keys: ":e table", Desc: "Open a table by name"},
			{Keys: ":limit N", Desc: "Rows per page"},
			{Keys: ":count", Desc: "Exact row count"},
			{Keys: ":conn name", Desc: "Connect (without a name: connection list)"},
			{Keys: ":noh", Desc: "Clear the search highlight"},
			{Keys: ":h", Desc: "This help"},
		}},
		keys.HelpGroup{Title: "Connections", Rows: []keys.HelpRow{
			{Keys: "␣c", Desc: "Connection list (⏎ connects or switches)"},
			{Keys: "ctrl-a", Desc: "New connection (in the list)"},
			{Keys: "ctrl-e", Desc: "Edit the selected connection (in the list)"},
			{Keys: "ctrl-r", Desc: "Delete the selected connection: press twice (in the list)"},
			{Keys: "ctrl-t", Desc: "Test the connection without saving (in the form)"},
			{Keys: "ctrl-x", Desc: "Disconnect the selected connection (in the list)"},
			{Keys: "esc  ctrl-c", Desc: "Cancel the running query (the server stops it too)"},
		}},
		keys.HelpGroup{Title: "Mouse", Rows: []keys.HelpRow{
			{Keys: "click", Desc: "Select"},
			{Keys: "double click", Desc: "Record view"},
			{Keys: "click header", Desc: "Sort by the column"},
			{Keys: "wheel", Desc: "Scroll"},
			{Keys: "shift+wheel", Desc: "Scroll sideways"},
			{Keys: "middle click tab", Desc: "Close the tab"},
			{Keys: "drag sidebar edge", Desc: "Resize the sidebar"},
			{Keys: "Option/Shift+drag", Desc: "Select text (iTerm2, Ghostty …)"},
		}},
	)
	return groups
}

func (m *Model) openHelp() {
	groups := m.helpGroups()
	keyW := 6
	for _, g := range groups {
		for _, r := range g.Rows {
			keyW = max(keyW, min(ansi.StringWidth(r.Keys), 18))
		}
	}
	var lines []string
	for _, g := range groups {
		lines = append(lines, style.Title.Render(g.Title))
		for _, r := range g.Rows {
			lines = append(lines, "  "+style.AccentS.Render(padTo(r.Keys, keyW))+"  "+r.Desc)
		}
		lines = append(lines, "")
	}
	lines = lines[:len(lines)-1] // no blank line after the last group
	// the popup is min(96, width-4) wide with 4 cells of border/padding
	m.popup = &textPopup{title: "Help", lines: wrapLines(lines, min(96, m.width-4)-4)}
}

func (m *Model) openColumnInfo(b *Buffer) {
	if b.Info == nil || b.CurCol >= len(b.Names) {
		return
	}
	name := b.Names[b.CurCol]
	var lines []string
	add := func(k, v string) {
		lines = append(lines, style.Muted.Render(fmt.Sprintf("%-11s", k))+" "+v)
	}
	if c, ok := b.Info.Column(name); ok {
		add("Column", style.Bold.Render(termtext.Line(c.Name)))
		add("Type", termtext.Line(c.ColumnType))
		add("Null", map[bool]string{true: "yes", false: "no"}[c.Nullable])
		def := style.Dim.Render("—")
		if c.Default != nil {
			def = termtext.Line(*c.Default)
		}
		add("Default", def)
		if c.Key != "" {
			add("Key", termtext.Line(c.Key))
		}
		if c.Extra != "" {
			add("Extra", termtext.Line(c.Extra))
		}
	}
	for _, ix := range b.Info.IndexesWith(name) {
		kind := "index"
		if ix.Unique {
			kind = "unique"
		}
		add("Index", termtext.Line(fmt.Sprintf("%s (%s: %s)", ix.Name, kind, strings.Join(ix.Columns, ", "))))
	}
	if fk, ok := b.Info.FK(name); ok {
		add("FK", termtext.Line(fmt.Sprintf("%s.%s(%s)  — gf to follow", fk.RefSchema, fk.RefTable, fk.RefColumn)))
	}
	if v, _, ok := b.curValue(); ok {
		lines = append(lines, "", style.Muted.Render("Value"))
		if v.Null {
			lines = append(lines, style.Null.Render("<NULL>"))
		} else {
			lines = append(lines, prettyValue(termtext.Block(v.S), b.Info)...)
		}
	}
	m.popup = &textPopup{title: "Column: " + termtext.Line(name), lines: lines}
}

func prettyValue(s string, _ any) []string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		var buf bytes.Buffer
		if json.Indent(&buf, []byte(t), "", "  ") == nil {
			return strings.Split(buf.String(), "\n")
		}
	}
	return strings.Split(s, "\n")
}

// ---------------------------------------------------------------- geometry

func (m *Model) popupRect() rect {
	w := min(96, m.width-4)
	h := m.height - 4
	switch p := m.popup.(type) {
	case *pickerPopup:
		h = min(max(12, m.height*2/3), m.height-2)
		w = min(90, m.width-4)
	case *textPopup:
		h = min(len(p.lines)+2, m.height-2)
	case *connForm:
		w, h = m.formSize(p)
	}
	return rect{(m.width - w) / 2, max((m.height-h)/2, 0), w, h}
}

func (m *Model) renderPopup() (string, rect) {
	r := m.popupRect()
	switch p := m.popup.(type) {
	case *pickerPopup:
		return p.p.View(r.w, r.h), r
	case *textPopup:
		return renderTextBox(p.title, p.lines, &p.scroll, r.w, r.h), r
	case *connForm:
		return m.renderForm(p, r.w, r.h), r
	case *recordPopup:
		b, _ := m.bufByID(p.bufID)
		if b == nil {
			m.popup = nil
			return "", r
		}
		title := fmt.Sprintf("Row %d — %s", b.Offset+b.CurRow+1, b.FullName())
		return renderTextBox(title, recordLines(b, r.w-4), &p.scroll, r.w, r.h), r
	}
	return "", r
}

func renderTextBox(title string, lines []string, scroll *int, w, h int) string {
	inner := w - 4
	rows := max(h-2, 1)
	*scroll = max(0, min(*scroll, max(len(lines)-rows, 0)))
	var out []string
	for i := 0; i < rows && *scroll+i < len(lines); i++ {
		out = append(out, ansi.Truncate(lines[*scroll+i], inner, "…"))
	}
	if len(lines) > rows {
		title = fmt.Sprintf("%s  %d/%d", title, *scroll+1, max(len(lines)-rows+1, 1))
	}
	return picker.Titled(style.Popup.Width(w).Height(h).Render(strings.Join(out, "\n")), title)
}

// recordLines renders one row vertically: name │ value (wrapped).
func recordLines(b *Buffer, w int) []string {
	if b.CurRow >= len(b.Raw) {
		return nil
	}
	nameW := 0
	for _, n := range b.Names {
		nameW = max(nameW, ansi.StringWidth(n))
	}
	nameW = min(nameW, 24)
	valW := max(w-nameW-3, 10)
	var lines []string
	for i, n := range b.Names {
		v := b.Raw[b.CurRow][i]
		label := style.Header.Render(padTo(ansi.Truncate(termtext.Line(n), nameW, "…"), nameW))
		indent := strings.Repeat(" ", nameW)
		sep := style.Dim.Render(" │ ")
		if v.Null {
			lines = append(lines, label+sep+style.Null.Render("<NULL>"))
			continue
		}
		var vlines []string
		for _, l := range prettyValue(termtext.Block(v.S), nil) {
			vlines = append(vlines, strings.Split(ansi.Hardwrap(l, valW, true), "\n")...)
		}
		for j, vl := range vlines {
			if j == 0 {
				lines = append(lines, label+sep+style.Base.Render(vl))
			} else {
				lines = append(lines, indent+sep+style.Base.Render(vl))
			}
		}
	}
	lines = append(lines, "", style.Dim.Render("J/K next/previous row · y copy JSON · esc close"))
	return lines
}

// ---------------------------------------------------------------- keys

func (m *Model) popupKey(key, text string) tea.Cmd {
	switch p := m.popup.(type) {
	case *connForm:
		return m.formKey(p, key, text)
	case *pickerPopup:
		if p.kind == pkConns && key == "ctrl+r" {
			it, ok := p.p.Selected()
			if !ok {
				return nil
			}
			name := it.Value.(string)
			if p.del != name { // the first ctrl-r only asks
				p.del = name
				p.p.Hint = "ctrl-r again: delete " + name + " · any other key: keep it"
				return nil
			}
			cur := p.p.Cursor
			cmd := m.deleteConn(name)
			if len(m.opts.Conns) == 0 {
				m.openConnForm("")
				return cmd
			}
			m.openConnPicker()
			m.popup.(*pickerPopup).p.Cursor = min(cur, len(m.opts.Conns)-1)
			return cmd
		}
		if p.kind == pkConns && p.del != "" {
			p.del, p.p.Hint = "", connPickerHint
		}
		if p.kind == pkConns && key == "ctrl+x" {
			it, ok := p.p.Selected()
			if !ok {
				return nil
			}
			cmd := m.disconnect(it.Value.(string))
			cur := p.p.Cursor
			m.openConnPicker()
			m.popup.(*pickerPopup).p.Cursor = cur
			return cmd
		}
		if p.kind == pkConns && (key == "ctrl+e" || key == "ctrl+a") {
			name := ""
			if it, ok := p.p.Selected(); ok && key == "ctrl+e" {
				name = it.Value.(string)
			}
			m.openConnForm(name)
			return nil
		}
		// ␣b then 1-9 goes straight to that buffer, as long as nothing is typed
		if p.kind == pkBuffers && p.p.Query() == "" && len(key) == 1 && key >= "1" && key <= "9" {
			if i := int(key[0] - '1'); i < len(m.buffers) {
				m.popup = nil
				m.switchTo(i)
				return nil
			}
		}
		switch p.p.HandleKey(key, text) {
		case picker.Cancel:
			m.popup = nil
			if p.kind == pkFormDB {
				m.popup = p.form
			}
		case picker.Select:
			it, _ := p.p.Selected()
			return m.pickerChoose(p, it)
		}
	case *textPopup:
		if m.scrollKey(&p.scroll, key, len(p.lines)) {
			return nil
		}
		switch key {
		case "esc", "q", "enter":
			m.popup = nil
		}
	case *recordPopup:
		b, _ := m.bufByID(p.bufID)
		if b == nil {
			m.popup = nil
			return nil
		}
		if m.scrollKey(&p.scroll, key, 1<<20) {
			return nil
		}
		switch key {
		case "esc", "q", "enter":
			m.popup = nil
		case "J", "n":
			if b.CurRow < len(b.Rows)-1 {
				b.CurRow++
				p.scroll = 0
			}
		case "K", "p":
			if b.CurRow > 0 {
				b.CurRow--
				p.scroll = 0
			}
		case "y":
			if s, ok := rowJSON(b, b.CurRow); ok {
				return m.copy(s, "row copied as JSON")
			}
		}
	}
	return nil
}

func (m *Model) scrollKey(scroll *int, key string, n int) bool {
	page := max(m.popupRect().h/2, 1)
	switch key {
	case "j", "down":
		*scroll++
	case "k", "up":
		*scroll--
	case "ctrl+d", "pgdown":
		*scroll += page
	case "ctrl+u", "pgup":
		*scroll -= page
	case "g", "home":
		*scroll = 0
	case "G", "end":
		*scroll = n
	default:
		return false
	}
	*scroll = max(*scroll, 0)
	return true
}

func (m *Model) pickerChoose(p *pickerPopup, it picker.Item) tea.Cmd {
	m.popup = nil
	switch p.kind {
	case pkTables:
		ref := it.Value.(tableRef)
		return m.openTable(ref.conn, ref.schema, ref.table, true, "") // the finder always opens a new buffer
	case pkBuffers:
		if _, i := m.bufByID(it.Value.(int)); i >= 0 {
			m.switchTo(i)
		}
	case pkFormDB:
		p.form.fields[ffDatabase].in.SetValue(it.Value.(string))
		p.form.focus = ffDatabase + 1 // so ⏎ saves next
		m.popup = p.form
	case pkConns:
		name := it.Value.(string)
		return m.connect(name)
	}
	return nil
}

// wrapLines wraps lines wider than w at spaces; continuation lines keep the
// line's indent plus two spaces.
func wrapLines(lines []string, w int) []string {
	var out []string
	for _, l := range lines {
		if ansi.StringWidth(l) <= w {
			out = append(out, l)
			continue
		}
		text := strings.TrimLeft(l, " ")
		indent := l[:len(l)-len(text)]
		for i, part := range strings.Split(ansi.Wrap(text, max(w-len(indent)-2, 10), ""), "\n") {
			if i > 0 {
				part = "  " + part
			}
			out = append(out, indent+part)
		}
	}
	return out
}
