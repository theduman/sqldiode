package app

import (
	"fmt"
	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/tuikit/spin"
	"image/color"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/tuikit/grid"
	"github.com/theduman/sqldiode/internal/tuikit/keys"
	"github.com/theduman/sqldiode/internal/tuikit/picker"
	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
)

type lipglossStyle = lipgloss.Style

func lipglossFg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

const (
	titleY  = 0
	tabsY   = 1
	bodyTop = 2
)

func (m *Model) bodyHeight() int { return max(m.height-4, 3) }
func (m *Model) statusY() int    { return m.height - 2 }

func (m *Model) sideRect() rect {
	if !m.sideVisible {
		return rect{}
	}
	return rect{0, bodyTop, m.sideW, m.bodyHeight()}
}

func (m *Model) mainRect() rect {
	x := 0
	if m.sideVisible {
		x = m.sideW
	}
	return rect{x, bodyTop, max(m.width-x, 10), m.bodyHeight()}
}

// gridRect is where the grid (header + rows) is drawn inside the main area.
func (m *Model) gridRect() rect {
	r := m.mainRect()
	return rect{r.x, r.y + 1, r.w, r.h - 1}
}

func padTo(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw > w {
		return ansi.Truncate(s, w, "")
	}
	return s + strings.Repeat(" ", w-sw)
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "sqldiode"
	return v
}

func (m *Model) render() string {
	if m.width < 20 || m.height < 8 {
		return "window too small"
	}
	// Database text is made visible where it enters the UI (termtext.Line /
	// Block); Frame drops any escape sequence that still slipped through.
	return termtext.Frame(m.compose())
}

func (m *Model) compose() string {
	var lines []string
	lines = append(lines, m.renderTitle())
	border := style.Dim.Render("│")
	if m.focusSide {
		border = style.AccentS.Render("│")
	}
	mw := m.mainRect().w
	tabs := m.renderTabs()
	if m.sideVisible {
		tabs = strings.Repeat(" ", m.sideW-1) + border + tabs
	}
	lines = append(lines, tabs)

	bh := m.bodyHeight()
	main := m.renderMain()
	var side []string
	if m.sideVisible {
		side = m.renderSidebar(m.sideW-1, bh)
	}
	for i := 0; i < bh; i++ {
		var l string
		if m.sideVisible {
			l = padTo(side[i], m.sideW-1) + border
		}
		ml := ""
		if i < len(main) {
			ml = main[i]
		}
		lines = append(lines, l+padTo(ml, mw))
	}
	lines = append(lines, m.renderStatus(), m.renderCmdLine())
	base := strings.Join(lines, "\n")

	var layers []*lipgloss.Layer
	if m.whichKey && len(m.keyState.Pending) > 0 {
		if s, r := m.renderWhichKey(); s != "" {
			layers = append(layers, lipgloss.NewLayer(s).X(r.x).Y(r.y).Z(1))
		}
	}
	if m.popup != nil {
		s, r := m.renderPopup()
		layers = append(layers, lipgloss.NewLayer(s).X(r.x).Y(r.y).Z(2))
	}
	if (m.mode == modeWhere || m.mode == modeOrder) && m.comp.open {
		s, r := m.renderComp()
		layers = append(layers, lipgloss.NewLayer(s).X(r.x).Y(r.y).Z(3))
	}
	if len(layers) == 0 {
		return base
	}
	all := append([]*lipgloss.Layer{lipgloss.NewLayer(base)}, layers...)
	return lipgloss.NewCompositor(all...).Render()
}

func (m *Model) renderTitle() string {
	left := style.Title.Render(" ⛁ " + m.connTitle())
	if b := m.curBuf(); b != nil {
		left += style.Dim.Render(" ▸ ") + style.Base.Render(b.FullName())
	}
	var badges []string
	if src := m.sources[m.active]; src != nil {
		info := src.ServerInfo()
		c := src.Conn()
		switch {
		case info.TLSCipher != "" && (c.TLS == config.TLSVerify || c.TLS == config.TLSVerifyCA):
			badges = append(badges, style.OK.Render("TLS ✓"))
		case info.TLSCipher != "" && !c.IsLoopback():
			// encrypted, but the certificate was not checked (preferred):
			// anyone in between could have answered
			badges = append(badges, style.Warn.Render(" TLS (unverified) "))
		case info.TLSCipher != "":
			badges = append(badges, style.OK.Render("TLS"))
		case !c.IsLoopback():
			badges = append(badges, style.Danger.Render(" ⚠ no TLS "))
		}
		if info.RWUser() {
			badges = append(badges, style.Warn.Render(" ⚠ RW user "))
		}
		badges = append(badges, style.Dim.Render("MySQL "+termtext.Line(info.Version)))
	}
	right := strings.Join(badges, " ") + " "
	gap := m.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return padTo(left, m.width)
	}
	return left + strings.Repeat(" ", gap) + right
}

