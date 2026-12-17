package keys

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func configMap() *Map {
	left := B("left", "left", "Left", "grid")
	left.Fixed = true
	esc := B("esc", "cancel", "Cancel", "")
	esc.Fixed = true
	down := B("j", "side.down", "Down", "side")
	down.Name = "down"
	return NewMap(
		B("space space", "find", "Find", ""), B("space b", "buffers", "Buffers", ""),
		B("g t", "buf.next", "Next buffer", ""), B("L", "buf.next", "Next buffer", ""), esc,
		B("h", "left", "Left", "grid"), left, B("j", "down", "Down", "grid"), down,
		B("ctrl+f", "page.next", "Next page", "grid"), B("ctrl+b", "page.prev", "Previous page", "grid"),
		B("n", "search.next", "Next match", "grid"), B("x", "disconnect", "Disconnect", "side"),
	)
}

func action(m *Map, ctx string, ks ...string) string {
	var s State
	a, _, st := feed(m, &s, ctx, ks...)
	if st != Matched {
		return ""
	}
	return a
}

func TestApply(t *testing.T) {
	base := configMap()
	m, warns := base.Apply(Config{
		{"leader", []string{","}},
		{"down", []string{"e"}},
		{"page.next", []string{"ctrl+b"}}, // the two swapped
		{"page.prev", []string{"ctrl+f"}},
		{"buffers", []string{"leader l", "f2"}},
		{"search.next", nil},
	})
	if len(warns) > 0 {
		t.Fatalf("warnings: %q", warns)
	}
	for _, c := range []struct {
		ctx, keys, want string
	}{
		{"grid", "e", "down"}, {"side", "e", "side.down"}, {"grid", "j", ""}, {"side", "j", ""},
		{"grid", "ctrl+b", "page.next"}, {"grid", "ctrl+f", "page.prev"},
		{"grid", ", ,", "find"}, {"grid", "space space", ""}, {"side", ", l", "buffers"}, {"grid", "f2", "buffers"},
		{"grid", "n", ""}, {"grid", "left", "left"}, {"grid", "g t", "buf.next"}, {"grid", "L", "buf.next"},
	} {
		if got := action(m, c.ctx, strings.Fields(c.keys)...); got != c.want {
			t.Errorf("%s in %s: %q, want %q", c.keys, c.ctx, got, c.want)
		}
	}
	if action(base, "grid", "j") != "down" {
		t.Error("Apply changed the defaults")
	}
	if m.Hint("find") != ",," || m.Hint("search.next") != "" {
		t.Errorf("hints: %q %q", m.Hint("find"), m.Hint("search.next"))
	}
}

func TestApplyWarnings(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  Config
		warn string            // in the only warning
		want map[string]string // keys in the grid → action
	}{
		{"unknown", Config{{"page.nxt", []string{"x"}}}, `unknown action "page.nxt"`, map[string]string{"ctrl+f": "page.next"}},
		{"fixed", Config{{"cancel", []string{"x"}}}, `unknown action "cancel"`, map[string]string{"esc": "cancel"}},
		{"taken", Config{{"page.next", []string{"n"}}}, "n is now page.next, no longer search.next", map[string]string{"n": "page.next", "ctrl+f": ""}},
		{"prefix", Config{{"page.next", []string{"g"}}}, "page.next: g clashes with gt (buf.next)", map[string]string{"g t": "buf.next", "ctrl+f": "page.next"}},
		{"longer", Config{{"page.next", []string{"j x"}}}, "page.next: jx clashes with j (down)", map[string]string{"j": "down", "ctrl+f": "page.next"}},
		{"arrow", Config{{"page.next", []string{"left"}}}, "page.next: ← clashes with ← (left)", map[string]string{"left": "left"}},
		{"twice", Config{{"page.next", []string{"z"}}, {"page.prev", []string{"z"}}}, "page.prev: z clashes with z (page.next)", map[string]string{"z": "page.next", "ctrl+b": "page.prev"}},
		{"leader", Config{{"leader", []string{"j"}}}, "leader: j clashes with j", map[string]string{"j": "down", "space b": "buffers"}},
	} {
		m, warns := configMap().Apply(c.cfg)
		if len(warns) != 1 || !strings.Contains(warns[0], c.warn) {
			t.Errorf("%s: warnings %q, want %q", c.name, warns, c.warn)
		}
		for ks, want := range c.want {
			if got := action(m, "grid", strings.Fields(ks)...); got != want {
				t.Errorf("%s: %s is %q, want %q", c.name, ks, got, want)
			}
		}
	}
	// a key used in another place is no clash
	if _, warns := configMap().Apply(Config{{"page.next", []string{"x"}}}); len(warns) > 0 {
		t.Errorf("x works only in the sidebar: %q", warns)
	}
	// a key for everywhere is
	if m, warns := configMap().Apply(Config{{"find", []string{"x"}}}); len(warns) != 1 || action(m, "side", "x") != "find" {
		t.Errorf("global x: %q", warns)
	}
}

