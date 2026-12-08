package app

import (
	"regexp"
	"strings"
	"testing"

	"github.com/theduman/sqldiode/internal/tuikit/style"
)

// The current match is drawn in the cursor colour, the others in yellow.
func TestMarkHitsCurrentMatch(t *testing.T) {
	re := regexp.MustCompile("(?i)paid")
	other, cur := markHits(`"status" : "paid"`, re, false), markHits(`"status" : "paid"`, re, true)
	if !strings.Contains(other, style.SearchHit.Render("paid")) || !strings.Contains(cur, style.Cursor.Render("paid")) || other == cur {
		t.Fatalf("other %q\ncurrent %q", other, cur)
	}
}
