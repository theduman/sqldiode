// Package query builds the only SQL this app sends. The table name is always
// quoted; the WHERE condition and ORDER BY list are user-typed fragments that
// must pass readonly.CheckFragment and are wrapped so they cannot change the
// statement's shape. Values the app itself inserts (quick filter, FK follow)
// are escaped literals.
package query

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/theduman/sqldiode/internal/readonly"
)

const (
	DefaultLimit = 100
	MaxLimit     = 5000
)

type Select struct {
	Schema, Table string
	Where         string // condition only, without the WHERE keyword
	OrderBy       string // list only, without ORDER BY
	// KeyOrder orders the rows when OrderBy is empty: the primary key
	// columns. Without an order MySQL may return the rows of LIMIT/OFFSET
	// pages in any order, so a row could show on two pages or on none.
	KeyOrder      []string
	Limit, Offset int
}

// QuoteIdent always quotes a MySQL identifier.
func QuoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

var plainIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// sqlWords are names that would be read as keywords, so Ident quotes them.
var sqlWords = map[string]bool{
	"select": true, "from": true, "where": true, "and": true, "or": true, "not": true, "in": true,
	"is": true, "null": true, "like": true, "between": true, "order": true, "by": true, "group": true,
	"limit": true, "offset": true, "asc": true, "desc": true, "key": true, "index": true,
	"update": true, "delete": true, "insert": true, "set": true, "do": true, "into": true, "lock": true,
	"share": true, "for": true, "true": true, "false": true, "interval": true, "case": true, "when": true,
	"then": true, "else": true, "end": true, "exists": true, "div": true, "mod": true, "xor": true,
	"regexp": true, "rlike": true, "binary": true, "collate": true, "escape": true, "having": true,
	"union": true, "replace": true, "call": true, "load": true, "use": true, "start": true, "begin": true,
	"commit": true, "rollback": true, "drop": true, "alter": true, "create": true, "grant": true,
}

// Ident writes a column name the way a person would type it: bare when that
// is unambiguous, backtick-quoted otherwise.
func Ident(name string) string {
	if plainIdent.MatchString(name) && !sqlWords[strings.ToLower(name)] {
		return name
	}
	return QuoteIdent(name)
}

// Literal renders a value for embedding into a typed fragment. Numbers stay
// bare when numeric is set and the text is a plain number.
func Literal(v string, numeric bool) string {
	if numeric {
		if _, err := strconv.ParseFloat(v, 64); err == nil && !strings.ContainsAny(v, "eExX ") {
			return v
		}
	}
	r := strings.NewReplacer(`\`, `\\`, `'`, `''`)
	return "'" + r.Replace(v) + "'"
}

func (s Select) table() (string, error) {
	if s.Schema == "" || s.Table == "" {
		return "", errors.New("schema and table are required")
	}
	return QuoteIdent(s.Schema) + "." + QuoteIdent(s.Table), nil
}

func (s Select) where() (string, error) {
	w := strings.TrimSpace(s.Where)
	if w == "" {
		return "", nil
	}
	if err := readonly.CheckFragment(w, false); err != nil {
		return "", err
	}
	return " WHERE (" + w + ")", nil
}

// SQL returns the paged SELECT for the data grid.
func (s Select) SQL() (string, error) {
	tbl, err := s.table()
	if err != nil {
		return "", err
	}
	where, err := s.where()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("SELECT * FROM " + tbl + where)
	if o := strings.TrimSpace(s.OrderBy); o != "" {
		if err := readonly.CheckFragment(o, true); err != nil {
			return "", err
		}
		b.WriteString(" ORDER BY " + o)
	} else if len(s.KeyOrder) > 0 {
		cols := make([]string, len(s.KeyOrder))
		for i, c := range s.KeyOrder {
			cols[i] = QuoteIdent(c)
		}
		b.WriteString(" ORDER BY " + strings.Join(cols, ", "))
	}
	limit := s.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	b.WriteString(" LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(max(s.Offset, 0)))
	return b.String(), nil
}

// CountSQL returns the exact COUNT(*) for the current WHERE.
func (s Select) CountSQL() (string, error) {
	tbl, err := s.table()
	if err != nil {
		return "", err
	}
	where, err := s.where()
	if err != nil {
		return "", err
	}
	return "SELECT COUNT(*) FROM " + tbl + where, nil
}

// SortItem is one entry of a simple ORDER BY list ("col", "`col` DESC").
type SortItem struct {
	Column string
	Desc   bool
}

var simpleOrder = regexp.MustCompile("^(`(?:[^`]|``)+`|[A-Za-z_][A-Za-z0-9_]*)(?:\\s+(?i:(asc|desc)))?$")

// ParseOrder understands simple "col [ASC|DESC], …" lists (used for the sort
// markers in the grid header). ok is false for anything more complex.
func ParseOrder(o string) ([]SortItem, bool) {
	o = strings.TrimSpace(o)
	if o == "" {
		return nil, true
	}
	var out []SortItem
	for _, part := range strings.Split(o, ",") {
		m := simpleOrder.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return nil, false
		}
		col := m[1]
		if strings.HasPrefix(col, "`") {
			col = strings.ReplaceAll(col[1:len(col)-1], "``", "`")
		}
		out = append(out, SortItem{Column: col, Desc: strings.EqualFold(m[2], "desc")})
	}
	return out, true
}

// FormatOrder writes a sort list back as text.
func FormatOrder(items []SortItem) string {
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = Ident(it.Column)
		if it.Desc {
			parts[i] += " DESC"
		}
	}
	return strings.Join(parts, ", ")
}
