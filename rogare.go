// Package rogare provides contract primitives for Go programs.
//
// All contract functions are typed no-ops under the standard Go toolchain.
// When built with the rog command, contract call sites are rewritten via
// AST transformation to enforce preconditions, postconditions, and assertions
// at runtime (development/test/ci builds) or stripped entirely (production builds).
//
// Critical variants (CriticalRequire, CriticalEnsure) are always enforced,
// regardless of build target.
//
// An optional second argument provides a stable name for the contract, used by
// rog diff to track contract identity across code changes.
//
//	rogare.Require(amount > 0, "amount.positive")
package rogare

// Require declares a precondition that must hold at function entry.
// Under standard go build, this is a no-op. Under rog, the condition is
// enforced and a violation panics with a descriptive message.
func Require(cond bool, name ...string) {}

// Ensure declares a postcondition checked at function exit.
// The provided function is evaluated after the enclosing function returns.
// Under standard go build, this is a no-op. Under rog, the function is
// deferred and a false return panics.
func Ensure(fn func() bool, name ...string) {}

// Assert declares an invariant that must hold at the point of the call.
// Under standard go build, this is a no-op. Under rog, the condition is
// enforced at the call site.
func Assert(cond bool, name ...string) {}

// CriticalRequire declares a precondition that is always enforced, including
// in production builds. Use for invariants where violation indicates
// structural corruption that must never be silently ignored.
func CriticalRequire(cond bool, name ...string) {}

// CriticalEnsure declares a postcondition that is always enforced, including
// in production builds.
func CriticalEnsure(fn func() bool, name ...string) {}
