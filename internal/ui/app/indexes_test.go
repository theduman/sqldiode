package app

import (
	"strings"
	"testing"
)

// gi opens the index buffer: details of every index, scrolled to the last
// line by G, searched by /, copied by yy; gi again switches back to it.
func TestIndexBuffer(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "users", false, ""))
	h.keys("g", "i")
	b := h.m.curBuf()
	if b.Kind != kindIndexes {
		t.Fatalf("gi should open the index buffer")
	}
	s := h.screen()
	for _, want := range []string{"Indexes users", "⚡ ix0", "a, b DESC", "Unique          yes", "BTREE", "~12.4K distinct values"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	h.keys("G")
	if s := h.screen(); !strings.Contains(s, "the optimizer does not use it") {
		t.Errorf("G should show the last line:\n%s", s)
	}
	h.keys("g", "g", "/")
	h.typeText("ix9")
	h.keys("enter")
	if s := h.screen(); !strings.Contains(s, "/ix9 [1/1]") || !strings.Contains(s, "⚡ ix9") {
		t.Errorf("search:\n%s", s)
	}
	h.keys("y", "y")
	if !strings.Contains(h.clip, "⚡ ix9") {
		t.Errorf("yy: %q", h.clip)
	}
	n := len(h.m.buffers)
	h.m.switchTo(0)
	h.keys("g", "i")
	if len(h.m.buffers) != n || h.m.curBuf() != b {
		t.Errorf("gi again should switch to the open index buffer")
	}
}
