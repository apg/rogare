// Package rewrite implements AST-level source rewriting for rogare.
// It transforms contract call sites into enforcement code (panics) or strips
// them entirely, depending on the build target.
package rewrite

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"golang.org/x/tools/go/ast/astutil"
)

// Target determines how contracts are rewritten.
type Target int

const (
	TargetDevelopment Target = iota
	TargetTest
	TargetCI
	TargetProduction
)

const rogareImportPath = "github.com/apg/rogare"

// Rewriter transforms a parsed Go file's contract call sites.
type Rewriter struct {
	fset   *token.FileSet
	info   *types.Info
	target Target
}

// New creates a new Rewriter.
func New(fset *token.FileSet, info *types.Info, target Target) *Rewriter {
	return &Rewriter{
		fset:   fset,
		info:   info,
		target: target,
	}
}

// RewriteFile rewrites all contract call sites in the file. It modifies
// the AST in place and returns it.
func (r *Rewriter) RewriteFile(file *ast.File) *ast.File {
	// Process each function declaration.
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		r.rewriteFunc(fn)
	}

	// Remove rogare import — all call sites have been rewritten (enforced or stripped).
	if !r.hasRogareCallSites(file) {
		astutil.DeleteImport(r.fset, file, rogareImportPath)
	}

	return file
}

func (r *Rewriter) rewriteFunc(fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}

	// First pass: collect Old() capture sites for Ensure closures.
	oldCaptures := r.collectOldCaptures(fn.Body)

	// Rewrite the function body statements.
	fn.Body.List = r.rewriteStmts(fn, fn.Body.List, oldCaptures)
}

// rewriteStmts processes a list of statements, rewriting contract calls.
func (r *Rewriter) rewriteStmts(fn *ast.FuncDecl, stmts []ast.Stmt, oldCaptures []oldCapture) []ast.Stmt {
	var result []ast.Stmt
	oldIdx := 0

	for _, stmt := range stmts {
		exprStmt, ok := stmt.(*ast.ExprStmt)
		if !ok {
			result = append(result, stmt)
			continue
		}

		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok {
			result = append(result, stmt)
			continue
		}

		kind, isContract := r.identifyContractCall(call)
		if !isContract {
			result = append(result, stmt)
			continue
		}

		switch {
		case r.target == TargetProduction && !kind.IsCritical():
			// Strip non-critical contracts in production.
			continue

		default:
			// Enforce the contract.
			rewritten := r.enforceContract(fn, call, kind, oldCaptures, &oldIdx)
			result = append(result, rewritten...)
		}
	}

	return result
}

// contractKind mirrors analysis.ContractKind but is local to avoid circular deps.
type contractKind int

const (
	ckRequire contractKind = iota
	ckEnsure
	ckAssert
	ckCriticalRequire
	ckCriticalEnsure
)

func (k contractKind) IsCritical() bool {
	return k == ckCriticalRequire || k == ckCriticalEnsure
}

func (k contractKind) String() string {
	switch k {
	case ckRequire:
		return "Require"
	case ckEnsure:
		return "Ensure"
	case ckAssert:
		return "Assert"
	case ckCriticalRequire:
		return "CriticalRequire"
	case ckCriticalEnsure:
		return "CriticalEnsure"
	default:
		return "Unknown"
	}
}

var ckMap = map[string]contractKind{
	"Require":         ckRequire,
	"Ensure":          ckEnsure,
	"Assert":          ckAssert,
	"CriticalRequire": ckCriticalRequire,
	"CriticalEnsure":  ckCriticalEnsure,
}

func (r *Rewriter) identifyContractCall(call *ast.CallExpr) (contractKind, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return 0, false
	}

	kind, ok := ckMap[sel.Sel.Name]
	if !ok {
		return 0, false
	}

	// Try to verify via type info first.
	if r.info != nil && r.info.Uses != nil {
		obj := r.info.Uses[sel.Sel]
		if obj != nil {
			fn, ok := obj.(*types.Func)
			if !ok {
				return 0, false
			}
			if fn.Pkg() == nil || fn.Pkg().Path() != rogareImportPath {
				return 0, false
			}
			return kind, true
		}
	}

	// Fallback: match by identifier name when type info is unavailable
	// (e.g., in unit tests without a full importer).
	if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == "rogare" {
		return kind, true
	}

	return 0, false
}

