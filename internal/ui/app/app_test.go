package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/theduman/sqldiode/internal/tuikit/spin"
	"image/color"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
	"github.com/theduman/sqldiode/internal/tuikit/style"
)

// ---------------------------------------------------------------- fake source

type fakeSource struct {
	selects    []query.Select
	twoSchemas bool          // Tables also returns crm.leads
	block      bool          // Select/Count wait until their context is cancelled
	stopped    chan struct{} // receives one value per cancelled blocking call
	selectErr  error         // returned by Select when set
}

func (f *fakeSource) wait(ctx context.Context) error {
	<-ctx.Done()
	f.stopped <- struct{}{}
	return ctx.Err()
}

func (f *fakeSource) Conn() config.Connection {
	return config.Connection{Name: "fake", Host: "127.0.0.1", Port: 3306, User: "root"}
}
func (f *fakeSource) ServerInfo() readonly.Info {
	return readonly.Info{Version: "8.4.0", Major: 8, TLSCipher: "TLS_AES"}
}
func (f *fakeSource) Close() error { return nil }

func (f *fakeSource) Databases(context.Context) ([]string, error) {
	return []string{"crm", "shop"}, nil
}

func (f *fakeSource) Tables(context.Context) ([]schema.Table, error) {
	t := []schema.Table{
		{Schema: "shop", Name: "orders", RowsEstimate: 250},
		{Schema: "shop", Name: "users", RowsEstimate: 3},
	}
	if f.twoSchemas {
		t = append(t, schema.Table{Schema: "crm", Name: "leads", RowsEstimate: 7})
	}
	return t, nil
}

var fakeInfos = map[string]*schema.TableInfo{
	"orders": {
		Columns: []schema.Column{
			{Name: "id", DataType: "int", ColumnType: "int", Key: "PRI"},
			{Name: "user_id", DataType: "int", ColumnType: "int"},
			{Name: "status", DataType: "enum", ColumnType: "enum('new','paid')", EnumValues: []string{"new", "paid"}},
		},
		FKs:     []schema.ForeignKey{{Column: "user_id", RefSchema: "shop", RefTable: "users", RefColumn: "id"}},
		Indexes: []schema.Index{{Name: "PRIMARY", Unique: true, Columns: []string{"id"}}},
	},
	"users": {
		Columns: []schema.Column{{Name: "id", DataType: "int", ColumnType: "int", Key: "PRI"}, {Name: "name", DataType: "varchar", ColumnType: "varchar(20)"}},
	},
}

func (f *fakeSource) TableInfo(_ context.Context, _, t string) (*schema.TableInfo, error) {
	ti, ok := fakeInfos[t]
	if !ok {
		return nil, fmt.Errorf("no table %s", t)
	}
	return ti, nil
}

// orders has 250 rows; users has 3.
func (f *fakeSource) Select(ctx context.Context, q query.Select) (*readonly.Result, error) {
	if f.block {
		return nil, f.wait(ctx)
	}
	if f.selectErr != nil {
		return nil, f.selectErr
	}
	f.selects = append(f.selects, q)
	total := 250
	if q.Table == "users" {
		total = 3
	}
	ti := fakeInfos[q.Table]
	res := &readonly.Result{Elapsed: time.Millisecond}
	for _, c := range ti.Columns {
		res.Columns = append(res.Columns, readonly.Column{Name: c.Name})
	}
	limit := q.Limit
	if limit == 0 {
		limit = query.DefaultLimit
	}
	for i := q.Offset; i < total && i < q.Offset+limit; i++ {
		row := make([]readonly.Value, len(ti.Columns))
		for c := range row {
			row[c] = readonly.Value{S: fmt.Sprintf("%s-%d", ti.Columns[c].Name, i+1)}
		}
		row[0] = readonly.Value{S: fmt.Sprint(i + 1)}
		if q.Table == "orders" {
			row[1] = readonly.Value{S: fmt.Sprint(i%3 + 1)}
			if i == 1 {
				row[2] = readonly.Value{Null: true}
			}
		}
		res.Rows = append(res.Rows, row)
	}
	return res, nil
}

func (f *fakeSource) Count(ctx context.Context, _ query.Select) (int64, error) {
	if f.block {
		return 0, f.wait(ctx)
	}
	return 250, nil
}
func (f *fakeSource) DDL(context.Context, string, string) (string, error) {
	return "CREATE TABLE `x` (\n  `id` int\n)", nil
}
func (f *fakeSource) Indexes(context.Context, string, string) ([]schema.IndexDetail, error) {
	var out []schema.IndexDetail
	for i := range 10 {
		out = append(out, schema.IndexDetail{Name: fmt.Sprint("ix", i), Type: "BTREE", Unique: i == 0, Visible: i != 9,
			Columns: []string{"a", "b DESC"}, Cardinality: 12400})
	}
	return out, nil
}

// ---------------------------------------------------------------- harness

type harness struct {
	t       *testing.T
	m       *Model
	src     *fakeSource
	now     time.Time
	clip    string
	store   *fakeStore
	dialed  []config.Connection // every Connect call
	dialErr error               // returned by Connect when set
}

type fakeStore struct {
	saved     []config.Connection
	passwords map[string]string
	saveErr   error // returned by Save when set
}

