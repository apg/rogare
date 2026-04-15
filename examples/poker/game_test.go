package main

import (
	"testing"

	"pgregory.net/rapid"
)

// gameMachine adapts Game to rapid's StateMachine interface.
// The skips model the valid state space — you can't redeal a scored
// game, can't redeal twice, can't score twice. Under `rog test`,
// the contracts enforce the same rules via panic; the state machine
// ensures we never generate an invalid call sequence in the first
// place, so rapid explores the full space of *valid* games.
type gameMachine struct {
	game *Game
}

func (sm *gameMachine) Init(t *rapid.T) {
	opponents := rapid.IntRange(1, MaxOpponents).Draw(t, "opponents")
	sm.game = NewGame("rapid", opponents)
}

func (sm *gameMachine) Redeal(t *rapid.T) {
	if sm.game.Scored || sm.game.Redeals <= 0 {
		t.Skip("precondition not met")
	}

	n := rapid.IntRange(1, HandSize).Draw(t, "discard_count")
	perm := rapid.Permutation([]int{0, 1, 2, 3, 4}).Draw(t, "perm")

	if err := sm.game.Redeal(perm[:n]); err != nil {
		t.Fatal(err)
	}
}

func (sm *gameMachine) Score(t *rapid.T) {
	if sm.game.Scored {
		t.Skip("precondition not met")
	}
	sm.game.Score()
}

func (sm *gameMachine) Check(t *rapid.T) {
	if !sm.game.Invariant() {
		t.Fatal("game invariant violated")
	}
	if !sm.game.Deck.Invariant() {
		t.Fatal("deck invariant violated")
	}
}

func TestGameStateMachine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var sm gameMachine
		sm.Init(t)
		t.Repeat(rapid.StateMachineActions(&sm))
	})
}

// TestScoreWinLoss verifies win/loss determination with controlled hands,
// since contracts don't cover game outcome logic.
func TestScoreWinLoss(t *testing.T) {
	royalFlush := []Card{
		{Ten, Spades}, {Jack, Spades}, {Queen, Spades}, {King, Spades}, {Ace, Spades},
	}
	highCard := []Card{
		{Two, Clubs}, {Three, Diamonds}, {Five, Hearts}, {Seven, Spades}, {Nine, Clubs},
	}
	fullHouse := []Card{
		{King, Clubs}, {King, Hearts}, {King, Spades}, {Four, Clubs}, {Four, Hearts},
	}

	t.Run("player wins", func(t *testing.T) {
		g := &Game{
			ID: "w", Deck: NewDeck(), Player: royalFlush,
			Opponents: [][]Card{highCard},
		}
		if r := g.Score(); !r.Won {
			t.Error("royal flush should beat high card")
		}
	})

	t.Run("player loses", func(t *testing.T) {
		g := &Game{
			ID: "l", Deck: NewDeck(), Player: highCard,
			Opponents: [][]Card{royalFlush},
		}
		if r := g.Score(); r.Won {
			t.Error("high card should not beat royal flush")
		}
	})

	t.Run("must beat all opponents", func(t *testing.T) {
		flush := []Card{
			{Two, Diamonds}, {Five, Diamonds}, {Eight, Diamonds}, {Jack, Diamonds}, {Ace, Diamonds},
		}
		g := &Game{
			ID: "m", Deck: NewDeck(), Player: flush,
			Opponents: [][]Card{highCard, fullHouse},
		}
		if r := g.Score(); r.Won {
			t.Error("flush loses to full house — should not win")
		}
	})
}
