# Example: 5-Card Draw Poker Server

This example demonstrates how to use `rogare` contracts throughout a
real Go application — a simple in-memory poker server with an HTTP API.

## Overview

The server manages games of 5-card draw poker. Each game deals a hand
to the player and up to 4 opponent hands. The player may discard and
redraw once, then all hands are scored. Opponent hands are hidden until
scoring.

**API:**

```
POST /games              — start a new game (body: {"opponents": 4})
GET  /games/{id}         — view your hand
POST /games/{id}/redeal  — discard and redraw (body: {"discard": [0, 2, 4]})
POST /games/{id}/score   — score against opponents
```

## Running

```bash
cd examples/poker
go run .
# In another terminal:
curl -X POST localhost:8080/games -d '{"opponents":3}'
```

Under standard `go build`, all `rogare` contracts compile as no-ops — zero
runtime cost. To enforce contracts during development:

```bash
rog run ./examples/poker
```

## How rogare Is Used

This example showcases every major rogare feature. Each section below
walks through the contract pattern and explains what it catches.

### Struct Invariants

The `Deck` type defines an `Invariant() bool` method (`deck.go:18`):

```go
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
```

When running under `rog`, every method on `Deck` automatically checks
this invariant at entry and exit. If a bug introduces a duplicate card
or grows the deck past 52, the invariant fires immediately — at the
method boundary where the corruption happened, not far downstream where
symptoms appear.

The `Game` struct (`game.go:38`) uses the same pattern to enforce that
redeals stay in range and hand sizes are always correct.

### Preconditions with `rogare.Require`

Preconditions document and enforce what callers must guarantee. In
`Deck.Deal` (`deck.go:51–52`):

```go
rogare.Require(n > 0, "deal.positive")
rogare.Require(n <= len(d.Cards), "deal.enough_cards")
```

These say: "you must ask for at least one card, and the deck must have
enough." The string labels (`"deal.positive"`) appear in panic messages
when contracts are enforced, making failures easy to trace.

More examples in `Game.Redeal` (`game.go:90–102`):

```go
rogare.Require(!g.Scored, "redeal.not_scored")
rogare.Require(g.Redeals > 0, "redeal.has_redeals")
rogare.Require(len(indices) > 0 && len(indices) <= HandSize, "redeal.valid_count")

for _, idx := range indices {
    rogare.Require(idx >= 0 && idx < HandSize, "redeal.valid_index")
}

rogare.Require(rogare.Distinct(intSlice), "redeal.distinct_indices")
```

This stack of preconditions makes the function's expectations explicit:
not already scored, redeals available, valid count, valid indices, no
duplicates. A caller violating any of these gets a clear, named error
instead of silent corruption.

### Postconditions with `rogare.Ensure` and `rogare.Old`

Postconditions verify that a function delivered what it promised. They
run after the function body completes (via `defer` under the hood).

In `Deck.Deal` (`deck.go:55–57`):

```go
rogare.Ensure(func() bool {
    return len(d.Cards) == rogare.Old(len(d.Cards)) - n
}, "deal.size_decreases")
```

`rogare.Old(len(d.Cards))` captures the deck size *at function entry*.
The postcondition then asserts that the deck shrank by exactly `n`. If
a bug in the deal logic leaves the deck the wrong size, this catches it
at the source.

`Deck.Return` (`deck.go:80–82`) uses the same pattern to verify the
deck grew:

```go
rogare.Ensure(func() bool {
    return len(d.Cards) == rogare.Old(len(d.Cards)) + len(cards)
}, "return.size_increases")
```

And `Game.Redeal` (`game.go:105–107`) ensures hand size is preserved:

```go
rogare.Ensure(func() bool {
    return len(g.Player) == HandSize
}, "redeal.hand_size_preserved")
```

### Mid-Function Assertions with `rogare.Assert`

Assertions check properties that should hold at a specific point in the
code — neither a precondition nor a postcondition, but a sanity check
on intermediate state.

After creating a new deck (`deck.go:39`):

```go
rogare.Assert(len(d.Cards) == 52, "deck.full")
```

