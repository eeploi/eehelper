package repo

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestImports: every Go file outside vendor imports only the standard
// library, this module and the two modules D-6 allows. Only internal/program
// imports os/exec, outside tests.
func TestImports(t *testing.T) {
	dir := root(t)
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(string(mod), "\n")
	module, ok := strings.CutPrefix(first, "module ")
	if !ok {
		t.Fatalf("go.mod starts with %q", first)
	}
	// D-6: only golang.org/x/crypto and golang.org/x/sys.
	allowed := []string{module, "golang.org/x/crypto", "golang.org/x/sys"}
	files := 0
	err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if name := e.Name(); path != dir && (name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		files++
		rel, _ := filepath.Rel(dir, path)
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if !standard(p) && !under(p, allowed) {
				t.Errorf("%s imports %s, which D-6 doesn't allow", rel, p)
			}
			// D-19: programs start only through internal/program.
			if p == "os/exec" && !strings.HasSuffix(rel, "_test.go") && filepath.Dir(rel) != filepath.Join("internal", "program") {
				t.Errorf("%s imports os/exec: programs start only through internal/program", rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no Go files found")
	}
}

// standard reports whether p is in the standard library: no dot in its first
// element.
func standard(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return !strings.Contains(first, ".")
}

// under reports whether p is one of the modules, or in one.
func under(p string, modules []string) bool {
	for _, m := range modules {
		if p == m || strings.HasPrefix(p, m+"/") {
			return true
		}
	}
	return false
}
