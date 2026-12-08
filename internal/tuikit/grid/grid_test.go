package grid

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func params() Params {
	cols := []Column{{Title: "id", Right: true}, {Title: "name"}, {Title: "user_id", FK: true}, {Title: "note"}}
	var rows [][]Cell
	for i := 0; i < 30; i++ {
		rows = append(rows, []Cell{{Text: "1"}, {Text: "Jane Doe"}, {Text: "77"}, {Null: true}})
	}
	rows[3][3] = Cell{Text: Sanitize("multi\nline\ttext")}
	ComputeWidths(cols, rows)
	return Params{Cols: cols, Rows: rows, Width: 60, Height: 10, RowNumStart: 1, Focused: true}
}

func TestSanitize(t *testing.T) {
	if got := Sanitize("a\nb\tc\x1b[31m"); got != "a⏎b c␛[31m" {
		t.Errorf("%q", got)
	}
}

func TestRenderFitsWidth(t *testing.T) {
	p := params()
	out := Render(p)
	lines := strings.Split(out, "\n")
	if len(lines) != p.Height {
		t.Errorf("height: %d lines", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > p.Width {
			t.Errorf("line %d too wide: %d", i, w)
		}
	}
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "<NULL>") || !strings.Contains(plain, "77 →") {
		t.Errorf("missing NULL/FK marker:\n%s", plain)
	}
}

func TestFitHorizontal(t *testing.T) {
	p := params()
	p.Width = 26
	p.CurCol = 3
	Fit(&p)
	g := Layout(p)
	found := false
	for k, c := range g.VisCols {
		if c == 3 && g.ColW[k] == p.Cols[3].Width {
			found = true
		}
	}
	if !found {
		t.Errorf("cursor column not fully visible: left=%d geom=%+v", p.Left, g)
	}
	p.CurCol = 0
	Fit(&p)
	if p.Left != 0 {
		t.Errorf("left should go back to 0, got %d", p.Left)
	}
}

func TestFitVertical(t *testing.T) {
	p := params()
	p.CurRow = 25
	Fit(&p)
	if p.Top > 25 || 25 >= p.Top+p.Height-HeaderRows {
		t.Errorf("row not visible: top=%d", p.Top)
	}
	p.CurRow = 0
	Fit(&p)
	if p.Top != 0 {
		t.Errorf("top %d", p.Top)
	}
}

func TestHitTesting(t *testing.T) {
	p := params()
	g := Layout(p)
	c, ok := g.ColumnAt(g.ColX[1] + 1)
	if !ok || c != 1 {
		t.Errorf("column at x: %d %v", c, ok)
	}
	if r, ok := g.RowAt(0, 0, len(p.Rows)); !ok || r != -1 {
		t.Errorf("header row: %d %v", r, ok)
	}
	if r, ok := g.RowAt(HeaderRows+2, 5, len(p.Rows)); !ok || r != 7 {
		t.Errorf("row: %d %v", r, ok)
	}
	if _, ok := g.RowAt(1, 0, len(p.Rows)); ok {
		t.Errorf("rule line is not a row")
	}
}
