package app

import (
	"fmt"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/theduman/sqldiode/internal/tuikit/style"
)

// Search (/, n, N) works on the grid's current page and in the DDL buffer.

// searchRe matches the search term, ignoring case; nil when there is none.
func (m *Model) searchRe() *regexp.Regexp {
	term := m.searchTerm()
	if term == "" {
		return nil
	}
	return regexp.MustCompile("(?i)" + regexp.QuoteMeta(term))
}

// searchTerm is the term to highlight: while / is being typed, the typed
// text (so matches light up as you type, like Neovim's incsearch);
// otherwise the last search.
func (m *Model) searchTerm() string {
	if m.mode == modeSearch {
		return m.input.String()
	}
	return m.search
}

// searchNext jumps to the next (dir 1) or previous (dir -1) match.
func (m *Model) searchNext(b *Buffer, dir int) tea.Cmd {
	if b.Kind == kindDDL {
		return m.jumpText(b, dir)
	}
	return m.jumpSearch(b, dir)
}

// searchCount returns the position of the current match and the number of
// matches, like Neovim's [3/12]. cur counts the matches up to the cursor, so
// it is 0 before the first one.
func (m *Model) searchCount(b *Buffer) (cur, total int) {
	if b.Kind == kindDDL {
		re := m.searchRe()
		if re == nil {
			return 0, 0
		}
		at := b.TextHit - 1
		if at < 0 {
			at = b.Scroll
		}
		for i, l := range b.Lines {
			if re.MatchString(l) {
				total++
				if i <= at {
					cur++
				}
			}
		}
		return cur, total
	}
	hit := m.searchHit(b)
	if hit == nil {
		return 0, 0
	}
	for r := range b.Rows {
		for c := range b.Cols {
			if hit(r, c) {
				total++
				if r < b.CurRow || r == b.CurRow && c <= b.CurCol {
					cur++
				}
			}
		}
	}
	return cur, total
}

func searchCountText(cur, total int) string { return fmt.Sprintf("[%d/%d]", cur, total) }

// jumpText moves to the next DDL line with a match, scrolling it into view.
func (m *Model) jumpText(b *Buffer, dir int) tea.Cmd {
	re := m.searchRe()
	n := len(b.Lines)
	if re == nil || n == 0 {
		return nil
	}
	h := max(m.bodyHeight()-1, 1) // lines shown under the title
	cur := b.TextHit - 1
	if cur < 0 {
		cur = b.Scroll
		if dir > 0 {
			cur-- // the first visible line counts too
		}
	}
	for i := 1; i <= n; i++ {
		idx := ((cur+dir*i)%n + n) % n
		if !re.MatchString(b.Lines[idx]) {
			continue
		}
		b.TextHit = idx + 1
		if idx < b.Scroll || idx >= b.Scroll+h {
			b.Scroll = max(0, min(idx-h/3, max(n-m.bodyHeight(), 0)))
		}
		return nil
	}
	return m.setMsg("not found: "+m.search, true)
}

// markHits renders line with every match highlighted: yellow, or in the
// cursor colour on the current match's line (like the grid's current cell).
func markHits(line string, re *regexp.Regexp, current bool) string {
	hit := style.SearchHit
	if current {
		hit = style.Cursor
	}
	var sb strings.Builder
	last := 0
	for _, loc := range re.FindAllStringIndex(line, -1) {
		sb.WriteString(style.Base.Render(line[last:loc[0]]))
		sb.WriteString(hit.Render(line[loc[0]:loc[1]]))
		last = loc[1]
	}
	sb.WriteString(style.Base.Render(line[last:]))
	return sb.String()
}
