// Package grid renders a virtualised data table (only the visible rows and
// columns are drawn) and maps screen coordinates back to cells.
package grid

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/tuikit/style"
)

const (
	MaxColWidth = 60
	MinColWidth = 3
	// HeaderRows is the number of lines above the first data row (title + rule).
	HeaderRows = 2
)

type Column struct {
	Title  string
	Width  int
	Marker string // sort marker shown after the title (▲ / ▼)
	FK     bool   // cells get a trailing "→"
	Right  bool   // right-align (numbers)
}

type Cell struct {
	Text   string // already sanitised for single-line display
	Null   bool   // rendered as <NULL>
	Dim    bool   // Text rendered dimmed (e.g. "missing" / "null" markers)
	Suffix string // dim type badge after the text (e.g. "dec")
}

func (c Cell) width() int {
	if c.Null {
		return 6 // "<NULL>"
	}
	w := ansi.StringWidth(c.Text)
	if c.Suffix != "" {
		w += 1 + ansi.StringWidth(c.Suffix)
	}
	return w
}

type Params struct {
	Cols         []Column
	Rows         [][]Cell
	CurRow       int
	CurCol       int
	Top, Left    int // first visible row / column
	RowNumStart  int // number printed for row 0
	Width        int
	Height       int
	Focused      bool
	Hit          func(row, col int) bool // search highlights
	EmptyMessage string
}

type Geometry struct {
	RowNumW int
	VisCols []int // column indices drawn, left to right
	ColX    []int // x of each visible column's first cell
	ColW    []int // drawn width of each visible column (may be truncated)
	VisRows int
}

// Sanitize makes a value safe for one grid line.
func Sanitize(s string) string {
	if !strings.ContainsAny(s, "\n\r\t\x1b") {
		return s
	}
	r := strings.NewReplacer("\r\n", "⏎", "\n", "⏎", "\r", "⏎", "\t", " ", "\x1b", "␛")
	return r.Replace(s)
}

// ComputeWidths sizes each column to fit its title and the loaded values.
func ComputeWidths(cols []Column, rows [][]Cell) {
	for i := range cols {
		w := ansi.StringWidth(cols[i].Title) + 2 // room for the sort marker
		for _, r := range rows {
			if i >= len(r) {
				continue
			}
			cw := r[i].width()
			if cols[i].FK {
				cw += 2
			}
			w = max(w, cw)
		}
		cols[i].Width = max(MinColWidth, min(w, MaxColWidth))
	}
}

func rowNumWidth(p Params) int {
	last := p.RowNumStart + max(len(p.Rows)-1, 0)
	return len(strconv.Itoa(last)) + 1
}

// Layout computes which columns/rows are visible.
func Layout(p Params) Geometry {
	g := Geometry{RowNumW: rowNumWidth(p)}
	g.VisRows = max(p.Height-HeaderRows, 0)
	x := g.RowNumW + 1 // number + "│"
	for i := max(p.Left, 0); i < len(p.Cols); i++ {
		if x >= p.Width {
			break
		}
		w := p.Cols[i].Width
		if x+w > p.Width {
			w = p.Width - x
			if w < MinColWidth && len(g.VisCols) > 0 {
				break
			}
		}
		g.VisCols = append(g.VisCols, i)
		g.ColX = append(g.ColX, x)
		g.ColW = append(g.ColW, w)
		x += w + 1
	}
	return g
}

// Fit scrolls Top/Left so the cursor is visible.
func Fit(p *Params) {
	if len(p.Cols) == 0 {
		p.Left, p.CurCol = 0, 0
	} else {
		p.CurCol = max(0, min(p.CurCol, len(p.Cols)-1))
		if p.CurCol < p.Left {
			p.Left = p.CurCol
		}
		for p.Left < p.CurCol {
			g := Layout(*p)
			fullyVisible := false
			for k, c := range g.VisCols {
				if c == p.CurCol && g.ColW[k] == p.Cols[c].Width {
					fullyVisible = true
				}
			}
			if fullyVisible {
				break
			}
			p.Left++
		}
	}
	vis := max(p.Height-HeaderRows, 1)
	if len(p.Rows) == 0 {
		p.Top, p.CurRow = 0, 0
		return
	}
	p.CurRow = max(0, min(p.CurRow, len(p.Rows)-1))
	if p.CurRow < p.Top {
		p.Top = p.CurRow
	}
	if p.CurRow >= p.Top+vis {
		p.Top = p.CurRow - vis + 1
	}
	p.Top = max(0, min(p.Top, max(len(p.Rows)-vis, 0)))
}

