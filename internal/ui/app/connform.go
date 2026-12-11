package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/tuikit/picker"
	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
	"github.com/theduman/sqldiode/internal/tuikit/textinput"
)

// ConnStore saves edited connections; tests use a fake.
type ConnStore interface {
	Save(conns []config.Connection) error
	SetPassword(name, pw string) error
	CopyPassword(oldName, newName string) error
	DeletePassword(name string) error
	KeepPassword(name string) (restore func() error, err error)
}

// FileStore saves to a connections.yaml file and the OS keyring.
func FileStore(path string) ConnStore { return fileStore(path) }

type fileStore string

func (s fileStore) Save(conns []config.Connection) error         { return config.Save(string(s), conns) }
func (fileStore) SetPassword(name, pw string) error              { return config.SetPassword(name, pw) }
func (fileStore) CopyPassword(o, n string) error                 { return config.CopyPassword(o, n) }
func (fileStore) DeletePassword(name string) error               { return config.DeletePassword(name) }
func (fileStore) KeepPassword(name string) (func() error, error) { return config.KeepPassword(name) }

// ---------------------------------------------------------------- form model

const (
	ffName = iota
	ffHost
	ffPort
	ffUser
	ffPassword
	ffDatabase
	ffTLS
	ffCAFile
	ffMCP
)

type formField struct {
	label   string
	in      textinput.Model
	choices []string // fixed values, changed with ←/→/space
	secret  bool
	hint    string
}

type connForm struct {
	orig   string            // name of the edited connection; "" = new connection
	from   config.Connection // the edited connection as saved
	fields []formField
	focus  int
	err    string
	ok     string // result of a successful connection test
	busy   string
}

type formTestMsg struct {
	form *connForm
	info readonly.Info
	err  error
}

type formDBsMsg struct {
	form *connForm
	dbs  []string
	err  error
}

func newConnForm(c config.Connection, orig string) *connForm {
	mk := func(label, v, hint string) formField {
		in := textinput.New("")
		in.SetValue(v)
		return formField{label: label, in: in, hint: hint}
	}
	port, tlsMode := "", string(config.TLSPreferred)
	if c.Port != 0 {
		port = strconv.Itoa(c.Port)
	}
	if c.TLS != "" {
		tlsMode = string(c.TLS)
	}
	pwHint := "empty: no password"
	if orig != "" {
		pwHint = "empty: keep the saved password"
	}
	mcp := "off"
	if c.MCP {
		mcp = "on"
	}
	f := &connForm{orig: orig, from: c, fields: []formField{
		mk("Name", c.Name, ""),
		mk("Host", c.Host, ""),
		mk("Port", port, "empty: 3306"),
		mk("User", c.User, ""),
		mk("Password", "", pwHint+" (stored in the OS keyring)"),
		mk("Database", c.Database, "⏎ choose from the server · empty: all databases"),
		mk("TLS", tlsMode, "←/→ · preferred: cert not checked · verify: cert + host · verify-ca: cert"),
		mk("CA file", c.CAFile, "PEM file: required for verify-ca, optional for verify"),
		mk("MCP", mcp, "←/→ change · on: AI agents can read this connection (sqldiode mcp)"),
	}}
	f.fields[ffPassword].secret = true
	f.fields[ffTLS].choices = []string{string(config.TLSPreferred), string(config.TLSVerify), string(config.TLSVerifyCA), string(config.TLSOff)}
	f.fields[ffMCP].choices = []string{"off", "on"}
	return f
}

func (f *connForm) value(i int) string { return strings.TrimSpace(f.fields[i].in.String()) }

// conn builds the connection from the form (not validated beyond the port).
func (f *connForm) conn() (config.Connection, error) {
	c := config.Connection{
		Name: f.value(ffName), Host: f.value(ffHost), User: f.value(ffUser),
		Database: f.value(ffDatabase), CAFile: f.value(ffCAFile),
		Password: f.fields[ffPassword].in.String(),
		MCP:      f.value(ffMCP) == "on",
	}
	if p := f.value(ffPort); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return c, fmt.Errorf("port must be a number between 1 and 65535")
		}
		c.Port = n
	}
	c.TLS = config.TLSMode(f.value(ffTLS))
	return c, nil
}

