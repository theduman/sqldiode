package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
)

// evil is database text that tries to steer the terminal: a hyperlink, a
// color, a screen clear, a clipboard write, a bell, a C1 CSI and DEL.
const evil = "\x1b]8;;https://evil.example\x07LINK\x1b]8;;\x07\x1b[31mRED\x1b[2J\x1b]52;c;aGk=\x07\x07\u009b1m\x7f"

// evilSource returns evil in every piece of text the database controls.
type evilSource struct{ fakeSource }

func (evilSource) ServerInfo() readonly.Info {
	return readonly.Info{Version: "8.4.0" + evil, Major: 8}
}
func (evilSource) Databases(context.Context) ([]string, error) { return []string{"db" + evil}, nil }
func (evilSource) Tables(context.Context) ([]schema.Table, error) {
	return []schema.Table{{Schema: "s" + evil, Name: "t" + evil, RowsEstimate: 1}}, nil
}
func (evilSource) TableInfo(context.Context, string, string) (*schema.TableInfo, error) {
	def := "d" + evil
	return &schema.TableInfo{Columns: []schema.Column{
		{Name: "c" + evil, DataType: "varchar", ColumnType: "varchar(9)" + evil, Default: &def, Extra: evil},
	}}, nil
}
func (evilSource) Select(context.Context, query.Select) (*readonly.Result, error) {
	return &readonly.Result{
		Columns: []readonly.Column{{Name: "c" + evil}},
		Rows:    [][]readonly.Value{{{S: "v" + evil + "\nsecond line\tend"}}},
	}, nil
}
func (evilSource) Count(context.Context, query.Select) (int64, error) {
	return 0, errors.New("count failed: " + evil)
}
func (evilSource) DDL(context.Context, string, string) (string, error) {
	return "CREATE TABLE `t` (\n  `c` varchar(9) COMMENT '" + evil + "'\n)", nil
}
func (evilSource) Indexes(context.Context, string, string) ([]schema.IndexDetail, error) {
	return []schema.IndexDetail{{Name: "i" + evil, Type: "t" + evil, Columns: []string{"c" + evil}, Comment: evil}}, nil
}

// checkScreen fails when the rendered screen holds anything but text, \n
// and SGR, or the evil color (SGR is allowed, but not from the database).
func checkScreen(t *testing.T, where, s string) {
	t.Helper()
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b {
			continue
		}
		j := i + 2
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
			j++
		}
		if i+1 >= len(s) || s[i+1] != '[' || j >= len(s) || s[j] != 'm' {
			t.Errorf("%s: escape sequence other than SGR at %d: %q", where, i, s[i:min(i+20, len(s))])
			return
		}
	}
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != 0x1b) || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Errorf("%s: control character %U on screen", where, r)
			return
		}
	}
	if strings.Contains(s, "\x1b[31mRED") {
		t.Errorf("%s: the database's color reached the screen", where)
	}
}

func TestDatabaseTextCannotSteerTheTerminal(t *testing.T) {
	src := &evilSource{}
	h := &harness{t: t, now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), store: &fakeStore{passwords: map[string]string{}}}
	h.m = New(Options{
		Conns:       []config.Connection{{Name: "fake", Host: "db.example.com", Port: 3306, User: "root", TLS: config.TLSPreferred}},
		InitialConn: "fake",
		Connect:     func(context.Context, config.Connection) (Source, error) { return src, nil },
		Store:       h.store,
		Clipboard:   func(s string) error { h.clip = s; return nil },
		Now:         func() time.Time { return h.now },
	})
	spinTick = func() tea.Cmd { return nil }
	h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
	h.run(h.m.Init())
	checkScreen(t, "sidebar and title", h.m.render())

	h.run(h.m.openTable("fake", "s"+evil, "t"+evil, false, ""))
	checkScreen(t, "grid", h.m.render())

	h.keys("enter")
	checkScreen(t, "record view", h.m.render())
	h.keys("esc", "K")
	checkScreen(t, "column info", h.m.render())
	h.keys("esc")

	h.run(h.m.countExact(h.m.curBuf()))
	checkScreen(t, "error message", h.m.render())

	h.keys("g", "d")
	checkScreen(t, "DDL", h.m.render())
	h.keys("q", "g", "i")
	if b := h.m.curBuf(); b.Kind != kindIndexes {
		t.Fatalf("gi should open the index buffer: %v", b.Kind)
	}
	checkScreen(t, "indexes", h.m.render())
}