func (s *fakeStore) Save(c []config.Connection) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	if err := config.Check(c); err != nil {
		return err
	}
	s.saved = append([]config.Connection(nil), c...)
	return nil
}
func (s *fakeStore) SetPassword(n, pw string) error { s.passwords[n] = pw; return nil }
func (s *fakeStore) DeletePassword(n string) error  { delete(s.passwords, n); return nil }
func (s *fakeStore) KeepPassword(n string) (func() error, error) {
	pw, ok := s.passwords[n]
	return func() error {
		if ok {
			s.passwords[n] = pw
		} else {
			delete(s.passwords, n)
		}
		return nil
	}, nil
}
func (s *fakeStore) CopyPassword(o, n string) error {
	if pw, ok := s.passwords[o]; ok {
		s.passwords[n] = pw
	} else {
		delete(s.passwords, n)
	}
	return nil
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, src: &fakeSource{}, now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		store: &fakeStore{passwords: map[string]string{}}}
	h.m = New(Options{
		Conns:       []config.Connection{{Name: "fake", Host: "127.0.0.1", Port: 3306, User: "root", TLS: config.TLSPreferred}},
		InitialConn: "fake",
		Connect: func(_ context.Context, c config.Connection) (Source, error) {
			h.dialed = append(h.dialed, c)
			if h.dialErr != nil {
				return nil, h.dialErr
			}
			return h.src, nil
		},
		Store:     h.store,
		Clipboard: func(s string) error { h.clip = s; return nil },
		Now:       func() time.Time { return h.now },
	})
	spinTick = func() tea.Cmd { return nil } // the test clock stands still
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.run(h.m.Init())
	return h
}

// run executes a command synchronously, feeding results back into Update.
// Timer commands (tea.Tick) are skipped: they never return within the deadline.
func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		h.send(msg)
	case <-time.After(150 * time.Millisecond):
	}
}

func (h *harness) send(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil:
		return
	case tea.BatchMsg:
		for _, c := range msg {
			h.run(c)
		}
		return
	}
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *harness) keys(ks ...string) {
	for _, k := range ks {
		var msg tea.KeyPressMsg
		switch k {
		case "space":
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		case "ctrl+d":
			msg = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
		case "ctrl+u", "ctrl+c", "ctrl+e", "ctrl+a", "ctrl+s", "ctrl+f", "ctrl+b", "ctrl+x":
			msg = tea.KeyPressMsg{Code: rune(k[5]), Mod: tea.ModCtrl}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		default:
			r := []rune(k)
			msg = tea.KeyPressMsg{Code: r[0], Text: k}
		}
		h.send(msg)
	}
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.keys(string(r))
	}
}

