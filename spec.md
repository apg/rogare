# rogare

### Product & Design Specification — v0.1 Working Draft

-----

## 1. Problem Statement

As a Go codebase evolves, engineers lose the ability to reason about it precisely. Changes have unknown blast radius. Architectural decisions become invisible. The gap between intent and reality widens silently, and the cost of that gap compounds with every release.

Existing tools address symptoms — test coverage, static analysis, linters — but none address the underlying problem: there is no continuous, low-friction mechanism for specifying what a system is supposed to do, verifying that it does it, and surfacing drift as the system changes.

> **Scope constraint:** observe is a Go-first tool. It does not use LLMs at runtime. It is built with the assistance of LLM tooling but operates entirely on static analysis, dynamic instrumentation, and statistical inference. It must work without a network connection, without a cloud backend, and without specialized hardware.

-----

## 2. Core Objectives

The tool addresses the problem at three layers:

- **Specification** — express what the system is supposed to do, in terms the language already understands
- **Observation** — watch what the system actually does across all execution contexts
- **Evolution** — surface drift between specification and reality as the system changes, and manage that drift explicitly

These are not three separate tools. They are three views of a single feedback loop between intent and reality.

-----

## 3. Design Principles

### 3.1 No LLMs at Runtime

LLMs may assist in building observe, but they are not present at runtime. Every operation the tool performs must be explainable without reference to a model. This is a hard constraint, not a preference.

The implications are significant: invariant inference is statistical and mathematical. Semantic diff is graph analysis. Blast radius estimation is static analysis. All of it is deterministic, auditable, and reproducible.

### 3.2 The Engineer Stays in the Loop

observe does not make decisions for engineers. It surfaces information and proposals, then waits. The engineer accepts, rejects, or edits. Accepted proposals become locked specifications. The tool never silently changes what the system is supposed to do.

This is the core distinction from a framework. Frameworks make decisions for you and trade flexibility for speed. observe increases the precision of the engineer’s own decisions.

### 3.3 Zero Additional Workflow

The tool must deliver value without asking engineers to change how they work. An engineer runs their code — locally, in tests, in CI — and observe accumulates observations as a byproduct. The specification emerges from behavior, rather than being demanded upfront.

### 3.4 Contracts are Code

Contracts live in the source as a valid Go library import. They are not sidecar files, not annotations in comments, not a separate DSL. The editor sees valid Go. The Go toolchain sees valid Go. `rog` intercepts the build process to instrument and, where configured, strip contracts from production binaries.

### 3.5 Production Builds are Clean

Non-critical contracts are compiled out of production binaries entirely via AST rewriting at build time. There is zero runtime overhead in production unless a contract is explicitly marked critical. Critical contracts are enforced always, regardless of build target.

-----

## 4. Architecture

### 4.1 Overview

observe is built on top of `rog`, a replacement for the `go` command. Engineers invoke `rog run`, `rog test`, `rog build` in place of their `go` equivalents. The tool intercepts the build process, instruments the source, hands off to the standard Go toolchain, and collects execution data.

|Stage               |What Happens                                                                                                                                                                                                                                        |
|--------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
|Intercept           |`rog` receives the build command in place of `go`                                                                                                                                                                                                  |
|Static Analysis     |`go/analysis` identifies all function boundaries, interface implementations, error return sites, and existing contract call sites                                                                                                                   |
|Satisfiability Check|Contract expressions are analyzed for obvious contradictions before compilation proceeds (see §4.3)                                                                                                                                                 |
|AST Rewrite         |Source is rewritten in a temp directory (`~/.cache/rogare/`). Observation probes are injected at every function boundary. Non-critical contract calls are stripped or activated based on build target. The engineer never sees or touches these files.|
|Compile             |Standard Go toolchain is invoked against the rewritten source                                                                                                                                                                                       |
|Execute             |The binary runs normally. Probes write a structured execution log to `~/.observe/logs/`                                                                                                                                                             |
|Infer               |The inference engine runs against accumulated logs using Daikon-style statistical analysis to propose invariants [1, 6]                                                                                                                             |
|Propose             |The engineer accepts, rejects, or edits proposed contracts. Accepted contracts are written back into the original source as contract library calls.                                                                                                 |

### 4.2 The Contract Library

Engineers import a standard Go package. The library functions are **typed no-ops** — they accept the correct argument types and return nothing. They contain no logic, execute no assertions, and produce no side effects. Their sole purpose is to allow code to compile under standard `go` tooling without modification.

All actual behavior — assertion enforcement, probe injection, value capture — is injected by `rog` through AST rewriting before the standard toolchain is invoked. The library is a syntactic placeholder, not an execution mechanism. There is nothing to “disable” in production, because the library never did anything to begin with. `rog` rewrites or strips the call sites depending on build target.

