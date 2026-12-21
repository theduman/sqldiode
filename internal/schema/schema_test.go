package schema

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/testdb"
)

func TestParseEnum(t *testing.T) {
	got := ParseEnum("enum('new','pa''id','a,b')")
	if !reflect.DeepEqual(got, []string{"new", "pa'id", "a,b"}) {
		t.Errorf("%v", got)
	}
}

func TestPrimaryKey(t *testing.T) {
	ti := &TableInfo{Indexes: []Index{
		{Name: "PRIMARY", Unique: true, Columns: []string{"b", "a"}},
		{Name: "a_idx", Columns: []string{"a"}},
	}}
	if got := ti.PrimaryKey(); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Errorf("primary key in key order: %v", got)
	}
	ti = &TableInfo{Indexes: []Index{{Name: "u", Unique: true, Columns: []string{"a"}}}}
	if got := ti.PrimaryKey(); got != nil {
		t.Errorf("a table without a primary key: %v", got)
	}
}

func TestLoader(t *testing.T) {
	env := testdb.New(t)
	ctx := context.Background()
	db, err := readonly.Open(ctx, env.Reader(), env.ReaderPass)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := NewLoader(db)

	tables, err := l.Tables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tb := range tables {
		if tb.Schema == env.Schema {
			names = append(names, tb.Name)
		}
	}
	if !reflect.DeepEqual(names, []string{"orders", "products", "users", "weird table"}) {
		t.Errorf("tables: %v", names)
	}

	ti, err := l.Info(ctx, env.Schema, "orders")
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for _, c := range ti.Columns {
		cols = append(cols, c.Name)
	}
	if !reflect.DeepEqual(cols, []string{"id", "user_id", "status", "total", "note", "created_at"}) {
		t.Errorf("columns: %v", cols)
	}
	st, _ := ti.Column("status")
	if st.DataType != "enum" || !reflect.DeepEqual(st.EnumValues, []string{"new", "paid", "shipped", "cancelled"}) {
		t.Errorf("status column: %+v", st)
	}
	fk, ok := ti.FK("user_id")
	if !ok || fk.RefTable != "users" || fk.RefColumn != "id" {
		t.Errorf("fk: %+v %v", fk, ok)
	}
	if len(ti.Indexes) == 0 || ti.Indexes[0].Name != "PRIMARY" {
		t.Errorf("indexes: %+v", ti.Indexes)
	}
	if ix := ti.IndexesWith("status"); len(ix) != 1 || ix[0].Name != "idx_status" {
		t.Errorf("status index: %+v", ix)
	}

	env.Exec(t, "CREATE TABLE "+env.Schema+".ixopts (a INT, b INT, t TEXT, UNIQUE KEY u (a, b DESC), "+
		"KEY p (t(10)) COMMENT 'prefix', KEY x ((a + b)) INVISIBLE, FULLTEXT KEY f (t))")
	ixs, err := l.Indexes(ctx, env.Schema, "ixopts")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]IndexDetail{}
	for _, ix := range ixs {
		ix.Cardinality = 0
		got[ix.Name] = ix
	}
	if want := map[string]IndexDetail{
		"u": {Name: "u", Type: "BTREE", Unique: true, Visible: true, Columns: []string{"a", "b DESC"}},
		"p": {Name: "p", Type: "BTREE", Visible: true, Columns: []string{"t(10)"}, Comment: "prefix"},
		"x": {Name: "x", Type: "BTREE", Columns: []string{"((`a` + `b`))"}},
		"f": {Name: "f", Type: "FULLTEXT", Visible: true, Columns: []string{"t"}},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("index details:\n got %+v\nwant %+v", got, want)
	}

	ddl, err := l.DDL(ctx, env.Schema, "weird table")
	if err != nil || !strings.Contains(ddl, "CREATE TABLE `weird table`") {
		t.Errorf("ddl: %v %q", err, ddl)
	}
	if _, err := l.Info(ctx, env.Schema, "nope"); err == nil {
		t.Errorf("missing table should error")
	}
}