// ColumnAt maps an x coordinate (relative to the grid) to a column index.
func (g Geometry) ColumnAt(x int) (int, bool) {
	for k, c := range g.VisCols {
		if x >= g.ColX[k] && x < g.ColX[k]+g.ColW[k]+1 {
			return c, true
		}
	}
	return 0, false
}

// RowAt maps a y coordinate (relative to the grid) to a row index; -1 = header.
func (g Geometry) RowAt(y, top, nrows int) (int, bool) {
	if y == 0 {
		return -1, true
	}
	if y < HeaderRows {
		return 0, false
	}
	r := top + y - HeaderRows
	if r >= nrows || y-HeaderRows >= g.VisRows {
		return 0, false
	}
	return r, true
}

func pad(s string, w int, right bool) string {
	sw := ansi.StringWidth(s)
	if sw > w {
		return ansi.Truncate(s, w, "…")
	}
	if right {
		return strings.Repeat(" ", w-sw) + s
	}
	return s + strings.Repeat(" ", w-sw)
}

// Render draws the grid.
func Render(p Params) string {
	g := Layout(p)
	sep := style.Dim.Render("│")
	var b strings.Builder

	// header
	b.WriteString(strings.Repeat(" ", g.RowNumW) + sep)
	for k, c := range g.VisCols {
		col := p.Cols[c]
		title := col.Title
		if col.Marker != "" {
			title += " " + col.Marker
		}
		hs := style.Header
		if c == p.CurCol && p.Focused {
			hs = hs.Underline(true)
		}
		b.WriteString(hs.Render(pad(title, g.ColW[k], false)) + sep)
	}
	b.WriteString("\n")
	// rule
	b.WriteString(style.Dim.Render(strings.Repeat("─", g.RowNumW) + "┼"))
	for k := range g.VisCols {
		b.WriteString(style.Dim.Render(strings.Repeat("─", g.ColW[k]) + "┼"))
	}

	if len(p.Rows) == 0 {
		msg := p.EmptyMessage
		if msg == "" {
			msg = "(no rows)"
		}
		b.WriteString("\n" + style.Dim.Render("  "+msg))
		return b.String()
	}

	for i := 0; i < g.VisRows; i++ {
		r := p.Top + i
		if r >= len(p.Rows) {
			break
		}
		b.WriteString("\n")
		onRow := r == p.CurRow
		num := strconv.Itoa(p.RowNumStart + r)
		ns := style.Dim
		marker := " "
		if onRow {
			ns = style.AccentS.Bold(true)
			if p.Focused {
				marker = "▌"
			}
		}
		b.WriteString(ns.Render(marker+pad(num, g.RowNumW-1, true)) + sep)
		for k, c := range g.VisCols {
			var cell Cell
			if c < len(p.Rows[r]) {
				cell = p.Rows[r][c]
			}
			b.WriteString(renderCell(p, cell, p.Cols[c], g.ColW[k], r, c, onRow) + sep)
		}
	}
	return b.String()
}

func renderCell(p Params, cell Cell, col Column, w, r, c int, onRow bool) string {
	var st lipgloss.Style
	text := cell.Text
	switch {
	case cell.Null:
		st = style.Null
		text = "<NULL>"
	case cell.Dim:
		st = style.Null
	default:
		st = style.Base
	}
	if cell.Suffix != "" && !cell.Null {
		text += " " + cell.Suffix
	}
	if p.Hit != nil && !cell.Null && p.Hit(r, c) {
		st = style.SearchHit
	}
	if onRow {
		st = st.Background(style.BgSel)
	}
	if onRow && c == p.CurCol && p.Focused {
		st = style.Cursor
		if cell.Null {
			st = st.Italic(true)
		}
	}
	if col.FK && !cell.Null && w > 3 {
		body := text
		if ansi.StringWidth(body) > w-2 {
			body = ansi.Truncate(body, w-2, "…")
		}
		arrow := style.Dim
		if onRow {
			arrow = arrow.Background(style.BgSel)
		}
		if onRow && c == p.CurCol && p.Focused {
			arrow = style.Cursor
		}
		rest := w - ansi.StringWidth(body) - 2
		return st.Render(body) + arrow.Render(" →") + st.Render(strings.Repeat(" ", rest))
	}
	return st.Render(pad(text, w, col.Right && !cell.Null))
}