func (h *harness) click(x, y int) {
	h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func (h *harness) screen() string { return ansi.Strip(h.m.render()) }

func (h *harness) tabs() []string {
	var out []string
	for _, b := range h.m.buffers {
		out = append(out, b.Title())
	}
	return out
}

// ---------------------------------------------------------------- tests

func TestConnectsAndListsTables(t *testing.T) {
	h := newHarness(t)
	s := h.screen()
	if !strings.Contains(s, "▾ shop") || !strings.Contains(s, "orders") {
		t.Fatalf("sidebar should list tables:\n%s", s)
	}
	for i, l := range strings.Split(h.m.render(), "\n") {
		if w := ansi.StringWidth(l); w > 120 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
}

func TestLeaderLeaderOpensAndReusesBuffer(t *testing.T) {
	h := newHarness(t)
	h.keys("space", "space")
	if _, ok := h.m.popup.(*pickerPopup); !ok {
		t.Fatalf("picker not open")
	}
	h.typeText("ord")
	h.keys("enter")
	h.keys("space", "space")
	h.typeText("users")
	h.keys("enter")
	if got := h.tabs(); strings.Join(got, ",") != "orders,users" {
		t.Fatalf("tabs: %v", got)
	}
	// the finder always opens a new buffer, even for an open table
	h.keys("space", "space")
	h.typeText("orders")
	if !strings.Contains(h.screen(), "[1]") {
		t.Errorf("open table should be tagged with its buffer number")
	}
	h.keys("enter")
	if got := h.tabs(); strings.Join(got, ",") != "orders,users,orders (2)" || h.m.cur != 2 {
		t.Fatalf("finder should open a second copy: tabs=%v cur=%d", got, h.m.cur)
	}
	// the sidebar still switches to the most recently used copy
	h.keys("g", "T", "g", "T") // → orders
	h.keys("space", "space")
	h.typeText("users")
	h.keys("enter") // → users (2)
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	h.keys("h", "g", "g", "j", "j", "enter") // fake → shop → orders
	if len(h.m.buffers) != 4 || h.m.cur != 0 {
		t.Errorf("sidebar should switch to the most recently used orders (index 0): %d buffers, cur %d", len(h.m.buffers), h.m.cur)
	}
}

func TestPagingAcrossPageEdge(t *testing.T) {
	h := newHarness(t)
	h.m.openTable("fake", "shop", "orders", false, "")
	h.run(h.m.loadBuffer(h.m.curBuf(), placeFirst))
	b := h.m.curBuf()
	if len(b.Rows) != 100 || b.rangeText() != "1–100 of ~250" {
		t.Fatalf("first page: %d rows, %q", len(b.Rows), b.rangeText())
	}
	h.keys("G", "j")
	if b.Offset != 100 || b.CurRow != 0 {
		t.Fatalf("j at the bottom should load the next page: offset=%d row=%d", b.Offset, b.CurRow)
	}
	h.keys("k")
	if b.Offset != 0 || b.CurRow != 99 {
		t.Fatalf("k at the top should load the previous page: offset=%d row=%d", b.Offset, b.CurRow)
	}
	h.keys("ctrl+f", "ctrl+f")
	if b.Offset != 200 || len(b.Rows) != 50 || !b.LastPage || b.rangeText() != "201–250 of 250" {
		t.Fatalf("last page: offset=%d rows=%d last=%v %q", b.Offset, len(b.Rows), b.LastPage, b.rangeText())
	}
	h.keys("ctrl+f")
	if b.Offset != 200 {
		t.Errorf("must not page past the end")
	}
}

func TestPagesOrderByPrimaryKey(t *testing.T) {
	h := newHarness(t)
	h.m.openTable("fake", "shop", "orders", false, "")
	h.run(h.m.loadBuffer(h.m.curBuf(), placeFirst))
	h.keys("ctrl+f")
	last := h.src.selects[len(h.src.selects)-1]
	if sql, _ := last.SQL(); last.OrderBy != "" || !strings.Contains(sql, " ORDER BY `id` LIMIT 100 OFFSET 100") {
		t.Fatalf("pages without ORDER BY should follow the primary key: %s", sql)
	}
	if c := h.m.curBuf().Cols[0]; c.Marker != "" {
		t.Errorf("the key order is not a sort the user chose: header marker %q", c.Marker)
	}
	h.m.openTable("fake", "shop", "users", false, "") // no primary key in the fake
	h.run(h.m.loadBuffer(h.m.curBuf(), placeFirst))
	last = h.src.selects[len(h.src.selects)-1]
	if sql, _ := last.SQL(); strings.Contains(sql, "ORDER BY") {
		t.Errorf("a table without a primary key keeps no order: %s", sql)
	}
}

func TestBarPageButtons(t *testing.T) {
	h := newHarness(t)
	h.m.openTable("fake", "shop", "orders", false, "")
	h.run(h.m.loadBuffer(h.m.curBuf(), placeFirst))
	b := h.m.curBuf()
	mr := h.m.mainRect()
	px := h.m.layoutBar(b, mr.w).pagerX
	if px != mr.w-4 {
		t.Fatalf("◀ should be 4 columns from the right end: x=%d width=%d", px, mr.w)
	}
	line := strings.Split(h.screen(), "\n")[mr.y]
	if !strings.HasSuffix(line, "1–100 of ~250   ◀ ▶ ") || ansi.StringWidth(line) != mr.x+mr.w {
		t.Fatalf("the bar should end with the range and ◀ ▶: %q", line)
	}
	h.click(mr.x+px, mr.y)
	if b.Offset != 0 || h.m.mode != modeNormal {
		t.Fatalf("◀ on the first page must stay: offset=%d mode=%v", b.Offset, h.m.mode)
	}
	h.click(mr.x+px+2, mr.y)
	if b.Offset != 100 || b.rangeText() != "101–200 of ~250" {
		t.Fatalf("▶ should load the next page: offset=%d %q", b.Offset, b.rangeText())
	}
	if x := h.m.layoutBar(b, mr.w).pagerX; x != px {
		t.Fatalf("the buttons moved from column %d to %d when the range grew", px, x)
	}
	h.click(mr.x+px+2, mr.y)
	h.click(mr.x+px+2, mr.y)
	if b.Offset != 200 || !b.LastPage {
		t.Fatalf("▶ must not page past the end: offset=%d last=%v", b.Offset, b.LastPage)
	}
	h.click(mr.x+px, mr.y)
	if b.Offset != 100 {
		t.Fatalf("◀ should load the previous page: offset=%d", b.Offset)
	}
	h.click(mr.x+px-3, mr.y) // on the range
	if h.m.mode != modeNormal {
		t.Fatalf("a click on the range must not start editing ORDER BY")
	}
}

func TestSortAndQuickFilter(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	b := h.m.curBuf()
	h.keys("l", "l", "s")
	if b.OrderBy != "status" {
		t.Fatalf("sort asc: %q", b.OrderBy)
	}
	h.keys("s")
	if b.OrderBy != "status DESC" {
		t.Fatalf("sort desc: %q", b.OrderBy)
	}
	h.keys("s")
	if b.OrderBy != "" {
		t.Fatalf("sort off: %q", b.OrderBy)
	}
	// row 2 has NULL status → quick filter becomes IS NULL
	h.keys("j", "=")
	if b.Where != "status IS NULL" {
		t.Fatalf("quick filter: %q", b.Where)
	}
	// a second quick filter is ANDed; numeric columns stay unquoted
	h.keys("0", "=")
	if b.Where != "status IS NULL AND id = 1" {
		t.Fatalf("second quick filter: %q", b.Where)
	}
	last := h.src.selects[len(h.src.selects)-1]
	if last.Where != b.Where {
		t.Errorf("reload should carry the filter: %+v", last)
	}
	h.keys("space", "F")
	if b.Where != "" {
		t.Errorf("WHERE should be cleared")
	}
}

// A typed condition keeps its meaning: the quick filter's AND must not bind
// to only the last part of an OR, however the OR is written.
func TestQuickFilterKeepsTypedCondition(t *testing.T) {
	for _, typed := range []string{"status = 'paid' OR\nid > 10", "status = 'paid' || id > 10", "id = 1"} {
		h := newHarness(t)
		h.run(h.m.openTable("fake", "shop", "orders", false, ""))
		b := h.m.curBuf()
		h.run(h.m.applyWhere(b, typed))
		h.keys("0", "=")
		want := "(" + typed + ") AND id = 1"
		if b.Where != want {
			t.Fatalf("typed %q: got %q, want %q", typed, b.Where, want)
		}
		// further quick filters extend the AND chain without new parentheses
		h.keys("l", "=")
		if want += " AND user_id = 1"; b.Where != want {
			t.Fatalf("typed %q, second quick filter: got %q, want %q", typed, b.Where, want)
		}
	}
}

func TestWhereOrderFieldsWithCompletion(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	b := h.m.curBuf()
	if s := h.screen(); !strings.Contains(s, "▽ WHERE") || !strings.Contains(s, "≡ ORDER BY") {
		t.Fatalf("empty fields should show their placeholders:\n%s", s)
	}
	h.keys("space", "f")
	if h.m.mode != modeWhere {
		t.Fatalf("␣f should start editing WHERE")
	}
	// column completion
	h.typeText("st")
	if !h.m.comp.open || h.m.comp.items[0].label != "status" {
		t.Fatalf("column completion: %+v", h.m.comp)
	}
	h.keys("tab")
	if h.m.input.String() != "status" {
		t.Fatalf("accepted: %q", h.m.input.String())
	}
	// enum values after "status = "
	h.typeText(" = ")
	if !h.m.comp.open || h.m.comp.items[0].text != "'new'" {
		t.Fatalf("enum completion: %+v", h.m.comp)
	}
	h.typeText("pa")
	if h.m.comp.items[0].text != "'paid'" {
		t.Fatalf("enum filtered: %+v", h.m.comp.items)
	}
	h.keys("enter") // accept completion, not apply
	if h.m.input.String() != "status = 'paid'" || h.m.mode != modeWhere {
		t.Fatalf("after accept: %q mode=%v", h.m.input.String(), h.m.mode)
	}
	// keyword completion
	h.typeText(" an")
	if !h.m.comp.open || h.m.comp.items[0].label != "AND" {
		t.Fatalf("keyword completion: %+v", h.m.comp.items)
	}
	h.keys("tab")
	h.typeText(" id > 10")
	// tab with no completion open → ORDER BY field (WHERE kept as draft)
	h.m.comp.open = false
	h.keys("tab")
	if h.m.mode != modeOrder {
		t.Fatalf("tab should switch to ORDER BY")
	}
	h.typeText("id de")
	if !h.m.comp.open || h.m.comp.items[0].label != "DESC" {
		t.Fatalf("ORDER BY completion: %+v", h.m.comp.items)
	}
	h.keys("tab", "enter")
	if h.m.mode != modeNormal || b.Where != "status = 'paid' AND id > 10" || b.OrderBy != "id DESC" {
		t.Fatalf("apply: mode=%v where=%q order=%q", h.m.mode, b.Where, b.OrderBy)
	}
	last := h.src.selects[len(h.src.selects)-1]
	if last.Where != b.Where || last.OrderBy != b.OrderBy || last.Offset != 0 {
		t.Errorf("query: %+v", last)
	}
	if s := h.screen(); !strings.Contains(s, "status = 'paid' AND id > 10") || !strings.Contains(s, "id ▼") {
		t.Errorf("applied text and sort marker should be visible:\n%s", s)
	}
	// esc discards edits
	h.keys("space", "f")
	h.typeText(" OR 1")
	h.keys("esc")
	if h.m.mode != modeNormal || b.Where != "status = 'paid' AND id > 10" {
		t.Errorf("esc must discard: %q", b.Where)
	}
	// a fragment that breaks out of WHERE is refused and editing continues
	h.keys("space", "f")
	h.typeText(") OR (1")
	h.m.comp.open = false
	h.keys("enter")
	if h.m.mode != modeWhere || !h.m.msgErr || b.Where != "status = 'paid' AND id > 10" {
		t.Errorf("bad fragment must be rejected: mode=%v err=%v where=%q", h.m.mode, h.m.msgErr, b.Where)
	}
}

func TestFollowFKAndRecordAndCopy(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	h.keys("l", "g", "f")
	b := h.m.curBuf()
	if b.Table != "users" || b.Where != "id = 1" {
		t.Fatalf("gf: %s %q", b.Table, b.Where)
	}
	h.keys("enter")
	if _, ok := h.m.popup.(*recordPopup); !ok {
		t.Fatalf("record view not open")
	}
	h.keys("y")
	if h.clip != `{"id": "1", "name": "name-1"}` {
		t.Errorf("row json: %s", h.clip)
	}
	h.keys("esc")
	h.keys("l", "y", "c")
	if h.clip != "name-1" {
		t.Errorf("cell copy: %q", h.clip)
	}
}

func TestQuitClosesBuffersThenExits(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	h.run(h.m.openTable("fake", "shop", "users", false, ""))
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd != nil || len(h.m.buffers) != 1 {
		t.Fatalf("q should close one buffer")
	}
	h.m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	_, cmd = h.m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd == nil {
		t.Fatalf("q with no buffers should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("expected QuitMsg")
	}
}

func TestMouse(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	h.run(h.m.openTable("fake", "shop", "users", false, ""))
	// click the first tab
	h.click(h.m.mainRect().x+2, tabsY)
	if h.m.cur != 0 {
		t.Fatalf("tab click: cur=%d", h.m.cur)
	}
	b := h.m.curBuf()
	gr := h.m.gridRect()
	// click a cell in the 4th data row
	h.click(gr.x+12, gr.y+2+3)
	if b.CurRow != 3 {
		t.Errorf("cell click: row=%d", b.CurRow)
	}
	// click a header → sort
	h.click(gr.x+12, gr.y)
	if b.OrderBy == "" {
		t.Errorf("header click should sort: %q", b.OrderBy)
	}
	// double click → record view
	h.now = h.now.Add(time.Second)
	h.click(gr.x+12, gr.y+2+1)
	h.now = h.now.Add(100 * time.Millisecond)
	h.click(gr.x+12, gr.y+2+1)
	if _, ok := h.m.popup.(*recordPopup); !ok {
		t.Fatalf("double click should open record view")
	}
	// click outside closes the popup
	h.click(0, 0)
	if h.m.popup != nil {
		t.Errorf("outside click should close popup")
	}
	// middle click on a tab closes it
	h.send(tea.MouseClickMsg{X: h.m.mainRect().x + 2, Y: tabsY, Button: tea.MouseMiddle})
	if len(h.m.buffers) != 1 {
		t.Errorf("middle click should close tab")
	}
	// wheel moves rows
	before := h.m.curBuf().CurRow
	h.send(tea.MouseWheelMsg{X: gr.x + 5, Y: gr.y + 5, Button: tea.MouseWheelDown})
	if h.m.curBuf().CurRow <= before && len(h.m.curBuf().Rows) > 1 {
		t.Errorf("wheel should move down")
	}
	// drag the sidebar border
	h.send(tea.MouseClickMsg{X: h.m.sideW - 1, Y: bodyTop + 3, Button: tea.MouseLeft})
	h.send(tea.MouseMotionMsg{X: 40, Y: bodyTop + 3, Button: tea.MouseLeft})
	h.send(tea.MouseReleaseMsg{X: 40, Y: bodyTop + 3, Button: tea.MouseLeft})
	if h.m.sideW != 41 {
		t.Errorf("sidebar drag: width=%d", h.m.sideW)
	}
}

func TestWhichKeyAndHelp(t *testing.T) {
	h := newHarness(t)
	h.keys("space")
	h.send(whichKeyMsg{seq: h.m.keySeq})
	if s := h.screen(); !strings.Contains(s, "Find table") || !strings.Contains(s, "Buffer list") {
		t.Errorf("which-key hint missing:\n%s", s)
	}
	h.keys("esc")
	if h.m.keyState.Active() {
		t.Errorf("esc should cancel the pending sequence")
	}
	h.keys("?")
	if _, ok := h.m.popup.(*helpPopup); !ok {
		t.Errorf("help popup")
	}
}

func TestSidebarKeys(t *testing.T) {
	h := newHarness(t)
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	h.keys("h")
	if !h.m.focusSide {
		t.Fatalf("ctrl+w h should focus sidebar")
	}
	h.keys("j", "j", "l") // fake → shop → orders → expand columns
	if !h.m.expanded[tableKey("fake", "shop", "orders")] {
		t.Fatalf("l should expand the table")
	}
	if s := h.screen(); !strings.Contains(s, "user_id") || !strings.Contains(s, "FK") {
		t.Errorf("columns with FK tag expected:\n%s", s)
	}
	h.keys("enter")
	if b := h.m.curBuf(); b == nil || b.Table != "orders" || h.m.focusSide {
		t.Errorf("enter on a table should open it and focus the grid")
	}
}

// Every open connection is a root of the sidebar tree; x on one, or ctrl-x
// in the ␣c picker, disconnects it and closes only its buffers.
// Without a connection named on the command line, the app asks which one to
// use, even when there is only one.
func TestStartsWithThePicker(t *testing.T) {
	var dialed int
	m := New(Options{
		Conns: []config.Connection{{Name: "only"}},
		Connect: func(context.Context, config.Connection) (Source, error) {
			dialed++
			return &fakeSource{}, nil
		},
		Store: &fakeStore{passwords: map[string]string{}},
	})
	if cmd := m.Init(); cmd != nil {
		cmd()
	}
	if pp, ok := m.popup.(*pickerPopup); !ok || pp.kind != pkConns || dialed != 0 || len(m.sources) != 0 {
		t.Fatalf("want the connection picker and no connection: popup=%T dialed=%d", m.popup, dialed)
	}

	// no connections at all: wait in the new-connection form, connect nowhere
	m = New(Options{
		Connect: func(context.Context, config.Connection) (Source, error) {
			dialed++
			return &fakeSource{}, nil
		},
		Store: &fakeStore{passwords: map[string]string{}},
	})
	if cmd := m.Init(); cmd != nil {
		cmd()
	}
	if f, ok := m.popup.(*connForm); !ok || f.orig != "" || dialed != 0 {
		t.Fatalf("want the new-connection form: popup=%T dialed=%d", m.popup, dialed)
	}
}

func TestSidebarConnectionTree(t *testing.T) {
	h := newHarness(t)
	h.m.opts.Conns = append(h.m.opts.Conns, config.Connection{Name: "second", Host: "10.0.0.2", Port: 3306, User: "root", Database: "shop"})
	h.keys("space", "c", "down", "enter") // connect the second one; the first stays open
	if len(h.m.sources) != 2 || h.m.active != "second" {
		t.Fatalf("both must be open: %v active=%q", len(h.m.sources), h.m.active)
	}
	var roots []string
	for _, n := range h.m.sideNodes() {
		if n.kind == nodeConn {
			roots = append(roots, n.label)
		}
	}
	if strings.Join(roots, ",") != "fake,second" {
		t.Fatalf("roots: %v", roots)
	}

	// the finder searches both connections, the active one first
	h.keys("space", "space")
	pp := h.m.popup.(*pickerPopup)
	if n := len(pp.p.Items); n != 4 || pp.p.Items[0].Label != "second · shop.orders" || pp.p.Items[2].Label != "fake · shop.orders" {
		t.Fatalf("finder items: %+v", pp.p.Items)
	}
	h.typeText("shop") // only names are searched, not the connection or database
	if n := pp.p.Count(); n != 0 {
		t.Fatalf("database name must not match: %d", n)
	}
	h.keys("esc", "space", "space")
	pp = h.m.popup.(*pickerPopup)
	h.typeText("ers") // orders and users, on both connections
	if n := pp.p.Count(); n != 4 {
		t.Fatalf("ers: %d", n)
	}
	for range 4 {
		if it, _ := pp.p.Selected(); strings.HasPrefix(it.Label, "fake · ") && strings.HasSuffix(it.Label, "users") {
			break
		}
		h.keys("down")
	}
	h.keys("enter")
	if b := h.m.curBuf(); b == nil || b.Conn != "fake" || h.m.active != "fake" {
		t.Fatalf("finder should open fake's users: %+v", b)
	}
	if s := h.screen(); !strings.Contains(s, "Connections") || strings.Count(s, "orders") < 2 {
		t.Fatalf("both trees expected:\n%s", s)
	}

	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	h.run(h.m.openTable("second", "shop", "users", false, ""))
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	h.keys("h")
	h.m.revealConn("second")
	h.keys("x")
	if _, ok := h.m.sources["second"]; ok || len(h.m.buffers) != 2 || h.m.buffers[0].Conn != "fake" || h.m.buffers[1].Conn != "fake" || h.m.active != "fake" {
		t.Fatalf("x must drop only second: sources=%d buffers=%d active=%q", len(h.m.sources), len(h.m.buffers), h.m.active)
	}

	h.keys("space", "c", "ctrl+x") // picker: disconnect fake
	if len(h.m.sources) != 0 || len(h.m.buffers) != 0 || h.m.active != "" {
		t.Fatalf("ctrl-x must drop fake: sources=%d buffers=%d", len(h.m.sources), len(h.m.buffers))
	}
	if pp, ok := h.m.popup.(*pickerPopup); !ok || pp.kind != pkConns {
		t.Fatalf("the picker should stay open: %T", h.m.popup)
	}
	if n := h.m.sideNodes(); len(n) != 1 || n[0].kind != nodeNote {
		t.Fatalf("empty tree: %+v", n)
	}
}

// / n N work in the grid and in the DDL buffer, and the status bar shows
// [current/total].
func TestSearchCountAndDDL(t *testing.T) {
	h := newHarness(t)
	h.run(h.m.openTable("fake", "shop", "users", false, ""))
	status := func(want string) {
		t.Helper()
		if s := h.screen(); !strings.Contains(s, want) {
			t.Fatalf("status should show %q:\n%s", want, s)
		}
	}
	h.keys("/")
	h.typeText("name")
	status("/name [0/3]") // matches light up while typing
	h.keys("esc")
	if strings.Contains(h.screen(), "/name [") {
		t.Fatalf("esc should drop the typed search")
	}
	h.keys("/")
	h.typeText("name-")
	h.keys("enter")
	status("/name- [1/3]")
	h.keys("n")
	status("/name- [2/3]")

	h.keys("g", "d") // CREATE TABLE `x` (\n  `id` int\n)
	b := h.m.curBuf()
	if b.Kind != kindDDL {
		t.Fatalf("gd should open the DDL buffer")
	}
	h.keys("/")
	h.typeText("T") // ignores case: lines 1 and 2
	h.keys("enter")
	if b.TextHit != 1 {
		t.Fatalf("first hit: %d", b.TextHit)
	}
	status("/T [1/2]")
	h.keys("n")
	if b.TextHit != 2 {
		t.Fatalf("n: %d", b.TextHit)
	}
	status("/T [2/2]")
	h.keys("n") // wraps
	status("/T [1/2]")
	h.keys("/")
	h.typeText("zzz")
	h.keys("enter")
	status("[0/0]")
}

func TestCommandLine(t *testing.T) {
	h := newHarness(t)
	h.keys(":")
	h.typeText("e users")
	h.keys("enter")
	if b := h.m.curBuf(); b == nil || b.Table != "users" {
		t.Fatalf(":e users")
	}
	h.keys(":")
	h.typeText("limit 20")
	h.keys("enter")
	if b := h.m.curBuf(); b.Limit != 20 {
		t.Errorf(":limit: %d", b.Limit)
	}
	h.keys(":")
	h.typeText("bogus")
	h.keys("enter")
	if !h.m.msgErr {
		t.Errorf("unknown command should error")
	}
}

func TestCancelRunningQuery(t *testing.T) {
	h := newHarness(t)
	h.src.stopped = make(chan struct{}, 4)
	h.keys(":")
	h.typeText("e orders")
	h.keys("enter")
	b := h.m.curBuf()
	if len(b.Rows) != 100 {
		t.Fatalf("rows: %d", len(b.Rows))
	}

	// a page load that never finishes: esc stops it (and the server query)
	h.src.block = true
	h.keys("ctrl+f")
	if !b.Loading || !strings.Contains(h.screen(), "esc: cancel") {
		t.Fatalf("should be loading:\n%s", h.screen())
	}
	h.keys("esc")
	select {
	case <-h.src.stopped:
	case <-time.After(time.Second):
		t.Fatal("query context was not cancelled")
	}
	if b.Loading || b.Err != errCancelled || len(b.Rows) != 0 {
		t.Fatalf("after cancel: loading=%v err=%v rows=%d", b.Loading, b.Err, len(b.Rows))
	}
	if s := h.screen(); !strings.Contains(s, "query cancelled") {
		t.Fatalf("screen:\n%s", s)
	}

	// r runs the same page again
	h.src.block = false
	h.keys("r")
	if b.Err != nil || b.Offset != 100 || len(b.Rows) != 100 {
		t.Fatalf("rerun: err=%v offset=%d rows=%d", b.Err, b.Offset, len(b.Rows))
	}

	// ctrl+c cancels a running count instead of quitting; the rows stay
	h.src.block = true
	h.keys("g", "C")
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("ctrl+c quit instead of cancelling the count")
		}
	}
	select {
	case <-h.src.stopped:
	case <-time.After(time.Second):
		t.Fatal("count context was not cancelled")
	}
	if len(b.Rows) != 100 || b.Err != nil {
		t.Fatalf("count cancel must keep the page: rows=%d err=%v", len(b.Rows), b.Err)
	}

	// nothing running: ctrl+c quits
	h.keys("ctrl+c") // asks first
	_, cmd = h.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c must quit when idle")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("ctrl+c must quit when idle")
	}
}

