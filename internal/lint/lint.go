// Package lint orchestrates contract-specific linting by combining
// static analysis and satisfiability checking.
package lint

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"sort"

	"github.com/apg/rogare/internal/analysis"
	"github.com/apg/rogare/internal/sat"
	"golang.org/x/tools/go/packages"
)

// Severity indicates the severity of a diagnostic.
type Severity int

const (
	SeverityError   Severity = iota
	SeverityWarning
)

func (s Severity) String() string {
	if s == SeverityError {
		return "ERROR"
	}
	return "WARNING"
}

// Diagnostic represents a single lint finding.
type Diagnostic struct {
	Pos      token.Position
	Severity Severity
	Message  string
	Detail   string // optional additional context
}

// Run performs contract linting on the given package patterns and returns
// all diagnostics found.
func Run(patterns []string) ([]Diagnostic, error) {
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

	var diags []Diagnostic

	for _, pkg := range pkgs {
		// Report package load errors.
		for _, e := range pkg.Errors {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				Message:  e.Msg,
			})
		}
		if len(pkg.Errors) > 0 {
			continue
		}

		d := lintPackage(pkg)
		diags = append(diags, d...)
	}

	sort.Slice(diags, func(i, j int) bool {
		if diags[i].Pos.Filename != diags[j].Pos.Filename {
			return diags[i].Pos.Filename < diags[j].Pos.Filename
		}
		return diags[i].Pos.Line < diags[j].Pos.Line
	})

	return diags, nil
}

func lintPackage(pkg *packages.Package) []Diagnostic {
	var diags []Diagnostic

	for _, file := range pkg.Syntax {
		fileDiags := lintFile(pkg.Fset, pkg.TypesInfo, pkg.Types, file)
		diags = append(diags, fileDiags...)
	}

	return diags
}

func lintFile(fset *token.FileSet, info *types.Info, typePkg *types.Package, file *ast.File) []Diagnostic {
	var diags []Diagnostic

	// Find contract call sites.
	sites := findContractSites(info, file)

	for _, site := range sites {
		pos := fset.Position(site.Call.Pos())

		// Check for assignment typo in condition.
		if site.Expr != nil {
			if hasAssignment(site.Expr) {
				diags = append(diags, Diagnostic{
					Pos:      pos,
					Severity: SeverityError,
					Message:  "possible assignment in contract predicate",
					Detail:   "did you mean == instead of =?",
				})
			}
		}

		// Run satisfiability check on the condition expression.
		if site.Expr != nil {
			result := sat.Check(site.Expr, info)
			switch result.Status {
			case sat.Unsatisfiable:
				diags = append(diags, Diagnostic{
					Pos:      pos,
					Severity: SeverityError,
					Message:  "unsatisfiable contract",
					Detail:   result.Message,
				})
			case sat.Tautological:
				diags = append(diags, Diagnostic{
					Pos:      pos,
					Severity: SeverityWarning,
					Message:  "tautological contract provides no value",
					Detail:   result.Message,
				})
			}
		}

		// Check for impure expressions.
		if site.Expr != nil {
			violations := checkExprPurity(info, typePkg, site.Expr)
			for _, v := range violations {
				diags = append(diags, Diagnostic{
					Pos:      fset.Position(v.Pos),
					Severity: SeverityWarning,
					Message:  "impure expression in contract predicate",
					Detail:   v.Message,
				})
			}
		}
	}

	// Check invariant methods.
	invDiags := lintInvariantMethods(fset, info, typePkg, file)
	diags = append(diags, invDiags...)

	return diags
}

// contractSite is a simplified version of analysis.ContractSite for
// direct AST walking (without the full analysis framework).
type contractSite struct {
	Kind analysis.ContractKind
	Name string
	Expr ast.Expr
	Call *ast.CallExpr
}

const rogareImportPath = "github.com/apg/rogare"

var kindMap = map[string]analysis.ContractKind{
	"Require":         analysis.KindRequire,
	"Ensure":          analysis.KindEnsure,
	"Assert":          analysis.KindAssert,
	"CriticalRequire": analysis.KindCriticalRequire,
	"CriticalEnsure":  analysis.KindCriticalEnsure,
}

func findContractSites(info *types.Info, file *ast.File) []contractSite {
	var sites []contractSite

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		kind, ok := kindMap[sel.Sel.Name]
		if !ok {
			return true
		}

		// Verify it's the rogare package.
		obj := info.Uses[sel.Sel]
		if obj == nil {
			return true
		}
		fn, ok := obj.(*types.Func)
		if !ok {
			return true
		}
		if fn.Pkg() == nil || fn.Pkg().Path() != rogareImportPath {
			return true
		}

		site := contractSite{
			Kind: kind,
			Call: call,
		}

		if len(call.Args) > 0 {
			site.Expr = call.Args[0]
		}
		if len(call.Args) >= 2 {
			if lit, ok := call.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				site.Name = lit.Value[1 : len(lit.Value)-1]
			}
		}

		sites = append(sites, site)
		return true
	})

	return sites
}

// purityViolation is a simplified version for direct use.
type purityViolation struct {
	Pos     token.Pos
	Message string
}

func checkExprPurity(info *types.Info, pkg *types.Package, expr ast.Expr) []purityViolation {
	var violations []purityViolation
	checkPurityExprWalk(info, pkg, expr, &violations)
	return violations
}

