// Package app is the root Bubble Tea model: layout, buffers, sidebar, popups,
// key sequences and mouse handling.
package app

import (
	"context"
	"fmt"
	"github.com/theduman/sqldiode/internal/tuikit/spin"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/colorprofile"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
	"github.com/theduman/sqldiode/internal/tuikit/grid"
	"github.com/theduman/sqldiode/internal/tuikit/keys"
	"github.com/theduman/sqldiode/internal/tuikit/style"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
	"github.com/theduman/sqldiode/internal/tuikit/textinput"
)

type Options struct {
	Conns       []config.Connection
	Connect     Connector
	Clipboard   func(string) error
	InitialConn string
	Notice      string // shown once at start (e.g. "no connections yet")
	Now         func() time.Time
	Store       ConnStore // where the connection form saves (default: the config file + OS keyring)

	Keymap      *keys.Map                 // the default keys with the user's changes
	KeyWarnings []string                  // mistakes in the keys file
	SaveKeys    func([]keys.Change) error // where changed keys are saved (nil: only kept until the app closes)
}

type mode int

const (
	modeNormal mode = iota
	modeCommand
	modeSearch
	modeWhere // typing in the WHERE field
	modeOrder // typing in the ORDER BY field
)

type Model struct {
	opts          Options
	width, height int

	sources    map[string]Source
	connecting map[string]bool
	// connGen goes up when a connection is dropped (edited, deleted or
	// disconnected): a connect still running is for the old settings
	connGen  map[string]int
	spinning bool   // a spinner tick is scheduled
	active   string // active connection name
	tables   map[string][]schema.Table
	infos    map[string]*schema.TableInfo // conn\x00schema\x00table

	// sidebar
	sideVisible bool
	sideW       int
	focusSide   bool
	sideCursor  int
	sideTop     int
	expanded    map[string]bool
	dragging    bool

	tabLeft int // columns of the tab strip scrolled off the left
	tabSpot tabSpot

	// buffers
	buffers []*Buffer
	cur     int
	nextID  int
	mru     []int // buffer IDs, most recent first

	keymap   *keys.Map
	keyState keys.State
	keySeq   int
	whichKey bool

	mode   mode
	input  textinput.Model
	search string

	// WHERE / ORDER BY editing
	editBuf    int
	draftWhere string
	draftOrder string
	comp       completion

	popup any

	msg     string
	msgErr  bool
	msgSeq  int
	quitSeq int // the message that asks for a second ctrl+c

	lastClick struct {
		at   time.Time
		x, y int
	}
}

