// Package propose manages the proposal lifecycle: presenting inferred
// invariants to the engineer for accept/reject/edit, and writing accepted
// contracts back into source files.
package propose

import (
	"bufio"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/apg/rogare/internal/infer"
	"github.com/apg/rogare/internal/taint"
	"golang.org/x/tools/go/ast/astutil"
)

// Decision represents the engineer's response to a proposal.
type Decision int

const (
	Accept Decision = iota
	Reject
	Edit
)

// Metadata tracks proposal history to avoid re-proposing rejected invariants.
type Metadata struct {
	Accepted []AcceptedContract `json:"accepted"`
	Rejected []RejectedContract `json:"rejected"`
}

// AcceptedContract records an accepted proposal.
type AcceptedContract struct {
	Function   string `json:"function"`
	Kind       string `json:"kind"`
	Expression string `json:"expression"`
	Name       string `json:"name"`
}

// RejectedContract records a rejected proposal.
type RejectedContract struct {
	Function   string `json:"function"`
	Expression string `json:"expression"`
}

// LoadMetadata reads proposal metadata from the .observe directory.
func LoadMetadata(projectDir string) (*Metadata, error) {
	path := metadataPath(projectDir)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Metadata{}, nil
		}
		return nil, err
	}
	var m Metadata
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SaveMetadata writes proposal metadata.
func SaveMetadata(projectDir string, m *Metadata) error {
	path := metadataPath(projectDir)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func metadataPath(projectDir string) string {
	return filepath.Join(projectDir, ".observe", "metadata.json")
}

// IsRejected checks if a candidate was previously rejected.
func (m *Metadata) IsRejected(c infer.Candidate) bool {
	for _, r := range m.Rejected {
		if r.Function == c.Function && r.Expression == c.Expression {
			return true
		}
	}
	return false
}

// IsAccepted checks if a candidate was already accepted.
func (m *Metadata) IsAccepted(c infer.Candidate) bool {
	for _, a := range m.Accepted {
		if a.Function == c.Function && a.Expression == c.Expression {
			return true
		}
	}
	return false
}

// FilterCandidates removes candidates that were previously rejected or accepted.
func FilterCandidates(candidates []infer.Candidate, m *Metadata) []infer.Candidate {
	var result []infer.Candidate
	for _, c := range candidates {
		if !m.IsRejected(c) && !m.IsAccepted(c) {
			result = append(result, c)
		}
	}
	return result
}

// InteractivePropose presents candidates to the engineer and returns decisions.
// Classifications may be nil if taint analysis was not run.
func InteractivePropose(candidates []infer.Candidate, classifications map[string]*taint.InvariantClassification, r io.Reader, w io.Writer) ([]infer.Candidate, []infer.Candidate) {
	scanner := bufio.NewScanner(r)
	var accepted, rejected []infer.Candidate

	fmt.Fprintf(w, "\n  %d invariants proposed.\n\n", len(candidates))

	for i, c := range candidates {
		fmt.Fprintf(w, "  [%d] %s\n", i+1, c.Function)
		fmt.Fprintf(w, "      %s: %s\n", c.Kind, c.Expression)
		if c.Name != "" {
			fmt.Fprintf(w, "      name: %s\n", c.Name)
		}
		fmt.Fprintf(w, "      seen: %d executions, confidence: %.3f\n", c.Observations, c.Confidence)

		// Show boundary classification if available.
		key := classificationKey(c)
		if classifications != nil {
			if cl, ok := classifications[key]; ok {
				PrintClassification(w, cl)
			}
		}

		fmt.Fprintf(w, "\n      accept? [y/n] ")

		if !scanner.Scan() {
			break
		}
		response := strings.TrimSpace(strings.ToLower(scanner.Text()))

		switch response {
		case "y", "yes":
			accepted = append(accepted, c)
			fmt.Fprintf(w, "      accepted.\n\n")
		default:
			rejected = append(rejected, c)
			fmt.Fprintf(w, "      rejected.\n\n")
		}
	}

	return accepted, rejected
}

// classificationKey returns the lookup key for a candidate's classification.
func classificationKey(c infer.Candidate) string {
	return c.Function + ":" + c.ParamName + ":" + c.Expression
}

// PrintClassification renders boundary analysis for a proposal.
func PrintClassification(w io.Writer, cl *taint.InvariantClassification) {
	fmt.Fprintf(w, "\n")
	switch cl.Class {
	case taint.ClassBoundary:
		fmt.Fprintf(w, "      recommendation: VALIDATION (this function is a trust boundary)\n")
		fmt.Fprintf(w, "        Add: if !(%s) { return err }\n", cl.Expression)
	case taint.ClassValidation:
		fmt.Fprintf(w, "      recommendation: VALIDATION (unguarded path from trust boundary)\n")
		printCallPaths(w, cl.Paths)
		fmt.Fprintf(w, "        Add validation at unguarded entry points,\n")
		fmt.Fprintf(w, "        then contract here: rogare.Require(%s)\n", cl.Expression)
	case taint.ClassContract:
		fmt.Fprintf(w, "      recommendation: CONTRACT (all paths from boundaries are guarded)\n")
		if len(cl.Paths) > 0 {
			printCallPaths(w, cl.Paths)
		}
	case taint.ClassInternal:
		fmt.Fprintf(w, "      recommendation: CONTRACT (internal function, no boundary callers)\n")
	}
}

// printCallPaths renders the call paths from trust boundaries.
func printCallPaths(w io.Writer, paths []taint.CallPath) {
	fmt.Fprintf(w, "      call paths from trust boundaries:\n")
	for _, p := range paths {
		status := "UNGUARDED"
		if p.Guarded {
			status = "guarded"
		}
		for j, step := range p.Steps {
			prefix := "        "
			if j == 0 {
				if step.IsBoundary {
					prefix = "      > "
				}
			}
			arrow := "->"
			if j == 0 {
				arrow = "  "
			}
			boundaryTag := ""
			if step.IsBoundary {
				boundaryTag = " [boundary]"
			}
			fmt.Fprintf(w, "%s%s %s%s\n", prefix, arrow, step.Caller, boundaryTag)
		}
		if len(p.Steps) > 0 {
			last := p.Steps[len(p.Steps)-1]
			fmt.Fprintf(w, "        -> %s (%s)\n", last.Callee, status)
		}
	}
}

// WriteContract inserts a contract call into a Go source file.
func WriteContract(filePath string, funcName string, c infer.Candidate) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parsing %s: %w", filePath, err)
	}

	// Find the target function.
	var targetFunc *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Name.Name == funcName {
			targetFunc = fn
			break
		}
	}

	if targetFunc == nil {
		return fmt.Errorf("function %s not found in %s", funcName, filePath)
	}

	// Build the contract statement.
	stmt, err := buildContractStmt(c)
	if err != nil {
		return fmt.Errorf("building contract statement: %w", err)
	}

	// Insert at the beginning of the function body.
	targetFunc.Body.List = append([]ast.Stmt{stmt}, targetFunc.Body.List...)

	// Ensure rogare import exists.
	astutil.AddImport(fset, file, "github.com/apg/rogare")

	// Write back.
	out, err := os.Create(filePath)
	if err != nil {
		return err
	}
	defer out.Close()

	return format.Node(out, fset, file)
}

