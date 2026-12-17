package app

import (
	"fmt"
	"strings"

	"github.com/theduman/sqldiode/internal/schema"
	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
)

const (
	indexMark   = "⚡ "
	indexIndent = "   "
)

// indexText is the text of the index buffer: every index with its details.
// It is plain text (searched by /) that styleIndexLine colors.
func indexText(ixs []schema.IndexDetail) string {
	if len(ixs) == 0 {
		return "(no indexes)"
	}
	var lines []string
	for i, ix := range ixs {
		if i > 0 {
			lines = append(lines, "")
		}
		add := func(label, value string) {
			lines = append(lines, indexIndent+fmt.Sprintf("%-14s", label)+"  "+termtext.Line(value))
		}
		lines = append(lines, indexMark+termtext.Line(ix.Name))
		add("Columns", strings.Join(ix.Columns, ", "))
		add("Unique", yesNo(ix.Unique))
		add("Type", ix.Type)
		if ix.Cardinality >= 0 {
			add("Cardinality", "~"+humanCount(ix.Cardinality)+" distinct values")
		}
		if !ix.Visible {
			add("Visible", "no (the optimizer does not use it)")
		}
		if ix.Comment != "" {
			add("Comment", ix.Comment)
		}
	}
	return strings.Join(lines, "\n")
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// styleIndexLine colors one line of indexText.
func styleIndexLine(l string) string {
	if strings.HasPrefix(l, indexMark) {
		return lipglossFg(style.Yellow).Render(l)
	}
	text, ok := strings.CutPrefix(l, indexIndent)
	if !ok {
		return style.Base.Render(l)
	}
	label, value, _ := strings.Cut(text, "  ")
	vs := style.Base
	if strings.TrimSpace(value) == "no" {
		vs = style.Dim
	}
	return style.Muted.Render(indexIndent+label) + vs.Render("  "+value)
}