// ---------------------------------------------------------------- open / keys

func (m *Model) openConnForm(name string) {
	if name == "" {
		m.popup = newConnForm(config.Connection{}, "")
		return
	}
	if c, ok := m.connByName(name); ok {
		m.popup = newConnForm(c, name)
	}
}

func (m *Model) formKey(f *connForm, key, text string) tea.Cmd {
	fd := &f.fields[f.focus]
	switch key {
	case "esc":
		m.openConnPicker()
		return nil
	case "tab", "down", "ctrl+n":
		f.focus = (f.focus + 1) % len(f.fields)
		return nil
	case "shift+tab", "up", "ctrl+p":
		f.focus = (f.focus + len(f.fields) - 1) % len(f.fields)
		return nil
	case "ctrl+s":
		return m.saveForm(f)
	case "ctrl+t":
		return m.testConn(f)
	case "enter":
		if f.focus == ffDatabase {
			return m.listDatabases(f)
		}
		return m.saveForm(f)
	}
	if fd.choices != nil {
		d := 0
		switch key {
		case "right", "space", "l":
			d = 1
		case "left", "h":
			d = -1
		}
		if d != 0 {
			i := slices.Index(fd.choices, fd.in.String())
			fd.in.SetValue(fd.choices[(i+d+len(fd.choices))%len(fd.choices)])
			f.ok = ""
		}
		return nil
	}
	if fd.in.HandleKey(key, text) {
		f.err, f.ok = "", ""
	}
	return nil
}

// dialConn is the connection the form would save, checked and ready to
// connect. With no password typed, an edited connection uses its saved one,
// unless the host, port or user changed: then it has none.
func (f *connForm) dialConn() (config.Connection, error) {
	c, err := f.conn()
	if err != nil {
		return c, err
	}
	// Check fills in defaults (port, TLS, ~ in caFile) in the slice: use
	// that copy, so the test dials what saving would store.
	conns := []config.Connection{c}
	err = config.Check(conns)
	c = conns[0]
	if c.Password == "" && f.orig != "" {
		if f.newTarget(c) {
			c.NoSavedPassword = true
		} else {
			c.Name = f.orig // the saved password is stored under the old name
		}
	}
	return c, err
}

// newTarget reports whether c (checked) goes to another server or user than
// the edited connection: its saved password must not be sent there.
func (f *connForm) newTarget(c config.Connection) bool {
	return f.orig != "" && (c.Host != f.from.Host || c.Port != f.from.Port || c.User != f.from.User)
}

// dropsPassword reports whether the form, as typed, would not use the
// edited connection's saved password because its target changed.
func (f *connForm) dropsPassword() bool {
	c, err := f.dialConn()
	return err == nil && c.NoSavedPassword
}

// testConn connects with the form's current values without saving them.
func (m *Model) testConn(f *connForm) tea.Cmd {
	c, err := f.dialConn()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	f.err, f.ok, f.busy = "", "", "testing the connection…"
	connect := m.opts.Connect
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		src, err := connect(ctx, c)
		if err != nil {
			return formTestMsg{form: f, err: err}
		}
		defer src.Close()
		return formTestMsg{form: f, info: src.ServerInfo()}
	}
}

func (m *Model) formTested(msg formTestMsg) {
	f := msg.form
	f.busy = ""
	if msg.err != nil {
		f.err = msg.err.Error()
		return
	}
	f.ok = "connected: MySQL " + msg.info.Version
}

// listDatabases connects with the form's current values and offers the
// server's databases in a picker.
func (m *Model) listDatabases(f *connForm) tea.Cmd {
	if f.value(ffHost) == "" || f.value(ffUser) == "" {
		f.err = "host and user are needed to list databases"
		return nil
	}
	c, err := f.dialConn()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	c.Database = ""
	f.err, f.busy = "", "listing databases…"
	connect := m.opts.Connect
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		src, err := connect(ctx, c)
		if err != nil {
			return formDBsMsg{form: f, err: err}
		}
		defer src.Close()
		dbs, err := src.Databases(ctx)
		return formDBsMsg{form: f, dbs: dbs, err: err}
	}
}

