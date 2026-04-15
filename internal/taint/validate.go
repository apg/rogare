package taint

import (
	"go/ast"
	"go/token"
	"strings"
)

// hasGuardInBody checks if a function body contains a conditional guard
// for the given invariant. For example, if expression is "amount > 0",
// it looks for patterns like:
//
//	if amount <= 0 { return ... }
//	if !(amount > 0) { return ... }
//
// This is structural matching, not semantic equivalence.
func hasGuardInBody(body *ast.BlockStmt, paramName, expression string) bool {
	for _, stmt := range body.List {
		ifStmt, ok := stmt.(*ast.IfStmt)
		if !ok {
			continue
		}

		// Check if the condition references the parameter.
		if !exprReferences(ifStmt.Cond, paramName) {
			continue
		}

		// Check if the body contains a return statement (early exit).
		if !hasReturn(ifStmt.Body) {
			continue
		}

		// Check if the condition is a negation of the invariant.
		if isNegation(ifStmt.Cond, paramName, expression) {
			return true
		}
	}
	return false
}

// exprReferences checks if an expression references a name (parameter).
func exprReferences(expr ast.Expr, name string) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == name
	case *ast.BinaryExpr:
		return exprReferences(e.X, name) || exprReferences(e.Y, name)
	case *ast.UnaryExpr:
		return exprReferences(e.X, name)
	case *ast.ParenExpr:
		return exprReferences(e.X, name)
	}
	return false
}

// hasReturn checks if a block contains a return statement.
func hasReturn(body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		switch stmt.(type) {
		case *ast.ReturnStmt:
			return true
		}
	}
	return false
}

// isNegation checks if a condition is the logical negation of an invariant.
// Supported patterns:
//
//	invariant "x > 0"  → guard "x <= 0"
//	invariant "x >= 0" → guard "x < 0"
//	invariant "x != nil" → guard "x == nil"
//	invariant "x > 0"  → guard "!(x > 0)"
func isNegation(cond ast.Expr, paramName, expression string) bool {
	// Pattern: !(expr)
	if unary, ok := cond.(*ast.UnaryExpr); ok && unary.Op == token.NOT {
		// The inner expression should match the invariant.
		if expressionMatches(unary.X, expression) {
			return true
		}
	}

	// Pattern: x <negated_op> value
	binCond, ok := cond.(*ast.BinaryExpr)
	if !ok {
		return false
	}

	// Parse the invariant expression to get its operator and operands.
	invOp, invLeft, invRight := parseSimpleComparison(expression)
	if invOp == token.ILLEGAL {
		return false
	}

	// Check if the condition has the negated operator.
	negOp := negateOp(invOp)
	if binCond.Op != negOp {
		return false
	}

	// Check operands match (allowing either order for commutative ops).
	condLeft := exprToString(binCond.X)
	condRight := exprToString(binCond.Y)

	return (condLeft == invLeft && condRight == invRight) ||
		(isCommutative(negOp) && condLeft == invRight && condRight == invLeft)
}

// expressionMatches checks if an AST expression matches a string expression.
func expressionMatches(expr ast.Expr, exprStr string) bool {
	return strings.TrimSpace(exprToString(expr)) == strings.TrimSpace(exprStr)
}

// parseSimpleComparison extracts operator and operands from "x op y".
func parseSimpleComparison(expr string) (token.Token, string, string) {
	// Try each operator (longest first to avoid ambiguity).
	ops := []struct {
		str string
		tok token.Token
	}{
		{">=", token.GEQ},
		{"<=", token.LEQ},
		{"!=", token.NEQ},
		{"==", token.EQL},
		{">", token.GTR},
		{"<", token.LSS},
	}

	for _, op := range ops {
		idx := strings.Index(expr, op.str)
		if idx >= 0 {
			left := strings.TrimSpace(expr[:idx])
			right := strings.TrimSpace(expr[idx+len(op.str):])
			return op.tok, left, right
		}
	}
	return token.ILLEGAL, "", ""
}

// negateOp returns the logical negation of a comparison operator.
func negateOp(op token.Token) token.Token {
	switch op {
	case token.GTR: // >  → <=
		return token.LEQ
	case token.LSS: // <  → >=
		return token.GEQ
	case token.GEQ: // >= → <
		return token.LSS
	case token.LEQ: // <= → >
		return token.GTR
	case token.EQL: // == → !=
		return token.NEQ
	case token.NEQ: // != → ==
		return token.EQL
	}
	return token.ILLEGAL
}

func isCommutative(op token.Token) bool {
	return op == token.EQL || op == token.NEQ
}

// exprToString converts a simple AST expression to a string.
func exprToString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.BasicLit:
		return e.Value
	case *ast.SelectorExpr:
		return exprToString(e.X) + "." + e.Sel.Name
	case *ast.ParenExpr:
		return "(" + exprToString(e.X) + ")"
	case *ast.UnaryExpr:
		return e.Op.String() + exprToString(e.X)
	case *ast.BinaryExpr:
		return exprToString(e.X) + " " + e.Op.String() + " " + exprToString(e.Y)
	}
	return ""
}