func New(opts Options) *Model {
	if opts.Connect == nil {
		opts.Connect = MySQLConnector
	}
	if opts.Clipboard == nil {
		opts.Clipboard = clipboard.WriteAll
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Keymap == nil {
		opts.Keymap = DefaultKeymap()
	}
	if opts.Store == nil {
		opts.Store = FileStore(config.DefaultPath())
	}
	return &Model{
		opts:        opts,
		sources:     map[string]Source{},
		connecting:  map[string]bool{},
		connGen:     map[string]int{},
		tables:      map[string][]schema.Table{},
		infos:       map[string]*schema.TableInfo{},
		sideVisible: true,
		sideW:       30,
		expanded:    map[string]bool{},
		keymap:      opts.Keymap,
		width:       100,
		height:      30,
	}
}

// ---------------------------------------------------------------- messages

type connectedMsg struct {
	name string
	gen  int // connGen when the connect started
	src  Source
	err  error
}

type tablesMsg struct {
	conn   string
	src    Source // the connection they were read from
	tables []schema.Table
	err    error
}

type infoMsg struct {
	conn, schema, table string
	src                 Source
	info                *schema.TableInfo
	err                 error
}

type loadedMsg struct {
	bufID int
	seq   int
	info  *schema.TableInfo
	res   *readonly.Result
	err   error
}

type countMsg struct {
	bufID int
	seq   int
	n     int64
	err   error
}

type textMsg struct {
	bufID int
	text  string
	err   error
}

type whichKeyMsg struct{ seq int }
type clearMsgMsg struct{ seq int }

// ---------------------------------------------------------------- init

func (m *Model) Init() tea.Cmd {
	// The answer (tea.BackgroundColorMsg) picks the dark or light palette;
	// terminals that do not answer keep the dark one.
	cmds := []tea.Cmd{tea.RequestBackgroundColor}
	if m.opts.Notice != "" {
		cmds = append(cmds, m.setMsg(m.opts.Notice, false))
	}
	// Connect only to a connection named on the command line; otherwise the
	// user picks one, even when there is only one, or adds the first one.
	switch {
	case m.opts.InitialConn != "":
		cmds = append(cmds, m.connect(m.opts.InitialConn))
	case len(m.opts.Conns) == 0:
		m.openConnForm("") // nothing to pick yet: wait in the new-connection form
	default:
		m.openConnPicker()
	}
	return tea.Batch(cmds...)
}

func (m *Model) connByName(name string) (config.Connection, bool) {
	for _, c := range m.opts.Conns {
		if c.Name == name {
			return c, true
		}
	}
	return config.Connection{}, false
}

func (m *Model) connect(name string) tea.Cmd {
	if _, ok := m.sources[name]; ok {
		m.active = name
		m.expanded[connKey(name)] = true
		m.revealConn(name)
		return nil
	}
	c, ok := m.connByName(name)
	if !ok {
		return m.setMsg("unknown connection: "+name, true)
	}
	if m.connecting[name] {
		return nil
	}
	m.connecting[name] = true
	connect, gen := m.opts.Connect, m.connGen[name]
	return tea.Batch(m.setMsg("connecting: "+name+" ("+c.Addr()+")…", false), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		src, err := connect(ctx, c)
		return connectedMsg{name: name, gen: gen, src: src, err: err}
	})
}

// metaTimeout bounds a metadata load (lists, table details): a server that
// stops answering shows an error instead of loading forever.
var metaTimeout = 30 * time.Second // a test shortens it

func (m *Model) loadTables(conn string) tea.Cmd {
	src := m.sources[conn]
	if src == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), metaTimeout)
		defer cancel()
		t, err := src.Tables(ctx)
		return tablesMsg{conn: conn, src: src, tables: t, err: err}
	}
}

func infoKey(conn, sc, t string) string { return conn + "\x00" + sc + "\x00" + t }

func (m *Model) loadInfo(conn, sc, t string) tea.Cmd {
	src := m.sources[conn]
	if src == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), metaTimeout)
		defer cancel()
		ti, err := src.TableInfo(ctx, sc, t)
		return infoMsg{conn: conn, schema: sc, table: t, src: src, info: ti, err: err}
	}
}

// ---------------------------------------------------------------- status message

func (m *Model) setMsg(s string, isErr bool) tea.Cmd {
	m.msg, m.msgErr = termtext.Line(s), isErr // errors may quote database text
	m.msgSeq++
	seq := m.msgSeq
	d := 4 * time.Second
	if isErr {
		d = 8 * time.Second
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return clearMsgMsg{seq: seq} })
}

// ---------------------------------------------------------------- buffers

func (m *Model) curBuf() *Buffer {
	if m.cur < 0 || m.cur >= len(m.buffers) {
		return nil
	}
	return m.buffers[m.cur]
}

func (m *Model) bufByID(id int) (*Buffer, int) {
	for i, b := range m.buffers {
		if b.ID == id {
			return b, i
		}
	}
	return nil, -1
}

func (m *Model) touch(id int) {
	out := []int{id}
	for _, x := range m.mru {
		if x != id {
			out = append(out, x)
		}
	}
	m.mru = out
}

