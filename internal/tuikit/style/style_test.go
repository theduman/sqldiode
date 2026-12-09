package style

import (
	"image/color"
	"math"
	"testing"

	"charm.land/lipgloss/v2"
)

// WCAG 2 relative luminance and contrast ratio.
func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		s := float64(v) / 0xffff
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// Text must reach WCAG AA (4.5) on common light terminal backgrounds and on
// the palette's own backgrounds; dim hints and highlights 3.
func TestLightPaletteContrast(t *testing.T) {
	p := LightPalette
	type pair struct {
		name   string
		fg, bg color.Color
		min    float64
	}
	var pairs []pair
	for name, term := range map[string]color.Color{
		"white": lipgloss.Color("#ffffff"), "solarized light": lipgloss.Color("#fdf6e3"), "light grey": lipgloss.Color("#eeeeee"),
	} {
		for fgName, fg := range map[string]color.Color{
			"Fg": p.Fg, "FgMuted": p.FgMuted, "Accent": p.Accent, "Green": p.Green,
			"Yellow": p.Yellow, "Red": p.Red, "Purple": p.Purple, "Cyan": p.Cyan,
		} {
			pairs = append(pairs, pair{fgName + " on " + name, fg, term, 4.5})
		}
		pairs = append(pairs, pair{"FgDim on " + name, p.FgDim, term, 3})
	}
	pairs = append(pairs,
		pair{"Fg on BgAlt (status, fields)", p.Fg, p.BgAlt, 4.5},
		pair{"Fg on BgSel (selected row)", p.Fg, p.BgSel, 4.5},
		pair{"Fg on BgCursor (cursor)", p.Fg, p.BgCursor, 4.5},
		pair{"FgMuted on BgAlt (inactive tab)", p.FgMuted, p.BgAlt, 4.5},
		pair{"Yellow on BgAlt (status)", p.Yellow, p.BgAlt, 4.5},
		pair{"Green on BgAlt (filter bar)", p.Green, p.BgAlt, 4.5},
		pair{"Accent on BgSel (picker)", p.Accent, p.BgSel, 4.5},
		pair{"FgDim on BgAlt (status hints)", p.FgDim, p.BgAlt, 3},
		pair{"Accent on BgCursor", p.Accent, p.BgCursor, 3},
		pair{"Green on BgCursor", p.Green, p.BgCursor, 3},
		pair{"Cyan on BgCursor", p.Cyan, p.BgCursor, 3},
	)
	for _, badge := range []struct {
		name string
		bg   color.Color
	}{{"Accent", p.Accent}, {"Yellow", p.Yellow}, {"Red", p.Red}, {"Green", p.Green}, {"Purple", p.Purple}, {"Cyan", p.Cyan}} {
		pairs = append(pairs, pair{"Bg on " + badge.name + " (badge)", p.Bg, badge.bg, 4.5})
	}
	for _, c := range pairs {
		if got := contrast(c.fg, c.bg); got < c.min {
			t.Errorf("%s: contrast %.2f, want ≥ %.1f", c.name, got, c.min)
		}
	}
}

func TestSetDark(t *testing.T) {
	t.Cleanup(func() { SetDark(true) })
	if Fg != DarkPalette.Fg {
		t.Fatalf("dark palette must be the default")
	}
	SetDark(false)
	if Fg != LightPalette.Fg || Base.GetForeground() != LightPalette.Fg || Cursor.GetBackground() != LightPalette.BgCursor {
		t.Errorf("SetDark(false) must switch colours and styles to the light palette")
	}
	SetDark(true)
	if Fg != DarkPalette.Fg || Base.GetForeground() != DarkPalette.Fg {
		t.Errorf("SetDark(true) must switch back")
	}
}

func TestNoColorKeepsHighlightsVisible(t *testing.T) {
	t.Cleanup(func() { SetNoColor(false) })
	plain := lipgloss.NewStyle()
	if Cursor.GetReverse() || Cur(plain).GetReverse() || Sel(plain).GetUnderline() {
		t.Fatalf("with colours, highlights must use backgrounds only")
	}
	SetNoColor(true)
	for name, s := range map[string]lipgloss.Style{
		"Cursor": Cursor, "TabOn": TabOn, "FieldOn": FieldOn, "Mode": Mode, "Warn": Warn, "Danger": Danger, "Cur": Cur(plain),
	} {
		if !s.GetReverse() {
			t.Errorf("%s must be reversed without colours", name)
		}
	}
	for name, s := range map[string]lipgloss.Style{"SelRow": SelRow, "SearchHit": SearchHit, "Sel": Sel(plain)} {
		if !s.GetUnderline() {
			t.Errorf("%s must be underlined without colours", name)
		}
	}
	SetDark(false) // switching palettes keeps the no-colour fallback
	if !Cursor.GetReverse() {
		t.Errorf("SetDark must keep the no-colour styles")
	}
	SetDark(true)
}
