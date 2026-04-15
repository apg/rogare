package rewrite

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"
)

// BuildConfig configures a build interception run.
type BuildConfig struct {
	// Patterns are the Go package patterns to build (e.g., "./...", "./cmd/app").
	Patterns []string

	// Target controls contract stripping and probe injection.
	Target Target

	// CacheDir is where rewritten source is stored.
	// Default: ~/.cache/rogare/
	CacheDir string

	// GoCommand is the Go subcommand to run: "run", "test", or "build".
	GoCommand string

	// ExtraArgs are additional arguments passed to the Go command.
	ExtraArgs []string

	// OutputPath is the output binary path for "build" command.
	OutputPath string

	// InjectProbes controls whether observation probes are injected.
	// This is separate from contract enforcement.
	InjectProbes bool
}

// Build performs the full build interception pipeline:
// 1. Load packages
// 2. Rewrite source to cache directory
// 3. Invoke standard Go toolchain against rewritten source
func Build(cfg BuildConfig) error {
	if cfg.CacheDir == "" {
		home, _ := os.UserHomeDir()
		cfg.CacheDir = filepath.Join(home, ".cache", "rogare")
	}

	// Load packages with full type info.
	loadCfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedSyntax |
			packages.NeedTypes |
			packages.NeedTypesInfo |
			packages.NeedImports |
			packages.NeedModule |
			packages.NeedDeps,
	}

	pkgs, err := packages.Load(loadCfg, cfg.Patterns...)
	if err != nil {
		return fmt.Errorf("loading packages: %w", err)
	}

	// Check for package load errors.
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			return fmt.Errorf("package %s: %s", pkg.PkgPath, e.Msg)
		}
	}

	if len(pkgs) == 0 {
		return fmt.Errorf("no packages found matching %v", cfg.Patterns)
	}

	// Use cwd as the root directory — patterns like ./api/... are relative
	// to it, so the rewrite dir must mirror the cwd's structure.
	rootDir, _ := os.Getwd()

	// Collect all unique modules from loaded packages.
	type moduleInfo struct {
		Path string
		Dir  string
	}
	seenModules := make(map[string]moduleInfo)
	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Dir != "" {
			seenModules[pkg.Module.Dir] = moduleInfo{
				Path: pkg.Module.Path,
				Dir:  pkg.Module.Dir,
			}
		}
	}

	// Compute cache directory for this rewrite.
	contentHash := computeContentHash(pkgs, cfg.Target)
	rewriteDir := filepath.Join(cfg.CacheDir, contentHash)

	// Rewrite all source files, using cwd as root so directory structure
	// is preserved relative to where the user invoked rog.
	if err := rewritePackages(pkgs, cfg.Target, rootDir, rewriteDir, cfg.InjectProbes); err != nil {
		return fmt.Errorf("rewriting source: %w", err)
	}

	// Generate probe init files for each package if observation is enabled.
	if cfg.InjectProbes {
		for _, pkg := range pkgs {
			pkgDir := ""
			if len(pkg.GoFiles) > 0 {
				rel, err := filepath.Rel(rootDir, filepath.Dir(pkg.GoFiles[0]))
				if err == nil {
					pkgDir = rel
				}
			}
			if err := WriteProbeInit(rewriteDir, pkg.Name, pkgDir, cfg.GoCommand == "test"); err != nil {
				return fmt.Errorf("writing probe init for %s: %w", pkg.PkgPath, err)
			}
		}
	}

	// Set up module files. If there's a go.work, copy it. Otherwise
	// copy go.mod from each module, placing them at the correct relative
	// paths within the rewrite dir.
	goWorkPath := filepath.Join(rootDir, "go.work")
	if _, err := os.Stat(goWorkPath); err == nil {
		if err := setupWorkspace(rootDir, rewriteDir); err != nil {
			return fmt.Errorf("setting up workspace: %w", err)
		}
	} else {
		// Single or multiple modules without go.work.
		for _, mod := range seenModules {
			relModDir, _ := filepath.Rel(rootDir, mod.Dir)
			destModDir := filepath.Join(rewriteDir, relModDir)
			if err := setupModule(mod.Dir, destModDir, mod.Path); err != nil {
				return fmt.Errorf("setting up module %s: %w", mod.Path, err)
			}
		}
		// Symlink from the root dir (cwd) so directory structure is preserved.
		symlinkDirs(rootDir, rewriteDir)
	}

	// Resolve all dependency checksums. Replace directives pointing to
	// local modules may introduce transitive deps not in the original go.sum.
	// For workspaces, run tidy in each module dir; otherwise at the root.
	if _, err := os.Stat(filepath.Join(rewriteDir, "go.work")); err == nil {
		// Workspace mode — tidy each module.
		for _, mod := range seenModules {
			relModDir, _ := filepath.Rel(rootDir, mod.Dir)
			destModDir := filepath.Join(rewriteDir, relModDir)
			tidyCmd := exec.Command("go", "mod", "tidy")
			tidyCmd.Dir = destModDir
			tidyCmd.Env = append(os.Environ(), "GOFLAGS=", "GONOSUMCHECK=*", "GONOSUMDB=*")
			tidyCmd.CombinedOutput() // best-effort
		}
	} else {
		tidyCmd := exec.Command("go", "mod", "tidy")
		tidyCmd.Dir = rewriteDir
		tidyCmd.Env = append(os.Environ(), "GOFLAGS=", "GONOSUMCHECK=*", "GONOSUMDB=*", "GOWORK=off")
		tidyCmd.CombinedOutput() // best-effort
	}

	// Invoke the Go toolchain.
	return invokeGo(cfg, rewriteDir, pkgs)
}

