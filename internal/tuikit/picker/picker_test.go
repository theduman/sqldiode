package picker

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFooterWrapsHint(t *testing.T) {
	p := New("t", []Item{{Label: "a"}, {Label: "b"}})
	p.Hint = "⏎ connect · ctrl-a new · ctrl-e edit · ctrl-r delete · ctrl-x disconnect"

	if got := p.footer(80); len(got) != 1 || !strings.HasSuffix(got[0], p.Hint) {
		t.Fatalf("fits on one line: %q", got)
	}

	got := p.footer(40)
	if len(got) < 2 || !strings.HasPrefix(got[0], "2 / 2") {
		t.Fatalf("must wrap below the count: %q", got)
	}
	var items []string
	for _, l := range got {
		if w := ansi.StringWidth(l); w > 40 {
			t.Errorf("line wider than 40 (%d): %q", w, l)
		}
		l = strings.TrimSpace(strings.TrimPrefix(l, "2 / 2"))
		items = append(items, strings.Split(l, " · ")...)
	}
	if strings.Join(items, " · ") != p.Hint {
		t.Fatalf("every key must stay with its description, in order: %q", got)
	}

	view := p.View(44, 12)
	for _, want := range []string{"ctrl-r delete", "ctrl-x disconnect", "a", "b"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}