func (m *Model) formDBs(msg formDBsMsg) {
	f := msg.form
	f.busy = ""
	if m.popup != f {
		return // the form was closed meanwhile
	}
	if msg.err != nil {
		f.err = msg.err.Error()
		return
	}
	cur := f.value(ffDatabase)
	items := []picker.Item{{Label: "(all databases)", Value: ""}}
	sel := 0
	for _, d := range msg.dbs {
		if d == cur {
			sel = len(items)
		}
		items = append(items, picker.Item{Label: termtext.Line(d), Value: d})
	}
	p := picker.New("Database — "+f.value(ffName), items)
	p.Hint = "⏎ choose · esc back"
	p.Move(sel)
	m.popup = &pickerPopup{kind: pkFormDB, p: p, form: f}
}

func (m *Model) saveForm(f *connForm) tea.Cmd {
	c, err := f.conn()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	pw := c.Password
	c.Password = ""
	conns := slices.Clone(m.opts.Conns)
	i := slices.IndexFunc(conns, func(x config.Connection) bool { return x.Name == f.orig })
	if f.orig != "" && i >= 0 {
		conns[i] = c
	} else {
		conns, i = append(conns, c), len(conns)
	}
	if err := config.Check(conns); err != nil {
		f.err = err.Error()
		return nil
	}
	// host, port or user changed without a new password: the saved one is
	// not carried over to the new target
	drop := pw == "" && f.newTarget(conns[i])
	// A renamed connection gets its password under the new name first; the
	// old entry is removed only once the file is saved. A failed save puts
	// the entry under the saved name back, so the old connection keeps its
	// password (and a new one never reaches the old target).
	st := m.opts.Store
	renamed := f.orig != "" && f.orig != c.Name
	// what is stored under the saved name now, to put back if saving fails
	restore := func() error { return nil }
	if pw != "" || renamed {
		if restore, err = st.KeepPassword(c.Name); err != nil {
			f.err = "cannot read the saved password: " + err.Error()
			return nil
		}
	}
	switch {
	case pw != "":
		if err := st.SetPassword(c.Name, pw); err != nil {
			f.err = "cannot save the password: " + err.Error()
			return nil
		}
	case drop && renamed:
		if err := st.DeletePassword(c.Name); err != nil { // a stale entry under the new name
			f.err = "cannot remove a saved password: " + err.Error()
			return nil
		}
	case renamed:
		if err := st.CopyPassword(f.orig, c.Name); err != nil {
			f.err = "cannot move the saved password: " + err.Error()
			return nil
		}
	}
	if err := st.Save(conns); err != nil {
		_ = restore()
		f.err = "cannot save: " + err.Error()
		return nil
	}
	msg, msgErr := "saved: "+c.Name, false
	if renamed || drop {
		if err := st.DeletePassword(f.orig); err != nil {
			msg, msgErr = "saved: "+c.Name+"; cannot remove the old password entry: "+err.Error(), true
		}
	}
	m.opts.Conns = conns
	m.popup = nil
	if f.orig != "" {
		m.dropConn(f.orig)
	}
	return tea.Batch(m.setMsg(msg, msgErr), m.connect(c.Name))
}

// dropConn disconnects and forgets everything loaded for a connection
// (its buffers are closed), so it can reconnect with new settings.
func (m *Model) dropConn(name string) {
	m.connGen[name]++ // a connect still running is for the old settings
	delete(m.connecting, name)
	src, ok := m.sources[name]
	if !ok {
		return
	}
	for i := len(m.buffers) - 1; i >= 0; i-- {
		if b := m.buffers[i]; b.Conn == name {
			b.cancelQueries()
			m.closeBuffer(i)
		}
	}
	_ = src.Close()
	delete(m.sources, name)
	delete(m.tables, name)
	for k := range m.infos {
		if strings.HasPrefix(k, name+"\x00") {
			delete(m.infos, k)
		}
	}
	if m.active == name {
		m.active = ""
		if b := m.curBuf(); b != nil {
			m.active = b.Conn
		} else {
			for _, c := range m.opts.Conns {
				if _, ok := m.sources[c.Name]; ok {
					m.active = c.Name
					break
				}
			}
		}
	}
}