func (m *Model) switchTo(i int) {
	if i < 0 || i >= len(m.buffers) {
		return
	}
	m.cur = i
	b := m.buffers[i]
	m.touch(b.ID)
	m.active = b.Conn
	m.focusSide = false
}

// existingBuffer returns the most recently used data buffer for the table.
func (m *Model) existingBuffer(conn, sc, t string) int {
	for _, id := range m.mru {
		b, i := m.bufByID(id)
		if b != nil && b.Kind == kindData && b.Conn == conn && b.Schema == sc && b.Table == t {
			return i
		}
	}
	return -1
}

// openTable: selecting a table that is already
// open switches to its buffer (most recent one) unless forceNew is set or
// a filter is given (FK follow).
func (m *Model) openTable(conn, sc, t string, forceNew bool, where string) tea.Cmd {
	if !forceNew && where == "" {
		if i := m.existingBuffer(conn, sc, t); i >= 0 {
			m.switchTo(i)
			return nil
		}
	}
	dup := 1
	for _, b := range m.buffers {
		if b.Kind == kindData && b.Conn == conn && b.Schema == sc && b.Table == t && b.Dup >= dup {
			dup = b.Dup + 1
		}
	}
	m.nextID++
	b := &Buffer{ID: m.nextID, Conn: conn, Schema: sc, Table: t, Kind: kindData, Dup: dup,
		Limit: query.DefaultLimit, Total: -1, Where: where}
	m.buffers = append(m.buffers, b)
	m.switchTo(len(m.buffers) - 1)
	return m.loadBuffer(b, placeFirst)
}

func (m *Model) loadBuffer(b *Buffer, place cursorPlacement) tea.Cmd {
	src := m.sources[b.Conn]
	if src == nil {
		b.Err = fmt.Errorf("not connected: %s", b.Conn)
		return nil
	}
	b.Seq++
	b.Loading = true
	b.Err = nil
	b.place = place
	seq, id := b.Seq, b.ID
	q := b.selectQuery()
	sc, t := b.Schema, b.Table
	ctx := b.newLoadCtx()
	return func() tea.Msg {
		ti, err := src.TableInfo(ctx, sc, t)
		if err != nil {
			return loadedMsg{bufID: id, seq: seq, err: err}
		}
		q.KeyOrder = ti.PrimaryKey()
		res, err := src.Select(ctx, q)
		return loadedMsg{bufID: id, seq: seq, info: ti, res: res, err: err}
	}
}

func (m *Model) estimate(conn, sc, t string) int64 {
	for _, tb := range m.tables[conn] {
		if tb.Schema == sc && tb.Name == t {
			return tb.RowsEstimate
		}
	}
	return -1
}

var numericTypes = map[string]bool{
	"tinyint": true, "smallint": true, "mediumint": true, "int": true, "integer": true, "bigint": true,
	"decimal": true, "numeric": true, "float": true, "double": true, "real": true, "year": true,
}

