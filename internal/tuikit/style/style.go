// Package style holds the shared colour palette and styles.
package style

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette is one set of colours: dark for dark terminal backgrounds, light
// for light ones. The terminal's own background is never painted; Bg is only
// used as text on coloured badges.
type Palette struct {
	Bg, BgAlt, BgSel, BgCursor                       color.Color
	Fg, FgDim, FgMuted                               color.Color
	Accent, Green, Yellow, Red, Purple, Cyan, Border color.Color
}

var DarkPalette = Palette{
	Bg:       lipgloss.Color("#1a1b26"),
	BgAlt:    lipgloss.Color("#24283b"),
	BgSel:    lipgloss.Color("#2f3549"),
	BgCursor: lipgloss.Color("#3d59a1"),
	Fg:       lipgloss.Color("#c0caf5"),
	FgDim:    lipgloss.Color("#565f89"),
	FgMuted:  lipgloss.Color("#737aa2"),
	Accent:   lipgloss.Color("#7aa2f7"),
	Green:    lipgloss.Color("#9ece6a"),
	Yellow:   lipgloss.Color("#e0af68"),
	Red:      lipgloss.Color("#f7768e"),
	Purple:   lipgloss.Color("#bb9af7"),
	Cyan:     lipgloss.Color("#7dcfff"),
	Border:   lipgloss.Color("#3b4261"),
}

// LightPalette keeps text readable on white and other light backgrounds
// (TestLightPaletteContrast checks the WCAG contrast ratios).
var LightPalette = Palette{
	Bg:       lipgloss.Color("#f4f5f8"),
	BgAlt:    lipgloss.Color("#e1e2e8"),
	BgSel:    lipgloss.Color("#cfd3e2"),
	BgCursor: lipgloss.Color("#b3c2eb"),
	Fg:       lipgloss.Color("#343b58"),
	FgDim:    lipgloss.Color("#737990"),
	FgMuted:  lipgloss.Color("#5a607d"),
	Accent:   lipgloss.Color("#2a56a6"),
	Green:    lipgloss.Color("#3f6b1f"),
	Yellow:   lipgloss.Color("#8a5a10"),
	Red:      lipgloss.Color("#a8324a"),
	Purple:   lipgloss.Color("#6a3fb0"),
	Cyan:     lipgloss.Color("#0f5a80"),
	Border:   lipgloss.Color("#b0b4c8"),
}

// The current colours and styles. Read them at render time: SetDark
// replaces them when the terminal reports its background.
var (
	Bg, BgAlt, BgSel, BgCursor                       color.Color
	Fg, FgDim, FgMuted                               color.Color
	Accent, Green, Yellow, Red, Purple, Cyan, Border color.Color

	Base, Dim, Muted, Bold, AccentS, Title, Header, Null    lipgloss.Style
	Warn, Danger, ErrorText, WarnText, OK, Match, SearchHit lipgloss.Style
	SelRow, Cursor, TabOn, TabOff, Status, Mode             lipgloss.Style
	Popup, Button, Field, FieldOn                           lipgloss.Style
)

var dark, noColor = true, false

func init() { build() }

// SetDark switches to the dark (true) or light (false) palette.
func SetDark(d bool) { dark = d; build() }

// SetNoColor marks a terminal without colours (NO_COLOR, TERM=dumb, …).
// Highlights that only change the background would vanish there, so the
// cursor, the active tab and badges are drawn reversed and selected rows
// underlined instead.
func SetNoColor(n bool) { noColor = n; build() }

// Sel highlights a selected row (background; underline without colours).
func Sel(s lipgloss.Style) lipgloss.Style {
	s = s.Background(BgSel)
	if noColor {
		s = s.Underline(true)
	}
	return s
}

// Cur highlights the cursor (background; reversed without colours).
func Cur(s lipgloss.Style) lipgloss.Style {
	s = s.Background(BgCursor)
	if noColor {
		s = s.Reverse(true)
	}
	return s
}

func build() {
	p := LightPalette
	if dark {
		p = DarkPalette
	}
	Bg, BgAlt, BgSel, BgCursor = p.Bg, p.BgAlt, p.BgSel, p.BgCursor
	Fg, FgDim, FgMuted = p.Fg, p.FgDim, p.FgMuted
	Accent, Green, Yellow, Red, Purple, Cyan, Border = p.Accent, p.Green, p.Yellow, p.Red, p.Purple, p.Cyan, p.Border

	Base = lipgloss.NewStyle().Foreground(Fg)
	Dim = lipgloss.NewStyle().Foreground(FgDim)
	Muted = lipgloss.NewStyle().Foreground(FgMuted)
	Bold = lipgloss.NewStyle().Foreground(Fg).Bold(true)
	AccentS = lipgloss.NewStyle().Foreground(Accent)
	Title = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	Header = lipgloss.NewStyle().Foreground(Cyan).Bold(true)
	Null = lipgloss.NewStyle().Foreground(FgDim).Italic(true)
	Warn = lipgloss.NewStyle().Foreground(Bg).Background(Yellow).Bold(true)
	Danger = lipgloss.NewStyle().Foreground(Bg).Background(Red).Bold(true)
	ErrorText = lipgloss.NewStyle().Foreground(Red)
	WarnText = lipgloss.NewStyle().Foreground(Yellow)
	OK = lipgloss.NewStyle().Foreground(Green)
	Match = lipgloss.NewStyle().Foreground(Yellow).Bold(true)
	SearchHit = lipgloss.NewStyle().Foreground(Bg).Background(Yellow)

	SelRow = lipgloss.NewStyle().Background(BgSel)
	Cursor = lipgloss.NewStyle().Background(BgCursor).Foreground(Fg).Bold(true)
	TabOn = lipgloss.NewStyle().Foreground(Bg).Background(Accent).Bold(true)
	TabOff = lipgloss.NewStyle().Foreground(FgMuted).Background(BgAlt)
	Status = lipgloss.NewStyle().Foreground(Fg).Background(BgAlt)
	Mode = lipgloss.NewStyle().Foreground(Bg).Background(Green).Bold(true)
	Popup = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Accent).Padding(0, 1)
	Button = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	Field = lipgloss.NewStyle().Foreground(Fg).Background(BgAlt)
	FieldOn = lipgloss.NewStyle().Foreground(Bg).Background(Accent)

	if noColor {
		for _, s := range []*lipgloss.Style{&Cursor, &TabOn, &FieldOn, &Mode, &Warn, &Danger} {
			*s = s.Reverse(true)
		}
		SelRow = SelRow.Underline(true)
		SearchHit = SearchHit.Underline(true)
	}
}