type tabItem struct {
	x0, x1 int // [x0, x1)
	idx    int // buffer index, -1 = [+]
}

func (m *Model) tabLabel(i int) string {
	b := m.buffers[i]
	s := fmt.Sprintf(" %d %s ", i+1, b.Title())
	if b.Loading {
		s = fmt.Sprintf(" %d %s %s ", i+1, b.Title(), spin.Frame(m.opts.Now()))
	}
	return s
}

const tabPlus = " + "

// noTabs is the tab line when nothing is open.
func (m *Model) noTabs() string {
	if k := m.keymap.Hint("find"); k != "" {
		return "  no buffers — " + k + " opens a table  "
	}
	return "  no buffers  "
}

// tabSpot is where the current tab was when it was last scrolled into view.
type tabSpot struct {
	buf           *Buffer
	x0, x1, avail int
}

// tabLayout returns the visible part of each tab. The tabs are one strip over
// the main area, scrolled by tabLeft; [+] follows the last tab and stays at the
// right edge when the strip is longer than the screen.
func (m *Model) tabLayout() []tabItem {
	r := m.mainRect()
	avail := r.w - ansi.StringWidth(tabPlus) - 1
	strip := make([]tabItem, len(m.buffers))
	end := 0
	for i := range m.buffers {
		w := ansi.StringWidth(m.tabLabel(i))
		strip[i] = tabItem{end, end + w, i}
		end += w + 1
	}
	if b := m.curBuf(); b != nil {
		// Only when the current tab changed or moved, so that the wheel can
		// scroll away from it.
		c := strip[m.cur]
		if spot := (tabSpot{b, c.x0, c.x1, avail}); spot != m.tabSpot {
			m.tabSpot = spot
			m.tabLeft = min(max(m.tabLeft, c.x1-avail), c.x0)
		}
	} else {
		end = ansi.StringWidth(m.noTabs())
	}
	m.tabLeft = max(min(m.tabLeft, end-1-avail), 0)

	var items []tabItem
	for _, it := range strip {
		x0, x1 := max(it.x0-m.tabLeft, 0), min(it.x1-m.tabLeft, avail)
		if x0 < x1 {
			items = append(items, tabItem{r.x + x0, r.x + x1, it.idx})
		}
	}
	x := r.x + min(end-m.tabLeft, avail+1)
	return append(items, tabItem{x, x + ansi.StringWidth(tabPlus), -1})
}

// renderTabs draws the tab line of the main area (without the sidebar's part).
func (m *Model) renderTabs() string {
	items := m.tabLayout()
	r := m.mainRect()
	var b strings.Builder
	for i := range m.buffers {
		st := style.TabOff
		if i == m.cur {
			st = style.TabOn
		}
		b.WriteString(st.Render(m.tabLabel(i)) + " ")
	}
	if len(m.buffers) == 0 {
		b.WriteString(style.Dim.Render(m.noTabs()))
	}
	w := items[len(items)-1].x0 - r.x // up to [+]
	// The column before [+] stays empty.
	tabs := padTo(ansi.Cut(b.String(), m.tabLeft, m.tabLeft+w-1), w)
	return padTo(tabs+style.Button.Render(tabPlus), r.w)
}

func (m *Model) gridParams(b *Buffer) grid.Params {
	r := m.gridRect()
	p := grid.Params{
		Cols: b.Cols, Rows: b.Rows,
		CurRow: b.CurRow, CurCol: b.CurCol, Top: b.Top, Left: b.Left,
		RowNumStart: b.Offset + 1,
		Width:       r.w, Height: r.h,
		Focused: !m.focusSide && m.popup == nil,
		Hit:     m.searchHit(b),
	}
	grid.Fit(&p)
	b.Top, b.Left, b.CurRow, b.CurCol = p.Top, p.Left, p.CurRow, p.CurCol
	return p
}

