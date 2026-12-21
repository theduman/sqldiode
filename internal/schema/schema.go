// Package schema reads table/column/index/FK metadata from information_schema
// and caches it per connection.
package schema

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
)

// System schemas are hidden, as in DataGrip's default view.
var systemSchemas = map[string]bool{
	"mysql": true, "sys": true, "information_schema": true, "performance_schema": true,
}

type Table struct {
	Schema       string
	Name         string
	IsView       bool
	RowsEstimate int64 // -1 = unknown
}

func (t Table) FullName() string { return t.Schema + "." + t.Name }

type Column struct {
	Name       string
	DataType   string // lower-case DATA_TYPE, e.g. "varchar"
	ColumnType string // full COLUMN_TYPE, e.g. "varchar(255)"
	Nullable   bool
	Key        string // PRI / UNI / MUL
	Default    *string
	Extra      string
	EnumValues []string
}

type ForeignKey struct {
	Name      string
	Column    string
	RefSchema string
	RefTable  string
	RefColumn string
}

type Index struct {
	Name    string
	Unique  bool
	Columns []string
}

// IndexDetail is everything the index buffer shows about one index.
type IndexDetail struct {
	Name        string
	Type        string // BTREE, FULLTEXT, …
	Unique      bool
	Visible     bool
	Columns     []string // as in the DDL: name, name(10), name DESC, (expression)
	Cardinality int64    // estimated distinct values; -1 = unknown
	Comment     string
}

type TableInfo struct {
	Columns []Column
	FKs     []ForeignKey
	Indexes []Index
}

func (ti *TableInfo) Column(name string) (Column, bool) {
	for _, c := range ti.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return Column{}, false
}

// PrimaryKey returns the columns of the primary key in key order, nil when
// the table has none.
func (ti *TableInfo) PrimaryKey() []string {
	for _, ix := range ti.Indexes {
		if ix.Name == "PRIMARY" {
			return ix.Columns
		}
	}
	return nil
}

func (ti *TableInfo) FK(column string) (ForeignKey, bool) {
	for _, fk := range ti.FKs {
		if fk.Column == column {
			return fk, true
		}
	}
	return ForeignKey{}, false
}

// FKColumns returns every column of the foreign key that fk is part of, in
// key order: one entry for a single-column key, several for a composite one.
func (ti *TableInfo) FKColumns(fk ForeignKey) []ForeignKey {
	var out []ForeignKey
	for _, f := range ti.FKs {
		if f.Name == fk.Name && f.RefSchema == fk.RefSchema && f.RefTable == fk.RefTable {
			out = append(out, f)
		}
	}
	return out
}

func (ti *TableInfo) IndexesWith(column string) []Index {
	var out []Index
	for _, ix := range ti.Indexes {
		for _, c := range ix.Columns {
			if c == column {
				out = append(out, ix)
				break
			}
		}
	}
	return out
}

type Loader struct {
	db     *readonly.DB
	mu     sync.Mutex
	tables []Table
	infos  map[string]*TableInfo
}

func NewLoader(db *readonly.DB) *Loader {
	return &Loader{db: db, infos: map[string]*TableInfo{}}
}

func (l *Loader) Invalidate() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tables = nil
	l.infos = map[string]*TableInfo{}
}

// Tables returns all user tables and views of the connection, sorted by
// schema and name.
func (l *Loader) Tables(ctx context.Context) ([]Table, error) {
	l.mu.Lock()
	cached := l.tables
	l.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	res, err := l.db.Query(ctx, `SELECT TABLE_SCHEMA AS s, TABLE_NAME AS n, TABLE_TYPE AS t, TABLE_ROWS AS r
FROM information_schema.TABLES
WHERE TABLE_SCHEMA NOT IN ('mysql', 'sys', 'information_schema', 'performance_schema')
ORDER BY TABLE_SCHEMA, TABLE_NAME`)
	if err != nil {
		return nil, err
	}
	tables := make([]Table, 0, len(res.Rows))
	for _, r := range res.Rows {
		t := Table{Schema: r[0].S, Name: r[1].S, IsView: r[2].S == "VIEW", RowsEstimate: -1}
		if !r[3].Null && !t.IsView {
			t.RowsEstimate, _ = strconv.ParseInt(r[3].S, 10, 64)
		}
		tables = append(tables, t)
	}
	l.mu.Lock()
	l.tables = tables
	l.mu.Unlock()
	return tables, nil
}

// Schemas returns the schema names that have at least one table, plus empty
// user schemas.
func (l *Loader) Schemas(ctx context.Context) ([]string, error) {
	res, err := l.db.Query(ctx, `SELECT SCHEMA_NAME AS s FROM information_schema.SCHEMATA ORDER BY SCHEMA_NAME`)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range res.Rows {
		if !systemSchemas[r[0].S] {
			out = append(out, r[0].S)
		}
	}
	return out, nil
}

