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
		f, perrs := parser.ParseFileAt(src, len(parsed)*lineSpan)
		for _, e := range perrs {
			l.errs = append(l.errs, formatErr(files, name, e.Pos, e.Msg))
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
	pkg, terrs := types.Check(path, merged, &types.Config{Importer: l, AllowNoBody: path != "main"}, l.info)
	for _, e := range terrs {
		l.errs = append(l.errs, formatErr(files, files[0], e.Pos, e.Msg))
	}
	if len(terrs) > 0 {
		return nil
	}
	l.pkgs[path] = pkg
	l.prog.Files = append(l.prog.Files, merged)
	l.prog.Pkgs = append(l.prog.Pkgs, pkg)
	return merged
}

// Each file of a package is parsed with its own range of line numbers
// (file i starts at line i*lineSpan+1), so a position in the merged package
// says which file it is in. formatErr turns such a position back into
// "file:line:col: message".
const lineSpan = 1 << 20

func formatErr(files []string, dflt string, pos token.Pos, msg string) string {
	name, line := dflt, pos.Line
	if i := pos.Line / lineSpan; i < len(files) {
		name, line = files[i], pos.Line%lineSpan
	}
	return fmt.Sprintf("%s:%d:%d: %s", name, line, pos.Col, fixPositions(files, msg))
}

// fixPositions rewrites positions of the form "at L:C" inside a message.
func fixPositions(files []string, msg string) string {
	var b strings.Builder
	for i := 0; i < len(msg); {
		if strings.HasPrefix(msg[i:], "at ") {
			j := i + 3
			k := j
			for k < len(msg) && msg[k] >= '0' && msg[k] <= '9' {
				k++
			}
			if k > j && k < len(msg) && msg[k] == ':' {
				m := k + 1
				for m < len(msg) && msg[m] >= '0' && msg[m] <= '9' {
					m++
				}
				if m > k+1 {
					line, _ := strconv.Atoi(msg[j:k])
					if n := line / lineSpan; n < len(files) && len(files) > 1 {
						b.WriteString("at " + files[n] + ":" + strconv.Itoa(line%lineSpan) + msg[k:m])
						i = m
						continue
					}
				}
			}
		}
		b.WriteByte(msg[i])
		i++
	}
	return b.String()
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
