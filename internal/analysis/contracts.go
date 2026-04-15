// Package analysis provides static analyzers for rogare contract detection.
package analysis

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// ContractKind identifies the type of contract primitive.
type ContractKind int

const (
	KindRequire ContractKind = iota
	KindEnsure
	KindAssert
	KindCriticalRequire
	KindCriticalEnsure
)

func (k ContractKind) String() string {
	switch k {
	case KindRequire:
		return "Require"
	case KindEnsure:
		return "Ensure"
	case KindAssert:
		return "Assert"
	case KindCriticalRequire:
		return "CriticalRequire"
	case KindCriticalEnsure:
		return "CriticalEnsure"
	default:
		return "Unknown"
	}
}

// IsCritical reports whether the contract kind is a critical variant.
func (k ContractKind) IsCritical() bool {
	return k == KindCriticalRequire || k == KindCriticalEnsure
}

// ContractSite represents a single contract call site found in source.
type ContractSite struct {
	Pos      token.Pos
	Kind     ContractKind
	Name     string         // from optional second argument, empty if unnamed
	Expr     ast.Expr       // the condition expression (first argument)
	FuncDecl *ast.FuncDecl  // enclosing function, nil if not in a function
	File     *ast.File
	Call     *ast.CallExpr
}

const rogareImportPath = "github.com/apg/rogare"

var kindMap = map[string]ContractKind{
	"Require":         KindRequire,
	"Ensure":          KindEnsure,
	"Assert":          KindAssert,
	"CriticalRequire": KindCriticalRequire,
	"CriticalEnsure":  KindCriticalEnsure,
}

// ContractAnalyzer finds all rogare contract call sites in a package.
var ContractAnalyzer = &analysis.Analyzer{
	Name:     "rogarecontracts",
	Doc:      "finds rogare contract call sites",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      runContractAnalyzer,
	ResultType: resultType((*ContractResult)(nil)),
}

// ContractResult holds the output of the contract analyzer.
type ContractResult struct {
	Sites []ContractSite
}

func runContractAnalyzer(pass *analysis.Pass) (interface{}, error) {
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)

	var result ContractResult
	var currentFunc *ast.FuncDecl
	var currentFile *ast.File

	// Track which file and function we're inside.
	nodeFilter := []ast.Node{
		(*ast.File)(nil),
		(*ast.FuncDecl)(nil),
		(*ast.CallExpr)(nil),
	}

	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		switch node := n.(type) {
		case *ast.File:
			if push {
				currentFile = node
			}
			return true
		case *ast.FuncDecl:
			if push {
				currentFunc = node
			} else {
				currentFunc = nil
			}
			return true
		case *ast.CallExpr:
			if !push {
				return false
			}
			site, ok := identifyContractCall(pass, node, currentFunc, currentFile)
			if ok {
				result.Sites = append(result.Sites, site)
			}
			return true
		}
		return true
	})

	return &result, nil
}

func identifyContractCall(pass *analysis.Pass, call *ast.CallExpr, fn *ast.FuncDecl, file *ast.File) (ContractSite, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ContractSite{}, false
	}

	kind, ok := kindMap[sel.Sel.Name]
	if !ok {
		return ContractSite{}, false
	}

	// Resolve the selector to verify it's the rogare package.
	obj := pass.TypesInfo.Uses[sel.Sel]
	if obj == nil {
		return ContractSite{}, false
	}
	fn2, ok := obj.(*types.Func)
	if !ok {
		return ContractSite{}, false
	}
	if fn2.Pkg() == nil || fn2.Pkg().Path() != rogareImportPath {
		return ContractSite{}, false
	}

	site := ContractSite{
		Pos:      call.Pos(),
		Kind:     kind,
		FuncDecl: fn,
		File:     file,
		Call:     call,
	}

	if len(call.Args) > 0 {
		site.Expr = call.Args[0]
	}

	// Extract optional name from second argument.
	if len(call.Args) >= 2 {
		if lit, ok := call.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			// Strip quotes.
			site.Name = lit.Value[1 : len(lit.Value)-1]
		}
	}

	return site, true
}