func (l *Loader) Info(ctx context.Context, schemaName, table string) (*TableInfo, error) {
	key := schemaName + "\x00" + table
	l.mu.Lock()
	if ti, ok := l.infos[key]; ok {
		l.mu.Unlock()
		return ti, nil
	}
	l.mu.Unlock()

	ti := &TableInfo{}
	res, err := l.db.Query(ctx, `SELECT COLUMN_NAME AS n, DATA_TYPE AS dt, COLUMN_TYPE AS ct, IS_NULLABLE AS nl,
  COLUMN_KEY AS k, COLUMN_DEFAULT AS d, EXTRA AS e
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION`, schemaName, table)
	if err != nil {
		return nil, err
	}
	if len(res.Rows) == 0 {
		return nil, fmt.Errorf("table not found: %s.%s", schemaName, table)
	}
	for _, r := range res.Rows {
		c := Column{
			Name: r[0].S, DataType: strings.ToLower(r[1].S), ColumnType: r[2].S,
			Nullable: r[3].S == "YES", Key: r[4].S, Extra: r[6].S,
		}
		if !r[5].Null {
			d := r[5].S
			c.Default = &d
		}
		if c.DataType == "enum" || c.DataType == "set" {
			c.EnumValues = ParseEnum(c.ColumnType)
		}
		ti.Columns = append(ti.Columns, c)
	}

	res, err = l.db.Query(ctx, `SELECT CONSTRAINT_NAME AS c, COLUMN_NAME AS n, REFERENCED_TABLE_SCHEMA AS rs,
  REFERENCED_TABLE_NAME AS rt, REFERENCED_COLUMN_NAME AS rc
FROM information_schema.KEY_COLUMN_USAGE
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND REFERENCED_TABLE_NAME IS NOT NULL
ORDER BY CONSTRAINT_NAME, ORDINAL_POSITION`, schemaName, table)
	if err != nil {
		return nil, err
	}
	for _, r := range res.Rows {
		ti.FKs = append(ti.FKs, ForeignKey{Name: r[0].S, Column: r[1].S, RefSchema: r[2].S, RefTable: r[3].S, RefColumn: r[4].S})
	}

	res, err = l.db.Query(ctx, `SELECT INDEX_NAME AS i, NON_UNIQUE AS nu, COLUMN_NAME AS n
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY INDEX_NAME = 'PRIMARY' DESC, INDEX_NAME, SEQ_IN_INDEX`, schemaName, table)
	if err != nil {
		return nil, err
	}
	for _, r := range res.Rows {
		n := len(ti.Indexes)
		if n == 0 || ti.Indexes[n-1].Name != r[0].S {
			ti.Indexes = append(ti.Indexes, Index{Name: r[0].S, Unique: r[1].S == "0"})
			n++
		}
		if !r[2].Null {
			ti.Indexes[n-1].Columns = append(ti.Indexes[n-1].Columns, r[2].S)
		}
	}

	l.mu.Lock()
	l.infos[key] = ti
	l.mu.Unlock()
	return ti, nil
}

// Indexes reads the details of a table's indexes. Unlike Info it is not
// cached: the cardinality changes.
func (l *Loader) Indexes(ctx context.Context, schemaName, table string) ([]IndexDetail, error) {
	res, err := l.db.Query(ctx, `SELECT INDEX_NAME AS i, NON_UNIQUE AS nu, INDEX_TYPE AS t, IS_VISIBLE AS v, INDEX_COMMENT AS c,
  COLUMN_NAME AS n, EXPRESSION AS e, SUB_PART AS p, COLLATION AS o, CARDINALITY AS d
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY INDEX_NAME = 'PRIMARY' DESC, INDEX_NAME, SEQ_IN_INDEX`, schemaName, table)
	if err != nil {
		return nil, err
	}
	var out []IndexDetail
	for _, r := range res.Rows {
		n := len(out)
		if n == 0 || out[n-1].Name != r[0].S {
			out = append(out, IndexDetail{Name: r[0].S, Unique: r[1].S == "0", Type: r[2].S, Visible: r[3].S == "YES", Comment: r[4].S})
			n++
		}
		col := r[5].S
		if r[5].Null {
			col = "(" + r[6].S + ")"
		}
		if !r[7].Null {
			col += "(" + r[7].S + ")"
		}
		if r[8].S == "D" {
			col += " DESC"
		}
		ix := &out[n-1]
		ix.Columns = append(ix.Columns, col)
		// each row counts the columns up to it: the last one is the index's
		ix.Cardinality = -1
		if !r[9].Null {
			ix.Cardinality, _ = strconv.ParseInt(r[9].S, 10, 64)
		}
	}
	return out, nil
}

// DDL returns SHOW CREATE TABLE output.
func (l *Loader) DDL(ctx context.Context, schemaName, table string) (string, error) {
	res, err := l.db.Query(ctx, "SHOW CREATE TABLE "+query.QuoteIdent(schemaName)+"."+query.QuoteIdent(table))
	if err != nil {
		return "", err
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) < 2 {
		return "", fmt.Errorf("cannot read DDL")
	}
	return res.Rows[0][1].S, nil
}

// ParseEnum extracts the values from "enum('a','b”c')".
func ParseEnum(columnType string) []string {
	open := strings.IndexByte(columnType, '(')
	if open < 0 || !strings.HasSuffix(columnType, ")") {
		return nil
	}
	body := columnType[open+1 : len(columnType)-1]
	var out []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case !in && c == '\'':
			in = true
			cur.Reset()
		case in && c == '\'' && i+1 < len(body) && body[i+1] == '\'':
			cur.WriteByte('\'')
			i++
		case in && c == '\\' && i+1 < len(body):
			cur.WriteByte(body[i+1])
			i++
		case in && c == '\'':
			in = false
			out = append(out, cur.String())
		case in:
			cur.WriteByte(c)
		}
	}
	return out
}