```go
import "github.com/you/contract"

func (l *Ledger) Withdraw(id string, amount int64) error {
    contract.Require(amount > 0)
    contract.Require(l.accounts[id].Balance >= amount)
    contract.Critical(func() bool {
        prev := contract.Old(sum(l.accounts))
        return sum(l.accounts) == prev-amount
    })

    // implementation
}
```

**Contract primitives:**

|Primitive                                |Production     |
|-----------------------------------------|---------------|
|`contract.Require(cond bool)`            |Stripped       |
|`contract.Ensure(fn func() bool)`        |Stripped       |
|`contract.Assert(cond bool)`             |Stripped       |
|`contract.CriticalRequire(cond bool)`    |Always enforced|
|`contract.CriticalEnsure(fn func() bool)`|Always enforced|

`contract.Old(val T) T` is available in any `Ensure` or `CriticalEnsure` expression to capture the value of an expression at function entry for comparison at exit.

**Named contracts:**

Contracts may be given a stable string name as a second argument. Names are used by `rog diff` to track contract identity across code changes — renames, moves, and refactors. Without a name, the diff falls back to expression-based matching, which is noisier.

```go
contract.Require(amount > 0, "amount.positive")
contract.Require(l.accounts[id].Balance >= amount, "balance.sufficient")
contract.CriticalEnsure(func() bool {
    return sum(l.accounts) == contract.Old(sum(l.accounts)) - amount
}, "ledger.conservation")
```

Names should be stable identifiers in dot notation. The diff algorithm treats a name change with an identical expression as a rename, and a name change with a significantly different expression as a retirement and addition.

**Struct invariants by convention:**

Any method named `Invariant() bool` or `CriticalInvariant() bool` on a receiver type is recognized by `rog` as a struct-level invariant. It is automatically injected at the entry and exit of every other method on that type — no interface implementation required, no contract library import for this feature.

```go
// Stripped in production builds
func (a *Account) Invariant() bool {
    return a.Balance >= -a.OverdraftLimit
}

// Always enforced — survives production build stripping
func (a *Account) CriticalInvariant() bool {
    return a.OverdraftLimit >= 0 // structural integrity — never acceptable to violate
}
```

`rog` detects both by convention during static analysis and injects calls accordingly. The naming convention mirrors the existing `CriticalRequire`/`CriticalEnsure` pattern — `Critical` prefix means always enforced regardless of build target.

Both methods can coexist on the same type. The non-critical invariant is checked in development and test builds only. The critical invariant is checked everywhere, always.

This corresponds to what Daikon calls “object invariants” [1] — properties checked at every method entry and exit on a given receiver type, not just within a single method. The difference is that here the invariant is written explicitly by the engineer rather than inferred, making it a first-class specification artifact rather than a candidate.

### 4.3 Contract Expression Language

Contract predicates must be valid Go expressions — the library is inert without `rog`, so everything inside a contract call must compile as standard Go. Beyond syntactic validity, expressions must satisfy three properties: **purity** (no side effects), **speed** (no I/O, no blocking), and **serializability** (values must be capturable in the observation log).

**Always permitted — pure Go expressions:**

- Comparisons: `==`, `!=`, `<`, `>`, `<=`, `>=`
- Boolean operators: `&&`, `||`, `!`
- Arithmetic: `+`, `-`, `*`, `/`, `%`
- Field access: `a.Balance`, `a.b.c`
- Index access: `slice[i]`, `map[key]`
- Nil checks: `ptr != nil`
- `len(slice)`, `cap(slice)`
- Type assertions (read-only): `x.(Type)`

**Library functions — provided by `rogare`, pure and serializable:**

```go
contract.Old(val T) T               // value at function entry
contract.Sum(slice []N) N           // sum of numeric slice
contract.Sorted(slice []T) bool     // slice is sorted ascending
contract.Contains(slice []T, val T) bool
contract.Distinct(slice []T) bool   // no duplicate elements
contract.Min(slice []N) N
contract.Max(slice []N) N
```

**Pure helper functions — same package only:**

Engineers may call functions defined in the same package, provided the function is annotated `//rogare:pure`. `rog` statically verifies the annotation is honest — if the function body contains side effects, I/O, or external calls, lint fails. If a pure function is later modified to include a side effect, lint fails at that point.

```go
//rogare:pure
func isValidAmount(amount int64) bool {
    return amount > 0 && amount <= MaxTransactionLimit
}

// Used freely in contracts within the same package
contract.Require(isValidAmount(amount), "amount.valid")
```

