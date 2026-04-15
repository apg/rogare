package main

import (
	"fmt"
	"sort"

	"github.com/apg/rogare"
)

// HandRank represents the strength of a poker hand.
type HandRank int

const (
	HighCard HandRank = iota
	OnePair
	TwoPair
	ThreeOfAKind
	Straight
	Flush
	FullHouse
	FourOfAKind
	StraightFlush
	RoyalFlush
)

func (h HandRank) String() string {
	return [...]string{
		"High Card",
		"One Pair",
		"Two Pair",
		"Three of a Kind",
		"Straight",
		"Flush",
		"Full House",
		"Four of a Kind",
		"Straight Flush",
		"Royal Flush",
	}[h]
}

// HandResult is the evaluated result of a 5-card hand.
type HandResult struct {
	Cards    []Card   `json:"cards"`
	Rank     HandRank `json:"rank"`
	RankName string   `json:"rank_name"`
	// HighCard is the highest relevant card for tiebreaking.
	HighCard Rank `json:"high_card"`
}

// ScoreHand evaluates a 5-card poker hand and returns its rank.
func ScoreHand(cards []Card) HandResult {
	// A poker hand is always exactly 5 cards, all distinct.
	rogare.CriticalRequire(len(cards) == 5, "score.five_cards")
	rogare.Require(rogare.Distinct(cards), "score.distinct")

	// Sort by rank for analysis.
	sorted := make([]Card, 5)
	copy(sorted, cards)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Rank < sorted[j].Rank
	})

	rogare.Assert(sorted[0].Rank <= sorted[4].Rank, "score.sorted")

	flush := isFlush(sorted)
	straight := isStraight(sorted)
	groups := rankGroups(sorted)

	var rank HandRank
	var highCard Rank

	switch {
	case flush && straight && sorted[0].Rank == Ten:
		rank = RoyalFlush
		highCard = Ace
	case flush && straight:
		rank = StraightFlush
		highCard = sorted[4].Rank
	case groups[0].count == 4:
		rank = FourOfAKind
		highCard = groups[0].rank
	case groups[0].count == 3 && groups[1].count == 2:
		rank = FullHouse
		highCard = groups[0].rank
	case flush:
		rank = Flush
		highCard = sorted[4].Rank
	case straight:
		rank = Straight
		highCard = sorted[4].Rank
	case groups[0].count == 3:
		rank = ThreeOfAKind
		highCard = groups[0].rank
	case groups[0].count == 2 && groups[1].count == 2:
		rank = TwoPair
		highCard = groups[0].rank
		if groups[1].rank > highCard {
			highCard = groups[1].rank
		}
	case groups[0].count == 2:
		rank = OnePair
		highCard = groups[0].rank
	default:
		rank = HighCard
		highCard = sorted[4].Rank
	}

	// The result rank must be valid.
	rogare.Assert(rank >= HighCard && rank <= RoyalFlush, "score.valid_rank")

	return HandResult{
		Cards:    cards,
		Rank:     rank,
		RankName: rank.String(),
		HighCard: highCard,
	}
}

// CompareHands returns >0 if a beats b, <0 if b beats a, 0 for tie.
func CompareHands(a, b HandResult) int {
	if a.Rank != b.Rank {
		return int(a.Rank) - int(b.Rank)
	}
	return int(a.HighCard) - int(b.HighCard)
}

func isFlush(sorted []Card) bool {
	suit := sorted[0].Suit
	for _, c := range sorted[1:] {
		if c.Suit != suit {
			return false
		}
	}
	return true
}

func isStraight(sorted []Card) bool {
	// Normal straight.
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Rank != sorted[i-1].Rank+1 {
			// Check for ace-low straight (A-2-3-4-5).
			if i == 4 && sorted[4].Rank == Ace && sorted[0].Rank == Two {
				return isStraight(sorted[:4]) // 2-3-4-5
			}
			return false
		}
	}
	return true
}

type rankGroup struct {
	rank  Rank
	count int
}

func rankGroups(sorted []Card) []rankGroup {
	counts := make(map[Rank]int)
	for _, c := range sorted {
		counts[c.Rank]++
	}

	var groups []rankGroup
	for rank, count := range counts {
		groups = append(groups, rankGroup{rank, count})
	}

	// Sort by count descending, then rank descending.
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].count != groups[j].count {
			return groups[i].count > groups[j].count
		}
		return groups[i].rank > groups[j].rank
	})

	return groups
}

// FormatHand returns a human-readable string for a hand.
func FormatHand(cards []Card) string {
	s := ""
	for i, c := range cards {
		if i > 0 {
			s += " "
		}
		s += fmt.Sprintf("[%s]", c)
	}
	return s
}