func (m *Model) renderMain() []string {
	r := m.mainRect()
	b := m.curBuf()
	if b == nil {
		return m.renderWelcome(r.w, r.h)
	}
	if b.Kind != kindData {
		return m.renderText(b, r.w, r.h)
	}
	lines := []string{m.renderFilterBar(b, r.w)}
	switch {
	case b.Err != nil && len(b.Rows) == 0:
		lines = append(lines, "", style.ErrorText.Render(" "+b.Err.Error()))
		return lines
	case b.Info == nil && b.Loading:
		now := m.opts.Now()
		lines = append(lines, "", style.Dim.Render(" "+spin.Frame(now)+" loading… "+spin.Elapsed(now.Sub(b.busySince))+" (esc: cancel)"))
		return lines
	}
	p := m.gridParams(b)
	if b.Err != nil {
		p.EmptyMessage = termtext.Line(b.Err.Error())
	}
	lines = append(lines, strings.Split(grid.Render(p), "\n")...)
	return lines
}

// renderText draws a DDL or index buffer.
func (m *Model) renderText(b *Buffer, w, h int) []string {
	var lines []string
	what, highlight := "structure", highlightSQL
	if b.Kind == kindIndexes {
		what, highlight = "indexes", styleIndexLine
	}
	lines = append(lines, style.Muted.Render(" "+b.FullName()+" — "+what+" (read-only)"))
	if b.Loading {
		return append(lines, style.Dim.Render(" "+spin.Frame(m.opts.Now())+" loading…"))
	}
	if b.Err != nil {
		return append(lines, style.ErrorText.Render(" "+b.Err.Error()))
	}
	re := m.searchRe()
	for i := 0; i < h-1; i++ {
		idx := b.Scroll + i
		if idx >= len(b.Lines) {
			break
		}
		text := highlight(b.Lines[idx])
		if re != nil && re.MatchString(b.Lines[idx]) {
			text = markHits(b.Lines[idx], re, idx == b.TextHit-1)
		}
		lines = append(lines, " "+text)
	}
	return lines
}

var sqlKeywordRe = regexp.MustCompile(`\b(CREATE TABLE|PRIMARY KEY|UNIQUE KEY|FOREIGN KEY|REFERENCES|CONSTRAINT|KEY|NOT NULL|DEFAULT|AUTO_INCREMENT|ENGINE|CHARSET|COLLATE|NULL|ON DELETE|ON UPDATE|CASCADE)\b`)

// highlightSQL colours DDL keywords and backtick identifiers.
func highlightSQL(line string) string {
	var b strings.Builder
	last := 0
	for _, loc := range sqlKeywordRe.FindAllStringIndex(line, -1) {
		b.WriteString(highlightIdents(line[last:loc[0]]))
		b.WriteString(style.AccentS.Render(line[loc[0]:loc[1]]))
		last = loc[1]
	}
	b.WriteString(highlightIdents(line[last:]))
	return b.String()
}

func highlightIdents(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i+1:], '`')
		if j < 0 {
			break
		}
		b.WriteString(style.Base.Render(s[:i]))
		b.WriteString(lipglossFg(style.Cyan).Render(s[i : i+j+2]))
		s = s[i+j+2:]
	}
	b.WriteString(style.Base.Render(s))
	return b.String()
}

func (m *Model) renderWelcome(w, h int) []string {
	lines := []string{"", style.Title.Render("  sqldiode") + style.Dim.Render("  — read-only MySQL browser"), ""}
	for _, t := range m.tips("find table") {
		lines = append(lines, "    "+style.AccentS.Render(fmt.Sprintf("%-4s", t[0]))+"  "+style.Base.Render(t[1]))
	}
	return lines
}

