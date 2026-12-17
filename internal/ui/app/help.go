package app

import (
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/tuikit/keys"
	"github.com/theduman/sqldiode/internal/tuikit/picker"
	"github.com/theduman/sqldiode/internal/tuikit/style"
)

// helpPopup is the help screen. It lists every key and changes them.
type helpPopup struct {
	cursor int // row, counted over all groups
	scroll int // first line shown
	edit   *keyEdit
	note   string // result of the last change
	bad    bool   // note is an error
}

// keyEdit is a change of one action's keys while the new key is pressed.
type keyEdit struct {
	name    string
	add     bool     // keep the keys it has
	pressed []string // so far
	ready   *keys.Edit
	err     error
}

// helpFooter is the height of the part under the list: a line, then two
// lines of text.
const helpFooter = 3

type helpLine struct {
	text string
	row  int // -1: title or empty line
}

func (m *Model) openHelp() { m.popup = &helpPopup{} }

func (m *Model) canChange(name string) bool {
	return name == keys.LeaderName || slices.Contains(m.keymap.Names(), name)
}

// ---------------------------------------------------------------- hints

// connHint is how to open the connection list: its key, or the command.
func (m *Model) connHint() string {
	if k := m.keymap.Hint("connections"); k != "" {
		return k
	}
	return ":conn"
}

// tips are the keys on the start screen.
func (m *Model) tips(find string) [][2]string {
	var out [][2]string
	for _, t := range [][2]string{{"find", find}, {"buffers", "buffer list"}, {"connections", "choose connection"},
		{"sidebar.toggle", "toggle sidebar"}, {"help", "all keys"}} {
		if k := m.keymap.Hint(t[0]); k != "" {
			out = append(out, [2]string{k, t[1]})
		}
	}
	if k := m.keymap.Hint("command"); k != "" {
		out = append(out, [2]string{k + "q", "quit"})
	}
	return out
}

// keysHint is the right end of the status bar.
func (m *Model) keysHint() string {
	s, color := " "+keys.Pretty([]string{m.keymap.Leader()})+" leader", style.FgDim
	if len(m.opts.KeyWarnings) > 0 {
		s, color = " ⚠ keys.yaml", style.Yellow
	}
	if k := m.keymap.Hint("help"); k != "" {
		s += " · " + k + " help"
	}
	return style.Status.Foreground(color).Render(s + " ")
}

func (m *Model) leaderTitle() string {
	k := keys.Pretty([]string{m.keymap.Leader()})
	if m.keymap.Leader() == keys.Leader {
		k += " Space"
	}
	return k + " (leader)"
}

// withLeader puts the leader key itself on top of its group.
func (m *Model) withLeader(gs []keys.HelpGroup) []keys.HelpGroup {
	row := keys.HelpRow{Keys: keys.Pretty([]string{m.keymap.Leader()}), Desc: "Leader key: starts the keys below", Name: keys.LeaderName}
	if len(gs) > 0 && gs[0].Title == m.leaderTitle() {
		gs[0].Rows = append([]keys.HelpRow{row}, gs[0].Rows...)
		return gs
	}
	return append([]keys.HelpGroup{{Title: m.leaderTitle(), Rows: []keys.HelpRow{row}}}, gs...)
}

// ---------------------------------------------------------------- list

func (m *Model) helpRows() []keys.HelpRow {
	var out []keys.HelpRow
	for _, g := range m.helpGroups() {
		out = append(out, g.Rows...)
	}
	return out
}