func buildContractStmt(c infer.Candidate) (ast.Stmt, error) {
	// Build: rogare.Require(expr, "name") or rogare.Ensure(func() bool { return expr }, "name")
	var src string
	switch c.Kind {
	case "Require":
		if c.Name != "" {
			src = fmt.Sprintf("package p\nfunc f() { rogare.Require(%s, %q) }", c.Expression, c.Name)
		} else {
			src = fmt.Sprintf("package p\nfunc f() { rogare.Require(%s) }", c.Expression)
		}
	case "Ensure":
		if c.Name != "" {
			src = fmt.Sprintf("package p\nfunc f() { rogare.Ensure(func() bool { return %s }, %q) }", c.Expression, c.Name)
		} else {
			src = fmt.Sprintf("package p\nfunc f() { rogare.Ensure(func() bool { return %s }) }", c.Expression)
		}
	default:
		return nil, fmt.Errorf("unsupported contract kind: %s", c.Kind)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return nil, fmt.Errorf("parsing contract expression: %w", err)
	}

	fn := file.Decls[0].(*ast.FuncDecl)
	if len(fn.Body.List) == 0 {
		return nil, fmt.Errorf("no statement generated")
	}

	// Clear all positions so format.Node doesn't insert line breaks
	// based on stale positions from the synthetic snippet.
	clearPositions(fn.Body.List[0])

	return fn.Body.List[0], nil
}

// clearPositions zeroes out all token.Pos fields in an AST subtree
// so that go/format treats the node as a single-line expression.
func clearPositions(node ast.Node) {
	ast.Inspect(node, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch x := n.(type) {
		case *ast.Ident:
			x.NamePos = token.NoPos
		case *ast.BasicLit:
			x.ValuePos = token.NoPos
		case *ast.SelectorExpr:
			// Handled by recursion into Ident children.
		case *ast.CallExpr:
			x.Lparen = token.NoPos
			x.Rparen = token.NoPos
			x.Ellipsis = token.NoPos
		case *ast.BinaryExpr:
			x.OpPos = token.NoPos
		case *ast.UnaryExpr:
			x.OpPos = token.NoPos
		case *ast.ParenExpr:
			x.Lparen = token.NoPos
			x.Rparen = token.NoPos
		case *ast.ExprStmt:
			// Handled by recursion into Expr child.
		case *ast.FuncLit:
			// For Ensure closures.
		case *ast.BlockStmt:
			x.Lbrace = token.NoPos
			x.Rbrace = token.NoPos
		case *ast.ReturnStmt:
			x.Return = token.NoPos
		case *ast.FuncType:
			x.Func = token.NoPos
		case *ast.FieldList:
			x.Opening = token.NoPos
			x.Closing = token.NoPos
		}
		return true
	})
}