Cross-package function calls are **never permitted** in contracts, regardless of annotation. `rog lint` enforces this as an error. The reasons are:

- Cross-package analysis makes purity verification a whole-program problem
- A contract’s meaning becomes coupled to another package’s evolution
- Drift in the external package silently changes the contract’s behavior

**Code sharing hierarchy:**

|Reuse scope                      |Mechanism                                             |
|---------------------------------|------------------------------------------------------|
|Across functions within a package|`//rogare:pure` helper function                         |
|Across methods within a type     |`Invariant()` / `CriticalInvariant()`                 |
|Across packages                  |Not permitted — reconsider where the invariant belongs|

**Explicitly forbidden in all contract expressions:**

- Function calls on receivers or external state — `l.Compute()`, `db.Query()`
- Goroutine operations — channels, `go`, `select`
- I/O of any kind
- Assignment statements
- Calls to functions in other packages
- Any expression with observable side effects

`rog lint` catches all of the above. Side effects in contracts produce undefined behavior — contracts may be stripped, duplicated, or reordered by the AST rewriter, so any side effect would produce non-deterministic results depending on build target.

### 4.4 Compile-Time Satisfiability Checking

`rog` performs lightweight satisfiability checking on contract expressions during the AST rewrite phase — before the standard compiler is invoked. This catches obvious contradictions that produce meaningless contracts: specifications that cannot be satisfied by any input.

This is **not** a full SMT solver. It is a fast, conservative contradiction detector using heuristics over the AST. It catches:

- Direct contradictions — `x > 10 && x < 5`, `a && !a`
- Equality conflicts — `x == 5 && x == 6`
- Tautological postconditions — `ensure { true }`
- Range impossibilities — `x >= 10 && x <= 5`

The same checks apply to `Invariant()` methods — a struct invariant that is always false or always true is caught at compile time.

Expressions that the checker cannot definitively classify as contradictory are passed through unchanged. False negatives (missed contradictions) are acceptable. False positives (rejecting valid contracts) are not.

**Example:**

```
$ rog build ./...

  contract error: ledger.go:47: unsatisfiable contract
      require { amount > 10 && amount < 5 }
      conflicting comparisons on 'amount': lower bound 10 exceeds upper bound 5

  compilation failed.
```

The satisfiability checker runs on every build. It adds negligible overhead — AST analysis is fast relative to compilation.

### 4.5 Build Targets

|Target       |Contracts              |Observation                                 |
|-------------|-----------------------|--------------------------------------------|
|`development`|All active and enforced|Full instrumentation, all boundaries        |
|`test`       |All active and enforced|Full instrumentation, all boundaries        |
|`ci`         |All active and enforced|Full instrumentation, results written to log|
|`production` |Critical only          |None                                        |

### 4.6 Observation

Observation is not limited to contract boundaries. The tool instruments every function entry and exit, every interface dispatch, and every error return site. This is intentional — the purpose of observation is to discover what *should* be contracted, not just to verify what already is.

Probes capture:

- Function identity (package, receiver, name)
- Input parameter values and types at entry
- Return values at exit
- Receiver state at entry and exit (for methods)
- Error path taken (nil or non-nil return)
- Execution timestamp and goroutine ID

Observations are written to a structured local log at `~/.observe/logs/`. The log format is append-only, modeled on Daikon’s `.dtrace` format [1], adapted for Go: binary encoding with per-package rotation and a configurable size cap. Inference reads the log offline; the log does not need to be retained indefinitely after invariants are accepted.

Over time, as contracts are accepted and locked, the inference engine deprioritizes already-specified boundaries and focuses on unspecified ones.

### 4.7 Invariant Inference

Inference is Daikon-style statistical analysis [1, 6] over the execution log. Daikon operates on a library of invariant patterns and can only infer invariants which match those patterns — it is not general-purpose reasoning. This is a feature, not a limitation: the results are deterministic, explainable, and reproducible.

**Invariant taxonomy:**

*Single variable*

- Constant value — `x == a` always
- Small value set — `x in {a, b, c}`
- Range bounds — `a <= x <= b`
- Non-zero — `x != 0`
- Modulus — `x == a (mod b)`

*Two variables*

- Linear relationship — `y == ax + b`
- Ordering — `x < y`, `x <= y`, `x == y`
- Functional — `y == fn(x)` for a library of known functions

*Three variables*

- Polynomial — `z == ax + by + c`

*Sequences and slices*

- Sortedness — slice is sorted ascending/descending
- Element containment — `x in slice`
- Non-nil elements — all elements non-nil
- Derived element invariants — `slice[i]` treated as a variable

*Conditional invariants*

- Properties that hold only when a guard condition is true — `p != nil => p.value > 0`
- Discovered by splitting the trace on predicates and inferring separate invariants per branch

