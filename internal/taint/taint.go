// Package taint implements two-hop taint analysis for boundary detection.
//
// It determines which function parameters receive data from untrusted sources
// (HTTP requests, JSON decoders, OS inputs, etc.) and whether validation
// exists between the taint source and the function call.
//
// The analysis runs in two passes:
//
//  1. Bottom-up: compute per-function taint summaries (which params are tainted,
//     which returns carry taint out).
//  2. Top-down: for each discovered invariant, trace callers backward (up to
//     two hops) to determine if the value is guarded by validation.
package taint

import "go/token"

// FuncTaint summarizes taint flow for a single function.
type FuncTaint struct {
	// Package is the fully qualified package path.
	Package string
	// Receiver is the receiver type (empty for functions).
	Receiver string
	// Name is the function or method name.
	Name string

	// TaintedParams[i] is true if parameter i carries taint into the function.
	TaintedParams []bool
	// TaintedReturns[i] is true if return value i carries taint out.
	TaintedReturns []bool

	// IsSource is true if this function is a known taint source
	// (decoder, os.Args, etc.)
	IsSource bool
	// IsBoundary is true if this function is a trust boundary
	// (HTTP handler, //rogare:boundary annotation, etc.)
	IsBoundary bool

	// Pos is the function's source position.
	Pos token.Position
}

// FuncKey returns a canonical key for this function: "pkg.Recv.Name" or "pkg.Name".
func (ft *FuncTaint) FuncKey() string {
	if ft.Receiver != "" {
		return ft.Package + "." + ft.Receiver + "." + ft.Name
	}
	return ft.Package + "." + ft.Name
}

// CallPath represents one path from a trust boundary to a function,
// showing how tainted data flows.
type CallPath struct {
	// Steps from boundary to target, outermost first.
	Steps []CallStep
	// Guarded is true if validation exists along this path for the
	// property in question.
	Guarded bool
	// GuardedAt is the step index where validation was found, or -1.
	GuardedAt int
}

// CallStep is one hop in a call path.
type CallStep struct {
	// Caller is the function making the call.
	Caller string
	// Callee is the function being called.
	Callee string
	// ParamName is the parameter name receiving tainted data.
	ParamName string
	// Pos is the call site position.
	Pos token.Position
	// IsBoundary is true if the caller is a trust boundary.
	IsBoundary bool
	// IsTainted is true if the argument at this call site is tainted.
	IsTainted bool
}

// Classification is the result of analyzing an invariant's position
// relative to trust boundaries.
type Classification int

const (
	// ClassContract means all call paths from boundaries are guarded
	// by upstream validation. The invariant is documentation.
	ClassContract Classification = iota
	// ClassValidation means at least one call path from a boundary
	// is unguarded. The invariant is load-bearing.
	ClassValidation
	// ClassBoundary means the function itself is a trust boundary.
	ClassBoundary
	// ClassInternal means no call paths from boundaries were found.
	// The function is purely internal.
	ClassInternal
)

func (c Classification) String() string {
	switch c {
	case ClassContract:
		return "contract"
	case ClassValidation:
		return "validation"
	case ClassBoundary:
		return "boundary"
	case ClassInternal:
		return "internal"
	}
	return "unknown"
}

// InvariantClassification is the full analysis result for one
// discovered invariant.
type InvariantClassification struct {
	// Function is the fully qualified function name.
	Function string
	// ParamName is the parameter the invariant applies to.
	ParamName string
	// Expression is the invariant expression (e.g., "amount > 0").
	Expression string

	// Class is the classification result.
	Class Classification
	// Paths are the call paths from trust boundaries to this function.
	// Empty if ClassInternal.
	Paths []CallPath
}
