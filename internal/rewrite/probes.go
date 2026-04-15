package rewrite

import (
	"fmt"
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

const rogareRuntimeImportPath = "github.com/apg/rogare/runtime"
const rogareRuntimeAlias = "_rogareruntime"

// InjectProbes adds observation probes at function entry/exit for every
// exported function and method in the file. Each probe calls
// rogareruntime.Entry() on entry and defers rogareruntime.Exit() to capture
// return values.
func (r *Rewriter) InjectProbes(file *ast.File) {
	pkgName := ""
	if file.Name != nil {
		pkgName = file.Name.Name
	}

	needsImport := false

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}

		// Probe all functions, not just exported — we want full observation.
		receiver := ""
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			receiver = exprString(fn.Recv.List[0].Type)
		}

		entry, exit := makeProbeStmts(pkgName, receiver, fn.Name.Name, fn)
		fn.Body.List = append([]ast.Stmt{entry, exit}, fn.Body.List...)
		needsImport = true
	}

	if needsImport {
		addRuntimeImport(file)
	}
}

// makeProbeStmts creates:
//
//	_rogare_entry_id := rogareruntime.Entry("pkg", "recv", "name", param1, param2, ...)
//	defer rogareruntime.Exit(_rogare_entry_id, &ret1, &ret2, ...)
func makeProbeStmts(pkg, receiver, name string, fn *ast.FuncDecl) (ast.Stmt, ast.Stmt) {
	// Collect parameter names for the Entry call.
	var paramNames []string
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, ident := range field.Names {
				paramNames = append(paramNames, ident.Name)
			}
		}
	}

	// Build parameter list for Entry call: pkg, receiver, name, paramNames, params...
	entryArgs := []ast.Expr{
		makeStringLit(pkg),
		makeStringLit(receiver),
		makeStringLit(name),
		makeStringLit(strings.Join(paramNames, ",")),
	}

	// Add each parameter value as an argument.
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, ident := range field.Names {
				entryArgs = append(entryArgs, ast.NewIdent(ident.Name))
			}
		}
	}

	// _rogare_entry_id := rogareruntime.Entry(...)
	entryStmt := &ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent("_rogare_entry_id")},
		Tok: token.DEFINE,
		Rhs: []ast.Expr{
			&ast.CallExpr{
				Fun: &ast.SelectorExpr{
					X:   ast.NewIdent(rogareRuntimeAlias),
					Sel: ast.NewIdent("Entry"),
				},
				Args: entryArgs,
			},
		},
	}

	// Build return value references for Exit call.
	exitArgs := []ast.Expr{ast.NewIdent("_rogare_entry_id")}

	// For named returns, pass pointers. For unnamed, we can't capture them
	// without naming them — skip for now (v1 limitation).
	if fn.Type.Results != nil {
		for _, field := range fn.Type.Results.List {
			for _, ident := range field.Names {
				exitArgs = append(exitArgs, ast.NewIdent(ident.Name))
			}
		}
	}

	// defer rogareruntime.Exit(...)
	exitStmt := &ast.DeferStmt{
		Call: &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   ast.NewIdent(rogareRuntimeAlias),
				Sel: ast.NewIdent("Exit"),
			},
			Args: exitArgs,
		},
	}

	return entryStmt, exitStmt
}

func exprString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return "*" + exprString(e.X)
	case *ast.SelectorExpr:
		return exprString(e.X) + "." + e.Sel.Name
	default:
		return fmt.Sprintf("%T", expr)
	}
}

// addRuntimeImport adds the rogareruntime import with an alias to avoid
// name collisions.
func addRuntimeImport(file *ast.File) {
	importSpec := &ast.ImportSpec{
		Name: ast.NewIdent(rogareRuntimeAlias),
		Path: &ast.BasicLit{
			Kind:  token.STRING,
			Value: strconv.Quote(rogareRuntimeImportPath),
		},
	}

	// Find or create import declaration.
	var importDecl *ast.GenDecl
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if ok && gd.Tok == token.IMPORT {
			importDecl = gd
			break
		}
	}

	if importDecl != nil {
		importDecl.Specs = append(importDecl.Specs, importSpec)
	} else {
		importDecl = &ast.GenDecl{
			Tok:   token.IMPORT,
			Specs: []ast.Spec{importSpec},
		}
		file.Decls = append([]ast.Decl{importDecl}, file.Decls...)
	}
}
