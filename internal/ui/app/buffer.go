package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
	"github.com/theduman/sqldiode/internal/tuikit/grid"
	"github.com/theduman/sqldiode/internal/tuikit/termtext"
)

type bufKind int

const (
	kindData bufKind = iota
	kindDDL
	kindIndexes
)

type cursorPlacement int

const (
	placeKeep cursorPlacement = iota
	placeFirst
	placeLast
)

type Buffer struct {
	ID     int
	Conn   string
	Schema string
	Table  string
	Kind   bufKind
	Dup    int // 2 → "orders (2)"

	Info    *schema.TableInfo
	Where   string // applied WHERE condition (typed)
	OrderBy string // applied ORDER BY list (typed)
	// quickWhere is the WHERE the last quick filter built: an AND chain, so
	// the next quick filter can extend it without parentheses.
	quickWhere string

	Offset int
	Limit  int

	Cols  []grid.Column
	Rows  [][]grid.Cell
	Raw   [][]readonly.Value
	Names []string

	CurRow, CurCol int
	Top, Left      int

	Loading   bool
	Err       error
	Seq       int
	Elapsed   time.Duration
	busySince time.Time // when the running load or count started (zero: none)
	LastPage  bool
	Total     int64 // -1 unknown
	Exact     bool  // Total is exact (COUNT or reached the end)
	place     cursorPlacement

	// cancel funcs of the running page load / exact count (nil = none)
	loadCancel, countCancel context.CancelFunc
	gotoLast                bool // jump to the last page when the count arrives

	Lines  []string // DDL / index buffer text
	Scroll int
	// TextHit is 1 + the line of the current search match; 0 = none
	TextHit int
}

func (b *Buffer) Title() string {
	name := b.Table
	if b.Kind == kindDDL {
		name = "DDL " + b.Table
	}
	if b.Kind == kindIndexes {
		name = "Indexes " + b.Table
	}
	if b.Dup > 1 {
		name += fmt.Sprintf(" (%d)", b.Dup)
	}
	return termtext.Line(name)
}

// FullName is schema.table for display.
func (b *Buffer) FullName() string { return termtext.Line(b.Schema + "." + b.Table) }

func (b *Buffer) selectQuery() query.Select {
	return query.Select{
		Schema: b.Schema, Table: b.Table,
		Where: b.Where, OrderBy: b.OrderBy,
		Limit: b.Limit, Offset: b.Offset,
	}
}

func (b *Buffer) curValue() (readonly.Value, string, bool) {
	if b.CurRow < 0 || b.CurRow >= len(b.Raw) || b.CurCol < 0 || b.CurCol >= len(b.Names) {
		return readonly.Value{}, "", false
	}
	return b.Raw[b.CurRow][b.CurCol], b.Names[b.CurCol], true
}

func humanCount(n int64) string {
	switch {
	case n < 10_000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return fmt.Sprintf("%.1fK", float64(n)/1000)
	case n < 1_000_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	return fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
}

var errCancelled = errors.New("query cancelled — r: run it again")

// newLoadCtx returns the context for a new page load; a load that is still
// running is cancelled (its result would be dropped anyway).
func (b *Buffer) newLoadCtx() context.Context {
	if b.loadCancel != nil {
		b.loadCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.loadCancel = cancel
	return ctx
}

func (b *Buffer) newCountCtx() context.Context {
	if b.countCancel != nil {
		b.countCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.countCancel = cancel
	return ctx
}

// running reports whether a page load or count of b is in flight.
func (b *Buffer) running() bool { return b.loadCancel != nil || b.countCancel != nil }

// busy reports whether b waits for anything: a query, or its table info.
func (b *Buffer) busy() bool { return b.Loading || b.running() }

// cancelQueries stops b's running queries (the server stops them too) and
// drops their late results. A cancelled page load leaves the grid empty with
// errCancelled; Offset/WHERE/ORDER BY stay as asked, so r runs it again.
func (b *Buffer) cancelQueries() {
	if b.loadCancel != nil {
		b.loadCancel()
		b.loadCancel = nil
		b.Loading = false
		b.Rows, b.Raw = nil, nil
		b.Err, b.Elapsed = errCancelled, 0
	}
	if b.countCancel != nil {
		b.countCancel()
		b.countCancel = nil
	}
	b.gotoLast = false
	b.Seq++
}

// rangeText renders "101–200 of ~12.4K".
func (b *Buffer) rangeText() string {
	if b.Kind != kindData {
		return ""
	}
	if len(b.Rows) == 0 {
		if b.Loading {
			return "loading…"
		}
		return "0 rows"
	}
	from, to := b.Offset+1, b.Offset+len(b.Rows)
	total := "?"
	switch {
	case b.Exact:
		total = fmt.Sprint(b.Total)
	case b.Total >= 0:
		total = "~" + humanCount(b.Total)
	}
	return fmt.Sprintf("%d–%d of %s", from, to, total)
}
