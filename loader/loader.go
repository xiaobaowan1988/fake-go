// Package loader finds, parses and type-checks a whole program: a main
// package made of one or more .fg files plus the local packages it imports
// (import paths below the module path declared in go.mod).
package loader

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/parser"
	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

const (
	ext       = ".fg"
	importTok = token.IMPORT
)

// Program is a loaded program. Pkgs and Files are in dependency order: every
// package comes after the packages it imports, the main package is last.
type Program struct {
	Files    []*ast.File
	Pkgs     []*types.Package
	Info     *types.Info
	Importer types.Importer
}

type loader struct {
	stub    types.Importer
	info    *types.Info
	modPath string
	modRoot string
	state   map[string]int // 1 loading, 2 done
	pkgs    map[string]*types.Package
	prog    *Program
	errs    []string
}

// Load loads the program named by target: a .fg file or a directory. Errors
// are returned as ready-to-print lines.
func Load(target string) (*Program, []string) {
	st, err := os.Stat(target)
	if err != nil {
		return nil, []string{"fakego: " + err.Error()}
	}
	dir := target
	var files []string
	if st.IsDir() {
		files, err = listFiles(dir)
		if err != nil {
			return nil, []string{"fakego: " + err.Error()}
		}
	} else {
		dir = filepath.Dir(target)
		files = []string{target}
	}
	abs, _ := filepath.Abs(dir)
	l := &loader{
		stub:  types.NewStubImporter(),
		info:  types.NewInfo(),
		state: map[string]int{},
		pkgs:  map[string]*types.Package{},
	}
	l.prog = &Program{Info: l.info, Importer: l}
	l.modPath, l.modRoot = findModule(abs)
	f := l.checkFiles("main", files)
	if f == nil || len(l.errs) > 0 {
		return nil, l.errs
	}
	return l.prog, nil
}

// Import implements types.Importer.
func (l *loader) Import(path string) (*types.Package, error) {
	if l.modPath != "" && (path == l.modPath || strings.HasPrefix(path, l.modPath+"/")) {
		return l.local(path)
	}
	return l.stub.Import(path)
}

func (l *loader) local(path string) (*types.Package, error) {
	switch l.state[path] {
	case 1:
		return nil, fmt.Errorf("import cycle through %s", path)
	case 2:
		return l.pkgs[path], nil
	}
	dir := filepath.Join(l.modRoot, strings.TrimPrefix(strings.TrimPrefix(path, l.modPath), "/"))
	files, err := listFiles(dir)
	if err != nil {
		return nil, err
	}
	l.state[path] = 1
	n := len(l.errs)
	l.checkFiles(path, files)
	l.state[path] = 2
	if len(l.errs) > n {
		return nil, fmt.Errorf("package %s has errors", path)
	}
	return l.pkgs[path], nil
}

// checkFiles parses and checks the files of one package.
func (l *loader) checkFiles(path string, files []string) *ast.File {
	var parsed []*ast.File
	bad := false
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			l.errs = append(l.errs, "fakego: "+err.Error())
			return nil
		}
		f, perrs := parser.ParseFile(src)
		for _, e := range perrs {
			l.errs = append(l.errs, fmt.Sprintf("%s:%v", name, e))
			bad = true
		}
		parsed = append(parsed, f)
	}
	if bad {
		return nil
	}
	merged, err := merge(parsed)
	if err != nil {
		l.errs = append(l.errs, fmt.Sprintf("%s: %v", path, err))
		return nil
	}
	label := path
	if len(files) > 0 {
		label = files[0]
		if len(files) > 1 {
			label = filepath.Dir(files[0])
		}
	}
	pkg, terrs := types.Check(path, merged, &types.Config{Importer: l, AllowNoBody: path != "main"}, l.info)
	for _, e := range terrs {
		l.errs = append(l.errs, fmt.Sprintf("%s:%v", label, e))
	}
	if len(terrs) > 0 {
		return nil
	}
	l.pkgs[path] = pkg
	l.prog.Files = append(l.prog.Files, merged)
	l.prog.Pkgs = append(l.prog.Pkgs, pkg)
	return merged
}

// merge joins the files of a package into one. Imports are file-scoped in Go
// but the checker has one file scope, so duplicate imports are dropped.
func merge(files []*ast.File) (*ast.File, error) {
	out := &ast.File{Package: files[0].Package, Name: files[0].Name}
	seen := map[string]bool{}
	for _, f := range files {
		if f.Name.Name != out.Name.Name {
			return nil, fmt.Errorf("found packages %s and %s", out.Name.Name, f.Name.Name)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != importTok {
				out.Decls = append(out.Decls, d)
				continue
			}
			cp := *gd
			cp.Specs = nil
			for _, s := range gd.Specs {
				is := s.(*ast.ImportSpec)
				key := is.Path.Value
				if is.Name != nil {
					key = is.Name.Name + " " + key
				}
				if !seen[key] {
					seen[key] = true
					cp.Specs = append(cp.Specs, s)
				}
			}
			if len(cp.Specs) > 0 {
				out.Decls = append(out.Decls, &cp)
			}
		}
	}
	return out, nil
}

func listFiles(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range ents {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, ext) && !strings.HasSuffix(n, "_test"+ext) {
			files = append(files, filepath.Join(dir, n))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no %s files in %s", ext, dir)
	}
	return files, nil
}

// findModule looks for go.mod in dir and its parents.
func findModule(dir string) (path, root string) {
	for d := dir; ; d = filepath.Dir(d) {
		if b, err := os.ReadFile(filepath.Join(d, "go.mod")); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "module ") {
					p := strings.TrimSpace(strings.TrimPrefix(line, "module "))
					if u, err := strconv.Unquote(p); err == nil {
						p = u
					}
					return p, d
				}
			}
		}
		if filepath.Dir(d) == d {
			return "", dir
		}
	}
}
