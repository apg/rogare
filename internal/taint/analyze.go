package taint

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/cha"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// Analyzer holds the state for taint analysis across a set of packages.
type Analyzer struct {
	prog    *ssa.Program
	pkgs    []*ssa.Package
	cg      *callgraph.Graph
	fset    *token.FileSet
	rawPkgs []*packages.Package

	sources    []SourcePattern
	boundaries []BoundaryPattern

	// Computed summaries keyed by *ssa.Function.
	summaries map[*ssa.Function]*FuncTaint
}

// NewAnalyzer loads packages and builds the call graph for taint analysis.
func NewAnalyzer(patterns []string) (*Analyzer, error) {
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

	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			return nil, fmt.Errorf("package %s: %s", pkg.PkgPath, e.Msg)
		}
	}

	prog, ssaPkgs := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()

	cg := cha.CallGraph(prog)

	return &Analyzer{
		prog:       prog,
		pkgs:       ssaPkgs,
		cg:         cg,
		fset:       prog.Fset,
		rawPkgs:    pkgs,
		sources:    DefaultSources(),
		boundaries: DefaultBoundaries(),
		summaries:  make(map[*ssa.Function]*FuncTaint),
	}, nil
}

// Summarize computes taint summaries for all reachable functions (pass 1).
func (a *Analyzer) Summarize() {
	// First, mark known sources and boundaries.
	for fn := range a.cg.Nodes {
		if fn == nil {
			continue
		}
		summary := a.getOrCreateSummary(fn)
		a.detectSource(fn, summary)
		a.detectBoundary(fn, summary)
	}

	// Then propagate taint through function bodies.
	// We do a simple iterative pass — two iterations suffice for two-hop.
	for i := 0; i < 2; i++ {
		for fn := range a.cg.Nodes {
			if fn == nil {
				continue
			}
			a.propagateFunction(fn)
		}
	}
}

// Classify determines how a discovered invariant should be enforced.
func (a *Analyzer) Classify(funcKey, paramName, expression string) *InvariantClassification {
	target := a.findFunc(funcKey)
	if target == nil {
		return &InvariantClassification{
			Function:   funcKey,
			ParamName:  paramName,
			Expression: expression,
			Class:      ClassInternal,
		}
	}

	summary := a.summaries[target]

	// If the function itself is a boundary, classify as boundary.
	if summary != nil && summary.IsBoundary {
		return &InvariantClassification{
			Function:   funcKey,
			ParamName:  paramName,
			Expression: expression,
			Class:      ClassBoundary,
		}
	}

	// Find the parameter index.
	paramIdx := findParamIndex(target, paramName)

	// Walk callers backward (up to two hops) to find paths from boundaries.
	paths := a.findBoundaryPaths(target, paramIdx, paramName, expression, 2)

	if len(paths) == 0 {
		return &InvariantClassification{
			Function:   funcKey,
			ParamName:  paramName,
			Expression: expression,
			Class:      ClassInternal,
		}
	}

	// If all paths are guarded, it's a contract. Otherwise, validation.
	allGuarded := true
	for _, p := range paths {
		if !p.Guarded {
			allGuarded = false
			break
		}
	}

	class := ClassValidation
	if allGuarded {
		class = ClassContract
	}

	return &InvariantClassification{
		Function:   funcKey,
		ParamName:  paramName,
		Expression: expression,
		Class:      class,
		Paths:      paths,
	}
}

// getOrCreateSummary returns or initializes a FuncTaint for the given function.
func (a *Analyzer) getOrCreateSummary(fn *ssa.Function) *FuncTaint {
	if s, ok := a.summaries[fn]; ok {
		return s
	}

	nParams := 0
	nReturns := 0
	if sig := fn.Signature; sig != nil {
		nParams = sig.Params().Len()
		nReturns = sig.Results().Len()
	}

	s := &FuncTaint{
		Package:        pkgPath(fn),
		Receiver:       receiverType(fn),
		Name:           fn.Name(),
		TaintedParams:  make([]bool, nParams),
		TaintedReturns: make([]bool, nReturns),
		Pos:            a.fset.Position(fn.Pos()),
	}
	a.summaries[fn] = s
	return s
}

