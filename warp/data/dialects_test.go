package data

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// The store writes standard SQL and takes everything engine-specific from
// its dialect: outside dialect.go (SQLite's), postgres.go and mysql.go, no
// file asks which engine it has (a type assertion or switch on sqlite,
// postgres or mysql) or holds a method of one.
func TestEngineSQLStaysInTheDialects(t *testing.T) {
	engines := map[string]bool{"sqlite": true, "postgres": true, "mysql": true}
	own := map[string]bool{"dialect.go": true, "postgres.go": true, "mysql.go": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		if own[file] || strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeAssertExpr:
				if id, ok := x.Type.(*ast.Ident); ok && engines[id.Name] {
					t.Errorf("%s asks whether the dialect is %s; give the dialect a method for what differs, in its own file.", fset.Position(x.Pos()), id.Name)
				}
			case *ast.CaseClause:
				for _, e := range x.List {
					if id, ok := e.(*ast.Ident); ok && engines[id.Name] {
						t.Errorf("%s switches on the dialect being %s; give the dialect a method for what differs, in its own file.", fset.Position(e.Pos()), id.Name)
					}
				}
			case *ast.FuncDecl:
				if x.Recv != nil && len(x.Recv.List) == 1 {
					if id, ok := x.Recv.List[0].Type.(*ast.Ident); ok && engines[id.Name] {
						t.Errorf("%s declares %s's method %s; move it to that dialect's file.", fset.Position(x.Pos()), id.Name, x.Name.Name)
					}
				}
			}
			return true
		})
	}
}
