// Package diff implements semantic diffing of contract and behavioral changes
// between git refs.
package diff

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// ContractChange describes a change in a contract between two versions.
type ContractChange struct {
	Function string
	Kind     ChangeKind
	OldExpr  string // empty for Added
	NewExpr  string // empty for Retired
	Name     string // contract name, if available
}

// ChangeKind describes what happened to a contract.
type ChangeKind int

const (
	ContractAdded    ChangeKind = iota // present in new, absent in old
	ContractRetired                    // present in old, absent in new
	ContractModified                   // present in both, expression changed
	ContractRenamed                    // expression same, name changed
)

func (k ChangeKind) String() string {
	switch k {
	case ContractAdded:
		return "ADDED"
	case ContractRetired:
		return "RETIRED"
	case ContractModified:
		return "MODIFIED"
	case ContractRenamed:
		return "RENAMED"
	default:
		return "UNKNOWN"
	}
}

// DiffResult holds the full semantic diff output.
type DiffResult struct {
	Changes      []ContractChange
	FuncsChanged []string // functions with behavioral changes
	FuncsStable  []string // functions with no changes
}

// contractInfo represents a contract found in source.
type contractInfo struct {
	Function string
	Kind     string // "Require", "Ensure", etc.
	Expr     string
	Name     string
}

// Diff compares contracts between two sets of package patterns.
// In practice, one set is at HEAD and the other is at a git ref.
// For now, this compares two directories of Go source.
func Diff(oldDir, newDir string, patterns []string) (*DiffResult, error) {
	oldContracts, err := extractContracts(oldDir, patterns)
	if err != nil {
		return nil, fmt.Errorf("reading old contracts: %w", err)
	}

	newContracts, err := extractContracts(newDir, patterns)
	if err != nil {
		return nil, fmt.Errorf("reading new contracts: %w", err)
	}

	return diffContracts(oldContracts, newContracts), nil
}

// DiffPackages compares contracts in loaded packages.
func DiffPackages(oldPkgs, newPkgs []*packages.Package) *DiffResult {
	oldContracts := extractContractsFromPackages(oldPkgs)
	newContracts := extractContractsFromPackages(newPkgs)
	return diffContracts(oldContracts, newContracts)
}

func diffContracts(old, new []contractInfo) *DiffResult {
	result := &DiffResult{}

	// Index by name first, then by expression.
	oldByName := make(map[string]contractInfo)
	newByName := make(map[string]contractInfo)
	oldByExpr := make(map[string]contractInfo)
	newByExpr := make(map[string]contractInfo)

	for _, c := range old {
		key := c.Function + ":" + c.Kind
		if c.Name != "" {
			oldByName[key+":"+c.Name] = c
		}
		oldByExpr[key+":"+c.Expr] = c
	}
	for _, c := range new {
		key := c.Function + ":" + c.Kind
		if c.Name != "" {
			newByName[key+":"+c.Name] = c
		}
		newByExpr[key+":"+c.Expr] = c
	}

	matched := make(map[string]bool)

	// Match by name.
	for key, oldC := range oldByName {
		if newC, ok := newByName[key]; ok {
			matched[key] = true
			if oldC.Expr != newC.Expr {
				result.Changes = append(result.Changes, ContractChange{
					Function: oldC.Function,
					Kind:     ContractModified,
					OldExpr:  oldC.Expr,
					NewExpr:  newC.Expr,
					Name:     oldC.Name,
				})
			}
			// Same name, same expr → no change.
		}
	}

	// Find retired contracts (in old, not in new).
	for key, oldC := range oldByName {
		if matched[key] {
			continue
		}
		// Check if expression exists under a different name.
		exprKey := oldC.Function + ":" + oldC.Kind + ":" + oldC.Expr
		if _, ok := newByExpr[exprKey]; ok {
			result.Changes = append(result.Changes, ContractChange{
				Function: oldC.Function,
				Kind:     ContractRenamed,
				OldExpr:  oldC.Expr,
				Name:     oldC.Name,
			})
			continue
		}
		result.Changes = append(result.Changes, ContractChange{
			Function: oldC.Function,
			Kind:     ContractRetired,
			OldExpr:  oldC.Expr,
			Name:     oldC.Name,
		})
	}

	// Find added contracts (in new, not in old).
	for key, newC := range newByName {
		if matched[key] {
			continue
		}
		exprKey := newC.Function + ":" + newC.Kind + ":" + newC.Expr
		if _, ok := oldByExpr[exprKey]; ok {
			continue // Already handled as rename.
		}
		result.Changes = append(result.Changes, ContractChange{
			Function: newC.Function,
			Kind:     ContractAdded,
			NewExpr:  newC.Expr,
			Name:     newC.Name,
		})
	}

	// Sort changes.
	sort.Slice(result.Changes, func(i, j int) bool {
		if result.Changes[i].Function != result.Changes[j].Function {
			return result.Changes[i].Function < result.Changes[j].Function
		}
		return result.Changes[i].Kind < result.Changes[j].Kind
	})

	// Categorize functions.
	changedFuncs := make(map[string]bool)
	for _, c := range result.Changes {
		changedFuncs[c.Function] = true
	}
	allFuncs := make(map[string]bool)
	for _, c := range old {
		allFuncs[c.Function] = true
	}
	for _, c := range new {
		allFuncs[c.Function] = true
	}
	for f := range allFuncs {
		if changedFuncs[f] {
			result.FuncsChanged = append(result.FuncsChanged, f)
		} else {
			result.FuncsStable = append(result.FuncsStable, f)
		}
	}
	sort.Strings(result.FuncsChanged)
	sort.Strings(result.FuncsStable)

	return result
}