func (r *Rewriter) enforceContract(fn *ast.FuncDecl, call *ast.CallExpr, kind contractKind, oldCaptures []oldCapture, oldIdx *int) []ast.Stmt {
	pos := r.fset.Position(call.Pos())
	loc := fmt.Sprintf("%s:%d", pos.Filename, pos.Line)

	// Extract contract name if present.
	contractName := ""
	if len(call.Args) >= 2 {
		if lit, ok := call.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			contractName = lit.Value[1 : len(lit.Value)-1]
		}
	}

	label := kind.String()
	if contractName != "" {
		label += " [" + contractName + "]"
	}

	switch kind {
	case ckRequire, ckCriticalRequire, ckAssert:
		if len(call.Args) == 0 {
			return nil
		}
		cond := call.Args[0]
		return []ast.Stmt{makeIfPanic(cond, fmt.Sprintf("rogare: %s failed at %s", label, loc))}

	case ckEnsure, ckCriticalEnsure:
		if len(call.Args) == 0 {
			return nil
		}
		// The first argument is a func() bool.
		fnArg := call.Args[0]

		// Insert Old captures before the defer.
		var stmts []ast.Stmt
		for *oldIdx < len(oldCaptures) {
			oc := oldCaptures[*oldIdx]
			stmts = append(stmts, makeOldCapture(oc))
			*oldIdx++
		}

		// Create: defer func() { if !fn() { panic("...") } }()
		deferStmt := makeDeferEnsure(fnArg, fmt.Sprintf("rogare: %s failed at %s", label, loc))
		stmts = append(stmts, deferStmt)
		return stmts
	}

	return nil
}

// makeIfPanic creates: if !(cond) { panic(msg) }
func makeIfPanic(cond ast.Expr, msg string) *ast.IfStmt {
	return &ast.IfStmt{
		Cond: &ast.UnaryExpr{
			Op: token.NOT,
			X: &ast.ParenExpr{
				X: cond,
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

// makeDeferEnsure creates: defer func() { if !fn() { panic(msg) } }()
func makeDeferEnsure(fnExpr ast.Expr, msg string) *ast.DeferStmt {
	return &ast.DeferStmt{
		Call: &ast.CallExpr{
			Fun: &ast.FuncLit{
				Type: &ast.FuncType{},
				Body: &ast.BlockStmt{
					List: []ast.Stmt{
						&ast.IfStmt{
							Cond: &ast.UnaryExpr{
								Op: token.NOT,
								X: &ast.CallExpr{
									Fun: fnExpr,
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
						},
					},
				},
			},
		},
	}
}

func makeStringLit(s string) *ast.BasicLit {
	return &ast.BasicLit{
		Kind:  token.STRING,
		Value: strconv.Quote(s),
	}
}

// oldCapture represents a rogare.Old(expr) call that needs to be captured
// at function entry.
type oldCapture struct {
	varName string   // generated variable name: _rogare_old_0, etc.
	expr    ast.Expr // the expression to capture
	call    *ast.CallExpr
}

// collectOldCaptures finds all rogare.Old() calls in the function body and
// assigns each a capture variable.
func (r *Rewriter) collectOldCaptures(body *ast.BlockStmt) []oldCapture {
	var captures []oldCapture
	counter := 0

	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		// Check for rogare.Old or just Old (if imported with dot).
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name != "Old" {
			return true
		}

		isNego := false
		if r.info != nil && r.info.Uses != nil {
			obj := r.info.Uses[sel.Sel]
			if obj != nil {
				fn, ok := obj.(*types.Func)
				if ok && fn.Pkg() != nil && fn.Pkg().Path() == rogareImportPath {
					isNego = true
				}
			}
		}
		// Fallback: match by identifier name.
		if !isNego {
			if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == "rogare" {
				isNego = true
			}
		}
		if !isNego {
			return true
		}

		if len(call.Args) > 0 {
			varName := fmt.Sprintf("_rogare_old_%d", counter)
			captures = append(captures, oldCapture{
				varName: varName,
				expr:    call.Args[0],
				call:    call,
			})
			counter++
		}

		return true
	})

	// Replace Old() call sites with the capture variable references.
	for _, oc := range captures {
		replaceOldCallSite(body, oc)
	}

	return captures
}

// replaceOldCallSite replaces a rogare.Old(expr) call with the capture variable.
func replaceOldCallSite(node ast.Node, oc oldCapture) {
	astutil.Apply(node, func(c *astutil.Cursor) bool {
		if c.Node() == oc.call {
			c.Replace(ast.NewIdent(oc.varName))
			return false
		}
		return true
	}, nil)
}

// makeOldCapture creates: _rogare_old_N := expr
func makeOldCapture(oc oldCapture) *ast.AssignStmt {
	return &ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent(oc.varName)},
		Tok: token.DEFINE,
		Rhs: []ast.Expr{oc.expr},
	}
}

func (r *Rewriter) hasRogareCallSites(file *ast.File) bool {
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if _, isContract := r.identifyContractCall(call); isContract {
			found = true
			return false
		}
		return true
	})
	return found
}