// tlsSource is a fake connection with given settings and TLS state.
type tlsSource struct {
	fakeSource
	conn   config.Connection
	cipher string
}

func (s *tlsSource) Conn() config.Connection { return s.conn }
func (s *tlsSource) ServerInfo() readonly.Info {
	return readonly.Info{Version: "8.4.0", Major: 8, TLSCipher: s.cipher}
}

// The title bar tells a checked certificate from an unchecked one.
func TestTLSBadge(t *testing.T) {
	for _, tc := range []struct {
		host   string
		mode   config.TLSMode
		cipher string
		want   string
	}{
		{"db.example.com", config.TLSVerify, "TLS_AES", "TLS ✓"},
		{"db.example.com", config.TLSVerifyCA, "TLS_AES", "TLS ✓"},
		{"db.example.com", config.TLSPreferred, "TLS_AES", "TLS (unverified)"},
		{"127.0.0.1", config.TLSPreferred, "TLS_AES", "TLS"},
		{"db.example.com", config.TLSPreferred, "", "⚠ no TLS"},
		{"127.0.0.1", config.TLSOff, "", ""},
	} {
		c := config.Connection{Name: "fake", Host: tc.host, Port: 3306, User: "root", TLS: tc.mode}
		src := &tlsSource{conn: c, cipher: tc.cipher}
		h := &harness{t: t, now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), store: &fakeStore{passwords: map[string]string{}}}
		h.m = New(Options{
			Conns: []config.Connection{c}, InitialConn: "fake",
			Connect: func(context.Context, config.Connection) (Source, error) { return src, nil },
			Store:   h.store, Now: func() time.Time { return h.now },
		})
		spinTick = func() tea.Cmd { return nil } // the test clock stands still
		h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
		h.run(h.m.Init())
		title := strings.Split(h.screen(), "\n")[0]
		// the badges sit between the connection name and the server version
		got := title[strings.Index(title, "fake")+len("fake") : strings.Index(title, "MySQL 8.4.0")]
		got = strings.TrimSpace(got)
		if got != tc.want {
			t.Errorf("%s %s cipher=%q: badge %q, want %q (title %q)", tc.host, tc.mode, tc.cipher, got, tc.want, title)
		}
	}
}

// hangSource never answers the list of tables or collections.
type hangSource struct{ fakeSource }

func (hangSource) Tables(ctx context.Context) ([]schema.Table, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A server that stops answering ends the list load with an error, not a
// sidebar that says "loading" forever.
func TestMetadataLoadHasDeadline(t *testing.T) {
	old := metaTimeout
	metaTimeout = 50 * time.Millisecond
	t.Cleanup(func() { metaTimeout = old })
	h := &harness{t: t, now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), store: &fakeStore{passwords: map[string]string{}}}
	h.m = New(Options{
		Conns: []config.Connection{config.Connection{Name: "fake", Host: "127.0.0.1", Port: 3306, User: "root"}}, InitialConn: "fake",
		Connect: func(context.Context, config.Connection) (Source, error) { return &hangSource{}, nil },
		Store:   h.store, Now: func() time.Time { return h.now },
	})
	spinTick = func() tea.Cmd { return nil }
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.run(h.m.Init())
	if !strings.Contains(h.m.msg, "cannot list tables") || !strings.Contains(h.m.msg, "deadline") {
		t.Errorf("message: %q", h.m.msg)
	}
}
