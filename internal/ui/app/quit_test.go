package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCtrlCAsksBeforeQuitting(t *testing.T) {
	const question = "press ctrl+c again to quit"
	h := newHarness(t)
	ctrlC := func() bool {
		_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if h.m.quitAsked() {
			return false // cmd only clears the question later
		}
		if cmd == nil {
			return false
		}
		_, quit := cmd().(tea.QuitMsg)
		return quit
	}
	second := func() bool {
		_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		_, quit := cmd().(tea.QuitMsg)
		return quit
	}
	// everywhere a key can be pressed: the main area, typing, a list, the help screen
	for _, open := range [][]string{nil, {":"}, {"space", "c"}, {"?"}, {"?", "e"}} {
		h.keys(open...)
		if ctrlC() || !strings.Contains(h.screen(), question) {
			t.Errorf("%q: the first ctrl+c must ask:\n%s", open, h.screen())
			continue
		}
		if !second() {
			t.Errorf("%q: the second ctrl+c must quit", open)
		}
		h.keys("esc", "esc")
	}
	// another key, a click, or the question going away: asked again
	for name, forget := range map[string]func(){
		"key":   func() { h.keys("j") },
		"click": func() { h.click(60, 10) },
		"time":  func() { h.send(clearMsgMsg{seq: h.m.msgSeq}) },
	} {
		ctrlC()
		forget()
		if strings.Contains(h.screen(), question) {
			t.Errorf("%s: the question is still shown", name)
		}
		if ctrlC() || !h.m.quitAsked() {
			t.Errorf("%s: ctrl+c must ask again", name)
		}
		h.keys("esc")
	}
	// :q quits at once
	h.keys(":", "q")
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal(":q must quit")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Error(":q must quit")
	}
}