func TestPagingKeysCtrlFAndG(t *testing.T) {
	h := newHarness(t)
	h.keys(":")
	h.typeText("e orders")
	h.keys("enter")
	b := h.m.curBuf()
	h.keys("ctrl+f")
	if b.Offset != 100 {
		t.Fatalf("ctrl+f: offset %d", b.Offset)
	}
	h.keys("ctrl+b")
	if b.Offset != 0 {
		t.Fatalf("ctrl+b: offset %d", b.Offset)
	}
	// g> without an exact count: counts (250 rows), then opens 201–250
	h.keys("g", ">")
	if !b.Exact || b.Offset != 200 || len(b.Rows) != 50 || !b.LastPage {
		t.Fatalf("g>: exact=%v offset=%d rows=%d", b.Exact, b.Offset, len(b.Rows))
	}
	h.keys("g", "<")
	if b.Offset != 0 || len(b.Rows) != 100 {
		t.Fatalf("g<: offset=%d", b.Offset)
	}
}

func TestHelpTextFitsNarrowScreen(t *testing.T) {
	h := newHarness(t)
	h.send(tea.WindowSizeMsg{Width: 70, Height: 40})
	h.keys("?")
	for _, l := range h.m.helpLines(h.m.popup.(*helpPopup), 70-4-4) {
		if w := ansi.StringWidth(l.text); w > 70-4-4 {
			t.Fatalf("help line wider than the popup (%d): %q", w, ansi.Strip(l.text))
		}
	}
}

