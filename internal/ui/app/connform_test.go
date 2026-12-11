package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/theduman/sqldiode/internal/config"
)

func TestConnFormEditDatabaseScope(t *testing.T) {
	h := newHarness(t)
	h.src.twoSchemas = true
	h.keys("space", "r")
	if n := len(h.m.tables["fake"]); n != 3 {
		t.Fatalf("no scope: want 3 tables, got %d", n)
	}
	h.keys(":")
	h.typeText("e orders")
	h.keys("enter")

	h.keys("space", "c", "ctrl+e")
	f, ok := h.m.popup.(*connForm)
	if !ok || f.orig != "fake" || f.value(ffHost) != "127.0.0.1" || f.value(ffTLS) != "preferred" {
		t.Fatalf("form: %#v", h.m.popup)
	}
	if s := h.screen(); !strings.Contains(s, "Edit connection — fake") || !strings.Contains(s, "Database") {
		t.Fatalf("screen:\n%s", s)
	}
	// Database: enter lists the server's databases (connecting with the form)
	for f.focus != ffDatabase {
		h.keys("down")
	}
	h.keys("enter")
	pp, ok := h.m.popup.(*pickerPopup)
	if !ok || pp.kind != pkFormDB || pp.p.Count() != 3 {
		t.Fatalf("db picker: %#v", h.m.popup)
	}
	if last := h.dialed[len(h.dialed)-1]; last.Database != "" || last.Name != "fake" {
		t.Fatalf("listing must connect without a database: %+v", last)
	}
	h.typeText("shop")
	h.keys("enter")
	if h.m.popup != f || f.value(ffDatabase) != "shop" {
		t.Fatalf("back to form with shop: %#v %q", h.m.popup, f.value(ffDatabase))
	}
	h.keys("enter") // save
	if h.m.popup != nil {
		t.Fatalf("form still open: %s", f.err)
	}
	if len(h.store.saved) != 1 || h.store.saved[0].Database != "shop" || h.store.saved[0].Port != 3306 {
		t.Fatalf("saved: %+v", h.store.saved)
	}
	if len(h.m.buffers) != 0 {
		t.Fatalf("buffers of the edited connection must be closed: %v", h.tabs())
	}
	// reconnected: only shop's tables are listed and selectable
	if h.m.active != "fake" || len(h.m.tables["fake"]) != 2 {
		t.Fatalf("scoped tables: %+v", h.m.tables["fake"])
	}
	h.keys("space", "space")
	if pp := h.m.popup.(*pickerPopup); pp.p.Count() != 2 {
		t.Fatalf("table picker must only offer shop tables, got %d", pp.p.Count())
	}
	h.keys("esc")
	if s := h.screen(); !strings.Contains(s, "fake · shop") || strings.Contains(s, "crm") {
		t.Fatalf("sidebar:\n%s", s)
	}
	h.keys(":")
	h.typeText("e leads")
	h.keys("enter")
	if len(h.m.buffers) != 0 || !strings.Contains(h.m.msg, "not found") {
		t.Fatalf(":e outside the database must fail: %q", h.m.msg)
	}
}