// detectSource checks if a function is a known taint source.
func (a *Analyzer) detectSource(fn *ssa.Function, summary *FuncTaint) {
	pkg := pkgPath(fn)
	name := fn.Name()

	for _, src := range a.sources {
		if src.Package != pkg {
			continue
		}
		// Match function name.
		if src.Func != "" && src.Func == name {
			summary.IsSource = true
			if src.TaintsReturn >= 0 && src.TaintsReturn < len(summary.TaintedReturns) {
				summary.TaintedReturns[src.TaintsReturn] = true
			}
		}
		// Match method name.
		if src.Method != "" && src.Method == name {
			summary.IsSource = true
			if src.TaintsReturn >= 0 && src.TaintsReturn < len(summary.TaintedReturns) {
				summary.TaintedReturns[src.TaintsReturn] = true
			}
		}
		// Match type — if this function's receiver or any param is of a tainted type,
		// mark all params as tainted.
		if src.Type != "" {
			if receiverMatchesType(fn, src.Package, src.Type) {
				for i := range summary.TaintedParams {
					summary.TaintedParams[i] = true
				}
			}
		}
	}
}

// detectBoundary checks if a function is a trust boundary.
func (a *Analyzer) detectBoundary(fn *ssa.Function, summary *FuncTaint) {
	// Check //rogare:boundary annotation.
	if hasDirective(fn, "//rogare:boundary") {
		summary.IsBoundary = true
		return
	}

	sig := fn.Signature
	if sig == nil {
		return
	}

	// Check parameter types against boundary patterns.
	for _, bp := range a.boundaries {
		if bp.ParamType != "" {
			for i := 0; i < sig.Params().Len(); i++ {
				paramType := sig.Params().At(i).Type()
				if matchesTypeName(paramType, bp.Package, bp.ParamType) {
					summary.IsBoundary = true
					return
				}
			}
		}

		// Check if the receiver implements a known boundary interface.
		if bp.Interface != "" && fn.Signature.Recv() != nil {
			recvType := fn.Signature.Recv().Type()
			if implementsInterface(a.prog, recvType, bp.Package, bp.Interface) {
				summary.IsBoundary = true
				return
			}
		}
	}

	// Heuristic: functions named "Handle*" or "Serve*" that take
	// http.ResponseWriter are boundaries.
	if strings.HasPrefix(fn.Name(), "Handle") || strings.HasPrefix(fn.Name(), "Serve") {
		for i := 0; i < sig.Params().Len(); i++ {
			if matchesTypeName(sig.Params().At(i).Type(), "net/http", "ResponseWriter") {
				summary.IsBoundary = true
				return
			}
		}
	}
}

// propagateFunction performs intra-function taint propagation.
// It walks SSA instructions to track how tainted values flow through
// assignments, field accesses, and function calls.
func (a *Analyzer) propagateFunction(fn *ssa.Function) {
	if fn.Blocks == nil {
		return
	}

	summary := a.getOrCreateSummary(fn)

	// Track which SSA values are tainted within this function.
	tainted := make(map[ssa.Value]bool)

	// Mark tainted parameters.
	for i, param := range fn.Params {
		if i < len(summary.TaintedParams) && summary.TaintedParams[i] {
			tainted[param] = true
		}
	}

	// Mark parameters whose type is a known tainted type (e.g., *http.Request).
	for _, param := range fn.Params {
		if a.isTypeTainted(param.Type()) {
			tainted[param] = true
		}
	}

	// Walk all blocks and instructions.
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			a.propagateInstruction(instr, tainted)
		}
	}

	// Update return taints.
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			ret, ok := instr.(*ssa.Return)
			if !ok {
				continue
			}
			for i, result := range ret.Results {
				if tainted[result] && i < len(summary.TaintedReturns) {
					summary.TaintedReturns[i] = true
				}
			}
		}
	}
}

// propagateInstruction tracks taint through a single SSA instruction.
func (a *Analyzer) propagateInstruction(instr ssa.Instruction, tainted map[ssa.Value]bool) {
	switch inst := instr.(type) {
	case *ssa.Call:
		a.propagateCall(inst, tainted)

	case *ssa.FieldAddr:
		// &tainted.Field → tainted
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.Field:
		// tainted.Field → tainted
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.IndexAddr:
		// &tainted[i] → tainted
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.Index:
		// tainted[i] → tainted
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.UnOp:
		// *tainted → tainted (pointer dereference)
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.Phi:
		// If any incoming value is tainted, result is tainted.
		for _, edge := range inst.Edges {
			if tainted[edge] {
				tainted[inst] = true
				break
			}
		}

	case *ssa.MakeInterface:
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.TypeAssert:
		if tainted[inst.X] {
			tainted[inst] = true
		}

	case *ssa.Extract:
		// Extract from a tuple (e.g., function return value).
		if tainted[inst.Tuple] {
			tainted[inst] = true
		}

	case *ssa.Store:
		// *addr = val — if val is tainted, the stored location is tainted.
		if tainted[inst.Val] {
			tainted[inst.Addr] = true
		}
	}
}