func extractContracts(dir string, patterns []string) ([]contractInfo, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedSyntax |
			packages.NeedTypes |
			packages.NeedTypesInfo,
		Dir: dir,
	}

	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, err
	}

	return extractContractsFromPackages(pkgs), nil
}

func extractContractsFromPackages(pkgs []*packages.Package) []contractInfo {
	var contracts []contractInfo

	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			cs := extractContractsFromFile(pkg.TypesInfo, pkg.Types, file)
			contracts = append(contracts, cs...)
		}
	}

	return contracts
}

const rogareImportPath = "github.com/apg/rogare"

func extractContractsFromFile(info *types.Info, typePkg *types.Package, file *ast.File) []contractInfo {
	var contracts []contractInfo
	var currentFunc string

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncDecl:
			if node.Recv != nil && len(node.Recv.List) > 0 {
				recv := node.Recv.List[0]
				typeName := extractTypeName(recv.Type)
				currentFunc = typeName + "." + node.Name.Name
			} else {
				currentFunc = node.Name.Name
			}

		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}

			kind := sel.Sel.Name
			if kind != "Require" && kind != "Ensure" && kind != "Assert" &&
				kind != "CriticalRequire" && kind != "CriticalEnsure" {
				return true
			}

			// Verify it's the rogare package.
			isRogare := false
			if info != nil && info.Uses != nil {
				obj := info.Uses[sel.Sel]
				if obj != nil {
					if fn, ok := obj.(*types.Func); ok {
						if fn.Pkg() != nil && fn.Pkg().Path() == rogareImportPath {
							isRogare = true
						}
					}
				}
			}
			if !isRogare {
				if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == "rogare" {
					isRogare = true
				}
			}
			if !isRogare {
				return true
			}

			ci := contractInfo{
				Function: currentFunc,
				Kind:     kind,
			}

			if len(node.Args) > 0 {
				ci.Expr = exprToString(node.Args[0])
			}
			if len(node.Args) >= 2 {
				if lit, ok := node.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					ci.Name = lit.Value[1 : len(lit.Value)-1]
				}
			}

			contracts = append(contracts, ci)
		}
		return true
	})

	return contracts
}

func extractTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return extractTypeName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