func computeContentHash(pkgs []*packages.Package, target Target) string {
	h := sha256.New()
	fmt.Fprintf(h, "target:%d\n", target)
	for _, pkg := range pkgs {
		for _, f := range pkg.GoFiles {
			data, err := os.ReadFile(f)
			if err == nil {
				fmt.Fprintf(h, "file:%s:%x\n", f, sha256.Sum256(data))
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:16]
}

func rewritePackages(pkgs []*packages.Package, target Target, moduleDir, rewriteDir string, injectProbes bool) error {
	for _, pkg := range pkgs {
		fset := pkg.Fset
		info := pkg.TypesInfo

		rewriter := New(fset, info, target)

		for i, file := range pkg.Syntax {
			if i >= len(pkg.GoFiles) {
				continue
			}
			origPath := pkg.GoFiles[i]

			// Compute relative path from module root.
			relPath, err := filepath.Rel(moduleDir, origPath)
			if err != nil {
				relPath = origPath
			}

			// Rewrite the AST.
			rewriter.RewriteFile(file)
			rewriter.InjectInvariants(file)

			// Inject observation probes if requested.
			if injectProbes {
				rewriter.InjectProbes(file)
				// Clear comments to prevent go/printer from interleaving
				// them with injected AST nodes at token.NoPos.
				file.Comments = nil
			}

			// Write to cache directory.
			destPath := filepath.Join(rewriteDir, relPath)
			if err := writeRewrittenFile(fset, file, destPath); err != nil {
				return fmt.Errorf("writing %s: %w", relPath, err)
			}
		}
	}
	return nil
}

func writeRewrittenFile(fset *token.FileSet, file *ast.File, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}

	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer f.Close()

	// Use go/printer to emit, then format for canonical style.
	cfg := printer.Config{
		Mode:     printer.UseSpaces | printer.TabIndent,
		Tabwidth: 8,
	}
	if err := cfg.Fprint(f, fset, file); err != nil {
		return err
	}

	return nil
}

// setupWorkspace copies go.work and all module go.mod/go.sum files,
// adjusting paths for the rewrite directory.
func setupWorkspace(rootDir, rewriteDir string) error {
	// Copy go.work, resolving relative use directives.
	goWorkPath := filepath.Join(rootDir, "go.work")
	goWorkData, err := os.ReadFile(goWorkPath)
	if err != nil {
		return fmt.Errorf("reading go.work: %w", err)
	}

	// Parse and fix up use directives to point to rewrite dir copies.
	// For now, just copy it as-is — use directives are relative and will
	// resolve correctly since we mirror the directory structure.
	destGoWork := filepath.Join(rewriteDir, "go.work")
	if err := os.MkdirAll(rewriteDir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(destGoWork, goWorkData, 0644); err != nil {
		return err
	}

	// Copy go.work.sum if it exists.
	goWorkSumPath := filepath.Join(rootDir, "go.work.sum")
	if data, err := os.ReadFile(goWorkSumPath); err == nil {
		os.WriteFile(filepath.Join(rewriteDir, "go.work.sum"), data, 0644)
	}

	// Set up each module referenced by go.work use directives.
	// Parse use directives from the go.work content.
	for _, line := range strings.Split(string(goWorkData), "\n") {
		line = strings.TrimSpace(line)
		// Match "use" directives: single line "use ./dir" or block entries.
		// Simple parsing: look for lines that could be use directory entries.
		dir := ""
		if strings.HasPrefix(line, "use ") {
			dir = strings.TrimSpace(strings.TrimPrefix(line, "use "))
		} else if strings.HasPrefix(line, "./") || strings.HasPrefix(line, ".") {
			// Could be inside a use ( ... ) block.
			dir = line
		}
		if dir == "" || dir == "(" || dir == ")" {
			continue
		}

		modDir := filepath.Join(rootDir, dir)
		if _, err := os.Stat(filepath.Join(modDir, "go.mod")); err != nil {
			continue
		}

		// Read module path from go.mod.
		goModData, err := os.ReadFile(filepath.Join(modDir, "go.mod"))
		if err != nil {
			continue
		}
		mf, err := modfile.Parse("go.mod", goModData, nil)
		if err != nil {
			continue
		}

		destModDir := filepath.Join(rewriteDir, dir)
		if err := setupModule(modDir, destModDir, mf.Module.Mod.Path); err != nil {
			return fmt.Errorf("setting up workspace module %s: %w", dir, err)
		}
	}

	// Symlink everything from rootDir.
	symlinkDirs(rootDir, rewriteDir)

	return nil
}

func setupModule(moduleDir, rewriteDir, modulePath string) error {
	// Copy go.mod, resolving relative replace directives to absolute
	// paths since the rewrite dir is in a different location.
	goModPath := filepath.Join(moduleDir, "go.mod")
	goModData, err := os.ReadFile(goModPath)
	if err != nil {
		return fmt.Errorf("reading go.mod: %w", err)
	}

	mf, err := modfile.Parse(goModPath, goModData, nil)
	if err != nil {
		return fmt.Errorf("parsing go.mod: %w", err)
	}

	for _, rep := range mf.Replace {
		if rep.New.Version == "" && !filepath.IsAbs(rep.New.Path) {
			// Relative local replace — resolve against the original module dir.
			abs := filepath.Join(moduleDir, rep.New.Path)
			abs, _ = filepath.Abs(abs)
			mf.AddReplace(rep.Old.Path, rep.Old.Version, abs, "")
		}
	}

	goModOut, err := mf.Format()
	if err != nil {
		return fmt.Errorf("formatting go.mod: %w", err)
	}

	destGoMod := filepath.Join(rewriteDir, "go.mod")
	if err := os.MkdirAll(rewriteDir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(destGoMod, goModOut, 0644); err != nil {
		return err
	}

	// Merge go.sum from the module and any replaced modules so that
	// transitive dependency checksums are available.
	var goSumLines []string
	goSumPath := filepath.Join(moduleDir, "go.sum")
	if data, err := os.ReadFile(goSumPath); err == nil {
		goSumLines = append(goSumLines, strings.Split(string(data), "\n")...)
	}

	// Also include go.sum from any local replace targets.
	for _, rep := range mf.Replace {
		if rep.New.Version == "" { // local replace
			repSumPath := filepath.Join(rep.New.Path, "go.sum")
			if data, err := os.ReadFile(repSumPath); err == nil {
				goSumLines = append(goSumLines, strings.Split(string(data), "\n")...)
			}
		}
	}

	if len(goSumLines) > 0 {
		// Deduplicate.
		seen := make(map[string]bool)
		var unique []string
		for _, line := range goSumLines {
			if line != "" && !seen[line] {
				seen[line] = true
				unique = append(unique, line)
			}
		}
		destGoSum := filepath.Join(rewriteDir, "go.sum")
		os.WriteFile(destGoSum, []byte(strings.Join(unique, "\n")+"\n"), 0644)
	}

	return nil
}

func symlinkDirs(moduleDir, rewriteDir string) {
	symlinkRecursive(moduleDir, rewriteDir)
}

// symlinkRecursive mirrors srcDir into destDir, symlinking entries that
// don't exist in destDir and recursing into directories that exist in both.
func symlinkRecursive(srcDir, destDir string) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		// Skip files/dirs we manage or that shouldn't be copied.
		if name == ".git" || name == ".cache" || name == "go.mod" || name == "go.sum" || name == "go.work" || name == "go.work.sum" {
			continue
		}
		dest := filepath.Join(destDir, name)
		src := filepath.Join(srcDir, name)

		destInfo, err := os.Lstat(dest)
		if err != nil {
			// Doesn't exist in dest — symlink the whole thing.
			os.Symlink(src, dest)
			continue
		}

		// If dest exists as a real directory (not a symlink), recurse
		// into it to fill in missing entries (e.g., subdirectories,
		// testdata, non-Go files alongside rewritten Go files).
		if destInfo.Mode().IsDir() && entry.IsDir() {
			symlinkRecursive(src, dest)
		}
	}
}

func invokeGo(cfg BuildConfig, rewriteDir string, pkgs []*packages.Package) error {
	args := []string{cfg.GoCommand}

	// For build, add output path.
	if cfg.GoCommand == "build" && cfg.OutputPath != "" {
		args = append(args, "-o", cfg.OutputPath)
	}

	// Add extra args.
	args = append(args, cfg.ExtraArgs...)

	// Add package patterns — use relative paths from rewrite dir.
	args = append(args, cfg.Patterns...)

	cmd := exec.Command("go", args...)
	cmd.Dir = rewriteDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	// Set environment for the rewrite dir.
	env := append(os.Environ(),
		"GONOSUMCHECK=*",
		"GONOSUMDB=*",
	)

	// If the rewrite dir has a go.work, let workspace mode operate normally.
	// Otherwise disable workspace mode and use -mod=mod for go.sum updates.
	if _, err := os.Stat(filepath.Join(rewriteDir, "go.work")); err == nil {
		env = append(env, "GOFLAGS=")
	} else {
		env = append(env, "GOFLAGS=-mod=mod", "GOWORK=off")
	}
	cmd.Env = env

	return cmd.Run()
}

// RewriteSource is a convenience function that takes Go source code,
// rewrites it according to the target, and returns the rewritten source.
// Useful for testing.
func RewriteSource(src []byte, target Target) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "test.go", src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parsing: %w", err)
	}

	// Type-check to get type info.
	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Uses:  make(map[*ast.Ident]types.Object),
		Defs:  make(map[*ast.Ident]types.Object),
	}

	conf := types.Config{
		Importer: nil, // We can't resolve imports in isolation.
		Error:    func(err error) {}, // Ignore type errors for testing.
	}
	conf.Check("test", fset, []*ast.File{file}, info)

	rewriter := New(fset, info, target)
	rewriter.RewriteFile(file)
	rewriter.InjectInvariants(file)

	var buf strings.Builder
	cfg := printer.Config{
		Mode:     printer.UseSpaces | printer.TabIndent,
		Tabwidth: 8,
	}
	if err := cfg.Fprint(&buf, fset, file); err != nil {
		return nil, err
	}

	return []byte(buf.String()), nil
}
