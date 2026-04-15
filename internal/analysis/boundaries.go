package analysis

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// FuncBoundary describes a function or method declaration with information
// relevant to contract analysis and probe injection.
type FuncBoundary struct {
	Pos          token.Pos
	Package      string
	Receiver     string // empty for functions, type name for methods
	ReceiverPtr  bool   // true if receiver is a pointer
	Name         string
	Params       []ParamInfo
	Returns      []ReturnInfo
	HasErrorReturn bool
	Decl         *ast.FuncDecl
}

// ParamInfo describes a function parameter.
type ParamInfo struct {
	Name string
	Type types.Type
}

// ReturnInfo describes a function return value.
type ReturnInfo struct {
	Name string // empty if unnamed
	Type types.Type
}

// BoundaryResult holds the output of the boundary analyzer.
type BoundaryResult struct {
	Funcs []FuncBoundary
}

// BoundaryAnalyzer identifies all function boundaries in a package.
var BoundaryAnalyzer = &analysis.Analyzer{
	Name:       "rogareboundaries",
	Doc:        "identifies function boundaries for probe injection",
	Requires:   []*analysis.Analyzer{inspect.Analyzer},
	Run:        runBoundaryAnalyzer,
	ResultType: resultType((*BoundaryResult)(nil)),
}

func runBoundaryAnalyzer(pass *analysis.Pass) (interface{}, error) {
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)

	var result BoundaryResult

	nodeFilter := []ast.Node{(*ast.FuncDecl)(nil)}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		decl := n.(*ast.FuncDecl)
		fb := FuncBoundary{
			Pos:     decl.Pos(),
			Package: pass.Pkg.Path(),
			Name:    decl.Name.Name,
			Decl:    decl,
		}

		// Extract receiver info.
		if decl.Recv != nil && len(decl.Recv.List) > 0 {
			recv := decl.Recv.List[0]
			fb.Receiver, fb.ReceiverPtr = extractReceiverType(recv.Type)
		}

		// Extract parameters.
		if decl.Type.Params != nil {
			for _, field := range decl.Type.Params.List {
				typ := pass.TypesInfo.TypeOf(field.Type)
				if len(field.Names) == 0 {
					fb.Params = append(fb.Params, ParamInfo{Type: typ})
				} else {
					for _, name := range field.Names {
						fb.Params = append(fb.Params, ParamInfo{
							Name: name.Name,
							Type: typ,
						})
					}
				}
			}
		}

		// Extract returns.
		if decl.Type.Results != nil {
			for _, field := range decl.Type.Results.List {
				typ := pass.TypesInfo.TypeOf(field.Type)
				isErr := isErrorType(typ)
				if isErr {
					fb.HasErrorReturn = true
				}
				if len(field.Names) == 0 {
					fb.Returns = append(fb.Returns, ReturnInfo{Type: typ})
				} else {
					for _, name := range field.Names {
						fb.Returns = append(fb.Returns, ReturnInfo{
							Name: name.Name,
							Type: typ,
						})
					}
				}
			}
		}

		result.Funcs = append(result.Funcs, fb)
	})

	return &result, nil
}

func extractReceiverType(expr ast.Expr) (name string, isPtr bool) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		if ident, ok := t.X.(*ast.Ident); ok {
			return ident.Name, true
		}
		// Handle qualified types.
		if sel, ok := t.X.(*ast.SelectorExpr); ok {
			return sel.Sel.Name, true
		}
	case *ast.Ident:
		return t.Name, false
	case *ast.IndexExpr:
		// Generic receiver: T[P]
		if ident, ok := t.X.(*ast.Ident); ok {
			return ident.Name, false
		}
	case *ast.IndexListExpr:
		// Generic receiver with multiple type params: T[P, Q]
		if ident, ok := t.X.(*ast.Ident); ok {
			return ident.Name, false
		}
	}
	return "", false
}

var errorInterface = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

func isErrorType(t types.Type) bool {
	if t == nil {
		return false
	}
	return types.Implements(t, errorInterface) ||
		types.Implements(types.NewPointer(t), errorInterface)
}
