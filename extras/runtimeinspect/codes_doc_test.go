package runtimeinspect

import (
	"errors"
	"fmt"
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

// packageCodes is every Code* constant of this package's sources, by value. A
// value is a string literal, another constant of this package, or a constant
// of a package of this module (`extension.CodeListForbidden`); any other value
// fails the test rather than pass unseen.
func packageCodes(t *testing.T) map[string]string {
	t.Helper()
	own := stringConsts(t, ".")
	codes := map[string]string{}
	for name, v := range own.values {
		if !strings.HasPrefix(name, "Code") {
			continue
		}
		code, err := own.resolve(t, v, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		codes[code] = name
	}
	return codes
}

// constFile is one package's string constants, and its files' imports by name.
type constFile struct {
	dir     string
	values  map[string]ast.Expr
	imports map[string]string // local name -> import path
	others  map[string]*constFile
}

const modulePath = "github.com/thonicdev/kubetower/"

func stringConsts(t *testing.T, dir string) *constFile {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	c := &constFile{dir: dir, values: map[string]ast.Expr{}, imports: map[string]string{}, others: map[string]*constFile{}}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			local := path[strings.LastIndex(path, "/")+1:]
			if imp.Name != nil {
				local = imp.Name.Name
			}
			c.imports[local] = path
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, id := range vs.Names {
					if i < len(vs.Values) {
						c.values[id.Name] = vs.Values[i]
					}
				}
			}
		}
	}
	return c
}

// resolve reads a constant's value down to its string literal.
func (c *constFile) resolve(t *testing.T, v ast.Expr, seen map[string]bool) (string, error) {
	switch e := v.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", fmt.Errorf("a %s, not a string", e.Kind)
		}
		return strconv.Unquote(e.Value)
	case *ast.Ident:
		if seen == nil {
			seen = map[string]bool{}
		}
		key := c.dir + "." + e.Name
		next, ok := c.values[e.Name]
		if !ok || seen[key] {
			return "", fmt.Errorf("%s is not a constant this test can read", e.Name)
		}
		seen[key] = true
		return c.resolve(t, next, seen)
	case *ast.SelectorExpr:
		pkg, ok := e.X.(*ast.Ident)
		if !ok {
			return "", fmt.Errorf("a selector on a %T, which this test cannot read", e.X)
		}
		path := c.imports[pkg.Name]
		if !strings.HasPrefix(path, modulePath) {
			return "", fmt.Errorf("%s.%s is outside this module", pkg.Name, e.Sel.Name)
		}
		other, ok := c.others[path]
		if !ok {
			other = stringConsts(t, filepath.Join("..", "..", filepath.FromSlash(strings.TrimPrefix(path, modulePath))))
			c.others[path] = other
		}
		return other.resolve(t, e.Sel, seen)
	}
	return "", fmt.Errorf("a %T, which this test cannot read", v)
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
