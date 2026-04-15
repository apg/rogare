# ADR 0002: Boundary-Aware Contract Proposals

## Status

Accepted

## Context

When `rog propose` discovers an invariant like `amount > 0` on a function, it currently proposes it as a contract (`rogare.Require`). But contracts are stripped in production builds. If the function sits at a trust boundary — handling HTTP input, decoding external data — stripping the check removes validation that should run in production.

The fundamental tension: a discovered invariant is a fact about what's true during observed execution. But *how* that fact should be enforced depends on *where* the function sits in the call graph relative to trust boundaries.

Consider:

```
HTTP Handler → service.Transfer() → account.Withdraw()
```

If `amount > 0` is discovered on `Withdraw`, the right answer depends:
- If `Transfer` already validates `amount > 0` before calling `Withdraw`, then Withdraw's invariant is a **contract** — it documents an expectation that callers guarantee. Safe to strip.
- If nothing validates before `Withdraw`, it's **load-bearing validation** — stripping it allows invalid input to corrupt state.

Users need guidance on which invariants are contracts (documentation of internal expectations) and which are missing validation (defensive checks that must survive into production).

## Decision

### Three-category classification

`rog propose` classifies each discovered invariant based on call graph analysis:

| Category | Signal | Proposal |
|---|---|---|
| **Boundary function** | Directly handles external input (HTTP, gRPC, CLI, file/env reads) | Validation: suggest `if amount <= 0 { return ErrInvalidAmount }` |
| **Unguarded internal** | Called from a trust boundary without upstream validation of this property | Validation at the unguarded call sites, contract at the function |
| **Guarded internal** | Every call path from a trust boundary validates this property upstream | Contract: `rogare.Require(amount > 0, "amount.positive")` |

### Trust boundary detection

A **trust boundary** is a point where data crosses from an uncontrolled source into application code. We detect these via static analysis patterns:

- Functions that implement `http.Handler` or are registered as HTTP handler funcs
- gRPC service method implementations
- Functions that decode JSON, protobuf, form data, or query parameters
- Functions that read `os.Args`, `os.Getenv`, `os.Stdin`, or files
- Exported functions in packages imported by external consumers (heuristic: not in `internal/`)
- Functions accepting `any`/`interface{}` parameters (type system provides no guarantees)

This catalog is extensible. Users can annotate additional boundaries via configuration.

### Call graph walk

For each discovered invariant on function F:

1. Build the reverse call graph (callers of F, callers of callers, etc.)
2. For each path from a trust boundary to F, check whether any function along the path validates the same property
3. "Validates the same property" means: contains a conditional check on the same parameter that would cause early return/error before reaching F

If all paths are guarded → contract. If any path is unguarded → the proposal identifies the unguarded path and suggests where validation belongs.

### Proposal output format

Instead of a flat list of contracts, proposals include call-path context:

```
[1] bank.(*Account).Deposit
    amount > 0 (observed 1175 times, never violated)

    Call paths:
      api.HandleDeposit → Deposit          (HTTP boundary, NO validation)
      bank.(*Account).Transfer → Deposit   (internal, Transfer validates amount > 0)

    Recommendation:
      ✓ Add validation in api.HandleDeposit:
          if req.Amount <= 0 { return ErrInvalidAmount }
      ✓ Add contract in bank.(*Account).Deposit:
          rogare.Require(amount > 0, "amount.positive")
```

### What counts as "load-bearing"

A check is load-bearing if removing it allows invalid state to reach code that assumes validity. Formally: an invariant on function F is load-bearing if there exists at least one call path from a trust boundary to F where no function along the path validates the invariant.

A contract (`rogare.Require`) is explicitly *not* load-bearing — it's documentation that may be stripped. If an invariant is load-bearing, it should be expressed as validation code (conditionals with error returns), not as a contract.

## Consequences

- `rog propose` requires call graph analysis (CHA or RTA), which is already available via `golang.org/x/tools/go/callgraph`
- The boundary pattern catalog needs maintenance as Go frameworks evolve
- Proposal output becomes richer — users see not just *what* invariant to add, but *why* it belongs where it does
- The distinction between "contract" and "validation" is made explicit in the tool's vocabulary, reducing the risk of users treating contracts as production safety checks
- `rog blast` can reuse the same call graph and boundary detection infrastructure
- False negatives in boundary detection (missing a trust boundary) are safer than false positives (the worst case is suggesting a contract where validation is needed — the user reviewing the proposal sees the call paths and can override)
