// Package picker is a Telescope-like fuzzy finder popup.
package picker

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"

	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/textinput"
)

type Item struct {
	Label     string // matched against the query
	MatchFrom int    // byte offset in Label where matching starts (e.g. skip "db.")
	Detail    string // dim text after the label
	Tag       string // right-aligned marker, e.g. "[2]"
	Value     any
}

type Result int

const (
	None Result = iota
	Select
	Cancel
)

// ListTop is the number of rows above the first item inside the popup,
// counting the top border: border, input, separator.
const ListTop = 3

type match struct {
	idx       int
	positions []int
}

type Model struct {
	Title   string
	Hint    string // footer key hint; "" = the default (open / new buffer / close)
	Items   []Item
	input   textinput.Model
	matches []match
	Cursor  int
	offset  int
	rows    int // visible list rows at last render
}

func New(title string, items []Item) *Model {
	p := &Model{Title: title, Items: items, input: textinput.New("❯ ")}
	p.refilter()
	return p
}

type source []Item

func (s source) String(i int) string { return s[i].Label[s[i].MatchFrom:] }
func (s source) Len() int            { return len(s) }

func (p *Model) Query() string { return p.input.String() }

func (p *Model) SetQuery(q string) {
	p.input.SetValue(q)
	p.refilter()
}

func (p *Model) refilter() {
	q := strings.TrimSpace(p.input.String())
	p.matches = p.matches[:0]
	if q == "" {
		for i := range p.Items {
			p.matches = append(p.matches, match{idx: i})
		}
	} else {
		for _, m := range fuzzy.FindFrom(q, source(p.Items)) {
			pos := m.MatchedIndexes
			if from := p.Items[m.Index].MatchFrom; from > 0 {
				for i := range pos {
					pos[i] += from
				}
			}
			p.matches = append(p.matches, match{idx: m.Index, positions: pos})
		}
	}
	p.Cursor, p.offset = 0, 0
}

func (p *Model) Count() int { return len(p.matches) }

// Selected returns the item under the cursor.
func (p *Model) Selected() (Item, bool) {
	if p.Cursor < 0 || p.Cursor >= len(p.matches) {
		return Item{}, false
	}
	return p.Items[p.matches[p.Cursor].idx], true
}

func (p *Model) Move(d int) {
	if len(p.matches) == 0 {
		return
	}
	p.Cursor = (p.Cursor + d + len(p.matches)) % len(p.matches)
}

func (p *Model) HandleKey(key, text string) Result {
	switch key {
	case "esc", "ctrl+c":
		return Cancel
	case "enter":
		if _, ok := p.Selected(); ok {
			return Select
		}
		return None
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.Move(1)
	case "up", "ctrl+p", "ctrl+k", "shift+tab":
		p.Move(-1)
	case "pgdown", "ctrl+d":
		p.Move(max(p.rows/2, 1))
	case "pgup", "ctrl+u":
		p.Move(-max(p.rows/2, 1))
	default:
		before := p.input.String()
		if p.input.HandleKey(key, text) && p.input.String() != before {
			p.refilter()
		}
	}
	return None
}

// Scroll moves the cursor by d rows (mouse wheel).
func (p *Model) Scroll(d int) {
	p.Cursor = max(0, min(len(p.matches)-1, p.Cursor+d))
}

// ClickRow selects the item at the given list row (0 = first visible item).
func (p *Model) ClickRow(r int) bool {
	i := p.offset + r
	if r < 0 || i >= len(p.matches) {
		return false
	}
	p.Cursor = i
	return true
}

