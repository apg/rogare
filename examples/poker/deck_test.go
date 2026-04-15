package main

import "testing"

func TestDeckInvariantViolations(t *testing.T) {
	// These test the Invariant method itself — the contract system
	// calls it automatically, but we verify it rejects bad states.
	t.Run("duplicates", func(t *testing.T) {
		d := &Deck{Cards: []Card{{Ace, Spades}, {Ace, Spades}}}
		if d.Invariant() {
			t.Error("should reject duplicates")
		}
	})
	t.Run("oversize", func(t *testing.T) {
		d := &Deck{Cards: make([]Card, 53)}
		if d.Invariant() {
			t.Error("should reject >52 cards")
		}
	})
}
