package app

import (
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
	"github.com/theduman/sqldiode/internal/tuikit/textinput"
)

// The filter bar is DataGrip's "WHERE | ORDER BY" pair: two inline fields
// the user types into, with completion for columns, keywords and enum values.

const maxCompRows = 8

type compItem struct {
	text   string // inserted text
	label  string // shown text
	detail string
	kind   byte // 'c' column, 'k' keyword, 'v' value
}

type completion struct {
	open  bool
	items []compItem
	sel   int
	top   int
	start int // rune index in the input where the replaced word starts
}

// ---------------------------------------------------------------- editing

func (m *Model) editBuffer() *Buffer {
	b, _ := m.bufByID(m.editBuf)
	return b
}

func (m *Model) startEdit(b *Buffer, md mode) {
	m.editBuf = b.ID
	m.draftWhere, m.draftOrder = b.Where, b.OrderBy
	m.focusSide = false
	m.switchField(md)
}

func (m *Model) switchField(md mode) {
	m.mode = md
	m.input = textinput.New("")
	if md == modeWhere {
		m.input.SetValue(m.draftWhere)
	} else {
		m.input.SetValue(m.draftOrder)
	}
	m.comp = completion{}
}

func (m *Model) saveDraft() {
	if m.mode == modeWhere {
		m.draftWhere = m.input.String()
	} else {
		m.draftOrder = m.input.String()
	}
}

func (m *Model) editKey(key, text string) tea.Cmd {
	b := m.editBuffer()
	if b == nil {
		m.mode = modeNormal
		return nil
	}
	if m.comp.open {
		switch key {
		case "up", "ctrl+p":
			m.moveComp(-1)
			return nil
		case "down", "ctrl+n":
			m.moveComp(1)
			return nil
		case "tab", "enter":
			m.acceptComp(m.comp.sel)
			return nil
		case "esc":
			m.comp.open = false
			return nil
		}
	}
	switch key {
	case "esc":
		m.mode = modeNormal // drafts are discarded
		return nil
	case "enter":
		m.saveDraft()
		return m.applyDrafts(b)
	case "tab", "shift+tab":
		m.saveDraft()
		if m.mode == modeWhere {
			m.switchField(modeOrder)
		} else {
			m.switchField(modeWhere)
		}
		return nil
	case "ctrl+space", "ctrl+@":
		m.updateComp(b, true)
		return nil
	}
	if m.input.HandleKey(key, text) {
		m.updateComp(b, false)
	}
	return nil
}

func (m *Model) applyDrafts(b *Buffer) tea.Cmd {
	w, o := strings.TrimSpace(m.draftWhere), strings.TrimSpace(m.draftOrder)
	if err := readonly.CheckFragment(w, false); err != nil {
		m.switchField(modeWhere)
		return m.setMsg("WHERE: "+err.Error(), true)
	}
	if err := readonly.CheckFragment(o, true); err != nil {
		m.switchField(modeOrder)
		return m.setMsg("ORDER BY: "+err.Error(), true)
	}
	m.mode = modeNormal
	if w == b.Where && o == b.OrderBy {
		return nil
	}
	b.OrderBy = o
	return m.applyWhere(b, w)
}

// applyWhere sets the condition and reloads from the first page.
func (m *Model) applyWhere(b *Buffer, w string) tea.Cmd {
	if err := readonly.CheckFragment(w, false); err != nil {
		return m.setMsg("WHERE: "+err.Error(), true)
	}
	b.Where = strings.TrimSpace(w)
	b.Offset, b.Exact = 0, false
	return m.loadBuffer(b, placeFirst)
}

func (m *Model) applyOrder(b *Buffer, o string) tea.Cmd {
	if err := readonly.CheckFragment(o, true); err != nil {
		return m.setMsg("ORDER BY: "+err.Error(), true)
	}
	b.OrderBy = strings.TrimSpace(o)
	b.Offset = 0
	return m.loadBuffer(b, placeFirst)
}

// ---------------------------------------------------------------- completion