func TestConnFormNewAndRename(t *testing.T) {
	h := newHarness(t)
	h.store.passwords["fake"] = "old"

	// new connection with a password
	h.keys("space", "c", "ctrl+a")
	f := h.m.popup.(*connForm)
	h.typeText("prod")
	h.keys("tab")
	h.typeText("db.example.com")
	h.keys("tab", "tab")
	h.typeText("reader")
	h.keys("tab")
	h.typeText("s3cret")
	if s := h.screen(); strings.Contains(s, "s3cret") || !strings.Contains(s, "••••••") {
		t.Fatalf("password must be masked:\n%s", s)
	}
	h.keys("ctrl+s")
	if h.m.popup != nil {
		t.Fatalf("not saved: %s", f.err)
	}
	if len(h.store.saved) != 2 || h.store.saved[1].Name != "prod" || h.store.saved[1].TLS != config.TLSPreferred {
		t.Fatalf("saved: %+v", h.store.saved)
	}
	if h.store.passwords["prod"] != "s3cret" {
		t.Fatalf("password: %v", h.store.passwords)
	}

	// a duplicate name is refused and the form stays open
	h.keys("space", "c", "ctrl+a")
	f = h.m.popup.(*connForm)
	h.typeText("prod")
	h.keys("tab")
	h.typeText("x")
	h.keys("tab", "tab")
	h.typeText("u")
	h.keys("enter")
	if h.m.popup != f || !strings.Contains(f.err, "used twice") {
		t.Fatalf("duplicate: popup=%T err=%q", h.m.popup, f.err)
	}
	h.keys("esc") // back to the connection picker
	if pp, ok := h.m.popup.(*pickerPopup); !ok || pp.kind != pkConns {
		t.Fatalf("esc should return to the picker: %#v", h.m.popup)
	}

	// rename keeps the saved password (moved to the new name)
	h.keys("esc", "space", "c")
	pp := h.m.popup.(*pickerPopup)
	for it, _ := pp.p.Selected(); it.Value != "fake"; it, _ = pp.p.Selected() {
		pp.p.Move(1)
	}
	h.keys("ctrl+e")
	f = h.m.popup.(*connForm)
	for range "fake" {
		h.keys("backspace")
	}
	h.typeText("local")
	h.keys("enter")
	if h.m.popup != nil {
		t.Fatalf("rename not saved: %s", f.err)
	}
	if h.store.passwords["local"] != "old" || h.store.passwords["fake"] != "" {
		t.Fatalf("password not moved: %v", h.store.passwords)
	}
	if _, ok := h.m.sources["fake"]; ok {
		t.Fatal("old connection must be dropped")
	}
	if h.m.active != "local" {
		t.Fatalf("active: %q", h.m.active)
	}
}

func TestPasteIntoFieldsAndPickers(t *testing.T) {
	h := newHarness(t)
	h.keys("space", "c", "ctrl+a")
	f := h.m.popup.(*connForm)
	h.keys("tab")
	h.send(tea.PasteMsg{Content: "db-replica.example.com\r\n"})
	if got := f.value(ffHost); got != "db-replica.example.com" {
		t.Fatalf("pasted host: %q", got)
	}
	h.keys("esc", "esc")

	h.keys("space", "space")
	h.send(tea.PasteMsg{Content: "users"})
	if pp := h.m.popup.(*pickerPopup); pp.p.Query() != "users" || pp.p.Count() != 1 {
		t.Fatalf("picker paste: %q (%d)", pp.p.Query(), pp.p.Count())
	}
	h.keys("enter")

	h.keys("space", "f")
	h.send(tea.PasteMsg{Content: "id = 2\n"})
	if got := h.m.input.String(); got != "id = 2" {
		t.Fatalf("WHERE paste: %q", got)
	}
}

func TestConnFormMCP(t *testing.T) {
	h := newHarness(t)
	h.keys("space", "c", "ctrl+e")
	f := h.m.popup.(*connForm)
	if f.value(ffMCP) != "off" {
		t.Fatalf("MCP starts off: %q", f.value(ffMCP))
	}
	for f.focus != ffMCP {
		h.keys("down")
	}
	h.keys("right", "enter")
	if h.m.popup != nil || len(h.store.saved) != 1 || !h.store.saved[0].MCP {
		t.Fatalf("saved: %+v (%s)", h.store.saved, f.err)
	}
	h.keys("space", "c", "ctrl+e")
	if f := h.m.popup.(*connForm); f.value(ffMCP) != "on" {
		t.Fatalf("edit shows MCP: %q", f.value(ffMCP))
	}
}

func TestConnFormTest(t *testing.T) {
	h := newHarness(t)
	h.keys("space", "c", "ctrl+a")
	f := h.m.popup.(*connForm)
	f.fields[ffName].in.SetValue("new")
	f.fields[ffHost].in.SetValue("db.example.com")
	f.fields[ffUser].in.SetValue("reader")
	f.fields[ffPassword].in.SetValue("s3cret")
	h.keys("ctrl+t")
	if h.m.popup != f || f.ok != "connected: MySQL 8.4.0" || len(h.store.saved) != 0 {
		t.Fatalf("test must connect without saving: ok=%q err=%q saved=%+v", f.ok, f.err, h.store.saved)
	}
	if last := h.dialed[len(h.dialed)-1]; last.Name != "new" || last.Password != "s3cret" {
		t.Fatalf("test must use the typed values: %+v", last)
	}
	// the test dials what saving would store: defaults filled in, ~ expanded
	f.fields[ffPort].in.SetValue("")
	f.fields[ffCAFile].in.SetValue("~/ca.pem")
	h.keys("ctrl+t")
	home, _ := os.UserHomeDir()
	if last := h.dialed[len(h.dialed)-1]; last.Port != 3306 || last.TLS != config.TLSPreferred || last.CAFile != filepath.Join(home, "ca.pem") {
		t.Fatalf("test must dial the normalized connection: %+v", last)
	}
	if s := h.screen(); !strings.Contains(s, "✓ "+"connected: MySQL 8.4.0") {
		t.Fatalf("screen:\n%s", s)
	}

	h.dialErr = errors.New("access denied")
	h.keys("ctrl+t")
	if f.ok != "" || f.err != "access denied" || len(h.store.saved) != 0 {
		t.Fatalf("failed test: ok=%q err=%q", f.ok, f.err)
	}
}