// helpLines is the list at width w; a long row takes several lines.
func (m *Model) helpLines(p *helpPopup, w int) []helpLine {
	groups := m.helpGroups()
	keyW := 6
	for _, g := range groups {
		for _, r := range g.Rows {
			keyW = max(keyW, min(ansi.StringWidth(r.Keys), 18))
		}
	}
	var out []helpLine
	if len(m.opts.KeyWarnings) > 0 {
		out = append(out, helpLine{style.Warn.Render(" Mistakes in keys.yaml "), -1})
		for _, l := range wrapLines(m.opts.KeyWarnings, w) {
			out = append(out, helpLine{l, -1})
		}
		out = append(out, helpLine{"", -1})
	}
	row := 0
	for i, g := range groups {
		if i > 0 {
			out = append(out, helpLine{"", -1})
		}
		out = append(out, helpLine{style.Title.Render(g.Title), -1})
		for _, r := range g.Rows {
			text := "  " + style.AccentS.Render(padTo(r.Keys, keyW)) + "  " + r.Desc
			if m.keymap.Changed(r.Name) {
				text += style.Dim.Render("  (default: " + m.prettySeqs(m.keymap.DefaultKeys(r.Name)) + ")")
			}
			for _, l := range wrapLines([]string{text}, w) {
				if row == p.cursor {
					l = style.Cursor.Render(padTo(ansi.Strip(l), w))
				}
				out = append(out, helpLine{l, row})
			}
			row++
		}
	}
	return out
}

func (m *Model) prettySeqs(seqs []string) string {
	if len(seqs) == 0 {
		return "no key"
	}
	var out []string
	for _, s := range seqs {
		out = append(out, m.keymap.PrettySeq(s))
	}
	return strings.Join(out, " ")
}

