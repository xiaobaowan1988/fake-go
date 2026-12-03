package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadMultiPackage(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"go.mod":      "module ex.com/m\n",
		"main.fg":     "package main\nimport (\"fmt\"; \"ex.com/m/a\")\nfunc main() { fmt.Println(a.F(), g()) }\n",
		"g.fg":        "package main\nimport \"fmt\"\nfunc g() string { return fmt.Sprint(1) }\n",
		"a/a.fg":      "package a\nimport \"ex.com/m/b\"\nfunc F() int { return b.X }\n",
		"b/b.fg":      "package b\nvar X = 3\n",
		"b/b_test.fg": "package b\nfunc broken( {",
	})
	prog, errs := Load(root)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	var names []string
	for _, p := range prog.Pkgs {
		names = append(names, p.Path)
	}
	if got := strings.Join(names, ","); got != "ex.com/m/b,ex.com/m/a,main" {
		t.Errorf("package order = %s", got)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"unexported": {map[string]string{
			"go.mod": "module ex.com/m\n", "a/a.fg": "package a\nfunc f() {}\n",
			"main.fg": "package main\nimport \"ex.com/m/a\"\nfunc main() { a.f() }\n"}, "f"},
		"cycle": {map[string]string{
			"go.mod": "module ex.com/m\n", "a/a.fg": "package a\nimport \"ex.com/m/b\"\nvar _ = b.X\n",
			"b/b.fg":  "package b\nimport \"ex.com/m/a\"\nvar X = a.Y\n",
			"main.fg": "package main\nimport \"ex.com/m/a\"\nvar _ = a.Y\nfunc main() {}\n"}, "cycle"},
		"mixed names": {map[string]string{
			"x.fg": "package main\nfunc main() {}\n", "y.fg": "package other\n"}, "found packages"},
		"dep type error": {map[string]string{
			"go.mod": "module ex.com/m\n", "a/a.fg": "package a\nvar X int = \"s\"\n",
			"main.fg": "package main\nimport \"ex.com/m/a\"\nvar _ = a.X\nfunc main() {}\n"}, "a.fg"},
	}
	for name, tc := range cases {
		root := t.TempDir()
		write(t, root, tc.files)
		_, errs := Load(root)
		if len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors = %q, want mention of %q", name, errs, tc.want)
		}
	}
}

// Errors in a multi-file package name the file they are in, also inside the
// "other declaration" part of a message.
func TestErrorsNameTheirFile(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"go.mod": "module ex.com/m\n",
		"a.fg":   "package main\nfunc main() { helper() }\nfunc dup() {}\n",
		"b.fg":   "package main\nfunc helper() { var x int = \"s\"; _ = x }\nfunc dup() {}\n",
	})
	_, errs := Load(root)
	all := strings.Join(errs, "\n")
	for _, want := range []string{
		"b.fg:2:",
		"b.fg:3:6: dup redeclared",
		"other declaration of dup at " + filepath.Join(root, "a.fg") + ":3:6",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "a.fg:2") {
		t.Errorf("error attributed to the wrong file:\n%s", all)
	}
}
