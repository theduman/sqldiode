package keys

import "testing"

func testMap() *Map {
	return NewMap(
		B("space space", "picker", "", ""),
		B("space b", "buffers", "", ""),
		B("g t", "next", "", ""),
		B("g g", "top", "", "grid"),
		B("j", "down", "", "grid"),
		B("j", "tree.down", "", "sidebar"),
		B("0", "col.first", "", "grid"),
		B("] p", "page.next", "", "grid"),
	)
}

func feed(m *Map, s *State, ctx string, keys ...string) (string, int, Status) {
	var a string
	var c int
	var st Status
	for _, k := range keys {
		a, c, st = m.Feed(s, k, ctx)
	}
	return a, c, st
}

func TestSequences(t *testing.T) {
	m := testMap()
	var s State
	if a, _, st := feed(m, &s, "grid", "space", "space"); a != "picker" || st != Matched {
		t.Errorf("leader leader: %q %v", a, st)
	}
	if _, _, st := m.Feed(&s, "space", "grid"); st != Pending {
		t.Errorf("space should be pending")
	}
	if a, _, _ := m.Feed(&s, "b", "grid"); a != "buffers" {
		t.Errorf("space b: %q", a)
	}
	if a, _, st := feed(m, &s, "grid", "g", "x"); a != "" || st != NoMatch || s.Active() {
		t.Errorf("g x should reset: %q %v %+v", a, st, s)
	}
}

func TestContext(t *testing.T) {
	m := testMap()
	var s State
	if a, _, _ := m.Feed(&s, "j", "sidebar"); a != "tree.down" {
		t.Errorf("sidebar j: %q", a)
	}
	if a, _, _ := m.Feed(&s, "j", "grid"); a != "down" {
		t.Errorf("grid j: %q", a)
	}
	if _, _, st := feed(m, &s, "sidebar", "g", "g"); st != NoMatch {
		t.Errorf("gg is grid-only")
	}
}

func TestCounts(t *testing.T) {
	m := testMap()
	var s State
	if a, c, _ := feed(m, &s, "grid", "1", "2", "j"); a != "down" || c != 12 {
		t.Errorf("12j: %q %d", a, c)
	}
	if a, c, _ := feed(m, &s, "grid", "3", "g", "t"); a != "next" || c != 3 {
		t.Errorf("3gt: %q %d", a, c)
	}
	// 0 without a count is a key, with a count it is a digit
	if a, c, _ := m.Feed(&s, "0", "grid"); a != "col.first" || c != 0 {
		t.Errorf("0: %q %d", a, c)
	}
	if a, c, _ := feed(m, &s, "grid", "1", "0", "j"); a != "down" || c != 10 {
		t.Errorf("10j: %q %d", a, c)
	}
}

func TestContinuations(t *testing.T) {
	m := testMap()
	got := m.Continuations([]string{"space"}, "grid")
	if len(got) != 2 || got[0].Action != "buffers" || got[1].Action != "picker" {
		t.Errorf("%+v", got)
	}
}

func TestPretty(t *testing.T) {
	if p := Pretty([]string{"space", "space"}); p != "␣␣" {
		t.Errorf("%q", p)
	}
	if p := Pretty([]string{"ctrl+w", "h"}); p != "<ctrl+w>h" {
		t.Errorf("%q", p)
	}
}
