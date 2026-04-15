package rewrite

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// InjectInvariants modifies methods on types that have Invariant() or
// CriticalInvariant() methods. For each such method (excluding the invariant
// methods themselves), it inserts a check at entry and a deferred check at exit.
func (r *Rewriter) InjectInvariants(file *ast.File) {
	// Find types with invariant methods.
	invariantTypes := r.findInvariantTypes(file)
	if len(invariantTypes) == 0 {
		return
	}

	// For each method on an invariant type, inject checks.
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv == nil || len(fn.Recv.List) == 0 {
			continue
		}

		// Skip invariant methods themselves.
		if fn.Name.Name == "Invariant" || fn.Name.Name == "CriticalInvariant" {
			continue
		}

		recvType := r.resolveReceiverTypeName(fn.Recv.List[0].Type)
		if recvType == "" {
			continue
		}

		inv, ok := invariantTypes[recvType]
		if !ok {
			continue
		}

		recvName := receiverVarName(fn)
		if recvName == "" {
			continue
		}

		r.injectInvariantChecks(fn, recvName, inv)
	}
}

type invariantInfo struct {
	hasInvariant         bool
	hasCriticalInvariant bool
}

func (r *Rewriter) findInvariantTypes(file *ast.File) map[string]invariantInfo {
	result := make(map[string]invariantInfo)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
			continue
		}

		if fn.Name.Name != "Invariant" && fn.Name.Name != "CriticalInvariant" {
			continue
		}

		recvType := r.resolveReceiverTypeName(fn.Recv.List[0].Type)
		if recvType == "" {
			continue
		}

		info := result[recvType]
		if fn.Name.Name == "Invariant" {
			info.hasInvariant = true
		} else {
			info.hasCriticalInvariant = true
		}
		result[recvType] = info
	}

	return result
}

func (r *Rewriter) resolveReceiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return r.resolveReceiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		if ident, ok := t.X.(*ast.Ident); ok {
			return ident.Name
		}
	case *ast.IndexListExpr:
		if ident, ok := t.X.(*ast.Ident); ok {
			return ident.Name
		}
	}
	return ""
}

func receiverVarName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	names := fn.Recv.List[0].Names
	if len(names) == 0 {
		return ""
	}
	return names[0].Name
}

func (r *Rewriter) injectInvariantChecks(fn *ast.FuncDecl, recvName string, inv invariantInfo) {
	var prepend []ast.Stmt

	pos := r.fset.Position(fn.Pos())
	loc := fmt.Sprintf("%s:%d", pos.Filename, pos.Line)

	// For non-production builds, check both invariant types.
	// For production builds, only check CriticalInvariant.
	if inv.hasInvariant && r.target != TargetProduction {
		msg := fmt.Sprintf("rogare: Invariant failed at entry of %s at %s", fn.Name.Name, loc)
		prepend = append(prepend, makeInvariantCheck(recvName, "Invariant", msg))
		prepend = append(prepend, makeDeferInvariantCheck(recvName, "Invariant",
			fmt.Sprintf("rogare: Invariant failed at exit of %s at %s", fn.Name.Name, loc)))
	}

	if inv.hasCriticalInvariant {
		msg := fmt.Sprintf("rogare: CriticalInvariant failed at entry of %s at %s", fn.Name.Name, loc)
		prepend = append(prepend, makeInvariantCheck(recvName, "CriticalInvariant", msg))
		prepend = append(prepend, makeDeferInvariantCheck(recvName, "CriticalInvariant",
			fmt.Sprintf("rogare: CriticalInvariant failed at exit of %s at %s", fn.Name.Name, loc)))
	}

	fn.Body.List = append(prepend, fn.Body.List...)
}

// makeInvariantCheck creates: if !recv.Invariant() { panic(msg) }
func makeInvariantCheck(recvName, methodName, msg string) *ast.IfStmt {
	return &ast.IfStmt{
		Cond: &ast.UnaryExpr{
			Op: token.NOT,
			X: &ast.CallExpr{
				Fun: &ast.SelectorExpr{
					X:   ast.NewIdent(recvName),
					Sel: ast.NewIdent(methodName),
				},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.ExprStmt{
					X: &ast.CallExpr{
						Fun:  ast.NewIdent("panic"),
						Args: []ast.Expr{makeStringLit(msg)},
					},
				},
			},
		},
	}
}

// makeDeferInvariantCheck creates: defer func() { if !recv.Invariant() { panic(msg) } }()
func makeDeferInvariantCheck(recvName, methodName, msg string) *ast.DeferStmt {
	return &ast.DeferStmt{
		Call: &ast.CallExpr{
			Fun: &ast.FuncLit{
				Type: &ast.FuncType{},
				Body: &ast.BlockStmt{
					List: []ast.Stmt{
						makeInvariantCheck(recvName, methodName, msg),
					},
				},
			},
		},
	}
}

// isErrorType checks if a type implements the error interface.
func isErrorType(t types.Type) bool {
	if t == nil {
		return false
	}
	errIface := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	return types.Implements(t, errIface) ||
		types.Implements(types.NewPointer(t), errIface)
}
