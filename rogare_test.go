package rogare

import "testing"

func TestRequireIsNoOp(t *testing.T) {
	// Must not panic under standard go build.
	Require(true)
	Require(false)
	Require(true, "named.contract")
	Require(false, "named.contract")
}

func TestEnsureIsNoOp(t *testing.T) {
	Ensure(func() bool { return true })
	Ensure(func() bool { return false })
	Ensure(func() bool { return true }, "named.contract")
}

func TestAssertIsNoOp(t *testing.T) {
	Assert(true)
	Assert(false)
	Assert(true, "named.contract")
}

func TestCriticalRequireIsNoOp(t *testing.T) {
	CriticalRequire(true)
	CriticalRequire(false)
}

func TestCriticalEnsureIsNoOp(t *testing.T) {
	CriticalEnsure(func() bool { return true })
	CriticalEnsure(func() bool { return false })
}

func TestOldIsIdentity(t *testing.T) {
	if got := Old(42); got != 42 {
		t.Errorf("Old(42) = %d, want 42", got)
	}
	if got := Old("hello"); got != "hello" {
		t.Errorf("Old(\"hello\") = %q, want \"hello\"", got)
	}
	type point struct{ X, Y int }
	p := point{1, 2}
	if got := Old(p); got != p {
		t.Errorf("Old(%v) = %v, want %v", p, got, p)
	}
}

func BenchmarkRequire(b *testing.B) {
	for b.Loop() {
		Require(true, "bench")
	}
}

func BenchmarkEnsure(b *testing.B) {
	for b.Loop() {
		Ensure(func() bool { return true }, "bench")
	}
}