*Object/receiver invariants*

- Properties that hold across all method calls on a given receiver — the struct-level analog of a class invariant [1]
- Checked at every method entry and exit for a given receiver type, not just within a single method

*Pre/post relationships*

- Relationships between entry and exit state — `result == orig(x) + 1`
- Conservation — `sum(collection) == orig(sum(collection))`

**Confidence:**

Each invariant type has its own confidence calculation based on a null hypothesis test — the probability that the observed pattern appeared by chance. The default threshold is 0.99 [1]. An invariant is never proposed if it was ever observed to be false. For ordering invariants like `a < b`, confidence after 9 observations where it always held is `1 - 1/2^9 = 0.998`. The threshold is configurable per project.

Confidence answers “was this likely chance?” not “is this semantically meaningful?” That distinction is why the engineer’s accept/reject step is not optional. A statistically confident invariant may still be an artifact of a limited test suite, not a real property of the system [1].

**Performance:**

Instrumentation overhead during development builds can be significant — potentially one to two orders of magnitude on large codebases [1]. This is expected and acceptable for development and test builds. Production builds have zero overhead. For large codebases, `rog observe` may be scoped to specific packages rather than `./...`.

Inference is run offline, not in real time. It runs on demand via `rog propose`.

Proposed invariants are expressed in terms of the contract library primitives. Accepted proposals are written back to the source as actual contract calls — not comments, not sidecar files.

### 4.8 Post-Daikon Research and Implications

Twenty-five years of research since Daikon has produced several advances directly relevant to observe’s design.

**The false positive problem**

Pure Daikon-style inference produces too many false positives — invariants that are statistically confident but not universally true — because it can only learn from observed executions [1]. The field’s response is a class of hybrid approaches called CEGIR (Counterexample Guided Invariant Generation). The most practical implementation is iDiscovery [2]: candidate invariants from dynamic inference are synthesized into assertions and instrumented back onto the program, which is then executed symbolically to generate new test cases that refute spurious invariants. This loop runs until fixpoint — no more invariants being added or removed — producing significantly higher quality results in a small number of iterations.

This is the right model for observe. The engineer’s accept/reject interaction is a manual version of this loop. An automated CEGIR stage before presenting proposals to the engineer would reduce noise significantly. This is a v2 consideration but should be designed for from the start.

**ICE learning**

ICE (Implication Counter-Examples) [3, 5] is a more powerful learning model than Daikon’s. Rather than learning only from positive and negative observations, ICE allows the teacher to express implications — “if the system was in state x and transitioned to state y, the invariant must cover both.” This enables discovery of inductive invariants that Daikon cannot find, and proves that learning from positive and negative examples alone is inherently non-robust [3]. The tradeoff is that ICE requires a formal verification engine in the loop to generate counterexamples. This is out of scope for v1 given the no-external-dependencies constraint, but worth tracking as Go’s static verification tooling matures.

**The nonlinear arithmetic gap**

Daikon does not support nonlinear invariants. Neither does ICE reliably — both timeout frequently on nonlinear arithmetic [4]. For most Go business logic this is an acceptable limitation. It becomes relevant for numeric-heavy domains (cryptography, signal processing, financial calculations). Flagged as a known limitation, not a blocker.

**The concurrent execution gap**

This is not addressed in the research literature in a way that directly applies to Go. Go’s goroutine and channel model creates observation challenges Daikon’s Java-oriented design never had to solve — concurrent state at boundaries is harder to snapshot cleanly than sequential execution. This is the hardest novel implementation problem in observe’s design and remains an open question.

**Net implication for observe**

The inference pipeline should be designed as Daikon-style dynamic inference first, with a CEGIR refinement loop as a later addition. The accept/reject UX is correct regardless — it is the human-in-the-loop equivalent of the automated counterexample cycle.

### 4.9 Evolution and Drift Detection

When locked contracts are violated by new observations, the tool surfaces the violation with context and asks for a decision. There are three outcomes:

- **Retire** — the behavior changed intentionally. The old contract is removed. The timestamp and prior contract text are preserved in a git-trackable history file.
- **Update** — the behavior changed intentionally. New observations are collected and a replacement contract is proposed.
- **Fix** — this is a bug. The tool shows affected call sites.

The tool never silently accepts drift. Every violation requires an explicit decision. This is the mechanism that keeps the specification honest over time.

-----

## 5. rogare Capabilities

`rog` is the foundation layer that observe builds on. Its current capabilities establish the core contract lifecycle. This section documents what is implemented and what it enables for observe.

### 5.1 Compile-Time Lint (`rog lint`)

