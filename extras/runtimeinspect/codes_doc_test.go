package runtimeinspect

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// packageCodes is every Code* constant of this package's sources, by value.
func packageCodes(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, id := range vs.Names {
					if !strings.HasPrefix(id.Name, "Code") || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					codes[v] = id.Name
				}
			}
		}
	}
	return codes
}

// TestEveryCodeIsInTheDocs: each code the Runtime Inspector answers has its
// row in docs/EXTRAS.md, and that table names no code the package lacks.
func TestEveryCodeIsInTheDocs(t *testing.T) {
	codes := packageCodes(t)
	if len(codes) < 50 {
		t.Fatalf("only %d codes found: the parse is wrong", len(codes))
	}
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "EXTRAS.md"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("docs/EXTRAS.md is not in this tree (the image's build context excludes docs), so it is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	const heading = "### Every answer the Runtime Inspector refuses with"
	_, table, found := strings.Cut(string(doc), heading)
	if !found {
		t.Fatalf("docs/EXTRAS.md has no %q", heading)
	}
	table, _, _ = strings.Cut(table, "\n## ")
	rows := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z0-9_]+)` \\| [0-9]{3} \\|").FindAllStringSubmatch(table, -1) {
		rows[m[1]] = true
	}
	for code, name := range codes {
		if !rows[code] {
			t.Errorf("%s (%q) has no row in docs/EXTRAS.md", name, code)
		}
	}
	for code := range rows {
		if _, ok := codes[code]; !ok {
			t.Errorf("docs/EXTRAS.md has a row for %q, which this package does not answer", code)
		}
	}
}