func (m *Model) applyLoaded(b *Buffer, msg loadedMsg) {
	b.Loading = false
	if msg.err != nil {
		// The page or filter changed before the query ran: the previous rows
		// must not stay on screen, or be copied, under the new state.
		b.Err = msg.err
		b.Rows, b.Raw, b.CurRow = nil, nil, 0
		return
	}
	b.Info = msg.info
	b.Elapsed = msg.res.Elapsed
	sortItems, _ := query.ParseOrder(b.OrderBy)
	b.Names = make([]string, len(msg.res.Columns))
	b.Cols = make([]grid.Column, len(msg.res.Columns))
	for i, c := range msg.res.Columns {
		b.Names[i] = c.Name
		col := grid.Column{Title: termtext.Line(c.Name)}
		if ci, ok := b.Info.Column(c.Name); ok {
			col.Right = numericTypes[ci.DataType]
		}
		if _, ok := b.Info.FK(c.Name); ok {
			col.FK = true
		}
		for _, o := range sortItems {
			if o.Column == c.Name {
				col.Marker = "▲"
				if o.Desc {
					col.Marker = "▼"
				}
			}
		}
		b.Cols[i] = col
	}
	b.Raw = msg.res.Rows
	b.Rows = make([][]grid.Cell, len(msg.res.Rows))
	for r, row := range msg.res.Rows {
		cells := make([]grid.Cell, len(row))
		for c, v := range row {
			cells[c] = grid.Cell{Text: termtext.Line(truncateRunes(v.S, 500)), Null: v.Null}
		}
		b.Rows[r] = cells
	}
	grid.ComputeWidths(b.Cols, b.Rows)

	limit := b.Limit
	if limit <= 0 {
		limit = query.DefaultLimit
	}
	b.LastPage = len(b.Rows) < limit
	switch {
	case b.LastPage:
		b.Total, b.Exact = int64(b.Offset+len(b.Rows)), true
	case b.Exact:
		// keep exact count from gC
	case b.Where == "":
		b.Total = m.estimate(b.Conn, b.Schema, b.Table)
	default:
		b.Total = -1
	}
	switch b.place {
	case placeFirst:
		b.CurRow, b.Top = 0, 0
	case placeLast:
		b.CurRow = max(len(b.Rows)-1, 0)
	}
	b.CurRow = max(0, min(b.CurRow, len(b.Rows)-1))
	b.CurCol = max(0, min(b.CurCol, len(b.Cols)-1))
}

func truncateRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// closeBuffer removes buffer i and focuses the most recently used remaining one.
func (m *Model) closeBuffer(i int) {
	if i < 0 || i >= len(m.buffers) {
		return
	}
	id := m.buffers[i].ID
	m.buffers = append(m.buffers[:i], m.buffers[i+1:]...)
	var mru []int
	for _, x := range m.mru {
		if x != id {
			mru = append(mru, x)
		}
	}
	m.mru = mru
	if len(m.buffers) == 0 {
		m.cur = 0
		return
	}
	if len(m.mru) > 0 {
		if _, j := m.bufByID(m.mru[0]); j >= 0 {
			m.cur = j
			return
		}
	}
	m.cur = min(i, len(m.buffers)-1)
}

// ---------------------------------------------------------------- update

type spinMsg struct{}

// spinTick schedules the next spinner frame. Tests replace it: their clock
// stands still.
var spinTick = func() tea.Cmd {
	return tea.Tick(spin.Interval, func(time.Time) tea.Msg { return spinMsg{} })
}