`rog lint` is a dedicated linting command for contract-specific errors that standard Go tooling cannot detect. It runs independently of the build and is designed for CI integration.

Errors and warnings detected:

|Category                |Example                          |Response                            |
|------------------------|---------------------------------|------------------------------------|
|Unsatisfiable contract  |`require { x > 10 && x < 5 }`    |Error — compilation blocked         |
|Tautological contract   |`ensure { true }`                |Warning — contract provides no value|
|Assignment typo         |`require { x = 5 }`              |Error — suggest `x == 5`            |
|Side effect in predicate|`require { updateCounter() > 0 }`|Warning — predicates must be pure   |
|Contradictory equality  |`require { x == 5 && x == 6 }`   |Error — unsatisfiable               |

```
$ rog lint ./...

  ledger.go:23  ERROR   unsatisfiable contract: conflicting comparisons on 'amount'
                        require { amount > 10 && amount < 5 }

  ledger.go:41  WARNING tautological contract provides no value
                        ensure { true }

  parser.go:17  ERROR   possible assignment typo in contract predicate
                        require { count = 0 }  →  did you mean count == 0?

  cache.go:88   WARNING side effect in contract predicate
                        require { cache.increment() > 0 }
                        predicates must be pure — side effects produce undefined behavior
```

Lint is idempotent, fast, and designed to run in CI on every push as a gate before the build.

### 5.2 Property-Based Testing Integration

Contracts are executable specifications. This makes them naturally composable with property-based testing (PBT): preconditions define the valid input space, postconditions define properties that must hold over outputs, and invariants are validated automatically by `rog`’s existing injection.

The recommended library is `rapid` (`pgregory.net/rapid`), which integrates with Go’s standard `testing` package.

The pattern for any contracted function:

```go
func TestWithdrawProperties(t *testing.T) {
    rapid.Check(t, func(t *rapid.T) {
        // Generate inputs satisfying the precondition
        balance := rapid.Int64Range(1, 1_000_000).Draw(t, "balance")
        amount  := rapid.Int64Range(1, balance).Draw(t, "amount") // satisfies Require

        ledger := NewLedger()
        ledger.CreateAccount("acc", "owner")
        ledger.accounts["acc"].Balance = balance

        err := ledger.Withdraw("acc", amount)

        // Postconditions become test properties
        if err == nil {
            if ledger.accounts["acc"].Balance != balance-amount {
                t.Fatalf("conservation violated: balance should be %d, got %d",
                    balance-amount, ledger.accounts["acc"].Balance)
            }
        }
    })
}
```

The key insight: **the contract is the test specification**. Engineers do not write separate test oracles — the contracts they have already written define exactly what PBT should verify. This eliminates the double-specification problem that makes PBT adoption difficult in practice.

When `rog` is active, contract violations during PBT runs surface as panics with full context, making falsified properties immediately actionable.

### 5.3 Fuzzing Integration

Go’s native fuzzer (`go test -fuzz`) explores inputs by mutation. Without guidance it explores the input space randomly. Contract violations provide a directional signal: a precondition violation means the fuzzer found an input the function was not designed to handle; a postcondition violation means an input that causes incorrect behavior.

`rog` surfaces contract violations as fuzzing failures, which causes the fuzzer to treat the violating input as interesting and explore its neighborhood. In practice this means the fuzzer finds contract-violating edge cases significantly faster than unguided mutation.

```go
func FuzzWithdraw(f *testing.F) {
    // Seed corpus — valid cases from existing tests
    f.Add(int64(1000), int64(100))
    f.Add(int64(50),   int64(50))

    f.Fuzz(func(t *testing.T, balance, amount int64) {
        if balance <= 0 || amount <= 0 {
            return // outside precondition domain, skip
        }

        ledger := NewLedger()
        ledger.CreateAccount("acc", "owner")
        ledger.accounts["acc"].Balance = balance

        // rogare contract violations surface as test failures here
        ledger.Withdraw("acc", amount)
    })
}
```

Minimized failing inputs from the fuzzer become regression tests. The corpus of interesting inputs accumulates over time, building a record of edge cases the system has been tested against.

-----

## 6. User Experience

### 6.1 Primary Interface

The primary interface is the CLI. observe has no web UI, no dashboard, no daemon. It works the same way everywhere — developer machine, CI, anywhere `rog` runs.

The mental model is closer to `git` than to Datadog. A small set of precise commands that answer specific questions about the system.

### 6.2 Command Reference