// propagateCall handles taint through function calls.
func (a *Analyzer) propagateCall(call *ssa.Call, tainted map[ssa.Value]bool) {
	callee := call.Call.StaticCallee()
	if callee == nil {
		// Dynamic call (interface method) — conservatively taint the result
		// if any argument is tainted.
		for _, arg := range call.Call.Args {
			if tainted[arg] {
				tainted[call] = true
				return
			}
		}
		return
	}

	calleeSummary := a.summaries[callee]

	// Check if callee is a known source — its return values are tainted.
	if calleeSummary != nil && calleeSummary.IsSource {
		for i, t := range calleeSummary.TaintedReturns {
			if t {
				// If return is a tuple, individual extracts will pick it up.
				// For single returns, taint the call itself.
				if callee.Signature.Results().Len() == 1 && i == 0 {
					tainted[call] = true
				}
			}
		}
	}

	// Check source patterns for decode targets (taints the argument).
	a.propagateSourcePatterns(call, callee, tainted)

	// If callee has tainted returns based on tainted params flowing in,
	// propagate taint through the call.
	if calleeSummary != nil {
		for i, t := range calleeSummary.TaintedReturns {
			if t {
				if callee.Signature.Results().Len() == 1 && i == 0 {
					tainted[call] = true
				}
			}
		}
	}
}

// propagateSourcePatterns checks if a call matches a known source pattern
// and taints the appropriate argument (e.g., json.Decode taints arg 0).
func (a *Analyzer) propagateSourcePatterns(call *ssa.Call, callee *ssa.Function, tainted map[ssa.Value]bool) {
	pkg := pkgPath(callee)
	name := callee.Name()

	for _, src := range a.sources {
		if src.Package != pkg {
			continue
		}
		matched := (src.Func != "" && src.Func == name) ||
			(src.Method != "" && src.Method == name)
		if !matched {
			continue
		}
		if src.TaintsArg >= 0 && src.TaintsArg < len(call.Call.Args) {
			tainted[call.Call.Args[src.TaintsArg]] = true
		}
		if src.TaintsReceiver && call.Call.IsInvoke() {
			tainted[call.Call.Value] = true
		}
	}
}

// isTypeTainted checks if a type matches a known tainted type pattern.
func (a *Analyzer) isTypeTainted(t types.Type) bool {
	for _, src := range a.sources {
		if src.Type != "" && matchesTypeName(t, src.Package, src.Type) {
			return true
		}
	}
	return false
}

// findBoundaryPaths traces callers backward to find paths from trust boundaries.
func (a *Analyzer) findBoundaryPaths(target *ssa.Function, paramIdx int, paramName, expression string, maxHops int) []CallPath {
	node := a.cg.Nodes[target]
	if node == nil {
		return nil
	}

	var paths []CallPath

	for _, edge := range node.In {
		caller := edge.Caller.Func
		if caller == nil {
			continue
		}

		callerSummary := a.summaries[caller]
		pos := a.fset.Position(edge.Site.Pos())

		step := CallStep{
			Caller:     funcKey(caller),
			Callee:     funcKey(target),
			ParamName:  paramName,
			Pos:        pos,
			IsBoundary: callerSummary != nil && callerSummary.IsBoundary,
			IsTainted:  a.isArgTaintedAtSite(edge, paramIdx),
		}

		if step.IsBoundary {
			// Found a boundary at hop 1.
			guarded := a.hasValidation(caller, paramName, expression)
			paths = append(paths, CallPath{
				Steps:     []CallStep{step},
				Guarded:   guarded,
				GuardedAt: boolToIdx(guarded, 0),
			})
			continue
		}

		// Hop 2: check callers of the caller.
		if maxHops > 1 {
			callerNode := a.cg.Nodes[caller]
			if callerNode == nil {
				continue
			}

			for _, edge2 := range callerNode.In {
				caller2 := edge2.Caller.Func
				if caller2 == nil {
					continue
				}
				caller2Summary := a.summaries[caller2]

				step2 := CallStep{
					Caller:     funcKey(caller2),
					Callee:     funcKey(caller),
					ParamName:  paramName,
					Pos:        a.fset.Position(edge2.Site.Pos()),
					IsBoundary: caller2Summary != nil && caller2Summary.IsBoundary,
					IsTainted:  true, // conservative at hop 2
				}

				if step2.IsBoundary {
					// Check validation at either hop.
					guardedAt2 := a.hasValidation(caller2, paramName, expression)
					guardedAt1 := a.hasValidation(caller, paramName, expression)
					guarded := guardedAt2 || guardedAt1

					guardIdx := -1
					if guardedAt2 {
						guardIdx = 0
					} else if guardedAt1 {
						guardIdx = 1
					}

					paths = append(paths, CallPath{
						Steps:     []CallStep{step2, step},
						Guarded:   guarded,
						GuardedAt: guardIdx,
					})
				}
			}
		}
	}

	return paths
}

