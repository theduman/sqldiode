// Package style holds the shared colour palette and styles.
package style

import (
	"charm.land/lipgloss/v2"
)

var (
	Bg       = lipgloss.Color("#1a1b26")
	BgAlt    = lipgloss.Color("#24283b")
	BgSel    = lipgloss.Color("#2f3549")
	BgCursor = lipgloss.Color("#3d59a1")
	Fg       = lipgloss.Color("#c0caf5")
	FgDim    = lipgloss.Color("#565f89")
	FgMuted  = lipgloss.Color("#737aa2")
	Accent   = lipgloss.Color("#7aa2f7")
	Green    = lipgloss.Color("#9ece6a")
	Yellow   = lipgloss.Color("#e0af68")
	Red      = lipgloss.Color("#f7768e")
	Purple   = lipgloss.Color("#bb9af7")
	Cyan     = lipgloss.Color("#7dcfff")
	Border   = lipgloss.Color("#3b4261")
)

var (
	Base      = lipgloss.NewStyle().Foreground(Fg)
	Dim       = lipgloss.NewStyle().Foreground(FgDim)
	Muted     = lipgloss.NewStyle().Foreground(FgMuted)
	Bold      = lipgloss.NewStyle().Foreground(Fg).Bold(true)
	AccentS   = lipgloss.NewStyle().Foreground(Accent)
	Title     = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	Header    = lipgloss.NewStyle().Foreground(Cyan).Bold(true)
	Null      = lipgloss.NewStyle().Foreground(FgDim).Italic(true)
	Warn      = lipgloss.NewStyle().Foreground(Bg).Background(Yellow).Bold(true)
	Danger    = lipgloss.NewStyle().Foreground(Bg).Background(Red).Bold(true)
	ErrorText = lipgloss.NewStyle().Foreground(Red)
	OK        = lipgloss.NewStyle().Foreground(Green)
	Match     = lipgloss.NewStyle().Foreground(Yellow).Bold(true)
	SearchHit = lipgloss.NewStyle().Foreground(Bg).Background(Yellow)

	SelRow  = lipgloss.NewStyle().Background(BgSel)
	Cursor  = lipgloss.NewStyle().Background(BgCursor).Foreground(Fg).Bold(true)
	TabOn   = lipgloss.NewStyle().Foreground(Bg).Background(Accent).Bold(true)
	TabOff  = lipgloss.NewStyle().Foreground(FgMuted).Background(BgAlt)
	Status  = lipgloss.NewStyle().Foreground(Fg).Background(BgAlt)
	Mode    = lipgloss.NewStyle().Foreground(Bg).Background(Green).Bold(true)
	Popup   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Accent).Padding(0, 1)
	Button  = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	Field   = lipgloss.NewStyle().Foreground(Fg).Background(BgAlt)
	FieldOn = lipgloss.NewStyle().Foreground(Bg).Background(Accent)
)