|Command                        |Description                                                                                   |
|-------------------------------|----------------------------------------------------------------------------------------------|
|`rog run ./...`               |Run with full observation active. Accumulates execution log.                                  |
|`rog test ./...`              |Test with full observation and contract verification active.                                  |
|`rog build -target=production`|Build with non-critical contracts stripped. Critical contracts enforced.                      |
|`rog lint ./...`              |Check for contract-specific errors: unsatisfiable contracts, tautologies, typos, side effects.|
|`rog propose`                 |Run inference against accumulated log. Present proposed invariants for acceptance.            |
|`rog check`                   |Verify locked contracts against recent observations. Surface violations.                      |
|`rog diff <ref>`              |Semantic diff between current observed behavior and behavior at git ref.                      |
|`rog blast <func>`            |Show what is affected if this function’s contract changes.                                    |
|`rog history <func>`          |Show contract evolution history for this function.                                            |

### 6.3 Recommended CI Pipeline

```yaml
- rog lint ./...                      # gate 1: contract correctness
- rog test ./...                      # gate 2: tests pass with contracts enforced
- go test -fuzz ./... -fuzztime=60s          # gate 3: fuzz for edge cases
- rog build -target=production        # gate 4: clean production binary
```

### 6.4 Proposal Interaction

```
$ rog propose

  3 invariants proposed from 847 observations.

  [1] accounting.Ledger.Deposit
      pre:  amount > 0
      post: account.Balance > contract.Old(account.Balance)
      seen: 423 executions, 0 violations

      accept? [y/n/edit] y
      locked. written to ledger.go

  [2] accounting.Ledger.Withdraw
      pre:  amount > 0 && account.Balance >= amount
      post: account.Balance == contract.Old(account.Balance) - amount
      seen: 318 executions, 0 violations

      accept? [y/n/edit] y
      locked. written to ledger.go

  [3] accounting.Ledger.Transfer
      pre:  amount > 0
      post: sum(all balances) == contract.Old(sum(all balances))
      seen: 106 executions, 0 violations

      accept? [y/n/edit] y
      locked. written to ledger.go
```

Accepted contracts are written directly into the source file at the correct location. The engineer reviews the change as a normal git diff before committing.

### 6.5 Violation Interaction

```
$ rog check

  [!] accounting.Ledger.Withdraw
      locked:   pre: account.Balance >= amount
      observed: account.Balance < amount on 12 executions

      [r] retire   behavior changed intentionally
      [u] update   behavior changed, propose replacement
      [f] fix      this is a bug, show affected call sites

      choice: _
```

-----

## 7. Worked Example: Accounting Ledger

### 7.1 Initial Code — No Contracts

```go
func (l *Ledger) Withdraw(id string, amount int64) error {
    a, ok := l.accounts[id]
    if !ok {
        return fmt.Errorf("account %s not found", id)
    }
    if amount <= 0 {
        return fmt.Errorf("amount must be positive")
    }
    if a.Balance < amount {
        return fmt.Errorf("insufficient funds")
    }
    a.Balance -= amount
    return nil
}
```

### 7.2 After Observation and Proposal

The struct invariant is written explicitly — it expresses a property that must hold across all operations on an `Account`, not just within a single method. `rog` injects it at the entry and exit of every method on `Account`.

```go
func (a *Account) Invariant() bool {
    return a.Balance >= -a.OverdraftLimit
}
```

The method-level contracts are proposed by the inference engine and accepted by the engineer:

```go
func (l *Ledger) Withdraw(id string, amount int64) error {
    contract.Require(amount > 0)
    contract.Require(l.accounts[id].Balance >= amount)
    contract.Critical(func() bool {
        prev := contract.Old(sum(l.accounts))
        return sum(l.accounts) == prev-amount
    })

    a, ok := l.accounts[id]
    if !ok {
        return fmt.Errorf("account %s not found", id)
    }
    a.Balance -= amount
    return nil
}
```

The third contract — conservation of value — was not written by the engineer. It was proposed by the inference engine after observing that total ledger balance was always preserved across withdrawals. The engineer confirmed it. It is marked critical and will never be compiled out.

### 7.3 Evolution: Adding Overdraft

The engineer adds overdraft support. On next `rog check`:

```
  [!] accounting.Ledger.Withdraw
      locked:   pre: account.Balance >= amount
      observed: account.Balance < amount on 8 executions

      choice: u

  Observing. Exercise overdraft withdrawals now. Ctrl+C when done.

  proposed replacement:
      pre:  amount > 0
      post: account.Balance >= -account.OverdraftLimit

      accept? [y/n/edit] y
      locked. previous contract retired 2024-02-03.
```

The history of this decision is preserved in `.observe/history`, tracked in git alongside the source.

### 7.5 Semantic Diff

`rog diff <ref>` compares behavioral changes between the current codebase and a prior git ref. The output is not a line diff — it is a structured report of what the system *does* differently, expressed in terms of contracts and observed execution paths.