var whereKeywords = []string{"AND", "OR", "NOT", "IN ()", "IS NULL", "IS NOT NULL", "LIKE", "NOT LIKE",
	"BETWEEN", "NULL", "TRUE", "FALSE", "NOW()", "CURDATE()", "INTERVAL", "DATE()", "LOWER()", "EXISTS ()"}

var orderKeywords = []string{"ASC", "DESC"}

var tokRe = regexp.MustCompile("`(?:[^`]|``)*`|'(?:[^'\\\\]|\\\\.|'')*'?|[A-Za-z0-9_$.]+|<>|!=|<=|>=|[=<>(),]")

func isWordRune(r rune) bool {
	return r == '_' || r == '$' || r == '`' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127
}

func unquoteIdent(s string) string {
	if len(s) >= 2 && s[0] == '`' && s[len(s)-1] == '`' {
		return strings.ReplaceAll(s[1:len(s)-1], "``", "`")
	}
	return s
}

// valueColumn finds the column a value is being typed for: "col = ", "col IN (", "col IN ('a', ".
func valueColumn(before string) string {
	toks := tokRe.FindAllString(before, -1)
	n := len(toks)
	if n < 2 {
		return ""
	}
	switch strings.ToUpper(toks[n-1]) {
	case "=", "!=", "<>":
		return unquoteIdent(toks[n-2])
	case "(", ",":
		for i := n - 1; i >= 2; i-- {
			if toks[i] == "(" {
				if strings.EqualFold(toks[i-1], "IN") {
					return unquoteIdent(toks[i-2])
				}
				return ""
			}
		}
	}
	return ""
}

func (m *Model) updateComp(b *Buffer, force bool) {
	text := m.input.Value
	pos := m.input.Pos
	start := pos
	for start > 0 && isWordRune(text[start-1]) {
		start--
	}
	prefix := string(text[start:pos])
	quoted := start > 0 && text[start-1] == '\''
	if quoted {
		start--
	}
	var items []compItem
	valueCtx := false
	if m.mode == modeWhere && b.Info != nil {
		if col, ok := b.Info.Column(valueColumn(string(text[:start]))); ok && len(col.EnumValues) > 0 {
			valueCtx = true
			for _, v := range col.EnumValues {
				items = append(items, compItem{text: query.Literal(v, false), label: termtext.Line(query.Literal(v, false)), detail: termtext.Line(col.Name), kind: 'v'})
			}
		}
	}
	if quoted && !valueCtx {
		m.comp = completion{}
		return
	}
	if !valueCtx {
		if b.Info != nil {
			for _, c := range b.Info.Columns {
				detail := c.ColumnType
				if c.Key == "PRI" {
					detail += " · PK"
				} else if _, ok := b.Info.FK(c.Name); ok {
					detail += " · FK"
				}
				items = append(items, compItem{text: query.Ident(c.Name), label: termtext.Line(c.Name), detail: termtext.Line(detail), kind: 'c'})
			}
		}
		kws := whereKeywords
		if m.mode == modeOrder {
			kws = orderKeywords
		}
		for _, k := range kws {
			items = append(items, compItem{text: k, label: k, kind: 'k'})
		}
	}
	items = rankComp(items, strings.Trim(prefix, "`"), valueCtx)
	if len(items) == 0 || (!force && !valueCtx && prefix == "") {
		m.comp = completion{}
		return
	}
	if len(items) == 1 && strings.EqualFold(items[0].label, strings.Trim(prefix, "`")) && !force {
		m.comp = completion{}
		return
	}
	m.comp = completion{open: true, items: items, start: start}
}

// rankComp keeps prefix matches first, then substring matches.
func rankComp(items []compItem, prefix string, valueCtx bool) []compItem {
	p := strings.ToLower(prefix)
	if p == "" {
		return items
	}
	var first, rest []compItem
	for _, it := range items {
		l := strings.ToLower(strings.Trim(it.label, "'"))
		switch {
		case strings.HasPrefix(l, p):
			first = append(first, it)
		case strings.Contains(l, p):
			rest = append(rest, it)
		}
	}
	return append(first, rest...)
}

