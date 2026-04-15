package sat

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// parseExpr parses a Go expression and returns its AST with type info.
func parseExpr(t *testing.T, expr string) (ast.Expr, *types.Info) {
	t.Helper()

	// Wrap in a function to get a valid Go file.
	src := `package p
var x, y, z int
var a, b bool
func f() bool { return ` + expr + ` }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "test.go", src, 0)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Uses:  make(map[*ast.Ident]types.Object),
		Defs:  make(map[*ast.Ident]types.Object),
	}

	conf := types.Config{}
	_, err = conf.Check("p", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatalf("type check error: %v", err)
	}

	// Find the return expression.
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "f" {
			continue
		}
		ret := fn.Body.List[0].(*ast.ReturnStmt)
		return ret.Results[0], info
	}
	t.Fatal("could not find expression")
	return nil, nil
}

func TestSatisfiable(t *testing.T) {
	tests := []struct {
		name string
		expr string
	}{
		{"simple comparison", "x > 0"},
		{"two vars", "x > 0 && y > 0"},
		{"range", "x > 0 && x < 100"},
		{"equality and compatible bound", "x == 5 && y > 0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expr, info := parseExpr(t, tt.expr)
			result := Check(expr, info)
			if result.Status != Satisfiable {
				t.Errorf("expected Satisfiable, got %v: %s", result.Status, result.Message)
			}
		})
	}
}

func TestUnsatisfiable(t *testing.T) {
	tests := []struct {
		name string
		expr string
	}{
		{"conflicting bounds", "x > 10 && x < 5"},
		{"conflicting equalities", "x == 5 && x == 6"},
		{"equality vs bound", "x == 3 && x > 10"},
		{"literal false", "false"},
		{"boolean contradiction", "a && !a"},
		{"equal bounds strict", "x > 5 && x < 5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expr, info := parseExpr(t, tt.expr)
			result := Check(expr, info)
			if result.Status != Unsatisfiable {
				t.Errorf("expected Unsatisfiable, got %v: %s", result.Status, result.Message)
			}
		})
	}
}

func TestTautological(t *testing.T) {
	tests := []struct {
		name string
		expr string
	}{
		{"literal true", "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expr, info := parseExpr(t, tt.expr)
			result := Check(expr, info)
			if result.Status != Tautological {
				t.Errorf("expected Tautological, got %v: %s", result.Status, result.Message)
			}
		})
	}
}