After dealing all hands in `NewGame` (`game.go:79`):

```go
rogare.Assert(deck.Remaining() == 52-totalHands*HandSize, "game.cards_dealt")
```

After sorting in `ScoreHand` (`hand.go:63`):

```go
rogare.Assert(sorted[0].Rank <= sorted[4].Rank, "score.sorted")
```

Assertions document assumptions that are "obviously true" — until
they're not. They cost nothing in production but catch logic errors
during development.

### Critical Contracts with `rogare.CriticalRequire`

Some contracts are so fundamental that they should be enforced even in
production builds. `ScoreHand` (`hand.go:53`):

```go
rogare.CriticalRequire(len(cards) == 5, "score.five_cards")
```

A hand that isn't exactly 5 cards would produce nonsense results. This
is a structural invariant that, if violated, indicates a serious bug —
not a user input error (input validation happens in the HTTP layer).
Critical contracts survive the production build target's stripping pass.

### Collection Helpers in Contracts

rogare provides pure helper functions that are useful inside contract
expressions. This example uses two of them:

**`rogare.Distinct`** — checks that all elements are unique. Used
extensively:

```go
rogare.Assert(rogare.Distinct(dealt), "deal.distinct")              // deck.go:65
rogare.Assert(rogare.Distinct(g.Player), "game.player_distinct")    // game.go:82
rogare.Require(rogare.Distinct(intSlice), "redeal.distinct_indices") // game.go:102
```

**`rogare.Contains`** — checks membership. Used in `Deck.Return`
(`deck.go:77`):

```go
rogare.Require(!rogare.Contains(d.Cards, c), "return.no_duplicates")
```

These helpers execute real logic (they're not no-ops), but under
production builds the entire enclosing contract call — including the
helper — is stripped.

### Named Contracts

Every contract in this example has a name:

```go
rogare.Require(n > 0, "deal.positive")
rogare.Assert(rogare.Distinct(dealt), "deal.distinct")
rogare.Ensure(func() bool { ... }, "deal.size_decreases")
```

Names serve three purposes:

1. **Panic messages** — When a contract fails, the name tells you
   *which* contract, not just the file and line.
2. **`rog lint`** — Static analysis references contracts by name.
3. **`rog history`** — Contract evolution is tracked by name across
   git history.

The convention used here is `component.property` (e.g.,
`"redeal.distinct_indices"`), but any string works.

## Contract Placement Summary

| Location | Contract Type | What It Catches |
|----------|--------------|-----------------|
| `Deck.Invariant()` | Struct invariant | Duplicate cards, oversized deck |
| `Game.Invariant()` | Struct invariant | Invalid redeals, wrong hand sizes |
| `Deck.Deal` | Require + Ensure + Assert | Bad args, wrong deck size change, non-distinct dealt cards |
| `Deck.Return` | Require + Ensure | Returning duplicates, wrong deck size change |
| `Game.Redeal` | Require + Ensure + Assert | Game state violations, hand size change, non-distinct cards |
| `Game.Score` | Require | Double-scoring, missing hand/opponents |
| `ScoreHand` | CriticalRequire + Require + Assert | Wrong card count, duplicates, sort order, invalid rank |

## What Happens at Each Build Target

| Contract | `rog run` / `rog test` | `rog build -target=production` |
|----------|--------------------------|-------------------------------|
| `Require` | Panics on violation | Stripped (no-op) |
| `Ensure` | Deferred check, panics on violation | Stripped |
| `Assert` | Panics on violation | Stripped |
| `CriticalRequire` | Panics on violation | **Kept** — panics on violation |
| `CriticalEnsure` | Deferred check, panics on violation | **Kept** |
| `Invariant()` | Auto-injected at method boundaries | Stripped |
| Standard `go build` | All contracts are no-ops | N/A |

## Testing

The tests in `hand_test.go` run under standard `go build` (contracts
are no-ops). To run with contracts enforced:

```bash
rog test ./examples/poker/...
```

This catches contract violations during test execution — useful for
finding edge cases that tests exercise but don't explicitly assert on.
