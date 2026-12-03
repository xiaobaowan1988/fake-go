package ast_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/parser"
)

// Cloning every function of every testdata program must give an identical
// tree (same Dump) made of entirely fresh nodes.
func TestCloneFuncDecls(t *testing.T) {
	files, _ := filepath.Glob("../interp/testdata/*.fg")
	if len(files) == 0 {
		t.Skip("no testdata")
	}
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, errs := parser.ParseFile(src)
		if len(errs) > 0 {
			continue
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			c := ast.CloneFuncDecl(fd)
			if ast.Dump(c) != ast.Dump(fd) {
				t.Fatalf("%s: clone of %s differs", name, fd.Name.Name)
			}
			orig := map[ast.Node]bool{}
			ast.Inspect(fd, func(n ast.Node) bool {
				if n != nil {
					orig[n] = true
				}
				return true
			})
			ast.Inspect(c, func(n ast.Node) bool {
				if n != nil && orig[n] {
					t.Fatalf("%s: clone of %s shares a node %T", name, fd.Name.Name, n)
				}
				return true
			})
		}
	}
}
