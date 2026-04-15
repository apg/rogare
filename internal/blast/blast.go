// Package blast implements blast radius analysis for contract changes.
// It combines static call graph analysis with observation data to show
// what is affected if a function's contract changes.
package blast

import (
	"fmt"
	"go/token"
	"go/types"
	"sort"
	"strings"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/cha"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// Result holds the blast radius analysis for a function.
type Result struct {
	Function       string
	DirectCallers  []CallerInfo
	TransCallers   []CallerInfo
	TotalCallers   int
}

// CallerInfo describes a caller of the target function.
type CallerInfo struct {
	Package  string
	Function string
	Position string // file:line
}

// Analyze performs blast radius analysis for the given function name
// within the given package patterns.
func Analyze(funcName string, patterns []string) (*Result, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedSyntax |
			packages.NeedTypes |
			packages.NeedTypesInfo |
			packages.NeedImports |
			packages.NeedDeps,
	}

	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("loading packages: %w", err)
	}

	// Build SSA program.
	prog, ssaPkgs := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()

	// Find the target function in SSA.
	targetFunc := findSSAFunc(ssaPkgs, funcName)
	if targetFunc == nil {
		return nil, fmt.Errorf("function %q not found", funcName)
	}

	// Build call graph using CHA (Class Hierarchy Analysis).
	cg := cha.CallGraph(prog)

	// Find callers.
	result := &Result{
		Function: funcName,
	}

	targetNode := cg.Nodes[targetFunc]
	if targetNode == nil {
		return result, nil
	}

	// Direct callers.
	directCallerSet := make(map[*ssa.Function]bool)
	for _, edge := range targetNode.In {
		caller := edge.Caller.Func
		if directCallerSet[caller] {
			continue
		}
		directCallerSet[caller] = true

		ci := CallerInfo{
			Function: caller.String(),
		}
		if caller.Package() != nil {
			ci.Package = caller.Package().Pkg.Path()
		}
		if pos := caller.Pos(); pos != token.NoPos {
			ci.Position = prog.Fset.Position(pos).String()
		}
		result.DirectCallers = append(result.DirectCallers, ci)
	}

	// Transitive callers (BFS up the call graph).
	transCallerSet := make(map[*ssa.Function]bool)
	queue := make([]*callgraph.Node, 0)
	for caller := range directCallerSet {
		node := cg.Nodes[caller]
		if node != nil {
			queue = append(queue, node)
		}
	}

	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]

		for _, edge := range node.In {
			caller := edge.Caller.Func
			if directCallerSet[caller] || transCallerSet[caller] {
				continue
			}
			if caller == targetFunc {
				continue
			}
			transCallerSet[caller] = true

			ci := CallerInfo{
				Function: caller.String(),
			}
			if caller.Package() != nil {
				ci.Package = caller.Package().Pkg.Path()
			}
			if pos := caller.Pos(); pos != token.NoPos {
				ci.Position = prog.Fset.Position(pos).String()
			}
			result.TransCallers = append(result.TransCallers, ci)

			callerNode := cg.Nodes[caller]
			if callerNode != nil {
				queue = append(queue, callerNode)
			}
		}
	}

	result.TotalCallers = len(result.DirectCallers) + len(result.TransCallers)

	// Sort callers.
	sort.Slice(result.DirectCallers, func(i, j int) bool {
		return result.DirectCallers[i].Function < result.DirectCallers[j].Function
	})
	sort.Slice(result.TransCallers, func(i, j int) bool {
		return result.TransCallers[i].Function < result.TransCallers[j].Function
	})

	return result, nil
}

func findSSAFunc(pkgs []*ssa.Package, funcName string) *ssa.Function {
	// funcName can be "FuncName" or "Type.Method".
	parts := strings.SplitN(funcName, ".", 2)

	for _, pkg := range pkgs {
		if pkg == nil {
			continue
		}

		if len(parts) == 1 {
			// Plain function.
			if f := pkg.Func(parts[0]); f != nil {
				return f
			}
		} else {
			// Method: look up the type, then the method.
			typeName := parts[0]
			methodName := parts[1]

			// Check named types in the package.
			scope := pkg.Pkg.Scope()
			obj := scope.Lookup(typeName)
			if obj == nil {
				continue
			}
			named, ok := obj.Type().(*types.Named)
			if !ok {
				continue
			}

			// Check pointer receiver methods.
			mset := types.NewMethodSet(types.NewPointer(named))
			for i := 0; i < mset.Len(); i++ {
				sel := mset.At(i)
				if sel.Obj().Name() == methodName {
					return pkg.Prog.FuncValue(sel.Obj().(*types.Func))
				}
			}

			// Check value receiver methods.
			mset = types.NewMethodSet(named)
			for i := 0; i < mset.Len(); i++ {
				sel := mset.At(i)
				if sel.Obj().Name() == methodName {
					return pkg.Prog.FuncValue(sel.Obj().(*types.Func))
				}
			}
		}
	}

	return nil
}

// PrintResult renders the blast radius analysis.
func PrintResult(r *Result) {
	fmt.Printf("\n  %s\n", r.Function)
	fmt.Printf("  %s\n\n", strings.Repeat("-", len(r.Function)))

	if len(r.DirectCallers) == 0 && len(r.TransCallers) == 0 {
		fmt.Println("  No callers found.")
		return
	}

	if len(r.DirectCallers) > 0 {
		fmt.Println("  DIRECT CALLERS")
		for _, c := range r.DirectCallers {
			fmt.Printf("    %s", c.Function)
			if c.Position != "" {
				fmt.Printf("  (%s)", c.Position)
			}
			fmt.Println()
		}
		fmt.Println()
	}

	if len(r.TransCallers) > 0 {
		fmt.Println("  TRANSITIVE CALLERS")
		for _, c := range r.TransCallers {
			fmt.Printf("    %s", c.Function)
			if c.Position != "" {
				fmt.Printf("  (%s)", c.Position)
			}
			fmt.Println()
		}
		fmt.Println()
	}

	fmt.Printf("  TOTAL: %d callers\n", r.TotalCallers)
}
