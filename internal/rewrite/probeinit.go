package rewrite

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
)

// WriteProbeInit creates a _rogare_init.go file in the rewrite dir that
// initializes the observation runtime. It generates:
//
//	func init() {
//	    rogareruntime.Init("/path/to/.observe/logs")
//	}
//
//	func TestMain(m *testing.M) {
//	    code := m.Run()
//	    rogareruntime.Flush()
//	    os.Exit(code)
//	}
func WriteProbeInit(rewriteDir, pkgName, relDir string, isTest bool) error {
	home, _ := os.UserHomeDir()
	logDir := filepath.Join(home, ".observe", "logs")

	// Build the init function.
	initFn := &ast.FuncDecl{
		Name: ast.NewIdent("init"),
		Type: &ast.FuncType{},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.ExprStmt{
					X: &ast.CallExpr{
						Fun: &ast.SelectorExpr{
							X:   ast.NewIdent(rogareRuntimeAlias),
							Sel: ast.NewIdent("Init"),
						},
						Args: []ast.Expr{
							&ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(logDir)},
						},
					},
				},
			},
		},
	}

	file := &ast.File{
		Name: ast.NewIdent(pkgName),
		Decls: []ast.Decl{
			&ast.GenDecl{
				Tok: token.IMPORT,
				Specs: []ast.Spec{
					&ast.ImportSpec{
						Name: ast.NewIdent(rogareRuntimeAlias),
						Path: &ast.BasicLit{
							Kind:  token.STRING,
							Value: strconv.Quote(rogareRuntimeImportPath),
						},
					},
				},
			},
			initFn,
		},
	}

	destPath := filepath.Join(rewriteDir, relDir, "rogare_init_.go")
	fset := token.NewFileSet()
	return writeRewrittenFile(fset, file, destPath)
}