func TestConnDelete(t *testing.T) {
	h := newHarness(t)
	h.store.passwords["fake"] = "pw"
	h.keys("space", "c")
	if s := h.screen(); !strings.Contains(s, connPickerHint) {
		t.Fatalf("the key hint must fit in the list:\n%s", s)
	}

	h.keys("ctrl+r") // asks first
	if s := h.screen(); len(h.m.opts.Conns) != 1 || !strings.Contains(s, "ctrl-r again: delete fake") {
		t.Fatalf("first ctrl-r must only ask: conns=%d\n%s", len(h.m.opts.Conns), s)
	}
	h.keys("down", "ctrl+r") // another key cancels: this ctrl-r asks again
	if len(h.m.opts.Conns) != 1 {
		t.Fatal("deleted without confirmation")
	}

	h.keys("ctrl+r")
	if len(h.m.opts.Conns) != 0 || len(h.store.saved) != 0 || len(h.m.sources) != 0 || len(h.m.buffers) != 0 {
		t.Fatalf("not deleted: conns=%+v sources=%d", h.m.opts.Conns, len(h.m.sources))
	}
	if _, ok := h.store.passwords["fake"]; ok {
		t.Fatal("the saved password must be removed")
	}
	if f, ok := h.m.popup.(*connForm); !ok || f.orig != "" {
		t.Fatalf("no connections left: want the new-connection form, got %T", h.m.popup)
	}
}

// A rename whose file save fails must leave the old connection with its
// password and put nothing under the new name.
func TestConnFormRenameSaveFails(t *testing.T) {
	h := newHarness(t)
	h.store.passwords["fake"] = "old"
	h.store.saveErr = errors.New("disk full")
	h.keys("space", "c", "ctrl+e")
	f := h.m.popup.(*connForm)
	f.fields[ffName].in.SetValue("local")
	h.keys("enter")
	if h.m.popup != f || !strings.Contains(f.err, "disk full") {
		t.Fatalf("failed save must keep the form open with the error: err=%q", f.err)
	}
	if h.store.passwords["fake"] != "old" || len(h.store.passwords) != 1 {
		t.Fatalf("password must stay under the old name only: %v", h.store.passwords)
	}

	// a later successful save moves it
	h.store.saveErr = nil
	h.keys("enter")
	if h.m.popup != nil || h.store.passwords["local"] != "old" || len(h.store.passwords) != 1 {
		t.Fatalf("rename: err=%q passwords=%v", f.err, h.store.passwords)
	}
}

