# ADR 0003: Two-Hop Taint Analysis for Boundary Detection

## Status

Accepted

## Context

ADR 0002 established that `rog propose` should classify invariants as validation vs. contracts based on trust boundary proximity. This ADR specifies the taint analysis design that enables that classification.

The core question: given a discovered invariant like `amount > 0` on function F, does the value of `amount` flow from an untrusted source without passing through validation?

One-hop analysis (decode site → immediate callee) catches the common case but misses the "parse helper" pattern where decoding is extracted into a helper function. Two-hop analysis catches this without the cost of full interprocedural taint tracking. Designing for two hops from the start avoids a costly retrofit later.

## Decision

### FuncTaint summary

Each analyzed function produces a summary:

```go
type FuncTaint struct {
    TaintedParams  []bool  // which params carry taint in
    TaintedReturns []bool  // which returns carry taint out
    IsSource       bool    // is this a taint source (decoder, os.Args, etc.)
    IsBoundary     bool    // annotated //rogare:boundary or detected as entry point
}
```

Summaries are computed once per function and reusable by all callers and all commands (`propose`, `blast`, `check`).

### Two-pass analysis

**Pass 1 (bottom-up):** Walk the call graph in reverse topological order. For each function, compute intra-function taint propagation using callee summaries. Produce a `FuncTaint` summary.

**Pass 2 (top-down):** For each discovered invariant, trace callers backward up to two hops. At each call site, check whether the argument comes from a tainted value and whether validation exists between the taint source and the call.

The two-hop limit means no fixpoint computation is needed.

### Intra-function taint propagation

Within a function body, taint flows through:

- **Decode targets** — pointer argument to Unmarshal/Decode becomes tainted
- **Field access** — `tainted.Field` is tainted
- **Assignment** — `x := tainted` taints x
- **Index access** — `tainted[i]` is tainted
- **Function returns** — if callee summary says return N is tainted, capturing it taints the variable

Taint does NOT propagate through arithmetic, string formatting, or type conversions. These transform the value in ways that make the original taint properties unreliable. This is a pragmatic choice — it reduces noise at the cost of some false negatives.

### Validation detection

A tainted value is considered "validated" for a specific property if it passes through a conditional guard:

- Discovered invariant: `amount > 0`
- Guard: `if amount <= 0 { return err }`

Matching is structural: the guard condition must be the logical negation of the invariant expression, and the guard body must cause the function to return (return statement, or call to a known error/panic function). This is exact expression matching, not semantic equivalence — good enough for the common patterns, with false negatives on complex guard logic.

### Known taint sources

A built-in catalog of taint sources covering:

- **Decoders**: `encoding/json`, `encoding/xml`, `encoding/gob`, `google.golang.org/protobuf/proto`
- **OS inputs**: `os.Args`, `os.Getenv`, `os.ReadFile`, `os.Stdin`, `flag` package
- **HTTP**: `*http.Request` fields (Body, URL, Header, Form)
- **IO**: `io.Reader.Read` targets
- **Channels**: receive expressions (cross-goroutine boundary)
- **Interface method calls**: return values from interface method calls (implementation unknown)

Extensible via `.rogare.json` configuration.

### User annotations

`//rogare:boundary` on a function declaration marks it as a trust boundary. This is the escape hatch for patterns the detector doesn't recognize.

### Package layout

```
internal/taint/
    taint.go        // FuncTaint, TaintSet, core types
    sources.go      // known taint source catalog, extensibility
    summarize.go    // pass 1: bottom-up summary computation
    classify.go     // pass 2: top-down boundary classification
    propagate.go    // intra-function taint propagation rules
    validate.go     // validation detection (conditional guards)
```

This package is a library. `propose` is the first consumer. `blast` and `check` import the same package when they need boundary information.

## Consequences

- Two-hop analysis catches the "parse helper" pattern without full interprocedural taint tracking
- The FuncTaint summary is the integration point — any command that needs boundary information computes or loads these summaries
- The known sources catalog requires maintenance as Go frameworks evolve, but is extensible via config
- False negatives (missing a taint source) are safer than false positives — worst case is suggesting a contract where validation is needed, and the user sees call paths in the proposal output to catch this
- Channel receives as default boundaries may be noisy in heavily concurrent code — this may need a configuration knob
- Validation detection via exact expression matching will miss complex guards (e.g., validation behind a helper function) — acceptable for v1, improvable later
