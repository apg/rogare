package main

import "testing"

// Hand ranking is pure logic that contracts don't cover — these
// tests verify the scoring rules are correct.

func TestHandRanks(t *testing.T) {
	tests := []struct {
		name string
		hand []Card
		want HandRank
	}{
		{"royal flush", []Card{
			{Ten, Spades}, {Jack, Spades}, {Queen, Spades}, {King, Spades}, {Ace, Spades},
		}, RoyalFlush},
		{"straight flush", []Card{
			{Five, Hearts}, {Six, Hearts}, {Seven, Hearts}, {Eight, Hearts}, {Nine, Hearts},
		}, StraightFlush},
		{"four of a kind", []Card{
			{Seven, Clubs}, {Seven, Diamonds}, {Seven, Hearts}, {Seven, Spades}, {King, Hearts},
		}, FourOfAKind},
		{"full house", []Card{
			{Three, Clubs}, {Three, Diamonds}, {Three, Hearts}, {King, Spades}, {King, Hearts},
		}, FullHouse},
		{"flush", []Card{
			{Two, Diamonds}, {Five, Diamonds}, {Eight, Diamonds}, {Jack, Diamonds}, {Ace, Diamonds},
		}, Flush},
		{"straight", []Card{
			{Four, Clubs}, {Five, Diamonds}, {Six, Hearts}, {Seven, Spades}, {Eight, Clubs},
		}, Straight},
		{"three of a kind", []Card{
			{Nine, Clubs}, {Nine, Diamonds}, {Nine, Hearts}, {Two, Spades}, {King, Hearts},
		}, ThreeOfAKind},
		{"two pair", []Card{
			{Four, Clubs}, {Four, Diamonds}, {Jack, Hearts}, {Jack, Spades}, {Ace, Hearts},
		}, TwoPair},
		{"one pair", []Card{
			{Ten, Clubs}, {Ten, Diamonds}, {Three, Hearts}, {Seven, Spades}, {Ace, Hearts},
		}, OnePair},
		{"high card", []Card{
			{Two, Clubs}, {Five, Diamonds}, {Eight, Hearts}, {Jack, Spades}, {Ace, Hearts},
		}, HighCard},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ScoreHand(tt.hand)
			if result.Rank != tt.want {
				t.Errorf("got %s, want %s", result.RankName, tt.want)
			}
		})
	}
}

func TestCompareHands(t *testing.T) {
	flush := ScoreHand([]Card{
		{Two, Diamonds}, {Five, Diamonds}, {Eight, Diamonds}, {Jack, Diamonds}, {Ace, Diamonds},
	})
	pair := ScoreHand([]Card{
		{Ten, Clubs}, {Ten, Diamonds}, {Three, Hearts}, {Seven, Spades}, {Ace, Hearts},
	})

	if CompareHands(flush, pair) <= 0 {
		t.Error("flush should beat pair")
	}
	if CompareHands(pair, flush) >= 0 {
		t.Error("pair should lose to flush")
	}
}