// Update handles a message, then keeps the spinner turning while something
// runs: one tick at a time, none when idle.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(spinMsg); ok {
		m.spinning = false
	}
	model, cmd := m.update(msg)
	busy := len(m.connecting) > 0
	now := m.opts.Now()
	for _, b := range m.buffers {
		switch {
		case !b.busy():
			b.busySince = time.Time{}
		case b.busySince.IsZero():
			b.busySince = now
		}
		busy = busy || b.busy()
	}
	if !busy {
		busy = m.sideLoading()
	}
	if busy && !m.spinning {
		m.spinning = true
		cmd = tea.Batch(cmd, spinTick())
	}
	return model, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.sideW = max(16, min(m.sideW, m.width/2))
		return m, nil

	case tea.BackgroundColorMsg:
		style.SetDark(msg.IsDark())
		return m, nil

	case tea.ColorProfileMsg:
		// NO_COLOR, TERM=dumb or no terminal: backgrounds are dropped, so
		// highlights switch to reverse video and underline.
		style.SetNoColor(msg.Profile == colorprofile.ASCII || msg.Profile == colorprofile.NoTTY)
		return m, nil

	case connectedMsg:
		if msg.gen != m.connGen[msg.name] {
			// the settings changed (or it was removed) while connecting
			if msg.src != nil {
				_ = msg.src.Close()
			}
			return m, nil
		}
		delete(m.connecting, msg.name)
		if msg.err != nil {
			return m, m.setMsg(msg.name+": "+msg.err.Error(), true)
		}
		m.sources[msg.name] = msg.src
		m.active = msg.name
		m.expanded[connKey(msg.name)] = true
		m.revealConn(msg.name)
		info := msg.src.ServerInfo()
		return m, tea.Batch(m.loadTables(msg.name),
			m.setMsg(fmt.Sprintf("connected: %s (MySQL %s)", msg.name, info.Version), false))

	case tablesMsg:
		if m.sources[msg.conn] != msg.src {
			return m, nil // disconnected or reconnected meanwhile
		}
		if msg.err != nil {
			return m, m.setMsg("cannot list tables: "+msg.err.Error(), true)
		}
		tables := msg.tables
		// a connection with a database only shows that schema's tables
		if c, ok := m.connByName(msg.conn); ok && c.Database != "" {
			tables = slices.DeleteFunc(tables, func(t schema.Table) bool { return t.Schema != c.Database })
			m.expanded[schemaKey(msg.conn, c.Database)] = true
		} else if sch := schemasOf(tables); len(sch) == 1 {
			m.expanded[schemaKey(msg.conn, sch[0])] = true
		}
		m.tables[msg.conn] = tables
		return m, nil

	case formDBsMsg:
		m.formDBs(msg)
		return m, nil

	case formTestMsg:
		m.formTested(msg)
		return m, nil

	case infoMsg:
		if m.sources[msg.conn] != msg.src {
			return m, nil // disconnected or reconnected meanwhile
		}
		if msg.err != nil {
			return m, m.setMsg(msg.err.Error(), true)
		}
		m.infos[infoKey(msg.conn, msg.schema, msg.table)] = msg.info
		return m, nil

	case loadedMsg:
		b, _ := m.bufByID(msg.bufID)
		if b == nil || b.Seq != msg.seq {
			return m, nil
		}
		b.loadCancel = nil
		m.applyLoaded(b, msg)
		if msg.info != nil {
			m.infos[infoKey(b.Conn, b.Schema, b.Table)] = msg.info
		}
		if b.Err != nil {
			return m, m.setMsg(b.Err.Error(), true)
		}
		return m, nil

	case countMsg:
		b, _ := m.bufByID(msg.bufID)
		if b == nil || b.Seq != msg.seq {
			return m, nil
		}
		b.countCancel = nil
		if msg.err != nil {
			b.gotoLast = false
			return m, m.setMsg("count: "+msg.err.Error(), true)
		}
		b.Total, b.Exact = msg.n, true
		if b.gotoLast {
			b.gotoLast = false
			return m, tea.Batch(m.setMsg(fmt.Sprintf("%s: %d rows", b.Table, msg.n), false), m.lastPage(b))
		}
		return m, m.setMsg(fmt.Sprintf("%s: %d rows", b.Table, msg.n), false)

	case textMsg:
		b, _ := m.bufByID(msg.bufID)
		if b == nil {
			return m, nil
		}
		b.Loading = false
		if msg.err != nil {
			b.Err = msg.err
			return m, m.setMsg(msg.err.Error(), true)
		}
		b.Lines, b.TextHit = strings.Split(termtext.Block(msg.text), "\n"), 0
		return m, nil

	case whichKeyMsg:
		if msg.seq == m.keySeq && len(m.keyState.Pending) > 0 {
			m.whichKey = true
		}
		return m, nil

	case clearMsgMsg:
		if msg.seq == m.msgSeq {
			m.msg = ""
		}
		return m, nil

	case tea.KeyPressMsg:
		return m, m.handleKey(msg)

	case tea.PasteMsg:
		return m, m.paste(msg.Content)

	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	}
	return m, nil
}

func schemasOf(ts []schema.Table) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range ts {
		if !seen[t.Schema] {
			seen[t.Schema] = true
			out = append(out, t.Schema)
		}
	}
	sort.Strings(out)
	return out
}