**How the diff is computed:**

`rog diff <ref>` runs both versions of the code against the test suite and compares the results. This makes the diff reproducible and controlled — the same inputs exercise both versions.

```
rog diff <ref>:
  1. run rog test ./... --observe --log=~/.observe/diff-a/ at <ref>
  2. run rog test ./... --observe --log=~/.observe/diff-b/ at HEAD
  3. diff contracts and observation logs
  4. surface affected call sites via static analysis
```

The behavioral diff reflects what the tests exercise. If a path exists in the contract but is never exercised by tests, it will not appear in the behavioral diff — and the output says so explicitly.

**How contracts are matched across versions:**

Named contracts are matched by name first. Unnamed contracts fall back to expression-based matching. The diff distinguishes between exact matches and inferred matches:

- Same name, same expression → no change
- Same name, different expression → contract evolved — delta shown
- Name in A, absent in B → retired
- Name absent in A, present in B → added
- Similar name or similar expression → probable rename, flagged as inferred

Git history is used as a first-pass hint for renamed files and moved functions — `git log --follow` tracks renames before falling back to contract-similarity matching.

```
$ rog diff main~1

  accounting.Ledger.Withdraw
  ──────────────────────────
  CONTRACT RETIRED   [balance.sufficient]
    pre: account.Balance >= amount
    → callers that depended on this guarantee are now unprotected

  CONTRACT ADDED     [balance.overdraft]
    pre:  amount > 0
    post: account.Balance >= -account.OverdraftLimit
    → new behavior: withdrawals may produce negative balances

  PATHS CHANGED
    previously unreachable: account.Balance < 0 after exit
    now reachable:          account.Balance in [-overdraftLimit, 0)

  CALL SITES AFFECTED
    ledger_test.go:112     TestWithdrawInsufficientFunds  — precondition no longer applies
    payment_service.go:88  ProcessRefund                  — downstream invariant may be violated

  accounting.Ledger.Transfer
  ──────────────────────────
  NO BEHAVIORAL CHANGE

  NOTE: 2 pure helper functions referenced in contracts were modified.
        Verify affected contracts still express intended behavior:
        ledger.go:isValidAmount  referenced by [amount.valid] in Withdraw, Deposit
```

The last note — tracking when `//rogare:pure` functions change and surfacing which contracts reference them — is the drift detection layer. A pure function changing is not an error, but any contract that depends on it deserves a second look.

A purely internal refactor that preserves all contracts and observed paths produces no output. That’s the spec. Engineers can use the diff to confidently say “this change is behavioral” or “this change is structural” — a distinction invisible in normal PR review.

### 7.6 Runtime Flow Mapping

`rog blast <func>` answers the question: if this function’s contract changes, what is affected? It combines static call graph analysis with the observation log to show both what *could* be affected and what *has actually been observed* to flow through this boundary.

```
$ rog blast Ledger.Withdraw

  Ledger.Withdraw
  ───────────────
  CONTRACT
    pre:  amount > 0
    pre:  account.Balance >= amount  (or >= -OverdraftLimit if overdraft enabled)
    post: account.Balance == orig - amount
    invariant: CriticalInvariant — always enforced

  DIRECT CALLERS                          OBSERVED     CONTRACT DEPENDENCY
  payment_service.go:88  ProcessRefund    2,341 calls  depends on post: balance guaranteed reduced
  ledger_service.go:201  BatchWithdraw    891 calls    depends on pre: amount > 0
  api/handlers.go:54     WithdrawHandler  14,892 calls no contract dependency detected

  TRANSITIVE CALLERS
  reconciler.go:33       DailyReconcile   via BatchWithdraw — assumes conservation invariant
  audit.go:71            AuditTrail       via ProcessRefund — logs post-state balance

  OBSERVATION SUMMARY
  paths observed:         4 distinct execution paths
  most common:            amount > 0, balance sufficient → success (93%)
  observed edge case:     amount == balance → balance == 0 (6%)
  never observed:         overdraft path (contract exists, never exercised in this environment)

  RISK
  HIGH  DailyReconcile depends on conservation invariant — any change to post condition
        will propagate to reconciliation logic
  LOW   WithdrawHandler has no detected contract dependency — change unlikely to affect it
```

The “never observed” line is important — it surfaces paths that contracts say are valid but that the observation log has never seen. These are the gaps where the test suite is weakest and where changes are most likely to produce surprises.

`rog blast` can also be run on a struct invariant:

```
$ rog blast Account.Invariant

  Account.Invariant: Balance >= -OverdraftLimit
  ─────────────────────────────────────────────
  METHODS PROTECTED BY THIS INVARIANT
  Withdraw    — checked at entry and exit
  Deposit     — checked at entry and exit
  Transfer    — checked at entry and exit (both accounts)

  OBSERVATION SUMMARY
  invariant held:         47,124 / 47,124 observed method calls (100%)
  closest violation seen: Balance == -OverdraftLimit exactly (18 observations)
  never violated in any observed execution

  RISK
  If OverdraftLimit is changed to 0 on existing accounts:
    18 observed states would immediately violate this invariant
```

This gives the engineer a precise, evidence-based picture of what their changes will touch — not a static dependency graph, but one grounded in what actually runs.

### 7.7 PBT Verification

After contracts are locked, PBT runs against them without additional specification:

```go
func TestWithdrawProperties(t *testing.T) {
    rapid.Check(t, func(t *rapid.T) {
        balance   := rapid.Int64Range(1, 1_000_000).Draw(t, "balance")
        amount    := rapid.Int64Range(1, balance).Draw(t, "amount")
        overdraft := rapid.Int64Range(0, 100_000).Draw(t, "overdraft")

        ledger := NewLedger()
        ledger.CreateAccount("acc", "owner")
        ledger.accounts["acc"].Balance = balance
        ledger.accounts["acc"].OverdraftLimit = overdraft

        before := sum(ledger.accounts)
        err := ledger.Withdraw("acc", amount)

        if err == nil {
            if sum(ledger.accounts) != before-amount {
                t.Fatalf("conservation violated")
            }
        }
    })
}
```

The contracts define the test. The test did not need to be designed separately.

-----

## 8. Explicitly Out of Scope (v1)

- State machine modeling or detection
- Framework conventions or scaffolding
- Web UI or dashboard
- Cloud backend or remote storage
- Production instrumentation *(considered for v2)*
- Language server / editor extension *(considered for v2)*
- Support for languages other than Go
- LLM integration at runtime, ever
- Full SMT solver for satisfiability checking *(lightweight heuristics only)*
- CEGIR automated refinement loop *(manual accept/reject is the v1 equivalent — see [2])*

-----

## 9. Open Design Questions

- **Contract history representation** — separate `.observe/history` file vs git notes vs structured comments in source. Separate file is simplest and most portable; git notes avoids extra files but is less visible; structured comments keep history co-located with code but pollute the source.
- **Concurrent observation** — how to snapshot receiver state cleanly at goroutine boundaries without introducing data races in the instrumentation itself. No prior art in the Daikon literature [1, 6] addresses Go’s concurrency model directly.
- **Inference prioritization heuristic** — once a contract is locked at a boundary, the full deprioritization rule for new proposals at that boundary is an open implementation question. Partially resolved: locked boundaries continue to accumulate observations for drift detection.
- **Generated code exclusion** — **Resolved:** any file whose leading comment contains “DO NOT EDIT” or “Code generated by” is skipped entirely. A `.rogareignore` file at the repo root handles all other exclusions using gitignore-style patterns.
- **Confidence threshold** — **Resolved:** Daikon’s default of 0.99 [1] is the starting point, configurable per project. Invariants observed to be false even once are never proposed.
- **Log format and retention** — **Resolved:** append-only binary trace modeled on Daikon’s `.dtrace` format [1], per-package rotation, configurable size cap. Logs are not retained indefinitely after invariants are accepted.

-----

## 10. References

[1] Ernst, M.D., Perkins, J.H., Guo, P.J., McCamant, S., Pacheco, C., Tschantz, M.S., Xiao, C. (2007). *The Daikon system for dynamic detection of likely invariants.* Science of Computer Programming, 69(1–3), 35–45.

[2] Zhang, L., Yang, G., Rungta, N., Person, S., Khurshid, S. (2014). *Feedback-driven dynamic invariant discovery (iDiscovery).* Proceedings of the International Symposium on Software Testing and Analysis (ISSTA). ACM.

[3] Garg, P., Löding, C., Madhusudan, P., Neider, D. (2014). *ICE: A robust framework for learning invariants.* Computer Aided Verification (CAV 2014). Lecture Notes in Computer Science, vol 8559. Springer.

[4] Nguyen, T.V. (2017). *SymInfer: Inferring program invariants using symbolic states.* Technical Report, George Mason University.

[5] Garg, P., Neider, D., Madhusudan, P., Roth, D. (2016). *Learning invariants using decision trees and implication counterexamples.* ACM SIGPLAN Notices, 51(1), 499–512. (POPL 2016)

[6] Ernst, M.D. (2000). *Dynamically discovering likely program invariants.* Ph.D. dissertation, University of Washington.

-----

*This document reflects design decisions made through iterative research and implementation. It is a working draft. Open questions are known gaps, not oversights.*