func checkPurityExprWalk(info *types.Info, pkg *types.Package, expr ast.Expr, violations *[]purityViolation) {
	if expr == nil {
		return
	}

	switch e := expr.(type) {
	case *ast.CallExpr:
		checkPurityCallDirect(info, pkg, e, violations)
		for _, arg := range e.Args {
			checkPurityExprWalk(info, pkg, arg, violations)
		}

	case *ast.UnaryExpr:
		if e.Op == token.ARROW {
			*violations = append(*violations, purityViolation{
				Pos:     e.Pos(),
				Message: "channel receive in contract expression",
			})
		}
		checkPurityExprWalk(info, pkg, e.X, violations)

	case *ast.BinaryExpr:
		checkPurityExprWalk(info, pkg, e.X, violations)
		checkPurityExprWalk(info, pkg, e.Y, violations)

	case *ast.ParenExpr:
		checkPurityExprWalk(info, pkg, e.X, violations)

	case *ast.SelectorExpr:
		checkPurityExprWalk(info, pkg, e.X, violations)

	case *ast.IndexExpr:
		checkPurityExprWalk(info, pkg, e.X, violations)
		checkPurityExprWalk(info, pkg, e.Index, violations)

	case *ast.FuncLit:
		// Closures in Ensure — check body.
		if e.Body != nil {
			for _, stmt := range e.Body.List {
				checkPurityStmtWalk(info, pkg, stmt, violations)
			}
		}
	}
}

func checkPurityCallDirect(info *types.Info, pkg *types.Package, call *ast.CallExpr, violations *[]purityViolation) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}

	obj := info.Uses[sel.Sel]
	if obj == nil {
		return
	}

	fn, ok := obj.(*types.Func)
	if !ok {
		return
	}

	fnPkg := fn.Pkg()
	if fnPkg == nil {
		return // builtin
	}

	// Allow rogare package functions.
	if fnPkg.Path() == rogareImportPath {
		return
	}

	// Cross-package call.
	if fnPkg != pkg {
		*violations = append(*violations, purityViolation{
			Pos:     call.Pos(),
			Message: "cross-package function call: " + fnPkg.Path() + "." + sel.Sel.Name,
		})
	}
}

func checkPurityStmtWalk(info *types.Info, pkg *types.Package, stmt ast.Stmt, violations *[]purityViolation) {
	if stmt == nil {
		return
	}

	switch s := stmt.(type) {
	case *ast.ExprStmt:
		checkPurityExprWalk(info, pkg, s.X, violations)
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			checkPurityExprWalk(info, pkg, r, violations)
		}
	case *ast.AssignStmt:
		*violations = append(*violations, purityViolation{
			Pos:     s.Pos(),
			Message: "assignment in contract expression",
		})
	case *ast.GoStmt:
		*violations = append(*violations, purityViolation{
			Pos:     s.Pos(),
			Message: "goroutine launch in contract expression",
		})
	case *ast.SendStmt:
		*violations = append(*violations, purityViolation{
			Pos:     s.Pos(),
			Message: "channel send in contract expression",
		})
	}
}

func hasAssignment(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		if assign, ok := n.(*ast.AssignStmt); ok {
			if assign.Tok == token.ASSIGN {
				found = true
			}
		}
		return true
	})
	return found
}

func lintInvariantMethods(fset *token.FileSet, info *types.Info, pkg *types.Package, file *ast.File) []Diagnostic {
	var diags []Diagnostic

	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok {
			return true
		}

		if fn.Name.Name != "Invariant" && fn.Name.Name != "CriticalInvariant" {
			return true
		}

		if fn.Recv == nil || len(fn.Recv.List) == 0 {
			return true
		}

		// Check the return expression for satisfiability if it's a simple return.
		if fn.Body != nil && len(fn.Body.List) == 1 {
			if ret, ok := fn.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
				result := sat.Check(ret.Results[0], info)
				pos := fset.Position(fn.Pos())
				switch result.Status {
				case sat.Unsatisfiable:
					diags = append(diags, Diagnostic{
						Pos:      pos,
						Severity: SeverityError,
						Message:  fmt.Sprintf("unsatisfiable %s method", fn.Name.Name),
						Detail:   result.Message,
					})
				case sat.Tautological:
					diags = append(diags, Diagnostic{
						Pos:      pos,
						Severity: SeverityWarning,
						Message:  fmt.Sprintf("tautological %s method provides no value", fn.Name.Name),
						Detail:   result.Message,
					})
				}
			}
		}

		return true
	})

	return diags
}

// HasErrors reports whether any diagnostics are errors.
func HasErrors(diags []Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

// PrintText writes diagnostics in a human-readable format.
func PrintText(w io.Writer, diags []Diagnostic) {
	for _, d := range diags {
		if d.Pos.IsValid() {
			fmt.Fprintf(w, "  %s:%d  %-7s  %s\n", d.Pos.Filename, d.Pos.Line, d.Severity, d.Message)
		} else {
			fmt.Fprintf(w, "  %-7s  %s\n", d.Severity, d.Message)
		}
		if d.Detail != "" {
			fmt.Fprintf(w, "          %s\n", d.Detail)
		}
	}
}

// PrintJSON writes diagnostics as JSON.
func PrintJSON(w io.Writer, diags []Diagnostic) error {
	type jsonDiag struct {
		File     string `json:"file,omitempty"`
		Line     int    `json:"line,omitempty"`
		Severity string `json:"severity"`
		Message  string `json:"message"`
		Detail   string `json:"detail,omitempty"`
	}

	var jd []jsonDiag
	for _, d := range diags {
		jd = append(jd, jsonDiag{
			File:     d.Pos.Filename,
			Line:     d.Pos.Line,
			Severity: d.Severity.String(),
			Message:  d.Message,
			Detail:   d.Detail,
		})
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(jd)
}
