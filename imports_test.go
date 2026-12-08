package sqldiode_test

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestReadOnlyImportRules enforces the read-only architecture:
//   - database/sql and the MySQL driver may only be imported by internal/readonly
//     (and the test-only helper internal/testdb)
//   - internal/testdb may only be imported from _test.go files
func TestReadOnlyImportRules(t *testing.T) {
	restricted := map[string]bool{
		"database/sql":                   true,
		"database/sql/driver":            true,
		"github.com/go-sql-driver/mysql": true,
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(filepath.Dir(path))
		isTest := strings.HasSuffix(path, "_test.go")
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if restricted[p] && dir != "internal/readonly" && dir != "internal/testdb" {
				t.Errorf("%s imports %s — only internal/readonly may talk to the database", path, p)
			}
			if p == "github.com/theduman/sqldiode/internal/testdb" && !isTest {
				t.Errorf("%s imports testdb from non-test code", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestReadonlySendsOnlyCheckedSQL: inside internal/readonly every statement
// reaches the server through DB.Query / DB.QueryLimit (which run CheckSQL
// first) and the private query func they call. The only other statements are
// two fixed ones in query: SELECT CONNECTION_ID() and KILL QUERY <own id>.
func TestReadonlySendsOnlyCheckedSQL(t *testing.T) {
	sqlCalls := map[string]bool{"Exec": true, "ExecContext": true, "QueryContext": true, "QueryRow": true,
		"QueryRowContext": true, "Prepare": true, "PrepareContext": true, "Begin": true, "BeginTx": true, "Raw": true}
	files, _ := filepath.Glob("internal/readonly/*.go")
	found := map[string]int{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if (name == "Query" || name == "QueryLimit") && fn.Recv != nil {
				// must start with: if err := CheckSQL(q); err != nil { … }
				first, ok := fn.Body.List[0].(*ast.IfStmt)
				call, ok2 := first.Init.(*ast.AssignStmt)
				if !ok || !ok2 || !strings.Contains(exprString(call.Rhs[0]), "CheckSQL(q)") {
					t.Errorf("%s must begin with CheckSQL(q)", name)
				}
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch {
				case sel.Sel.Name == "query" && name != "Query" && name != "QueryLimit":
					t.Errorf("%s: %s calls the unchecked query", fset.Position(call.Pos()), name)
				case sel.Sel.Name == "Query" && exprString(sel.X) != "d":
					t.Errorf("%s: %s calls %s.Query directly", fset.Position(call.Pos()), name, exprString(sel.X))
				case sqlCalls[sel.Sel.Name]:
					key := name + ":" + sel.Sel.Name
					found[key]++
					args := ""
					if len(call.Args) > 1 {
						args = exprString(call.Args[1])
					}
					switch {
					case key == "query:QueryContext" && args == "q":
					case key == "query:QueryRowContext" && args == `"SELECT CONNECTION_ID()"`:
					case key == "query:ExecContext" && strings.HasPrefix(args, `"KILL QUERY " +`):
					default:
						t.Errorf("%s: unexpected %s(%s) in %s", fset.Position(call.Pos()), sel.Sel.Name, args, name)
					}
				}
				return true
			})
		}
	}
	for _, k := range []string{"query:QueryContext", "query:QueryRowContext", "query:ExecContext"} {
		if found[k] != 1 {
			t.Errorf("%s: want exactly 1 call, found %d", k, found[k])
		}
	}
}

func exprString(e ast.Expr) string {
	var sb strings.Builder
	_ = printer.Fprint(&sb, token.NewFileSet(), e)
	return sb.String()
}
