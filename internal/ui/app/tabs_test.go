package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (h *harness) tabRow() string { return strings.Split(h.screen(), "\n")[tabsY] }

func (h *harness) wheelTabs(b tea.MouseButton, n int) {
	for range n {
		h.send(tea.MouseWheelMsg{X: h.m.mainRect().x + 3, Y: tabsY, Button: b})
		h.screen()
	}
}

// checkTabs compares the clickable areas with what is drawn.
func (h *harness) checkTabs() {
	h.t.Helper()
	row, r := h.tabRow(), h.m.mainRect()
	if w := ansi.StringWidth(row); w != h.m.width {
		h.t.Errorf("tab row is %d wide, want %d: %q", w, h.m.width, row)
	}
	items := h.m.tabLayout()
	for _, it := range items {
		if it.x0 < r.x || it.x1 > r.x+r.w {
			h.t.Errorf("tab %d is outside the main area: %+v", it.idx, it)
		}
		drawn, label := ansi.Cut(row, it.x0, it.x1), tabPlus
		if it.idx >= 0 {
			label = h.m.tabLabel(it.idx)
		}
		if !strings.Contains(label, drawn) {
			h.t.Errorf("tab %d: %q is drawn where %q can be clicked", it.idx, drawn, label)
		}
	}
	if items[len(items)-1].idx != -1 {
		h.t.Errorf("[+] is missing: %+v", items)
	}
}

func TestTabsStartAtMainArea(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	h.checkTabs()
	side := strings.Repeat(" ", h.m.sideW-1) + "│"
	if row := h.tabRow(); !strings.HasPrefix(row, side+" 1 ") {
		t.Errorf("tabs must start right of the sidebar: %q", row)
	}
	h.m.sideVisible = false
	h.checkTabs()
	if row := h.tabRow(); !strings.HasPrefix(row, " 1 ") {
		t.Errorf("without the sidebar tabs start at the left: %q", row)
	}
}

func TestTabsScroll(t *testing.T) {
	h := newHarness(t)
	const n = 20
	for i := range n {
		h.run(h.m.openTable("fake", "shop", fmt.Sprintf("table_number_%d", i+1), false, ""))
	}
	visible := func(i int) bool { return strings.Contains(h.tabRow(), h.m.tabLabel(i)) }
	h.checkTabs()
	if !visible(n-1) || visible(0) {
		t.Fatalf("the new tab must be scrolled into view: %q", h.tabRow())
	}
	// every wheel direction a trackpad or a mouse sends
	for _, dir := range [][2]tea.MouseButton{
		{tea.MouseWheelLeft, tea.MouseWheelRight}, {tea.MouseWheelUp, tea.MouseWheelDown},
	} {
		h.wheelTabs(dir[0], 1)
		h.checkTabs()
		h.wheelTabs(dir[0], 200)
		h.checkTabs()
		if !visible(0) || visible(n-1) || h.m.tabLeft != 0 {
			t.Errorf("scrolling left must reach the first tab: %q", h.tabRow())
		}
		h.wheelTabs(dir[1], 200)
		h.checkTabs()
		if !visible(n-1) || visible(0) {
			t.Errorf("scrolling right must reach the last tab: %q", h.tabRow())
		}
	}
	if h.m.cur != n-1 {
		t.Errorf("scrolling must not switch tabs: cur=%d", h.m.cur)
	}
	// a click after scrolling hits the tab under the pointer
	h.wheelTabs(tea.MouseWheelLeft, 200)
	h.click(h.m.tabLayout()[1].x0+1, tabsY)
	if h.m.cur != 1 {
		t.Errorf("click after scrolling: cur=%d", h.m.cur)
	}
	// switching scrolls the tab into view, also from far away
	h.m.switchTo(n - 2)
	h.checkTabs()
	if !visible(n - 2) {
		t.Errorf("the current tab must be in view: %q", h.tabRow())
	}
	// closing tabs never leaves the strip scrolled past its end
	for len(h.m.buffers) > 1 {
		h.m.closeBuffer(0)
		h.checkTabs()
	}
	if h.m.tabLeft != 0 {
		t.Errorf("one tab fits, but the strip is scrolled by %d", h.m.tabLeft)
	}
}

func TestLongTabName(t *testing.T) {
	h := newHarness(t)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.run(h.m.openTable("fake", "shop", "start_"+strings.Repeat("x", 80)+"_end", false, ""))
	h.checkTabs()
	if !strings.Contains(h.tabRow(), "start_") {
		t.Errorf("a name longer than the screen shows its start: %q", h.tabRow())
	}
	h.wheelTabs(tea.MouseWheelRight, 100)
	h.checkTabs()
	if !strings.Contains(h.tabRow(), "_end") {
		t.Errorf("its end is reachable by scrolling: %q", h.tabRow())
	}
}

func TestPlusWithoutTabs(t *testing.T) {
	h := newHarness(t)
	h.checkTabs()
	x := ansi.StringWidth(strings.Split(h.tabRow(), tabPlus)[0])
	h.click(x+1, tabsY)
	if h.m.popup == nil {
		t.Errorf("[+] must open the finder")
	}
}
