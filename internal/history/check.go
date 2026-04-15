package history

import (
	"fmt"

	"github.com/apg/rogare/internal/trace"
)

// Violation represents a locked contract that was violated by observations.
type Violation struct {
	Function   string
	Contract   string // expression text
	Name       string // contract name
	Kind       string // "Require" or "Ensure"
	Violations int    // number of violating observations
	Total      int    // total observations for this function
}

// CheckContracts compares locked contracts against trace data.
// For now, this is a structural check — it looks for functions that have
// contracts but whose observed parameter/return ranges suggest violations.
//
// Full expression evaluation against traces requires a Go expression evaluator,
// which is a v2 feature. For v1, we check simple structural invariants:
// - positive: all observed values > 0
// - nonzero: all observed values != 0
// - range: all observed values within the locked range
func CheckContracts(contracts []LockedContract, data *trace.TraceData) []Violation {
	funcTraces := data.FuncTraces()
	var violations []Violation

	for _, lc := range contracts {
		ft, ok := funcTraces[lc.Function]
		if !ok {
			continue // no observations for this function
		}

		v := checkSingleContract(lc, ft)
		if v != nil {
			violations = append(violations, *v)
		}
	}

	return violations
}

// LockedContract represents a contract that has been accepted and locked.
type LockedContract struct {
	Function   string
	Expression string
	Name       string
	Kind       string // "Require" or "Ensure"
}

func checkSingleContract(lc LockedContract, ft *trace.FuncTrace) *Violation {
	total := len(ft.Calls)
	if total == 0 {
		return nil
	}

	violationCount := 0

	// Simple pattern matching on the expression to determine what to check.
	// This is a heuristic — full expression evaluation is a v2 feature.
	for _, call := range ft.Calls {
		if lc.Kind == "Require" {
			// Check parameter values against the contract.
			for _, p := range call.Entry.Params {
				if violated := checkValueAgainstExpr(p.Name, p.Data, lc.Expression); violated {
					violationCount++
					break
				}
			}
		}
	}

	if violationCount > 0 {
		return &Violation{
			Function:   lc.Function,
			Contract:   lc.Expression,
			Name:       lc.Name,
			Kind:       lc.Kind,
			Violations: violationCount,
			Total:      total,
		}
	}

	return nil
}

// checkValueAgainstExpr is a simple heuristic check.
// For v1, it recognizes patterns like "x > 0", "x != 0", "x >= N".
func checkValueAgainstExpr(paramName string, value interface{}, expr string) bool {
	num, ok := toFloat64(value)
	if !ok {
		return false
	}

	// Pattern: "paramName > 0"
	pattern := fmt.Sprintf("%s > 0", paramName)
	if expr == pattern && num <= 0 {
		return true
	}

	// Pattern: "paramName != 0"
	pattern = fmt.Sprintf("%s != 0", paramName)
	if expr == pattern && num == 0 {
		return true
	}

	// Pattern: "paramName >= 0"
	pattern = fmt.Sprintf("%s >= 0", paramName)
	if expr == pattern && num < 0 {
		return true
	}

	return false
}

func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}