func (m *Model) renderStatus() string {
	modeName, ms := " NORMAL ", style.Mode
	switch {
	case m.mode == modeCommand:
		modeName, ms = " COMMAND ", style.Mode.Background(style.Purple)
	case m.mode == modeSearch:
		modeName, ms = " SEARCH ", style.Mode.Background(style.Yellow)
	case m.mode == modeWhere:
		modeName, ms = " WHERE ", style.Mode.Background(style.Cyan)
	case m.mode == modeOrder:
		modeName, ms = " ORDER BY ", style.Mode.Background(style.Cyan)
	case m.popup != nil:
		modeName, ms = " POPUP ", style.Mode.Background(style.Accent)
	}
	parts := []string{ms.Render(modeName)}
	sep := style.Status.Foreground(style.FgDim).Render(" │ ")
	st := style.Status
	if m.focusSide {
		parts = append(parts, st.Render(" sidebar"))
	}
	if b := m.curBuf(); b != nil {
		parts = append(parts, st.Render(" "+b.Title()))
		if rt := b.rangeText(); rt != "" {
			parts = append(parts, sep+st.Render(rt))
		}
		switch {
		case b.running():
			now := m.opts.Now()
			parts = append(parts, sep+st.Foreground(style.Yellow).Render(spin.Frame(now)+" "+spin.Elapsed(now.Sub(b.busySince))+" · esc: cancel"))
		case b.Elapsed > 0:
			parts = append(parts, sep+st.Foreground(style.FgMuted).Render(fmt.Sprintf("%d ms", b.Elapsed.Milliseconds())))
		}
		if term := m.searchTerm(); term != "" {
			cur, total := m.searchCount(b)
			parts = append(parts, sep+st.Foreground(style.Yellow).Render("/"+term+" "+searchCountText(cur, total)))
		}
	}
	left := strings.Join(parts, "")
	right := ""
	if m.keyState.Active() {
		pend := keys.Pretty(m.keyState.Pending)
		if m.keyState.Count > 0 {
			pend = fmt.Sprint(m.keyState.Count) + pend
		}
		right = st.Foreground(style.Yellow).Bold(true).Render(" " + pend + " ")
	} else {
		right = m.keysHint()
	}
	gap := m.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 0 {
		return ansi.Truncate(left, m.width, "")
	}
	return left + st.Render(strings.Repeat(" ", gap)) + right
}

func (m *Model) renderCmdLine() string {
	if m.quitAsked() { // also while typing
		return padTo(style.WarnText.Render(" "+m.msg), m.width)
	}
	switch m.mode {
	case modeCommand, modeSearch:
		return padTo(m.input.View(m.width, true, style.Base), m.width)
	case modeWhere, modeOrder:
		if m.msgErr && m.msg != "" {
			return padTo(style.ErrorText.Render(" "+m.msg), m.width)
		}
		return padTo(style.Muted.Render(" ⏎ apply · esc cancel · tab WHERE ⇄ ORDER BY · ctrl+space suggestions · ↑↓ select"), m.width)
	}
	if m.msg != "" {
		if m.msgErr {
			return padTo(style.ErrorText.Render(" "+m.msg), m.width)
		}
		return padTo(style.Muted.Render(" "+m.msg), m.width)
	}
	return strings.Repeat(" ", m.width)
}

func (m *Model) renderWhichKey() (string, rect) {
	conts := m.keymap.Continuations(m.keyState.Pending, m.keyContext())
	if len(conts) == 0 {
		return "", rect{}
	}
	var items []string
	maxW := 0
	for _, c := range conts {
		k := keys.Pretty(c.Keys[len(m.keyState.Pending):])
		it := style.AccentS.Render(fmt.Sprintf("%-6s", k)) + style.Base.Render(c.Desc)
		items = append(items, it)
		maxW = max(maxW, ansi.StringWidth(it))
	}
	colW := maxW + 3
	inner := m.width - 4
	cols := max(inner/colW, 1)
	rows := (len(items) + cols - 1) / cols
	var lines []string
	for r := 0; r < rows; r++ {
		var l string
		for c := 0; c < cols; c++ {
			i := c*rows + r
			if i < len(items) {
				l += padTo(items[i], colW)
			}
		}
		lines = append(lines, l)
	}
	title := keys.Pretty(m.keyState.Pending) + " …"
	box := style.Popup.Width(m.width).Render(strings.Join(lines, "\n"))
	box = picker.Titled(box, title)
	h := lipgloss.Height(box)
	return box, rect{0, m.statusY() - h, m.width, h}
}