// deleteConn disconnects a connection, removes it from the file and forgets
// its saved password.
func (m *Model) deleteConn(name string) tea.Cmd {
	conns := slices.DeleteFunc(slices.Clone(m.opts.Conns), func(c config.Connection) bool { return c.Name == name })
	if err := m.opts.Store.Save(conns); err != nil {
		return m.setMsg("cannot delete: "+err.Error(), true)
	}
	m.opts.Conns = conns
	m.dropConn(name)
	m.clampSide(m.sideNodes())
	if err := m.opts.Store.DeletePassword(name); err != nil {
		return m.setMsg("deleted: "+name+", but its saved password stays in the keyring: "+err.Error(), true)
	}
	return m.setMsg("deleted: "+name, false)
}

// disconnect closes a connection and its buffers; the others stay open.
func (m *Model) disconnect(name string) tea.Cmd {
	if _, ok := m.sources[name]; !ok {
		return m.setMsg(name+" is not connected", true)
	}
	m.dropConn(name)
	m.clampSide(m.sideNodes())
	return m.setMsg("disconnected: "+name, false)
}

// ---------------------------------------------------------------- render

const formLabelW = 10

func (m *Model) formSize(f *connForm) (w, h int) {
	return min(76, m.width-4), min(len(f.fields)+6, m.height-2)
}

func (m *Model) renderForm(f *connForm, w, h int) string {
	inner := w - 4
	valW := max(inner-formLabelW-1, 8)
	var lines []string
	for i, fd := range f.fields {
		focused := i == f.focus
		ls := style.Muted
		if focused {
			ls = style.AccentS
		}
		label := ls.Render(padTo(fd.label, formLabelW)) + " "
		var val string
		switch {
		case fd.choices != nil:
			val = style.Base.Render(fd.in.String())
			if focused {
				val = style.AccentS.Render("‹ ") + style.Bold.Render(fd.in.String()) + style.AccentS.Render(" ›")
			}
		case fd.secret:
			in := fd.in
			in.Value = []rune(strings.Repeat("•", len(fd.in.Value)))
			val = in.View(valW, focused, style.Base)
		default:
			val = fd.in.View(valW, focused, style.Base)
		}
		lines = append(lines, label+val)
	}
	lines = append(lines, "")
	switch {
	case f.busy != "":
		lines = append(lines, style.Dim.Render(f.busy))
	case f.err != "":
		lines = append(lines, style.ErrorText.Render(ansi.Truncate(f.err, inner, "…")))
	case f.ok != "":
		lines = append(lines, style.OK.Render(ansi.Truncate("✓ "+f.ok, inner, "…")))
	case f.dropsPassword():
		lines = append(lines, style.WarnText.Render(ansi.Truncate("⚠ host, port or user changed: the saved password is not used; type it again (empty: no password)", inner, "…")))
	default:
		lines = append(lines, style.Dim.Render(ansi.Truncate(f.fields[f.focus].hint, inner, "…")))
	}
	lines = append(lines, style.Dim.Render(ansi.Truncate("tab/↑↓ move · ctrl-t test · ⏎/ctrl-s save · esc cancel", inner, "")))
	title := "New connection"
	if f.orig != "" {
		title = "Edit connection — " + f.orig
	}
	return picker.Titled(style.Popup.Width(w).Height(h).Render(strings.Join(lines, "\n")), title)
}

// formClick focuses the clicked field (y relative to the popup's top).
func (f *connForm) click(y int) {
	if i := y - 1; i >= 0 && i < len(f.fields) {
		f.focus = i
	}
}
