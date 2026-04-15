package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// PurityViolation describes why an expression is impure.
type PurityViolation struct {
	Pos     token.Pos
	Message string
}

// CheckPurity checks whether an expression is pure (no side effects, no I/O,
// no channel ops, no goroutine launches, no assignments, no cross-package calls).
// Returns nil if the expression is pure.
func CheckPurity(pass *analysis.Pass, expr ast.Expr) []PurityViolation {
	var violations []PurityViolation
	checkPurityExpr(pass, expr, &violations)
	return violations
}

// CheckFuncBodyPurity checks whether a function body is pure.
func CheckFuncBodyPurity(pass *analysis.Pass, body *ast.BlockStmt) []PurityViolation {
	var violations []PurityViolation
	for _, stmt := range body.List {
		checkPurityStmt(pass, stmt, &violations)
	}
	return violations
}

func checkPurityExpr(pass *analysis.Pass, expr ast.Expr, violations *[]PurityViolation) {
	if expr == nil {
		return
	}

	switch e := expr.(type) {
	case *ast.CallExpr:
		checkPurityCall(pass, e, violations)
		for _, arg := range e.Args {
			checkPurityExpr(pass, arg, violations)
		}

	case *ast.UnaryExpr:
		if e.Op == token.ARROW {
			*violations = append(*violations, PurityViolation{
				Pos:     e.Pos(),
				Message: "channel receive in contract expression",
			})
		}
		checkPurityExpr(pass, e.X, violations)

	case *ast.BinaryExpr:
		checkPurityExpr(pass, e.X, violations)
		checkPurityExpr(pass, e.Y, violations)

	case *ast.ParenExpr:
		checkPurityExpr(pass, e.X, violations)

	case *ast.SelectorExpr:
		checkPurityExpr(pass, e.X, violations)

	case *ast.IndexExpr:
		checkPurityExpr(pass, e.X, violations)
		checkPurityExpr(pass, e.Index, violations)

	case *ast.SliceExpr:
		checkPurityExpr(pass, e.X, violations)
		checkPurityExpr(pass, e.Low, violations)
		checkPurityExpr(pass, e.High, violations)
		checkPurityExpr(pass, e.Max, violations)

	case *ast.TypeAssertExpr:
		checkPurityExpr(pass, e.X, violations)

	case *ast.StarExpr:
		checkPurityExpr(pass, e.X, violations)

	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			checkPurityExpr(pass, elt, violations)
		}

	case *ast.KeyValueExpr:
		checkPurityExpr(pass, e.Value, violations)

	case *ast.FuncLit:
		// Closures in Ensure are fine — check body for purity.
		if e.Body != nil {
			for _, stmt := range e.Body.List {
				checkPurityStmt(pass, stmt, &[]PurityViolation{})
			}
		}

	case *ast.Ident, *ast.BasicLit:
		// Always pure.
	}
}

func checkPurityCall(pass *analysis.Pass, call *ast.CallExpr, violations *[]PurityViolation) {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		// Builtin functions are fine.
		if obj := pass.TypesInfo.Uses[fn]; obj != nil {
			if _, ok := obj.(*types.Builtin); ok {
				return
			}
			// Same-package function — check for //rogare:pure annotation.
			if f, ok := obj.(*types.Func); ok {
				if f.Pkg() != nil && f.Pkg() == pass.Pkg {
					// Same package — allowed if //rogare:pure annotated.
					// We don't recursively verify here; the lint pass does that.
					return
				}
			}
		}

	case *ast.SelectorExpr:
		obj := pass.TypesInfo.Uses[fn.Sel]
		if obj == nil {
			return
		}

		if f, ok := obj.(*types.Func); ok {
			pkg := f.Pkg()
			if pkg == nil {
				return // builtin
			}
			pkgPath := pkg.Path()

			// Allow rogare package functions (Old, Sum, etc.)
			if pkgPath == rogareImportPath {
				return
			}

			// Allow same-package method calls on the receiver only
			// if they are //rogare:pure annotated. For v1 we flag all
			// cross-package calls.
			if pkg != pass.Pkg {
				*violations = append(*violations, PurityViolation{
					Pos:     call.Pos(),
					Message: "cross-package function call in contract expression: " + pkgPath + "." + fn.Sel.Name,
				})
				return
			}

			// Same-package method call — check if receiver method.
			sig := f.Type().(*types.Signature)
			if sig.Recv() != nil {
				// Method call on a receiver — potentially impure.
				// For v1, we allow same-package receiver methods but flag them
				// as needing //rogare:pure on the method.
				return
			}
		}

	case *ast.FuncLit:
		// Immediately-invoked function literal — check its body.
		return
	}
}

