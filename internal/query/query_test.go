package query

import (
	"reflect"
	"strings"
	"testing"

	"github.com/theduman/sqldiode/internal/readonly"
)

func TestSimpleSelect(t *testing.T) {
	sql, err := Select{Schema: "shop", Table: "orders"}.SQL()
	if err != nil || sql != "SELECT * FROM `shop`.`orders` LIMIT 100 OFFSET 0" {
		t.Errorf("got %q %v", sql, err)
	}
}

func TestWhereOrderPage(t *testing.T) {
	s := Select{Schema: "shop", Table: "orders", Where: "status = 'paid' AND total > 100", OrderBy: "id DESC", Limit: 50, Offset: 100}
	sql, err := s.SQL()
	if err != nil {
		t.Fatal(err)
	}
	want := "SELECT * FROM `shop`.`orders` WHERE (status = 'paid' AND total > 100) ORDER BY id DESC LIMIT 50 OFFSET 100"
	if sql != want {
		t.Errorf("\n got %s\nwant %s", sql, want)
	}
	if err := readonly.CheckSQL(sql); err != nil {
		t.Errorf("guard: %v", err)
	}
	cnt, _ := s.CountSQL()
	if cnt != "SELECT COUNT(*) FROM `shop`.`orders` WHERE (status = 'paid' AND total > 100)" {
		t.Errorf("count: %s", cnt)
	}
}

// Typed fragments that try to break out of the statement are refused before
// any SQL is produced.
func TestKeyOrder(t *testing.T) {
	s := Select{Schema: "shop", Table: "orders", KeyOrder: []string{"shop_id", "we`ird"}, Offset: 100}
	sql, err := s.SQL()
	want := "SELECT * FROM `shop`.`orders` ORDER BY `shop_id`, `we``ird` LIMIT 100 OFFSET 100"
	if err != nil || sql != want {
		t.Fatalf("\n got %s %v\nwant %s", sql, err, want)
	}
	if err := readonly.CheckSQL(sql); err != nil {
		t.Errorf("guard: %v", err)
	}
	s.OrderBy = "status DESC"
	if sql, _ := s.SQL(); !strings.Contains(sql, " ORDER BY status DESC LIMIT") {
		t.Errorf("a typed ORDER BY replaces the key order: %s", sql)
	}
	if cnt, _ := s.CountSQL(); strings.Contains(cnt, "ORDER BY") {
		t.Errorf("count needs no order: %s", cnt)
	}
}

func TestHostileFragments(t *testing.T) {
	bad := []Select{
		{Where: "1) UNION SELECT authentication_string FROM mysql.user WHERE (1"},
		{Where: "1; DELETE FROM orders"},
		{Where: "id = 1 -- "},
		{Where: "id = 1 FOR UPDATE"},
		{OrderBy: "id LIMIT 1 UNION SELECT 1"},
		{OrderBy: "id; DROP TABLE orders"},
	}
	for _, s := range bad {
		s.Schema, s.Table = "shop", "orders"
		if sql, err := s.SQL(); err == nil {
			t.Errorf("should reject %+v → %s", s, sql)
		}
	}
	// names are quoted, so odd table names cannot inject either
	sql, _ := Select{Schema: "a`b", Table: "c; DROP"}.SQL()
	if !strings.HasPrefix(sql, "SELECT * FROM `a``b`.`c; DROP`") || readonly.CheckSQL(sql) != nil {
		t.Errorf("table quoting: %s", sql)
	}
}

func TestLimitClamp(t *testing.T) {
	sql, _ := Select{Schema: "s", Table: "t", Limit: 999999, Offset: -5}.SQL()
	if !strings.HasSuffix(sql, "LIMIT 5000 OFFSET 0") {
		t.Errorf("clamp: %s", sql)
	}
}

func TestIdentAndLiteral(t *testing.T) {
	cases := map[string]string{"status": "status", "user_id": "user_id", "order": "`order`", "we`ird": "`we``ird`", "2fa": "`2fa`", "a b": "`a b`"}
	for in, want := range cases {
		if got := Ident(in); got != want {
			t.Errorf("Ident(%q) = %q want %q", in, got, want)
		}
	}
	if got := Literal(`it's \ x`, false); got != `'it''s \\ x'` {
		t.Errorf("literal: %s", got)
	}
	if got := Literal("42", true); got != "42" {
		t.Errorf("numeric: %s", got)
	}
	if got := Literal("0x41", true); got != "'0x41'" {
		t.Errorf("hex must stay quoted: %s", got)
	}
	// a literal embedded in a WHERE always passes the fragment guard
	w := "note = " + Literal(`x'); DROP TABLE t; --`, false)
	if err := readonly.CheckFragment(w, false); err != nil {
		t.Errorf("escaped literal rejected: %v", err)
	}
}

func TestParseOrder(t *testing.T) {
	got, ok := ParseOrder("status DESC, `we``ird`, id asc")
	want := []SortItem{{"status", true}, {"we`ird", false}, {"id", false}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("%v %v", got, ok)
	}
	if _, ok := ParseOrder("FIELD(status, 'a', 'b')"); ok {
		t.Errorf("expressions are not simple")
	}
	if FormatOrder(want) != "status DESC, `we``ird`, id" {
		t.Errorf("format: %s", FormatOrder(want))
	}
}
