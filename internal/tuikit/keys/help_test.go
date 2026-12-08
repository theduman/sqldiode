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
		{"g", []HelpRow{{"gt", "Next buffer"}, {"gg", "First row / Top"}}},
		{"␣ Space", []HelpRow{{"␣␣", "Find"}, {"␣b", "Buffers"}}},
		{"y", []HelpRow{{"yy", "Copy"}}},
		{"General", []HelpRow{{"?", "Help"}}},
		{"Table · Tree", []HelpRow{{"<ctrl+f>", "Next page"}}},
		{"Table", []HelpRow{{"j ↓", "Down"}}},
		{"Tree", []HelpRow{{"h", "Collapse"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