func (m *Model) moveComp(d int) {
	n := len(m.comp.items)
	if n == 0 {
		return
	}
	m.comp.sel = (m.comp.sel + d + n) % n
	if m.comp.sel < m.comp.top {
		m.comp.top = m.comp.sel
	}
	if m.comp.sel >= m.comp.top+maxCompRows {
		m.comp.top = m.comp.sel - maxCompRows + 1
	}
}

func (m *Model) acceptComp(i int) {
	if i < 0 || i >= len(m.comp.items) {
		return
	}
	it := m.comp.items[i]
	v := m.input.Value
	pos := m.input.Pos
	end := pos
	for end < len(v) && isWordRune(v[end]) {
		end++
	}
	if it.kind == 'v' && end < len(v) && v[end] == '\'' {
		end++ // replace the closing quote too
	}
	ins := []rune(it.text)
	cursor := m.comp.start + len(ins)
	if strings.HasSuffix(it.text, "()") {
		cursor-- // place the cursor inside the parentheses
	}
	nv := append(append(append([]rune{}, v[:m.comp.start]...), ins...), v[end:]...)
	m.input.Value, m.input.Pos = nv, cursor
	m.comp = completion{}
}

// ---------------------------------------------------------------- render

type barLayout struct {
	whereX, whereW int
	orderX, orderW int
	whereClear     int // x of ✕, -1 if none
	orderClear     int
	pagerX         int // x of ◀ (▶ is two to the right), -1 if the bar is too narrow
	rng            string
}

// pagerTail follows the row range at the right end of the bar.
const pagerTail = "   ◀ ▶ "

const fieldChrome = 3 // icon + spaces before the text

func (m *Model) fieldText(b *Buffer, md mode) string {
	switch {
	case m.mode == md && m.editBuf == b.ID:
		return m.input.String()
	case md == modeWhere:
		if m.mode == modeOrder && m.editBuf == b.ID {
			return m.draftWhere
		}
		return b.Where
	default:
		if m.mode == modeWhere && m.editBuf == b.ID {
			return m.draftOrder
		}
		return b.OrderBy
	}
}

// layoutBar puts the row range and the ◀ ▶ page buttons at the right end, as
// long as the fields keep 40 columns. It sizes the WHERE field to its text
// (between 35% and 70% of the rest); ORDER BY gets what is left.
func (m *Model) layoutBar(b *Buffer, w int) barLayout {
	pagerX := -1
	rng := " " + b.rangeText()
	if pw := ansi.StringWidth(rng + pagerTail); w-pw >= 40 {
		w -= pw
		pagerX = w + ansi.StringWidth(rng) + 3
	}
	wt := ansi.StringWidth(m.fieldText(b, modeWhere))
	whereW := max(min(wt+fieldChrome+4, w*70/100), max(w*35/100, 24))
	whereW = min(whereW, w-12)
	l := barLayout{whereX: 0, whereW: whereW, orderX: whereW + 1, orderW: w - whereW - 1, whereClear: -1, orderClear: -1, pagerX: pagerX}
	if pagerX >= 0 {
		l.rng = rng
	}
	if b.Where != "" && !(m.mode == modeWhere && m.editBuf == b.ID) {
		l.whereClear = l.whereX + l.whereW - 2
	}
	if b.OrderBy != "" && !(m.mode == modeOrder && m.editBuf == b.ID) {
		l.orderClear = l.orderX + l.orderW - 2
	}
	return l
}

func (m *Model) renderField(b *Buffer, md mode, w int, clear bool) string {
	editing := m.mode == md && m.editBuf == b.ID
	icon, label := "▽", "WHERE"
	if md == modeOrder {
		icon, label = "≡", "ORDER BY"
	}
	iconS := style.Dim
	if editing {
		iconS = style.AccentS
	}
	contentW := w - fieldChrome
	if clear {
		contentW -= 2
	}
	var body string
	text := m.fieldText(b, md)
	switch {
	case editing:
		body = m.input.View(contentW, true, style.Base)
	case text == "":
		body = style.Dim.Render(label)
	default:
		body = highlightFragment(ansi.Truncate(text, contentW, "…"))
	}
	out := " " + iconS.Render(icon) + " " + padTo(body, contentW)
	if clear {
		out += " " + style.ErrorText.Render("✕")
	}
	bg := style.BgAlt
	if editing {
		bg = style.BgSel
	}
	return lipgloss.NewStyle().Background(bg).Render(padTo(out, w))
}