func (m *Model) renderHelp(p *helpPopup, w, h int) string {
	inner, rows := w-4, max(h-2-helpFooter, 1)
	lines := m.helpLines(p, inner)
	first, last := -1, 0
	for i, l := range lines {
		if l.row == p.cursor {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if p.cursor == 0 && last < rows {
		first = 0 // with the titles above the first row
	}
	p.scroll = max(p.scroll, last-rows+1)
	p.scroll = max(0, min(p.scroll, first, len(lines)-rows))
	var out []string
	for i := range rows {
		l := ""
		if p.scroll+i < len(lines) {
			l = ansi.Truncate(lines[p.scroll+i].text, inner, "…")
		}
		out = append(out, l)
	}
	out = append(out, style.Dim.Render(strings.Repeat("─", inner)))
	for _, l := range m.helpFoot(p) {
		out = append(out, ansi.Truncate(l, inner, "…"))
	}
	return picker.Titled(style.Popup.Width(w).Height(h).Render(strings.Join(out, "\n")), "Help")
}

// helpFoot is the two lines under the list.
func (m *Model) helpFoot(p *helpPopup) [2]string {
	e := p.edit
	if e == nil {
		note := style.OK.Render(p.note)
		if p.bad {
			note = style.ErrorText.Render(p.note)
		}
		return [2]string{note, style.Dim.Render("e change key · a add key · d default · x no key · esc close")}
	}
	what := style.Bold.Render(m.keymap.Describe(e.name)) + style.Dim.Render(" (now "+m.prettySeqs(m.keymap.CurrentKeys(e.name))+")")
	if len(e.pressed) == 0 {
		verb := ": press the new key"
		if e.add {
			verb = ": press one more key for it"
		}
		return [2]string{what + verb, style.Dim.Render("esc cancel")}
	}
	what += " → " + style.AccentS.Render(keys.Pretty(e.pressed))
	var pre *keys.PrefixError
	switch {
	case errors.As(e.err, &pre):
		return [2]string{what + " …", style.Muted.Render(pre.Error()+": press one more key") + style.Dim.Render(" · backspace undo · esc cancel")}
	case e.err != nil:
		return [2]string{what, style.ErrorText.Render(e.err.Error()) + style.Dim.Render(" · backspace undo · esc cancel")}
	case len(e.ready.Taken) > 0:
		return [2]string{what, style.Muted.Render("⏎ save, and take it from "+quoted(e.ready.Taken)) + style.Dim.Render(" · backspace undo · esc cancel")}
	}
	return [2]string{what, style.Dim.Render("⏎ save · backspace undo · esc cancel")}
}

func quoted(ss []string) string { return `"` + strings.Join(ss, `", "`) + `"` }

// ---------------------------------------------------------------- keys & mouse

func (m *Model) helpMove(p *helpPopup, d int) {
	if p.edit == nil {
		p.cursor = max(0, min(p.cursor+d, len(m.helpRows())-1))
	}
}

// helpClick puts the cursor on the row at line y of the popup.
func (m *Model) helpClick(p *helpPopup, y int) {
	r := m.popupRect()
	lines := m.helpLines(p, r.w-4)
	if i := p.scroll + y; p.edit == nil && y >= 0 && y < r.h-2-helpFooter && i < len(lines) && lines[i].row >= 0 {
		p.cursor = lines[i].row
	}
}

func (m *Model) helpKey(p *helpPopup, key string) tea.Cmd {
	if p.edit != nil {
		m.editKeyPress(p, key)
		return nil
	}
	page := max((m.popupRect().h-helpFooter)/2, 1)
	switch key {
	case "j", "down":
		m.helpMove(p, 1)
	case "k", "up":
		m.helpMove(p, -1)
	case "ctrl+d", "pgdown":
		m.helpMove(p, page)
	case "ctrl+u", "pgup":
		m.helpMove(p, -page)
	case "g", "home":
		p.cursor = 0
	case "G", "end":
		m.helpMove(p, 1<<20)
	case "esc", "q", "?":
		m.popup = nil
	case "e", "enter", "a", "d", "x":
		p.note, p.bad = "", false
		row := m.helpRows()[p.cursor]
		switch {
		case !m.canChange(row.Name):
			p.note, p.bad = "this key cannot be changed", true
		case key == "d":
			ed, err := m.keymap.Reset(row.Name)
			m.saveKeys(p, row.Name, ed, err)
		case row.Name == keys.LeaderName && (key == "x" || key == "a"):
			p.note, p.bad = "the leader is one key: e changes it", true
		case key == "x":
			ed, err := m.keymap.Set(row.Name, nil)
			m.saveKeys(p, row.Name, ed, err)
		default:
			p.edit = &keyEdit{name: row.Name, add: key == "a"}
		}
	}
	return nil
}

// editKeyPress takes the new key. Enter and backspace can be the new key
// themselves as long as nothing is pressed yet.
func (m *Model) editKeyPress(p *helpPopup, key string) {
	e := p.edit
	switch {
	case key == "esc":
		p.edit = nil
		return
	case key == "enter" && len(e.pressed) > 0:
		if e.err == nil {
			p.edit = nil
			m.saveKeys(p, e.name, e.ready, nil)
		}
		return
	case key == "backspace" && len(e.pressed) > 0:
		e.pressed = e.pressed[:len(e.pressed)-1]
		if len(e.pressed) == 0 {
			return
		}
	case e.name == keys.LeaderName:
		e.pressed = []string{key}
	default:
		e.pressed = append(e.pressed, key)
	}
	var seqs []string
	if e.add {
		seqs = append(seqs, m.keymap.CurrentKeys(e.name)...)
	}
	e.ready, e.err = m.keymap.Set(e.name, append(seqs, m.keymap.FileSeq(e.pressed)))
}

// saveKeys writes a change to the keys file and uses it from now on.
func (m *Model) saveKeys(p *helpPopup, name string, ed *keys.Edit, err error) {
	if err == nil && m.opts.SaveKeys != nil {
		err = m.opts.SaveKeys(ed.Changes)
	}
	if err != nil {
		p.note, p.bad = err.Error(), true
		return
	}
	m.keymap = ed.Map
	m.keyState.Reset()
	p.note, p.bad = "saved: "+m.keymap.Describe(name)+" is "+m.prettySeqs(m.keymap.CurrentKeys(name)), false
	if len(ed.Taken) > 0 {
		p.note += " (taken from " + quoted(ed.Taken) + ")"
	}
	// the list is in another order now: stay on the same action
	for i, r := range m.helpRows() {
		if r.Name == name {
			p.cursor = i
			break
		}
	}
}