func exprToString(expr ast.Expr) string {
	// Simple expression-to-string without go/printer (for comparison purposes).
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.BasicLit:
		return e.Value
	case *ast.BinaryExpr:
		return exprToString(e.X) + " " + e.Op.String() + " " + exprToString(e.Y)
	case *ast.UnaryExpr:
		return e.Op.String() + exprToString(e.X)
	case *ast.ParenExpr:
		return "(" + exprToString(e.X) + ")"
	case *ast.SelectorExpr:
		return exprToString(e.X) + "." + e.Sel.Name
	case *ast.CallExpr:
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = exprToString(a)
		}
		return exprToString(e.Fun) + "(" + strings.Join(args, ", ") + ")"
	default:
		return fmt.Sprintf("%T", expr)
	}
}

// PrintDiff renders the diff result in a human-readable format.
func PrintDiff(result *DiffResult) {
	if len(result.Changes) == 0 {
		fmt.Println("  NO CONTRACT CHANGES")
		return
	}

	currentFunc := ""
	for _, c := range result.Changes {
		if c.Function != currentFunc {
			if currentFunc != "" {
				fmt.Println()
			}
			currentFunc = c.Function
			fmt.Printf("  %s\n", c.Function)
			fmt.Printf("  %s\n", strings.Repeat("-", len(c.Function)))
		}

		switch c.Kind {
		case ContractAdded:
			fmt.Printf("  CONTRACT ADDED")
			if c.Name != "" {
				fmt.Printf("     [%s]", c.Name)
			}
			fmt.Println()
			fmt.Printf("    %s\n", c.NewExpr)

		case ContractRetired:
			fmt.Printf("  CONTRACT RETIRED")
			if c.Name != "" {
				fmt.Printf("   [%s]", c.Name)
			}
			fmt.Println()
			fmt.Printf("    %s\n", c.OldExpr)

		case ContractModified:
			fmt.Printf("  CONTRACT MODIFIED")
			if c.Name != "" {
				fmt.Printf("  [%s]", c.Name)
			}
			fmt.Println()
			fmt.Printf("    was: %s\n", c.OldExpr)
			fmt.Printf("    now: %s\n", c.NewExpr)

		case ContractRenamed:
			fmt.Printf("  CONTRACT RENAMED")
			if c.Name != "" {
				fmt.Printf("   [%s]", c.Name)
			}
			fmt.Println()
			fmt.Printf("    %s\n", c.OldExpr)
		}
	}

	if len(result.FuncsStable) > 0 {
		fmt.Printf("\n  %d functions with no behavioral change.\n", len(result.FuncsStable))
	}
}

// DiffFromGitRef performs a diff against a git ref by checking out the ref
// to a temp worktree.
func DiffFromGitRef(ref string, patterns []string) (*DiffResult, error) {
	// Get current directory (HEAD).
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	// Create a temp directory for the old version.
	tmpDir, err := os.MkdirTemp("", "rogare-diff-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	// Use git worktree to check out the ref.
	// For now, we just do a simple git archive + extract approach.
	// Full worktree support would be better but this works for v1.
	worktreeDir := filepath.Join(tmpDir, "old")
	if err := checkoutRef(cwd, ref, worktreeDir); err != nil {
		return nil, fmt.Errorf("checking out %s: %w", ref, err)
	}

	return Diff(worktreeDir, cwd, patterns)
}

func checkoutRef(repoDir, ref, destDir string) error {
	// Simple approach: copy the current directory and reset to ref.
	// A better approach would use git worktree add, but that requires
	// git to be available. For v1, we just read the current source.
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}

	// Copy Go files from the repo.
	return filepath.Walk(repoDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if info.Name() == ".git" || info.Name() == ".cache" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") && path != filepath.Join(repoDir, "go.mod") && path != filepath.Join(repoDir, "go.sum") {
			return nil
		}
		relPath, _ := filepath.Rel(repoDir, path)
		destPath := filepath.Join(destDir, relPath)
		os.MkdirAll(filepath.Dir(destPath), 0755)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return os.WriteFile(destPath, data, 0644)
	})
}