// View renders the popup with border at the given outer size.
func (p *Model) View(w, h int) string {
	innerW := w - 4 // border + padding
	footer := p.footer(innerW)
	p.rows = max(h-2-2-len(footer), 1) // border, input, separator, footer
	if p.Cursor < p.offset {
		p.offset = p.Cursor
	}
	if p.Cursor >= p.offset+p.rows {
		p.offset = p.Cursor - p.rows + 1
	}
	var lines []string
	lines = append(lines, p.input.View(innerW, true, style.Base))
	lines = append(lines, style.Dim.Render(strings.Repeat("─", innerW)))
	for r := 0; r < p.rows; r++ {
		i := p.offset + r
		if i >= len(p.matches) {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, p.renderItem(p.matches[i], innerW, i == p.Cursor))
	}
	for _, l := range footer {
		lines = append(lines, style.Dim.Render(l))
	}
	box := style.Popup.Width(w).Height(h)
	return renderTitled(box.Render(strings.Join(lines, "\n")), p.Title)
}

// footer is the match count and the key hint, right-aligned. A hint that
// does not fit wraps onto more lines, breaking only between its "·"
// separated items, so a key always stays next to its description.
func (p *Model) footer(w int) []string {
	hint := p.Hint
	if hint == "" {
		hint = "⏎ open · esc close"
	}
	var lines []string
	left, cur := fmt.Sprintf("%d / %d", len(p.matches), len(p.Items)), ""
	flush := func() {
		gap := max(w-ansi.StringWidth(left)-ansi.StringWidth(cur), 1)
		lines = append(lines, left+strings.Repeat(" ", gap)+cur)
		left, cur = "", ""
	}
	for _, item := range strings.Split(hint, " · ") {
		next := item
		if cur != "" {
			next = cur + " · " + item
		}
		if cur != "" && ansi.StringWidth(left)+1+ansi.StringWidth(next) > w {
			flush()
			next = item
		}
		cur = next
	}
	flush()
	return lines
}

func (p *Model) renderItem(m match, w int, selected bool) string {
	it := p.Items[m.idx]
	hit := map[int]bool{}
	for _, pos := range m.positions {
		hit[pos] = true
	}
	base, hl := style.Base, style.Match
	if selected {
		base = base.Background(style.BgSel).Bold(true)
		hl = hl.Background(style.BgSel)
	}
	var b strings.Builder
	prefix := "  "
	if selected {
		prefix = style.AccentS.Background(style.BgSel).Render("▌ ")
	}
	b.WriteString(prefix)
	// fuzzy positions are byte offsets
	for i, r := range it.Label {
		if hit[i] {
			b.WriteString(hl.Render(string(r)))
		} else {
			b.WriteString(base.Render(string(r)))
		}
	}
	left := b.String()
	detail := ""
	if it.Detail != "" {
		ds := style.Dim
		if selected {
			ds = ds.Background(style.BgSel)
		}
		detail = ds.Render("  " + it.Detail)
	}
	tag := ""
	if it.Tag != "" {
		ts := style.AccentS
		if selected {
			ts = ts.Background(style.BgSel)
		}
		tag = ts.Render(it.Tag)
	}
	used := ansi.StringWidth(left) + ansi.StringWidth(detail) + ansi.StringWidth(tag)
	fill := " "
	if selected {
		fill = style.SelRow.Render(" ")
	}
	if used > w {
		s := ansi.Truncate(left+detail, w-ansi.StringWidth(tag)-1, "…")
		return s + " " + tag
	}
	return left + detail + strings.Repeat(fill, w-used) + tag
}

// renderTitled writes the title into the top border: ╭─ Title ───╮
func renderTitled(box, title string) string {
	if title == "" {
		return box
	}
	nl := strings.IndexByte(box, '\n')
	if nl < 0 {
		return box
	}
	top := box[:nl]
	w := ansi.StringWidth(top)
	t := " " + title + " "
	tw := ansi.StringWidth(t)
	if tw+4 > w {
		return box
	}
	bs := lipgloss.NewStyle().Foreground(style.Accent)
	newTop := bs.Render("╭─") + style.Title.Render(t) + bs.Render(strings.Repeat("─", w-tw-3)+"╮")
	return newTop + box[nl:]
}

// Titled is exported for other popups that share the border style.
func Titled(box, title string) string { return renderTitled(box, title) }
