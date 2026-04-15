package main

import "testing"

func TestAllCardsHas52Unique(t *testing.T) {
	cards := AllCards()
	if len(cards) != 52 {
		t.Fatalf("AllCards() = %d cards, want 52", len(cards))
	}
	seen := make(map[Card]bool)
	for _, c := range cards {
		if seen[c] {
			t.Fatalf("duplicate: %s", c)
		}
		seen[c] = true
	}
}
