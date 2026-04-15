package analysis

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// InvariantMethod describes an Invariant() or CriticalInvariant() method
// found on a named type.
type InvariantMethod struct {
	Pos        token.Pos
	TypeName   string
	MethodName string
	IsCritical bool
	Decl       *ast.FuncDecl
}

// InvariantResult holds types that have invariant methods and all other
// methods on those types that need invariant injection.
type InvariantResult struct {
	Methods []InvariantMethod
	// TypeMethods maps type name to all its method declarations (excluding
	// the invariant methods themselves). These are the methods that need
	// invariant checks injected at entry and exit.
	TypeMethods map[string][]*ast.FuncDecl
}

// InvariantAnalyzer detects Invariant() bool and CriticalInvariant() bool
// methods on named types by convention.
var InvariantAnalyzer = &analysis.Analyzer{
	Name:       "rogareinvariants",
	Doc:        "detects Invariant() and CriticalInvariant() methods on types",
	Requires:   []*analysis.Analyzer{inspect.Analyzer},
	Run:        runInvariantAnalyzer,
	ResultType: resultType((*InvariantResult)(nil)),
}

func runInvariantAnalyzer(pass *analysis.Pass) (interface{}, error) {
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)

	result := &InvariantResult{
		TypeMethods: make(map[string][]*ast.FuncDecl),
	}

	// First pass: find all invariant methods.
	invariantTypes := make(map[string]bool)

	nodeFilter := []ast.Node{(*ast.FuncDecl)(nil)}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		decl := n.(*ast.FuncDecl)
		if decl.Recv == nil || len(decl.Recv.List) == 0 {
			return
		}

		name := decl.Name.Name
		if name != "Invariant" && name != "CriticalInvariant" {
			return
		}

		// Check signature: func() bool
		if !isInvariantSignature(pass, decl) {
			return
		}

		recvType, _ := extractReceiverType(decl.Recv.List[0].Type)
		if recvType == "" {
			return
		}

		isCritical := name == "CriticalInvariant"
		invariantTypes[recvType] = true

		result.Methods = append(result.Methods, InvariantMethod{
			Pos:        decl.Pos(),
			TypeName:   recvType,
			MethodName: name,
			IsCritical: isCritical,
			Decl:       decl,
		})
	})

	// Second pass: collect all other methods on types that have invariants.
	if len(invariantTypes) > 0 {
		insp.Preorder(nodeFilter, func(n ast.Node) {
			decl := n.(*ast.FuncDecl)
			if decl.Recv == nil || len(decl.Recv.List) == 0 {
				return
			}

			name := decl.Name.Name
			if name == "Invariant" || name == "CriticalInvariant" {
				return
			}

			recvType, _ := extractReceiverType(decl.Recv.List[0].Type)
			if !invariantTypes[recvType] {
				return
			}

			result.TypeMethods[recvType] = append(result.TypeMethods[recvType], decl)
		})
	}

	return result, nil
}

// isInvariantSignature checks that the function has no parameters and returns bool.
func isInvariantSignature(pass *analysis.Pass, decl *ast.FuncDecl) bool {
	// No params (besides receiver).
	if decl.Type.Params != nil && len(decl.Type.Params.List) > 0 {
		return false
	}

	// Returns exactly one bool.
	if decl.Type.Results == nil || len(decl.Type.Results.List) != 1 {
		return false
	}

	retType := pass.TypesInfo.TypeOf(decl.Type.Results.List[0].Type)
	if retType == nil {
		return false
	}

	basic, ok := retType.(*types.Basic)
	return ok && basic.Kind() == types.Bool
}
