package launch

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// The gate of `kubetower mcp` and the audit view read one audit.Log: the one
// Run makes. A second log, handed to either, is one the gate never breaks or
// one the view never reads, and Settings › Audit then says kept while every
// read of `kubetower mcp` is refused (#486).
func TestTheMCPGateAndTheAuditViewShareOneLog(t *testing.T) {
	// mcpAuditLog is called once in the package, by Run.
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && calledName(call) == "mcpAuditLog" {
					calls = append(calls, fn.Name.Name+" at "+fset.Position(call.Pos()).String())
				}
				return true
			})
		}
	}
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "Run at ") {
		t.Fatalf("mcpAuditLog is called %d times (%q), want once, in Run", len(calls), calls)
	}

	// Run hands the variable it made to both.
	_, funcs := runSource(t)
	made := ""
	handed := map[string]string{}
	ast.Inspect(funcs["Run"].Body, func(n ast.Node) bool {
		if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 {
			if call, ok := assign.Rhs[0].(*ast.CallExpr); ok && calledName(call) == "mcpAuditLog" {
				if id, ok := assign.Lhs[0].(*ast.Ident); ok {
					made = id.Name
				}
			}
		}
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) > 0 {
			if name := calledName(call); name == "consoleOptions" || name == "mountRoutes" {
				handed[name] = "<not a variable>"
				if id, ok := call.Args[len(call.Args)-1].(*ast.Ident); ok {
					handed[name] = id.Name
				}
			}
		}
		return true
	})
	if made == "" {
		t.Fatal("Run does not keep mcpAuditLog's log in a variable")
	}
	for _, callee := range []string{"consoleOptions", "mountRoutes"} {
		if handed[callee] != made {
			t.Errorf("Run hands %s %q as its last argument, want %q, the log mcpAuditLog made", callee, handed[callee], made)
		}
	}

	// Each side takes the log it is handed, by the parameter's name.
	lastParam := func(fn *ast.FuncDecl) string {
		params := fn.Type.Params.List
		names := params[len(params)-1].Names
		return names[len(names)-1].Name
	}
	view, gate := "", ""
	ast.Inspect(funcs["consoleOptions"].Body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok {
			if id, ok := lit.Type.(*ast.Ident); ok && id.Name == "auditTrail" {
				for _, elt := range lit.Elts {
					if kv, ok := elt.(*ast.KeyValueExpr); ok {
						if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "mcp" {
							if v, ok := kv.Value.(*ast.Ident); ok {
								view = v.Name
							}
						}
					}
				}
			}
		}
		return true
	})
	ast.Inspect(funcs["mountRoutes"].Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) == 3 {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "New" {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "mcpgate" {
					if v, ok := call.Args[1].(*ast.Ident); ok {
						gate = v.Name
					}
				}
			}
		}
		return true
	})
	if want := lastParam(funcs["consoleOptions"]); view != want {
		t.Errorf("the audit view's log is %q, want consoleOptions' parameter %q", view, want)
	}
	if want := lastParam(funcs["mountRoutes"]); gate != want {
		t.Errorf("the MCP gate's log is %q, want mountRoutes' parameter %q", gate, want)
	}
}