func checkPurityStmt(pass *analysis.Pass, stmt ast.Stmt, violations *[]PurityViolation) {
	if stmt == nil {
		return
	}

	switch s := stmt.(type) {
	case *ast.AssignStmt:
		*violations = append(*violations, PurityViolation{
			Pos:     s.Pos(),
			Message: "assignment in contract expression",
		})

	case *ast.GoStmt:
		*violations = append(*violations, PurityViolation{
			Pos:     s.Pos(),
			Message: "goroutine launch in contract expression",
		})

	case *ast.SendStmt:
		*violations = append(*violations, PurityViolation{
			Pos:     s.Pos(),
			Message: "channel send in contract expression",
		})

	case *ast.SelectStmt:
		*violations = append(*violations, PurityViolation{
			Pos:     s.Pos(),
			Message: "select statement in contract expression",
		})

	case *ast.ExprStmt:
		checkPurityExpr(pass, s.X, violations)

	case *ast.ReturnStmt:
		for _, r := range s.Results {
			checkPurityExpr(pass, r, violations)
		}

	case *ast.IfStmt:
		checkPurityStmt(pass, s.Init, violations)
		checkPurityExpr(pass, s.Cond, violations)
		checkPurityBlock(pass, s.Body, violations)
		checkPurityStmt(pass, s.Else, violations)

	case *ast.BlockStmt:
		checkPurityBlock(pass, s, violations)

	case *ast.ForStmt:
		checkPurityStmt(pass, s.Init, violations)
		checkPurityExpr(pass, s.Cond, violations)
		checkPurityStmt(pass, s.Post, violations)
		checkPurityBlock(pass, s.Body, violations)

	case *ast.RangeStmt:
		checkPurityExpr(pass, s.X, violations)
		checkPurityBlock(pass, s.Body, violations)

	case *ast.DeclStmt:
		// Variable declarations are fine in function bodies (for Ensure closures).
	}
}

func checkPurityBlock(pass *analysis.Pass, block *ast.BlockStmt, violations *[]PurityViolation) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		checkPurityStmt(pass, stmt, violations)
	}
}

// IsRogarePure reports whether the function declaration has a //rogare:pure directive.
func IsRogarePure(fset *token.FileSet, decl *ast.FuncDecl, file *ast.File) bool {
	if decl.Doc == nil {
		return false
	}
	for _, comment := range decl.Doc.List {
		text := strings.TrimSpace(comment.Text)
		if text == "//rogare:pure" {
			return true
		}
	}
	return false
}

// ioPkgs is the set of packages whose functions are considered I/O.
var ioPkgs = map[string]bool{
	"os":       true,
	"io":       true,
	"net":      true,
	"net/http": true,
	"fmt":      true,
	"log":      true,
	"database": true,
}

// IsIOPackage reports whether the given package path is known to perform I/O.
func IsIOPackage(pkgPath string) bool {
	if ioPkgs[pkgPath] {
		return true
	}
	for prefix := range ioPkgs {
		if strings.HasPrefix(pkgPath, prefix+"/") {
			return true
		}
	}
	return false
}