// isArgTaintedAtSite checks if the argument at the given parameter index
// is tainted at the call site.
func (a *Analyzer) isArgTaintedAtSite(edge *callgraph.Edge, paramIdx int) bool {
	site := edge.Site
	if site == nil {
		return false
	}
	call := site.Common()
	if call == nil {
		return false
	}
	args := call.Args
	// For method calls, SSA prepends the receiver as arg 0.
	// Adjust index if needed.
	if paramIdx < len(args) {
		// Check if this value is tainted in the caller's context.
		callerTainted := a.computeLocalTaint(edge.Caller.Func)
		return callerTainted[args[paramIdx]]
	}
	return false
}

// computeLocalTaint computes which SSA values are tainted in a function.
// This is a simplified version of propagateFunction that returns the taint set.
func (a *Analyzer) computeLocalTaint(fn *ssa.Function) map[ssa.Value]bool {
	if fn.Blocks == nil {
		return nil
	}

	summary := a.summaries[fn]
	tainted := make(map[ssa.Value]bool)

	// Mark tainted parameters.
	if summary != nil {
		for i, param := range fn.Params {
			if i < len(summary.TaintedParams) && summary.TaintedParams[i] {
				tainted[param] = true
			}
		}
	}

	// Mark parameters whose type is a known tainted type.
	for _, param := range fn.Params {
		if a.isTypeTainted(param.Type()) {
			tainted[param] = true
		}
	}

	// Walk instructions.
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			a.propagateInstruction(instr, tainted)
		}
	}

	return tainted
}

// hasValidation checks if a function contains a conditional guard for the
// given invariant expression on the given parameter name.
// For example, if expression is "amount > 0", looks for "if amount <= 0 { return ... }".
func (a *Analyzer) hasValidation(fn *ssa.Function, paramName, expression string) bool {
	// Walk the AST of the function to find conditional guards.
	// SSA doesn't preserve the original conditional structure well enough,
	// so we go back to the AST.
	astFn := a.findASTFunc(fn)
	if astFn == nil || astFn.Body == nil {
		return false
	}

	return hasGuardInBody(astFn.Body, paramName, expression)
}

// findASTFunc locates the AST FuncDecl corresponding to an SSA function.
func (a *Analyzer) findASTFunc(fn *ssa.Function) *ast.FuncDecl {
	pos := fn.Pos()
	if !pos.IsValid() {
		return nil
	}

	for _, pkg := range a.rawPkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				if fd.Pos() == pos {
					return fd
				}
			}
		}
	}
	return nil
}

// findFunc locates an SSA function by its canonical key.
// It tries exact match first, then falls back to matching by package name
// (e.g., "main.NewGame" matches "github.com/apg/rogare/examples/poker.NewGame"
// when the package name is "main").
func (a *Analyzer) findFunc(key string) *ssa.Function {
	// Exact match.
	for fn := range a.cg.Nodes {
		if fn != nil && funcKey(fn) == key {
			return fn
		}
	}

	// Extract the package name and function/method from the key.
	// Key format: "pkg.Name" or "pkg.Recv.Name"
	keyPkg, keyRest := splitFirst(key, ".")
	if keyRest == "" {
		return nil
	}

	for fn := range a.cg.Nodes {
		if fn == nil || fn.Package() == nil {
			continue
		}
		// Match by Go package name (not import path).
		if fn.Package().Pkg.Name() != keyPkg {
			continue
		}
		// Check if the function/method part matches.
		full := funcKey(fn)
		pkgPath := fn.Package().Pkg.Path()

		// Try direct match: "pkgPath.keyRest"
		if idx := strings.Index(full, "."+keyRest); idx >= 0 {
			if full[:idx] == pkgPath {
				return fn
			}
		}

		// Try with package-qualified receiver.
		// Trace key: "bank.*Account.Deposit" → keyRest = "*Account.Deposit"
		// SSA key: "github.com/.../bank.*bank.Account.Deposit"
		// Insert package name after the pointer star (if any).
		qualifiedRest := keyRest
		if strings.HasPrefix(keyRest, "*") {
			qualifiedRest = "*" + keyPkg + "." + keyRest[1:]
		} else if dot := strings.Index(keyRest, "."); dot > 0 {
			// Non-pointer receiver: "Recv.Method" → "pkg.Recv.Method"
			qualifiedRest = keyPkg + "." + keyRest
		}
		if qualifiedRest != keyRest {
			if idx := strings.Index(full, "."+qualifiedRest); idx >= 0 {
				if full[:idx] == pkgPath {
					return fn
				}
			}
		}
	}
	return nil
}

