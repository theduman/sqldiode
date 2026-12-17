package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/theduman/sqldiode/internal/tuikit/keys"
)

// TestKeysDoc keeps docs/keys.md equal to the help screen (?). After changing
// a key or its description, regenerate it:
//
//	UPDATE_DOCS=1 go test ./internal/ui/app -run TestKeysDoc
func TestKeysDoc(t *testing.T) {
	m := New(Options{Store: &fakeStore{passwords: map[string]string{}}})
	var sb strings.Builder
	sb.WriteString("# Keys\n\n" +
		"<!-- Generated from the help screen by TestKeysDoc (internal/ui/app/keysdoc_test.go). Do not edit by hand. -->\n\n" +
		"The same list opens in sqldiode with `?`. `␣` is the space bar, the leader key: press it, and a hint shows the keys that can follow. " +
		"Keys under a section such as *Sidebar* work while that part of the screen has the focus. " +
		"Keys with a name in the last column can be changed, see [Changing keys](usage.md#changing-keys).\n")
	cell := func(s string) string { return strings.ReplaceAll(s, "|", "\\|") }
	for _, g := range m.helpGroups() {
		if !slices.ContainsFunc(g.Rows, func(r keys.HelpRow) bool { return r.Name != "" }) {
			fmt.Fprintf(&sb, "\n## %s\n\n| Keys | Action |\n|------|--------|\n", g.Title)
			for _, r := range g.Rows {
				fmt.Fprintf(&sb, "| `%s` | %s |\n", cell(r.Keys), cell(r.Desc))
			}
			continue
		}
		fmt.Fprintf(&sb, "\n## %s\n\n| Keys | Action | Name in `keys.yaml` |\n|------|--------|------|\n", g.Title)
		for _, r := range g.Rows {
			name := "`" + r.Name + "`"
			if !m.canChange(r.Name) {
				name = "" // esc
			}
			fmt.Fprintf(&sb, "| `%s` | %s | %s |\n", cell(r.Keys), cell(r.Desc), name)
		}
	}
	const path = "../../../docs/keys.md"
	if os.Getenv("UPDATE_DOCS") != "" {
		if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	// git on Windows may check the file out with CRLF line endings
	if err != nil || strings.ReplaceAll(string(got), "\r\n", "\n") != sb.String() {
		t.Fatalf("docs/keys.md is out of date; regenerate it: UPDATE_DOCS=1 go test ./internal/ui/app -run TestKeysDoc")
	}
}
