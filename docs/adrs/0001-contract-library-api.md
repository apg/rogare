# ADR 0001: Contract Library API Design

## Status

Accepted

## Context

The contract library is the public API surface of rogare. Every Go program using rogare imports this package and writes contract expressions using its functions. The design must satisfy competing constraints:

1. **Compile under standard `go build`** — no build tags, no code generation, no preprocessing required for the code to be valid Go.
2. **Zero runtime cost as no-ops** — under standard `go build`, contract functions must do nothing.
3. **Named contracts for diffing** — contracts need an optional stable name for `rog diff` to track identity across refactors.
4. **Type-safe `Old` capture** — `Old(expr)` must preserve the type of `expr` without casts.
5. **Collection helpers must work without rogare** — helpers like `Sum`, `Sorted` are used inside contract expressions but the code must compile and run (as a no-op contract wrapping a real computation) under standard Go.

## Decision

### Variadic name parameter

Contract functions use `func Require(cond bool, name ...string)` rather than separate `Require` and `RequireNamed` functions. This keeps the API surface minimal and allows both:

```go
rogare.Require(amount > 0)
rogare.Require(amount > 0, "amount.positive")
```

Only the first element of `name` is used. Additional elements are silently ignored. This is idiomatic Go for optional parameters.

### Generic `Old[T]`

`Old` uses Go 1.18+ generics: `func Old[T any](val T) T`. Under standard `go build`, it is the identity function. Under rogare rewriting, the call site is transformed to capture `val` at function entry and return the captured copy at exit.

The generic signature ensures type safety without requiring the user to cast or assert types. The `any` constraint is intentionally broad — `Old` must work with any value type the user might want to capture.

### Helpers compute, not no-op

Collection helpers (`Sum`, `Sorted`, `Contains`, `Distinct`, `Min`, `Max`) are real implementations, not no-ops. This is correct because:

- They are pure functions with no side effects
- They are called inside contract expressions which are themselves no-ops (the enclosing `Require`/`Ensure` discards the result)
- Under production builds, the entire contract call site (including helper calls) is stripped by rogare's AST rewriter
- Making them real functions means code compiles and is semantically valid under standard `go build` — a developer can call `rogare.Sum(s)` in a test and get the right answer

The `Numeric` constraint covers all Go numeric types via `~int | ~int8 | ... | ~float64`. `Min` and `Max` use `cmp.Ordered` from the standard library, which also covers strings — this is intentional, as ordering invariants on string slices are valid.

### Config format: JSON over TOML

We chose `.rogare.json` over `.rogare.toml` to avoid an external dependency (`github.com/BurntSushi/toml`). The config surface is small enough that JSON is adequate, and `encoding/json` is in the standard library. This can be revisited if the config grows more complex.

## Consequences

- Minimum Go version is 1.22 (generics + `cmp` package)
- The contract library has zero external dependencies
- `Min` and `Max` panic on empty slices — this is documented and matches the behavior of similar functions in the standard library
- The variadic `name` pattern means the linter should warn if more than one name is provided
