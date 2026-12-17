package app

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/theduman/sqldiode/internal/tuikit/keys"
)

// The names are what users write in keys.yaml: every one is one set of keys,
// wherever it works, and no default key hides another.
func TestDefaultKeymapNames(t *testing.T) {
	m := DefaultKeymap()
	if _, warns := m.Apply(nil); len(warns) > 0 {
		t.Errorf("warnings without changes: %q", warns)
	}
	type place struct{ name, ctx, action string }
	byPlace := map[place][]string{}
	for _, b := range m.Bindings() {
		if b.Name == "" {
			t.Errorf("%v has no name", b)
		}
		if !b.Fixed {
			p := place{b.Name, b.Context, b.Action}
			byPlace[p] = append(byPlace[p], strings.Join(b.Keys, " "))
		}
	}
	for p, ks := range byPlace {
		var want []string
		for _, s := range m.DefaultKeys(p.name) {
			want = append(want, strings.ReplaceAll(s, keys.LeaderName, keys.Leader))
		}
		if !reflect.DeepEqual(ks, want) {
			t.Errorf("%+v has the keys %q, but %s has %q elsewhere", p, ks, p.name, want)
		}
	}
	// every name can be given a new key, and taken back
	for _, n := range append(m.Names(), keys.LeaderName) {
		ed, err := m.Set(n, []string{"f12"})
		if err != nil || len(ed.Taken) > 0 {
			t.Errorf("%s: %v, %+v", n, err, ed)
			continue
		}
		if ed, err = ed.Map.Reset(n); err != nil || !reflect.DeepEqual(ed.Map.Bindings(), m.Bindings()) {
			t.Errorf("%s does not go back to its default: %v", n, err)
		}
	}
	for a := range actionNames {
		if !slices.ContainsFunc(m.Bindings(), func(b keys.Binding) bool { return b.Action == a }) {
			t.Errorf("actionNames has %q, which no key does", a)
		}
	}
}

// helpRow puts the cursor of the help screen on an action.
func (h *harness) helpRow(name string) *helpPopup {
	h.t.Helper()
	if h.m.popup == nil {
		h.keys("?")
	}
	p := h.m.popup.(*helpPopup)
	i := slices.IndexFunc(h.m.helpRows(), func(r keys.HelpRow) bool { return r.Name == name })
	if i < 0 {
		h.t.Fatalf("%s is not on the help screen", name)
	}
	p.cursor = i
	return p
}

func TestChangeKeys(t *testing.T) {
	h := newHarness(t)
	var saved []keys.Change
	h.m.opts.SaveKeys = func(cs []keys.Change) error { saved = append(saved, cs...); return nil }

	// e, the new key, enter
	p := h.helpRow("sidebar.toggle")
	h.keys("e")
	if s := h.screen(); !strings.Contains(s, "Toggle sidebar (now ␣e): press the new key") {
		t.Errorf("no prompt:\n%s", s)
	}
	h.keys("f3", "enter")
	want := []keys.Change{{Entry: keys.Entry{Name: "sidebar.toggle", Keys: []string{"f3"}}}}
	if !reflect.DeepEqual(saved, want) || !strings.Contains(h.screen(), "saved: Toggle sidebar is <f3>") || !strings.Contains(h.screen(), "(default: ␣e)") {
		t.Errorf("saved %+v\n%s", saved, h.screen())
	}
	if h.m.helpRows()[p.cursor].Name != "sidebar.toggle" {
		t.Error("the cursor left the action")
	}
	h.keys("esc", "f3")
	if h.m.popup != nil || h.m.sideVisible {
		t.Error("the new key must work at once")
	}
	h.keys("space", "e")
	if h.m.sideVisible {
		t.Error("the old key must not work any more")
	}
	h.keys("f3")

	// a key that is in use: says whose it is, takes it on enter
	saved = nil
	h.helpRow("sidebar.toggle")
	h.keys("e", "q")
	if s := h.screen(); !strings.Contains(s, `take it from "Close buffer / quit"`) {
		t.Errorf("the other action is not named:\n%s", s)
	}
	h.keys("enter")
	want = []keys.Change{{Entry: keys.Entry{Name: "sidebar.toggle", Keys: []string{"q"}}}, {Entry: keys.Entry{Name: "quit"}}}
	if !reflect.DeepEqual(saved, want) {
		t.Errorf("saved %+v", saved)
	}

	// d: default
	saved = nil
	h.helpRow("sidebar.toggle")
	h.keys("d")
	if len(saved) != 1 || !saved[0].Default || h.m.keymap.Changed("sidebar.toggle") {
		t.Errorf("default: %+v", saved)
	}
	h.helpRow("quit") // under "No key" now
	h.keys("d")
	if h.m.keymap.Hint("quit") != "q" {
		t.Error("quit did not get its key back")
	}

	// a: one more key; a sequence, with a wrong key taken back
	h.helpRow("down")
	h.keys("a", "g")
	if s := h.screen(); !strings.Contains(s, "press one more key") {
		t.Errorf("g alone starts other keys:\n%s", s)
	}
	h.keys("enter") // does nothing yet
	h.keys("z", "backspace", "n", "enter")
	if got := h.m.keymap.CurrentKeys("down"); !reflect.DeepEqual(got, []string{"j", "g n"}) {
		t.Errorf("down: %q", got)
	}

	// x: no key; the arrow still works
	h.helpRow("down")
	h.keys("x")
	if got := h.m.keymap.Hint("down"); got != "↓" {
		t.Errorf("down without a key: %q", got)
	}

	// the leader
	h.helpRow(keys.LeaderName)
	h.keys("e", "j", "enter") // free since down has no key
	h.keys("esc")
	h.keys("j", "c")
	if p, ok := h.m.popup.(*pickerPopup); !ok || p.kind != pkConns {
		t.Error("the new leader does not work")
	}
	h.keys("esc")
	if s := h.screen(); !strings.Contains(s, " j leader · ? help ") || !strings.Contains(s, "no buffers — jj opens") {
		t.Errorf("the hints still show the old leader:\n%s", s)
	}
}

