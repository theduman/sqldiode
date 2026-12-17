package keys

import (
	"reflect"
	"testing"
)

func TestHelpGroups(t *testing.T) {
	m := NewMap(
		B("space space", "find", "Find", ""),
		B("g t", "buf.next", "Next buffer", ""),
		B("space b", "buffers", "Buffers", ""),
		B("g g", "top", "First row", "table"),
		B("g g", "top", "Top", "tree"),
		B("y y", "yank", "Copy", "table"),
		B("?", "help", "Help", ""),
		B("ctrl+f", "page.next", "Next page", "table"),
		B("ctrl+f", "page.next", "Next page", "tree"),
		B("j", "down", "Down", "table"),
		B("down", "down", "Down", "table"),
		B("h", "collapse", "Collapse", "tree"),
	)
	got := m.Help(
		[]Section{{"g", "g"}, {"space", "␣ Space"}},
		[]Section{{"", "General"}, {"table", "Table"}, {"tree", "Tree"}},
	)
	want := []HelpGroup{
		{"g", []HelpRow{{"gt", "Next buffer", "buf.next"}, {"gg", "First row / Top", "top"}}},
		{"␣ Space", []HelpRow{{"␣␣", "Find", "find"}, {"␣b", "Buffers", "buffers"}}},
		{"y", []HelpRow{{"yy", "Copy", "yank"}}},
		{"General", []HelpRow{{"?", "Help", "help"}}},
		{"Table · Tree", []HelpRow{{"<ctrl+f>", "Next page", "page.next"}}},
		{"Table", []HelpRow{{"j ↓", "Down", "down"}}},
		{"Tree", []HelpRow{{"h", "Collapse", "collapse"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