// An edited connection whose host, port or user changed must not send its
// saved password to the new target: without a new one it has none.
func TestConnFormNewTargetDropsPassword(t *testing.T) {
	edit := func(h *harness) *connForm {
		h.keys("space", "c", "ctrl+e")
		return h.m.popup.(*connForm)
	}
	const warn = "host, port or user changed: the saved password is not used"

	// only TLS changed: the saved password is used
	h := newHarness(t)
	h.store.passwords["fake"] = "old"
	f := edit(h)
	f.fields[ffTLS].in.SetValue(string(config.TLSVerify))
	h.keys("ctrl+t")
	if last := h.dialed[len(h.dialed)-1]; last.NoSavedPassword || last.Name != "fake" {
		t.Fatalf("same target must use the saved password: %+v", last)
	}

	for _, change := range []struct {
		field int
		value string
	}{{ffHost, "other.example.com"}, {ffPort, "3307"}, {ffUser, "admin"}} {
		h := newHarness(t)
		h.store.passwords["fake"] = "old"
		f := edit(h)
		f.fields[change.field].in.SetValue(change.value)
		if s := h.screen(); !strings.Contains(s, warn) {
			t.Fatalf("field %d changed: the form must say the password is not used:\n%s", change.field, s)
		}
		h.keys("ctrl+t")
		if last := h.dialed[len(h.dialed)-1]; !last.NoSavedPassword || last.Password != "" {
			t.Fatalf("field %d changed: test must not use the saved password: %+v", change.field, last)
		}
		h.keys("enter")
		if h.m.popup != nil || len(h.store.passwords) != 0 {
			t.Fatalf("field %d changed: saving must drop the old password: err=%q %v", change.field, f.err, h.store.passwords)
		}
	}

	// a new password for the new target is saved, and no warning shows
	h = newHarness(t)
	h.store.passwords["fake"] = "old"
	f = edit(h)
	f.fields[ffHost].in.SetValue("other.example.com")
	f.fields[ffPassword].in.SetValue("new")
	if s := h.screen(); strings.Contains(s, warn) {
		t.Fatalf("a typed password must not warn:\n%s", s)
	}
	h.keys("enter")
	if h.store.passwords["fake"] != "new" {
		t.Fatalf("new password: %v", h.store.passwords)
	}

	// renamed and moved: neither name keeps a password
	h = newHarness(t)
	h.store.passwords["fake"] = "old"
	h.store.passwords["prod"] = "stale"
	f = edit(h)
	f.fields[ffName].in.SetValue("prod")
	f.fields[ffHost].in.SetValue("other.example.com")
	h.keys("enter")
	if h.m.popup != nil || len(h.store.passwords) != 0 {
		t.Fatalf("rename + new target: err=%q %v", f.err, h.store.passwords)
	}
}

// A new password whose save fails must not stay in the keyring: the old
// connection would keep its old settings but use the new password.
func TestConnFormNewPasswordSaveFails(t *testing.T) {
	for _, old := range []string{"old", ""} {
		h := newHarness(t)
		if old != "" {
			h.store.passwords["fake"] = old
		}
		h.store.saveErr = errors.New("disk full")
		h.keys("space", "c", "ctrl+e")
		f := h.m.popup.(*connForm)
		f.fields[ffPassword].in.SetValue("new")
		h.keys("enter")
		if h.m.popup != f || !strings.Contains(f.err, "disk full") {
			t.Fatalf("failed save must keep the form open with the error: err=%q", f.err)
		}
		if pw, ok := h.store.passwords["fake"]; pw != old || ok != (old != "") {
			t.Errorf("old password %q: keyring has %q (%v)", old, pw, ok)
		}
	}
}

// closeSource records whether it was closed.
type closeSource struct {
	*fakeSource
	closed bool
}

func (s *closeSource) Close() error { s.closed = true; return nil }

// A connect still running when the connection is edited belongs to the
// old settings: its late result is closed, not shown under the new ones.
func TestEditWhileConnecting(t *testing.T) {
	oldSrc, newSrc := &closeSource{fakeSource: &fakeSource{}}, &closeSource{fakeSource: &fakeSource{}}
	release := make(chan struct{})
	h := &harness{t: t, now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), store: &fakeStore{passwords: map[string]string{}}}
	h.m = New(Options{
		Conns: []config.Connection{config.Connection{Name: "fake", Host: "old.example.com", Port: 3306, User: "root", TLS: config.TLSPreferred}},
		Connect: func(_ context.Context, c config.Connection) (Source, error) {
			if c.Host == "old.example.com" {
				<-release
				return oldSrc, nil
			}
			return newSrc, nil
		},
		Store: h.store, Now: func() time.Time { return h.now },
	})
	spinTick = func() tea.Cmd { return nil }
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})

	// start connecting to the old target; its result is held back
	late := make(chan tea.Msg, 4)
	for _, c := range h.m.connect("fake")().(tea.BatchMsg) {
		go func() {
			if msg, ok := c().(connectedMsg); ok {
				late <- msg
			}
		}()
	}
	h.keys("space", "c", "ctrl+e")
	f := h.m.popup.(*connForm)
	f.fields[ffHost].in.SetValue("new.example.com")
	h.keys("enter")
	if h.m.sources["fake"] != newSrc {
		t.Fatalf("the edited connection must connect with its new settings: %v", h.m.sources["fake"])
	}
	close(release)
	h.send(<-late)
	if h.m.sources["fake"] != newSrc || !oldSrc.closed || newSrc.closed {
		t.Errorf("late old result: source new=%v, old closed=%v", h.m.sources["fake"] == newSrc, oldSrc.closed)
	}
}