func TestChangeKeysRefused(t *testing.T) {
	h := newHarness(t)
	saves := 0
	h.m.opts.SaveKeys = func([]keys.Change) error { saves++; return nil }
	for _, c := range []struct{ key, want string }{{"up", "cannot be changed"}, {"3", "starts a count"}} {
		h.helpRow("refresh")
		h.keys("e", c.key, "enter")
		if !strings.Contains(h.screen(), c.want) || saves > 0 {
			t.Errorf("%s: %d saves\n%s", c.key, saves, h.screen())
		}
		h.keys("esc")
	}
	// esc leaves the change, then the help screen
	if h.m.popup == nil {
		t.Fatal("esc closed the help screen while a key was changed")
	}
	h.helpRow("cancel")
	h.keys("e")
	if !strings.Contains(h.screen(), "this key cannot be changed") {
		t.Errorf("esc itself:\n%s", h.screen())
	}
	h.keys("G", "e") // a mouse row
	if !strings.Contains(h.screen(), "this key cannot be changed") {
		t.Errorf("mouse row:\n%s", h.screen())
	}
	// what cannot be saved is not used either
	h.m.opts.SaveKeys = func([]keys.Change) error { return errors.New("disk full") }
	h.helpRow("refresh")
	h.keys("e", "f5", "enter")
	if !strings.Contains(h.screen(), "disk full") || h.m.keymap.Changed("refresh") {
		t.Errorf("failed save:\n%s", h.screen())
	}
	h.keys("q")
	if h.m.popup != nil {
		t.Error("q must close the help screen")
	}
}

func TestHelpScreen(t *testing.T) {
	h := newHarness(t)
	h.m.opts.KeyWarnings = []string{`line 3: page.nxt: unknown action`}
	if s := h.screen(); !strings.Contains(s, "⚠ keys.yaml") {
		t.Errorf("the status bar does not tell about the mistake:\n%s", s)
	}
	for _, size := range [][2]int{{130, 32}, {60, 16}, {24, 10}} {
		h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		h.keys("?")
		p := h.m.popup.(*helpPopup)
		if size[0] > 100 && !strings.Contains(h.screen(), "unknown action") {
			t.Errorf("the mistake is not listed:\n%s", h.screen())
		}
		// the cursor stays on the screen all the way down and up
		n := len(h.m.helpRows())
		for _, k := range []string{"j", "k"} {
			for range n + 2 {
				h.screen()
				lines := h.m.helpLines(p, h.m.popupRect().w-4)
				i := slices.IndexFunc(lines, func(l helpLine) bool { return l.row == p.cursor })
				if i < p.scroll || i >= p.scroll+h.m.popupRect().h-2-helpFooter {
					t.Fatalf("%v: row %d is at line %d, shown from %d", size, p.cursor, i, p.scroll)
				}
				h.keys(k)
			}
		}
		if p.cursor != 0 || p.scroll != 0 && size[1] > 10 {
			t.Errorf("%v: back at the top: row %d, line %d", size, p.cursor, p.scroll)
		}
		h.keys("esc")
	}
	// mouse
	h.send(tea.WindowSizeMsg{Width: 130, Height: 32})
	h.m.opts.KeyWarnings = nil
	h.keys("?")
	p, r := h.m.popup.(*helpPopup), h.m.popupRect()
	h.screen()
	h.click(r.x+5, r.y+1+3) // title, leader, find, buffers
	if got := h.m.helpRows()[p.cursor].Name; got != "buffers" {
		t.Errorf("click: on %s", got)
	}
	h.send(tea.MouseWheelMsg{X: r.x + 5, Y: r.y + 5, Button: tea.MouseWheelDown})
	if p.cursor != 5 {
		t.Errorf("wheel: row %d", p.cursor)
	}
}
