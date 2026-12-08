// Package textinput is a minimal single-line editor with readline keys.
package textinput

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type Model struct {
	Value  []rune
	Pos    int
	Prompt string
}

func New(prompt string) Model { return Model{Prompt: prompt} }

func (m *Model) SetValue(s string) {
	m.Value = []rune(s)
	m.Pos = len(m.Value)
}

func (m *Model) String() string { return string(m.Value) }

// HandleKey applies an editing key. It returns false for keys it does not
// handle (enter, esc, tab, …) so the caller can act on them.
func (m *Model) HandleKey(key, text string) bool {
	switch key {
	case "backspace", "ctrl+h":
		if m.Pos > 0 {
			m.Value = append(m.Value[:m.Pos-1], m.Value[m.Pos:]...)
			m.Pos--
		}
	case "delete", "ctrl+d":
		if m.Pos < len(m.Value) {
			m.Value = append(m.Value[:m.Pos], m.Value[m.Pos+1:]...)
		}
	case "left", "ctrl+b":
		if m.Pos > 0 {
			m.Pos--
		}
	case "right", "ctrl+f":
		if m.Pos < len(m.Value) {
			m.Pos++
		}
	case "home", "ctrl+a":
		m.Pos = 0
	case "end", "ctrl+e":
		m.Pos = len(m.Value)
	case "ctrl+u":
		m.Value = m.Value[m.Pos:]
		m.Pos = 0
	case "ctrl+k":
		m.Value = m.Value[:m.Pos]
	case "ctrl+w", "alt+backspace":
		i := m.Pos
		for i > 0 && m.Value[i-1] == ' ' {
			i--
		}
		for i > 0 && m.Value[i-1] != ' ' {
			i--
		}
		m.Value = append(m.Value[:i], m.Value[m.Pos:]...)
		m.Pos = i
	case "space":
		m.insert(" ")
	default:
		if text == "" || strings.ContainsAny(text, "\x00\r\n\t\x1b") {
			return false
		}
		m.insert(text)
	}
	return true
}

func (m *Model) insert(s string) {
	r := []rune(s)
	v := make([]rune, 0, len(m.Value)+len(r))
	v = append(v, m.Value[:m.Pos]...)
	v = append(v, r...)
	v = append(v, m.Value[m.Pos:]...)
	m.Value = v
	m.Pos += len(r)
}

// View renders prompt + value with a block cursor, fitted to width.
func (m Model) View(width int, focused bool, st lipgloss.Style) string {
	before := string(m.Value[:m.Pos])
	cur := " "
	after := ""
	if m.Pos < len(m.Value) {
		cur = string(m.Value[m.Pos])
		after = string(m.Value[m.Pos+1:])
	}
	avail := width - ansi.StringWidth(m.Prompt) - 1
	// keep the cursor visible by trimming from the left
	for avail > 0 && ansi.StringWidth(before) > avail-1 {
		_, size := firstRune(before)
		before = before[size:]
	}
	cursor := cur
	if focused {
		cursor = lipgloss.NewStyle().Reverse(true).Render(cur)
	}
	s := m.Prompt + st.Render(before) + cursor + st.Render(after)
	return ansi.Truncate(s, width, "")
}

func firstRune(s string) (rune, int) {
	for i, r := range s {
		if i > 0 {
			return r, i
		}
	}
	return 0, len(s)
}
