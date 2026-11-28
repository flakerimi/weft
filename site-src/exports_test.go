package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The data guide's "Everything it exports" is the whole of warp/data's API:
// every function and method the package exports, read from its source, is
// declared in that block and every type is named there, and the block
// declares nothing the package lacks. So a name made public only for tests
// shows here as one the guide does not list.
func TestDataGuideListsEveryExport(t *testing.T) {
	funcs, types := exportsOf(t, "../warp/data")
	guide, err := os.ReadFile("content/docs/guides/data.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(guide), "## Everything it exports")
	block, _, ok2 := strings.Cut(after, "```\n\n")
	if !ok || !ok2 {
		t.Fatal("content/docs/guides/data.md has no Everything it exports block; give it one.")
	}
	listed := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^func (?:\([^)]*\) )?(\w+)|^type (\w+)`).FindAllStringSubmatch(block, -1) {
		listed[m[1]+m[2]] = true
	}
	for _, name := range funcs {
		if !listed[name] {
			t.Errorf("warp/data exports %s, which the data guide's Everything it exports does not list; list it, or keep it unexported.", name)
		}
	}
	for _, name := range types {
		if !regexp.MustCompile(`\b` + name + `\b`).MatchString(block) {
			t.Errorf("warp/data exports the type %s, which the data guide's Everything it exports does not name; list it, or keep it unexported.", name)
		}
	}
	for name := range listed {
		if !slices.Contains(funcs, name) && !slices.Contains(types, name) {
			t.Errorf("the data guide's Everything it exports lists %s, which warp/data does not export; take it out of content/docs/guides/data.md.", name)
		}
	}
}

// exportsOf lists the exported functions and methods (on exported types),
// and the exported types, of the package in dir, by name, from its files that
// are not tests.
func exportsOf(t *testing.T, dir string) (funcs, types []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				if d.Recv != nil && !ast.IsExported(receiverType(d.Recv.List[0].Type)) {
					continue
				}
				funcs = append(funcs, d.Name.Name)
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.IsExported() {
						types = append(types, ts.Name.Name)
					}
				}
			}
		}
	}
	slices.Sort(funcs)
	slices.Sort(types)
	return slices.Compact(funcs), slices.Compact(types)
}

// receiverType is the name of a method's receiver type: Store in *Store[T].
func receiverType(x ast.Expr) string {
	switch e := x.(type) {
	case *ast.StarExpr:
		return receiverType(e.X)
	case *ast.IndexExpr:
		return receiverType(e.X)
	case *ast.IndexListExpr:
		return receiverType(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}