var fragKeywordRe = regexp.MustCompile(`(?i)\b(AND|OR|NOT|IN|IS|NULL|LIKE|BETWEEN|ASC|DESC|TRUE|FALSE|INTERVAL|EXISTS)\b`)

// highlightFragment colours keywords and string literals of a typed fragment.
func highlightFragment(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		i := strings.IndexByte(s, '\'')
		plain := s
		if i >= 0 {
			plain = s[:i]
		}
		out.WriteString(fragKeywordRe.ReplaceAllStringFunc(plain, func(k string) string {
			return style.AccentS.Render(k) + "\x1b[39m"
		}))
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i+1:], '\'')
		if j < 0 {
			out.WriteString(lipglossFg(style.Green).Render(s[i:]))
			break
		}
		out.WriteString(lipglossFg(style.Green).Render(s[i : i+j+2]))
		s = s[i+j+2:]
	}
	return out.String()
}

func (m *Model) renderFilterBar(b *Buffer, w int) string {
	l := m.layoutBar(b, w)
	out := m.renderField(b, modeWhere, l.whereW, l.whereClear >= 0) + style.Dim.Render("│") +
		m.renderField(b, modeOrder, l.orderW, l.orderClear >= 0)
	if l.pagerX < 0 {
		return out
	}
	prevS, nextS := style.Button, style.Button
	if b.Offset == 0 {
		prevS = style.Dim
	}
	if b.LastPage {
		nextS = style.Dim
	}
	return out + style.Base.Render(l.rng) + "   " + prevS.Render("◀") + " " + nextS.Render("▶") + " "
}

// compRect places the completion list under the word being completed.
func (m *Model) compRect() rect {
	b := m.editBuffer()
	if b == nil || !m.comp.open {
		return rect{}
	}
	mr := m.mainRect()
	l := m.layoutBar(b, mr.w)
	fx := l.whereX
	if m.mode == modeOrder {
		fx = l.orderX
	}
	w := 20
	for _, it := range m.comp.items {
		w = max(w, ansi.StringWidth(it.label)+ansi.StringWidth(it.detail)+8)
	}
	w = min(w, 60)
	h := min(len(m.comp.items), maxCompRows) + 2
	x := mr.x + fx + fieldChrome + min(ansi.StringWidth(string(m.input.Value[:m.comp.start])), 40)
	x = max(0, min(x, m.width-w))
	return rect{x, mr.y + 1, w, h}
}

func (m *Model) renderComp() (string, rect) {
	r := m.compRect()
	inner := r.w - 2
	var lines []string
	for i := 0; i < maxCompRows && m.comp.top+i < len(m.comp.items); i++ {
		idx := m.comp.top + i
		it := m.comp.items[idx]
		mark := map[byte]string{'c': "▪ ", 'k': "k ", 'v': "' "}[it.kind]
		ms := map[byte]lipglossStyle{'c': lipglossFg(style.Cyan), 'k': style.AccentS, 'v': lipglossFg(style.Green)}[it.kind]
		ls, ds := style.Base, style.Dim
		if idx == m.comp.sel {
			ms, ls, ds = style.Cur(ms), style.Cur(ls).Bold(true), style.Cur(ds)
		}
		gap := max(inner-2-ansi.StringWidth(it.label)-ansi.StringWidth(it.detail), 1)
		line := ms.Render(mark) + ls.Render(it.label+strings.Repeat(" ", gap)) + ds.Render(it.detail)
		lines = append(lines, ansi.Truncate(line, inner, "…"))
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(style.Border).Width(r.w).Render(strings.Join(lines, "\n"))
	return box, r
}