// FuncPosition returns the source file path and bare function name for a
// trace-style function key (e.g., "bank.*Account.Deposit").
// Returns empty strings if the function is not found.
func (a *Analyzer) FuncPosition(key string) (filePath string, funcName string) {
	fn := a.findFunc(key)
	if fn == nil {
		return "", ""
	}
	pos := a.fset.Position(fn.Pos())
	if !pos.IsValid() {
		return "", ""
	}
	return pos.Filename, fn.Name()
}

func splitFirst(s, sep string) (string, string) {
	idx := strings.Index(s, sep)
	if idx < 0 {
		return s, ""
	}
	return s[:idx], s[idx+len(sep):]
}

// DumpBoundaries prints all detected trust boundaries for debugging.
func (a *Analyzer) DumpBoundaries() {
	for fn, summary := range a.summaries {
		if summary.IsBoundary {
			fmt.Printf("  BOUNDARY: %s (%s)\n", funcKey(fn), summary.Pos)
		}
		if summary.IsSource {
			fmt.Printf("  SOURCE: %s (%s)\n", funcKey(fn), summary.Pos)
		}
	}
}

// --- helpers ---

func pkgPath(fn *ssa.Function) string {
	if fn.Package() != nil {
		return fn.Package().Pkg.Path()
	}
	return ""
}

func receiverType(fn *ssa.Function) string {
	sig := fn.Signature
	if sig == nil || sig.Recv() == nil {
		return ""
	}
	return types.TypeString(sig.Recv().Type(), nil)
}

func funcKey(fn *ssa.Function) string {
	pkg := pkgPath(fn)
	recv := ""
	if fn.Signature != nil && fn.Signature.Recv() != nil {
		recv = types.TypeString(fn.Signature.Recv().Type(), func(p *types.Package) string {
			return p.Name()
		})
	}
	if recv != "" {
		return pkg + "." + recv + "." + fn.Name()
	}
	return pkg + "." + fn.Name()
}

func findParamIndex(fn *ssa.Function, name string) int {
	sig := fn.Signature
	if sig == nil {
		return -1
	}
	params := sig.Params()
	for i := 0; i < params.Len(); i++ {
		if params.At(i).Name() == name {
			return i
		}
	}
	return -1
}

func matchesTypeName(t types.Type, pkg, name string) bool {
	// Check named types and their pointers.
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	if named, ok := t.(*types.Named); ok {
		obj := named.Obj()
		if obj.Name() == name && obj.Pkg() != nil && obj.Pkg().Path() == pkg {
			return true
		}
	}
	// Check interface types.
	if iface, ok := t.(*types.Interface); ok {
		_ = iface
		// Interface matching by name requires the underlying named type.
	}
	return false
}

func receiverMatchesType(fn *ssa.Function, pkg, typeName string) bool {
	sig := fn.Signature
	if sig == nil || sig.Recv() == nil {
		return false
	}
	return matchesTypeName(sig.Recv().Type(), pkg, typeName)
}

func implementsInterface(prog *ssa.Program, recvType types.Type, pkg, ifaceName string) bool {
	// Look up the interface type in the package.
	for _, p := range prog.AllPackages() {
		if p.Pkg.Path() != pkg {
			continue
		}
		obj := p.Pkg.Scope().Lookup(ifaceName)
		if obj == nil {
			continue
		}
		tn, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}
		iface, ok := tn.Type().Underlying().(*types.Interface)
		if !ok {
			continue
		}
		// Check if recvType (or *recvType) implements the interface.
		if types.Implements(recvType, iface) {
			return true
		}
		if ptr, ok := recvType.(*types.Pointer); ok {
			if types.Implements(ptr.Elem(), iface) {
				return true
			}
		} else {
			if types.Implements(types.NewPointer(recvType), iface) {
				return true
			}
		}
	}
	return false
}

func hasDirective(fn *ssa.Function, directive string) bool {
	// SSA doesn't preserve comments. We'd need to check the AST.
	// For now, return false — annotation detection requires AST access.
	// TODO: implement by looking up the AST function and checking comments.
	_ = directive
	return false
}

func boolToIdx(b bool, idx int) int {
	if b {
		return idx
	}
	return -1
}
