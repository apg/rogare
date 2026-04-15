package main

import (
	"fmt"

	"github.com/apg/rogare"
)

const (
	HandSize      = 5
	MaxOpponents  = 4
	MaxTotalHands = MaxOpponents + 1 // player + opponents
	CardsNeeded   = MaxTotalHands * HandSize
)

// Game manages a single round of 5-card draw poker.
// The player gets one hand, and up to 4 opponents get hands dealt face-down.
// The player may redeal once (discard and draw), then all hands are scored.
type Game struct {
	ID        string       `json:"id"`
	Deck      *Deck        `json:"-"`
	Player    []Card       `json:"player_hand"`
	Opponents [][]Card     `json:"-"` // hidden until scoring
	Redeals   int          `json:"redeals_remaining"`
	Scored    bool         `json:"scored"`
	Result    *GameResult  `json:"result,omitempty"`
}

// GameResult holds the final scoring.
type GameResult struct {
	PlayerResult    HandResult   `json:"player"`
	OpponentResults []HandResult `json:"opponents"`
	Won             bool         `json:"won"`
	Summary         string       `json:"summary"`
}

// Invariant ensures the game is structurally valid at all times.
func (g *Game) Invariant() bool {
	if g.Redeals < 0 || g.Redeals > 1 {
		return false
	}
	if len(g.Player) != 0 && len(g.Player) != HandSize {
		return false
	}
	for _, opp := range g.Opponents {
		if len(opp) != HandSize {
			return false
		}
	}
	return true
}

// NewGame creates a new poker game with the given number of opponents (1–4).
func NewGame(id string, numOpponents int) *Game {
	rogare.Require(numOpponents >= 1 && numOpponents <= MaxOpponents, "game.opponent_count")

	totalHands := numOpponents + 1
	rogare.Require(totalHands*HandSize <= 52, "game.enough_cards")

	deck := NewDeck()
	rogare.Assert(deck.Remaining() == 52, "game.fresh_deck")

	g := &Game{
		ID:      id,
		Deck:    deck,
		Redeals: 1,
	}

	// Deal opponent hands first (they're hidden).
	for i := 0; i < numOpponents; i++ {
		hand := deck.Deal(HandSize)
		g.Opponents = append(g.Opponents, hand)
	}

	// Deal the player's hand.
	g.Player = deck.Deal(HandSize)

	// After dealing, we should have used exactly totalHands * HandSize cards.
	rogare.Assert(deck.Remaining() == 52-totalHands*HandSize, "game.cards_dealt")

	// Player hand and all opponent hands must be distinct from each other.
	rogare.Assert(rogare.Distinct(g.Player), "game.player_distinct")

	return g
}

// Redeal lets the player discard specific cards and draw replacements.
// indices specifies which card positions (0–4) to discard.
func (g *Game) Redeal(indices []int) error {
	rogare.Require(!g.Scored, "redeal.not_scored")
	rogare.Require(g.Redeals > 0, "redeal.has_redeals")
	rogare.Require(len(indices) > 0 && len(indices) <= HandSize, "redeal.valid_count")

	// All indices must be valid card positions.
	for _, idx := range indices {
		rogare.Require(idx >= 0 && idx < HandSize, "redeal.valid_index")
	}

	// Indices must be distinct — can't discard the same card twice.
	intSlice := make([]int, len(indices))
	copy(intSlice, indices)
	rogare.Require(rogare.Distinct(intSlice), "redeal.distinct_indices")

	// Ensure we still have 5 cards after redeal.
	rogare.Ensure(func() bool {
		return len(g.Player) == HandSize
	}, "redeal.hand_size_preserved")

	// Collect the discarded cards.
	discarded := make([]Card, 0, len(indices))
	for _, idx := range indices {
		discarded = append(discarded, g.Player[idx])
	}

	// Return discards to the deck, then draw replacements.
	g.Deck.Return(discarded)
	replacements := g.Deck.Deal(len(indices))

	// Replace the discarded positions.
	for i, idx := range indices {
		g.Player[idx] = replacements[i]
	}

	g.Redeals--

	rogare.Assert(rogare.Distinct(g.Player), "redeal.player_still_distinct")

	return nil
}

// Score evaluates all hands and determines the winner.
func (g *Game) Score() *GameResult {
	rogare.Require(!g.Scored, "score.not_already_scored")
	rogare.Require(len(g.Player) == HandSize, "score.player_has_hand")
	rogare.Require(len(g.Opponents) > 0, "score.has_opponents")

	playerResult := ScoreHand(g.Player)

	var opponentResults []HandResult
	for _, opp := range g.Opponents {
		opponentResults = append(opponentResults, ScoreHand(opp))
	}

	// Determine if player won (must beat ALL opponents).
	won := true
	bestOpponent := opponentResults[0]
	for _, opp := range opponentResults {
		if CompareHands(playerResult, opp) <= 0 {
			won = false
		}
		if CompareHands(opp, bestOpponent) > 0 {
			bestOpponent = opp
		}
	}

	var summary string
	if won {
		summary = fmt.Sprintf("You win with %s!", playerResult.RankName)
	} else {
		summary = fmt.Sprintf("You lose. Best opponent had %s.", bestOpponent.RankName)
	}

	g.Scored = true
	g.Result = &GameResult{
		PlayerResult:    playerResult,
		OpponentResults: opponentResults,
		Won:             won,
		Summary:         summary,
	}

	return g.Result
}
