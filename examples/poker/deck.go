package main

import (
	"math/rand/v2"

	"github.com/apg/rogare"
)

// Deck is a mutable collection of cards that can be dealt from.
// Cards are removed from the end (top of deck).
type Deck struct {
	Cards []Card
}

// Invariant checks that the deck is always in a valid state:
// no duplicate cards and no more than 52 cards. This is checked
// at entry and exit of every method on Deck when running under rogare.
func (d *Deck) Invariant() bool {
	if len(d.Cards) > 52 {
		return false
	}
	seen := make(map[Card]bool, len(d.Cards))
	for _, c := range d.Cards {
		if seen[c] {
			return false // duplicate
		}
		seen[c] = true
	}
	return true
}

// NewDeck creates a shuffled 52-card deck.
func NewDeck() *Deck {
	cards := AllCards()
	rand.Shuffle(len(cards), func(i, j int) {
		cards[i], cards[j] = cards[j], cards[i]
	})
	d := &Deck{Cards: cards}
	rogare.Assert(len(d.Cards) == 52, "deck.full")
	return d
}

// Remaining returns the number of cards left in the deck.
func (d *Deck) Remaining() int {
	return len(d.Cards)
}

// Deal removes n cards from the top of the deck and returns them.
func (d *Deck) Deal(n int) []Card {
	// Preconditions: n must be positive and the deck must have enough cards.
	rogare.Require(n > 0, "deal.positive")
	rogare.Require(n <= len(d.Cards), "deal.enough_cards")

	// Postcondition: deck size decreases by exactly n.
	rogare.Ensure(func() bool {
		return len(d.Cards) == rogare.Old(len(d.Cards))-n
	}, "deal.size_decreases")

	top := len(d.Cards) - n
	dealt := make([]Card, n)
	copy(dealt, d.Cards[top:])
	d.Cards = d.Cards[:top]

	// The dealt cards should all be distinct.
	rogare.Assert(rogare.Distinct(dealt), "deal.distinct")

	return dealt
}

// Return puts cards back into the deck (used during redeal).
func (d *Deck) Return(cards []Card) {
	rogare.Require(len(cards) > 0, "return.nonempty")
	rogare.Require(len(d.Cards)+len(cards) <= 52, "return.capacity")

	// None of the returned cards should already be in the deck.
	for _, c := range cards {
		rogare.Require(!rogare.Contains(d.Cards, c), "return.no_duplicates")
	}

	rogare.Ensure(func() bool {
		return len(d.Cards) == rogare.Old(len(d.Cards))+len(cards)
	}, "return.size_increases")

	d.Cards = append(d.Cards, cards...)
	// Shuffle the returned cards back in.
	rand.Shuffle(len(d.Cards), func(i, j int) {
		d.Cards[i], d.Cards[j] = d.Cards[j], d.Cards[i]
	})
}
