// Package sat provides a lightweight satisfiability checker for contract
// expressions. It is not a full SAT/SMT solver — it detects obvious
// contradictions using heuristic pattern matching over the AST.
//
// False negatives (missed contradictions) are acceptable.
// False positives (rejecting valid contracts) are not.
package sat

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
)

// Result describes the outcome of a satisfiability check.
type Result struct {
	Status  Status
	Message string
}

// Status indicates whether a contract expression is satisfiable.
type Status int

const (
	Satisfiable   Status = iota // expression appears satisfiable (or couldn't determine)
	Unsatisfiable               // definite contradiction detected
	Tautological                // expression is always true
)

// Constraint represents a single constraint on a variable extracted from
// a conjunction of conditions.
type Constraint struct {
	Var string    // canonical variable string
	Op  token.Token
	Val constant.Value // nil if not a constant comparison
}

// Check analyzes a contract expression for obvious contradictions or tautologies.
func Check(expr ast.Expr, info *types.Info) Result {
	if expr == nil {
		return Result{Status: Tautological, Message: "empty contract expression"}
	}

	// Check for trivial tautology: literal true.
	if isLiteralBool(expr, true) {
		return Result{Status: Tautological, Message: "tautological contract: always true"}
	}

	// Check for trivial unsatisfiability: literal false.
	if isLiteralBool(expr, false) {
		return Result{Status: Unsatisfiable, Message: "unsatisfiable contract: always false"}
	}

	// Extract conjuncts (terms connected by &&).
	conjuncts := extractConjuncts(expr)

	// Extract constraints grouped by variable.
	varConstraints := make(map[string][]Constraint)
	for _, conj := range conjuncts {
		cs := extractConstraint(conj, info)
		for _, c := range cs {
			varConstraints[c.Var] = append(varConstraints[c.Var], c)
		}
	}

	// Check for contradictions within each variable's constraints.
	for varName, constraints := range varConstraints {
		if result := checkContradictions(varName, constraints); result.Status != Satisfiable {
			return result
		}
	}

	// Check for a && !a pattern.
	if result := checkBooleanContradiction(conjuncts, info); result.Status != Satisfiable {
		return result
	}

	return Result{Status: Satisfiable}
}

func isLiteralBool(expr ast.Expr, val bool) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	if val {
		return ident.Name == "true"
	}
	return ident.Name == "false"
}

// extractConjuncts flattens a && b && c into [a, b, c].
func extractConjuncts(expr ast.Expr) []ast.Expr {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op != token.LAND {
		return []ast.Expr{expr}
	}
	return append(extractConjuncts(bin.X), extractConjuncts(bin.Y)...)
}

// extractConstraint tries to extract variable constraints from a comparison expression.
func extractConstraint(expr ast.Expr, info *types.Info) []Constraint {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return nil
	}

	switch bin.Op {
	case token.EQL, token.NEQ, token.LSS, token.GTR, token.LEQ, token.GEQ:
		// Try to extract: var op const or const op var.
		if c, ok := tryVarConstConstraint(bin.X, bin.Op, bin.Y, info); ok {
			return []Constraint{c}
		}
		if c, ok := tryVarConstConstraint(bin.Y, flipOp(bin.Op), bin.X, info); ok {
			return []Constraint{c}
		}
	}

	return nil
}

func tryVarConstConstraint(varExpr ast.Expr, op token.Token, valExpr ast.Expr, info *types.Info) (Constraint, bool) {
	varStr := exprString(varExpr)
	if varStr == "" {
		return Constraint{}, false
	}

	val := constValue(valExpr, info)
	if val == nil {
		return Constraint{}, false
	}

	return Constraint{
		Var: varStr,
		Op:  op,
		Val: val,
	}, true
}

func flipOp(op token.Token) token.Token {
	switch op {
	case token.LSS:
		return token.GTR
	case token.GTR:
		return token.LSS
	case token.LEQ:
		return token.GEQ
	case token.GEQ:
		return token.LEQ
	default:
		return op // EQL, NEQ are symmetric
	}
}

func constValue(expr ast.Expr, info *types.Info) constant.Value {
	if info == nil {
		return nil
	}
	tv, ok := info.Types[expr]
	if !ok {
		return nil
	}
	return tv.Value
}

// exprString produces a canonical string for a variable expression.
func exprString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		prefix := exprString(e.X)
		if prefix == "" {
			return ""
		}
		return prefix + "." + e.Sel.Name
	case *ast.IndexExpr:
		prefix := exprString(e.X)
		idx := exprString(e.Index)
		if prefix == "" || idx == "" {
			return ""
		}
		return prefix + "[" + idx + "]"
	case *ast.StarExpr:
		inner := exprString(e.X)
		if inner == "" {
			return ""
		}
		return "*" + inner
	case *ast.BasicLit:
		return e.Value
	case *ast.ParenExpr:
		return exprString(e.X)
	}
	return ""
}