func TestSet(t *testing.T) {
	m := configMap()
	ed, err := m.Set("page.next", []string{"n"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{Entry: Entry{"page.next", []string{"n"}}}, {Entry: Entry{Name: "search.next"}}}
	if !reflect.DeepEqual(ed.Changes, want) || !reflect.DeepEqual(ed.Taken, []string{"Next match"}) {
		t.Errorf("changes %+v, taken %q", ed.Changes, ed.Taken)
	}
	// what was saved loads without a warning and gives the same keys
	var cfg Config
	for _, c := range ed.Changes {
		cfg = cfg.With(c.Entry)
	}
	again, warns := m.Apply(cfg)
	if len(warns) > 0 || !reflect.DeepEqual(again.Bindings(), ed.Map.Bindings()) {
		t.Errorf("reloaded: %q", warns)
	}
	// the default again: the file needs no line for it
	ed, err = ed.Map.Set("page.next", []string{"ctrl+f"})
	if err != nil || len(ed.Changes) != 1 || !ed.Changes[0].Default || ed.Map.Changed("page.next") {
		t.Errorf("back to the default: %+v, %v", ed, err)
	}
	// resetting takes the default key back from the action that has it now
	ed, _ = m.Set("page.next", []string{"n"})
	ed, err = ed.Map.Reset("search.next")
	if err != nil || action(ed.Map, "grid", "n") != "search.next" || !reflect.DeepEqual(ed.Taken, []string{"Next page"}) {
		t.Errorf("reset: %+v, %v", ed, err)
	}

	var pre *PrefixError
	if _, err := m.Set("page.next", []string{"g"}); !errors.As(err, &pre) {
		t.Errorf("g: %v", err)
	}
	for seq, want := range map[string]string{
		"j j": `j already is "Down"`, "left": "← cannot be changed", "esc": "always cancels", "5": "starts a count", "": "no key",
	} {
		if _, err := m.Set("page.next", []string{seq}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", seq, err, want)
		}
	}
	if _, err := m.Set("page.next", []string{"z", "z z"}); err == nil {
		t.Error("z and zz cannot both work")
	}
	if ed, err := m.Set("leader", []string{","}); err != nil || action(ed.Map, "grid", ",", "b") != "buffers" {
		t.Errorf("leader: %v", err)
	}
	if _, err := m.Set("leader", []string{"j"}); err == nil {
		t.Error("the leader cannot be a key that does something")
	}
}

func TestParseSeq(t *testing.T) {
	for in, want := range map[string]string{
		"g t": "g t", "Ctrl-N": "ctrl+n", "ctrl+N": "ctrl+n", "alt+ctrl+x": "ctrl+alt+x", "shift+g": "G", "shift+Tab": "shift+tab",
		"ctrl++": "ctrl++", "ctrl+-": "ctrl+-", "-": "-", "+": "+", "F5": "f5", "ş": "ş", "leader b": "leader b", "0": "0", "g 1": "g 1",
	} {
		if got, err := ParseSeq(in); got != want || err != nil {
			t.Errorf("%q: %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestFileSeq(t *testing.T) {
	m := configMap()
	for want, in := range map[string][]string{"leader b": {"space", "b"}, "leader leader": {"space", "space"}, "space": {"space"}, "g space": {"g", "space"}} {
		if got := m.FileSeq(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestHelpNoKey(t *testing.T) {
	m, _ := configMap().Apply(Config{{"search.next", nil}})
	gs := m.Help(nil, []Section{{"", "General"}, {"grid", "Grid"}, {"side", "Side"}})
	if last := gs[len(gs)-1]; last.Title != "No key" || !reflect.DeepEqual(last.Rows, []HelpRow{{"—", "Next match", "search.next"}}) {
		t.Errorf("%+v", last)
	}
}