// The palette follows the terminal background: Init asks for it and the
// answer switches between the dark and light palette.
func TestThemeFollowsTerminalBackground(t *testing.T) {
	t.Cleanup(func() { style.SetDark(true) })
	asked := false
	want := reflect.TypeOf(tea.RequestBackgroundColor())
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				walk(c)
			}
		} else if reflect.TypeOf(msg) == want {
			asked = true
		}
	}
	h := newHarness(t)
	walk(h.m.Init())
	if !asked {
		t.Errorf("Init must request the terminal background colour")
	}

	h.send(tea.BackgroundColorMsg{Color: color.White})
	if style.Fg != style.LightPalette.Fg {
		t.Errorf("a light background must switch to the light palette")
	}
	h.send(tea.BackgroundColorMsg{Color: color.Black})
	if style.Fg != style.DarkPalette.Fg {
		t.Errorf("a dark background must switch to the dark palette")
	}
}

// Without colours (NO_COLOR, TERM=dumb) backgrounds are dropped, so the
// cursor must still show: reverse video survives the ASCII profile.
func TestNoColorCursorVisible(t *testing.T) {
	t.Cleanup(func() { style.SetNoColor(false) })
	asciiScreen := func(h *harness) string {
		var b strings.Builder
		w := &colorprofile.Writer{Forward: &b, Profile: colorprofile.ASCII}
		if _, err := w.Write([]byte(h.m.View().Content)); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	reverse := regexp.MustCompile(`\x1b\[[0-9;]*\b7m`)

	h := newHarness(t)
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if reverse.MatchString(asciiScreen(h)) {
		t.Fatalf("with colours nothing should be reversed")
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	if !reverse.MatchString(asciiScreen(h)) {
		t.Errorf("without colours the cursor must be drawn in reverse video")
	}
}

func TestLeaderBDigitJumpsToBuffer(t *testing.T) {
	h := newHarness(t)
	for _, tb := range []string{"orders", "users", "items"} {
		h.run(h.m.openTable("fake", "shop", tb, false, ""))
	}
	h.keys("space", "b", "1")
	if h.m.cur != 0 || h.m.popup != nil {
		t.Fatalf("␣b1: cur=%d popup=%v", h.m.cur, h.m.popup)
	}
	h.keys("space", "b", "3")
	if h.m.cur != 2 || h.m.popup != nil {
		t.Fatalf("␣b3: cur=%d popup=%v", h.m.cur, h.m.popup)
	}
	// no buffer 9: the digit is typed into the search instead
	h.keys("space", "b", "9")
	if p, ok := h.m.popup.(*pickerPopup); !ok || p.p.Query() != "9" || h.m.cur != 2 {
		t.Fatalf("␣b9 should stay in the list: cur=%d popup=%v", h.m.cur, h.m.popup)
	}
	h.keys("esc")
	// once a search is typed, digits are part of it
	h.keys("space", "b", "u", "1")
	if p, ok := h.m.popup.(*pickerPopup); !ok || p.p.Query() != "u1" || h.m.cur != 2 {
		t.Fatalf("digits after a search: cur=%d popup=%v", h.m.cur, h.m.popup)
	}
}

// ctrl+d / ctrl+u move the view with the cursor, like Vim: the cursor keeps
// its place on the screen instead of only moving down to the last line.
func TestHalfScreenScrollsView(t *testing.T) {
	h := newHarness(t)

	h.run(h.m.openTable("fake", "shop", "orders", false, ""))
	b := h.m.curBuf()
	half := h.m.gridHeight() / 2
	h.screen()
	for i, c := range []struct {
		key      string
		row, top int
	}{{"ctrl+d", half, half}, {"ctrl+d", 2 * half, 2 * half}, {"ctrl+u", half, half}, {"ctrl+u", 0, 0}} {
		h.keys(c.key)
		h.screen()
		if b.CurRow != c.row || b.Top != c.top {
			t.Fatalf("step %d %s: row=%d top=%d, want row=%d top=%d", i, c.key, b.CurRow, b.Top, c.row, c.top)
		}
	}
}

// While a query runs, a spinner turns in the tab, the status bar and the
// empty grid, next to the time the query has been running.
func TestSpinnerWhileQueryRuns(t *testing.T) {
	h := newHarness(t)
	ticks := 0
	spinTick = func() tea.Cmd { ticks++; return nil }
	h.m.spinning = false // the stub never sends the tick that would clear it
	h.src.block = true
	h.keys(":")
	h.typeText("e orders")
	h.keys("enter")
	if ticks != 1 {
		t.Fatalf("a running query starts the spinner once: %d ticks", ticks)
	}
	h.send(spinMsg{})
	if ticks != 2 {
		t.Fatalf("the spinner keeps turning while the query runs: %d ticks", ticks)
	}
	h.now = h.now.Add(2300 * time.Millisecond)
	s := h.screen()
	f := spin.Frame(h.now)
	for _, want := range []string{" 1 orders " + f + " ", f + " 2.3s · esc: cancel", f + " loading… 2.3s (esc: cancel)"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	h.keys("esc")
	h.send(spinMsg{})
	if ticks != 2 {
		t.Fatalf("the spinner stops with the query: %d ticks", ticks)
	}
	if s := h.screen(); strings.Contains(s, "esc: cancel") || strings.Contains(s, f) {
		t.Fatalf("spinner left on screen:\n%s", s)
	}
}

// A page or filter that fails to load must not leave the previous rows on
// screen (and copyable) under the new offset or WHERE.
func TestFailedLoadDropsOldRows(t *testing.T) {
	h := newHarness(t)
	h.m.openTable("fake", "shop", "orders", false, "")
	h.run(h.m.loadBuffer(h.m.curBuf(), placeFirst))
	b := h.m.curBuf()
	h.src.selectErr = errors.New("lost connection")
	h.keys("ctrl+f")
	if b.Offset != 100 || len(b.Rows) != 0 || len(b.Raw) != 0 {
		t.Fatalf("failed page: offset=%d rows=%d raw=%d", b.Offset, len(b.Rows), len(b.Raw))
	}
	h.clip = ""
	h.keys("y", "y")
	if h.clip != "" {
		t.Fatalf("a row of the old page was copied: %q", h.clip)
	}
	if s := h.screen(); !strings.Contains(s, "lost connection") {
		t.Fatalf("the error must be shown:\n%s", s)
	}
}

// A foreign key over several columns is followed with all of them, taken
// from the same row, whichever of its columns the cursor is on.
func TestFollowCompositeFK(t *testing.T) {
	fakeInfos["pairs"] = &schema.TableInfo{
		Columns: []schema.Column{
			{Name: "id", DataType: "int", ColumnType: "int", Key: "PRI"},
			{Name: "uid", DataType: "int", ColumnType: "int"},
			{Name: "uname", DataType: "varchar", ColumnType: "varchar(20)"},
		},
		FKs: []schema.ForeignKey{
			{Name: "fk_user", Column: "uid", RefSchema: "shop", RefTable: "users", RefColumn: "id"},
			{Name: "fk_user", Column: "uname", RefSchema: "shop", RefTable: "users", RefColumn: "name"},
		},
	}
	t.Cleanup(func() { delete(fakeInfos, "pairs") })
	for _, keys := range [][]string{{"l"}, {"l", "l"}} {
		h := newHarness(t)
		h.run(h.m.openTable("fake", "shop", "pairs", false, ""))
		h.keys(keys...)
		h.keys("g", "f")
		b := h.m.curBuf()
		if want := "id = 'uid-1' AND name = 'uname-1'"; b.Table != "users" || b.Where != want {
			t.Fatalf("gf on column %d: %s %q, want %q", len(keys), b.Table, b.Where, want)
		}
	}
}