// checkContradictions looks for contradictions in a set of constraints on
// the same variable.
func checkContradictions(varName string, constraints []Constraint) Result {
	var equalities []constant.Value
	var lowerBounds []constant.Value // from > and >=
	var upperBounds []constant.Value // from < and <=
	var lowerStrict []bool
	var upperStrict []bool

	for _, c := range constraints {
		if c.Val == nil {
			continue
		}
		switch c.Op {
		case token.EQL:
			equalities = append(equalities, c.Val)
		case token.GTR:
			lowerBounds = append(lowerBounds, c.Val)
			lowerStrict = append(lowerStrict, true)
		case token.GEQ:
			lowerBounds = append(lowerBounds, c.Val)
			lowerStrict = append(lowerStrict, false)
		case token.LSS:
			upperBounds = append(upperBounds, c.Val)
			upperStrict = append(upperStrict, true)
		case token.LEQ:
			upperBounds = append(upperBounds, c.Val)
			upperStrict = append(upperStrict, false)
		}
	}

	// Check for conflicting equalities: x == 5 && x == 6.
	if len(equalities) >= 2 {
		for i := 1; i < len(equalities); i++ {
			if constant.Compare(equalities[0], token.NEQ, equalities[i]) {
				return Result{
					Status:  Unsatisfiable,
					Message: fmt.Sprintf("conflicting equalities on '%s': %s and %s", varName, equalities[0], equalities[i]),
				}
			}
		}
	}

	// Check equality against bounds: x == 5 && x > 10.
	for _, eq := range equalities {
		for i, lb := range lowerBounds {
			if lowerStrict[i] && constant.Compare(eq, token.LEQ, lb) {
				return Result{
					Status:  Unsatisfiable,
					Message: fmt.Sprintf("equality on '%s' (%s) violates lower bound (> %s)", varName, eq, lb),
				}
			}
			if !lowerStrict[i] && constant.Compare(eq, token.LSS, lb) {
				return Result{
					Status:  Unsatisfiable,
					Message: fmt.Sprintf("equality on '%s' (%s) violates lower bound (>= %s)", varName, eq, lb),
				}
			}
		}
		for i, ub := range upperBounds {
			if upperStrict[i] && constant.Compare(eq, token.GEQ, ub) {
				return Result{
					Status:  Unsatisfiable,
					Message: fmt.Sprintf("equality on '%s' (%s) violates upper bound (< %s)", varName, eq, ub),
				}
			}
			if !upperStrict[i] && constant.Compare(eq, token.GTR, ub) {
				return Result{
					Status:  Unsatisfiable,
					Message: fmt.Sprintf("equality on '%s' (%s) violates upper bound (<= %s)", varName, eq, ub),
				}
			}
		}
	}

	// Check lower bound vs upper bound: x > 10 && x < 5.
	for i, lb := range lowerBounds {
		for j, ub := range upperBounds {
			impossible := false
			if lowerStrict[i] && upperStrict[j] {
				// x > lb && x < ub → need lb < ub - 1, i.e., lb >= ub is impossible
				impossible = constant.Compare(lb, token.GEQ, ub)
			} else if lowerStrict[i] {
				// x > lb && x <= ub → need lb < ub
				impossible = constant.Compare(lb, token.GEQ, ub)
			} else if upperStrict[j] {
				// x >= lb && x < ub → need lb < ub
				impossible = constant.Compare(lb, token.GEQ, ub)
			} else {
				// x >= lb && x <= ub → need lb <= ub
				impossible = constant.Compare(lb, token.GTR, ub)
			}

			if impossible {
				return Result{
					Status:  Unsatisfiable,
					Message: fmt.Sprintf("conflicting bounds on '%s': lower bound %s conflicts with upper bound %s", varName, lb, ub),
				}
			}
		}
	}

	return Result{Status: Satisfiable}
}

// checkBooleanContradiction detects patterns like a && !a.
func checkBooleanContradiction(conjuncts []ast.Expr, info *types.Info) Result {
	positive := make(map[string]bool)
	negative := make(map[string]bool)

	for _, c := range conjuncts {
		str := exprString(c)
		if str != "" {
			positive[str] = true
		}

		// Check for !expr.
		if unary, ok := c.(*ast.UnaryExpr); ok && unary.Op == token.NOT {
			inner := exprString(unary.X)
			if inner != "" {
				negative[inner] = true
			}
		}
	}

	for v := range positive {
		if negative[v] {
			return Result{
				Status:  Unsatisfiable,
				Message: fmt.Sprintf("boolean contradiction: '%s' and '!%s'", v, v),
			}
		}
	}

	return Result{Status: Satisfiable}
}
