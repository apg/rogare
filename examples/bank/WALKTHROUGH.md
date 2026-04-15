# Bank Example: Contract Discovery Walkthrough

This walkthrough demonstrates rogare's contract discovery workflow. We start
with a plain Go package — no contracts — and use rogare to observe, infer,
and harden the code.

## Step 0: The Starting Code

`account.go` is a minimal bank account:

```go
type Account struct {
    Name    string
    Balance int // in cents
}

func NewAccount(name string, initialDeposit int) *Account
func (a *Account) Deposit(amount int)
func (a *Account) Withdraw(amount int) bool
func (a *Account) Transfer(to *Account, amount int) bool
```

No contracts. No assertions. No validation beyond the `Withdraw` check
for sufficient funds. The test suite includes unit tests and a rapid
state machine that drives random sequences of deposits, withdrawals, and
transfers.

```
$ go test -v ./...
=== RUN   TestAccountStateMachine
    account_test.go:112: [rapid] OK, passed 100 tests
--- PASS: TestAccountStateMachine (0.00s)
PASS
```

## Step 1: Run Under rog test (Observation)

```
$ rog test ./...
```

This runs the test suite with rogare's AST rewriter, which:
1. Enforces any existing contracts (none yet — so this is a no-op)
2. Injects observation probes at function entry/exit to record
   parameter values, return values, and receiver state

The probes produce trace files in `~/.observe/logs/`.

## Step 2: Propose Contracts

```
$ rog propose --dry-run
```

rogare reads the trace files, runs Daikon-style statistical inference
over the observed values, and proposes invariants. With `--dry-run`,
it shows proposals without modifying source files.

### Expected Proposals

Based on the code and test behavior, the inference engine should detect:

**NewAccount preconditions:**
- `initialDeposit >= 0` — observed range: all test inputs are non-negative
  (but our code doesn't enforce this! You *can* create an account with
  negative balance)

**Deposit preconditions:**
- `amount > 0` — all observed deposits are positive
  (but our code doesn't enforce this! You *can* deposit a negative amount,
  which silently withdraws)

**Withdraw preconditions:**
- `amount > 0` — all observed withdrawals are positive
  (but our code doesn't enforce this! You *can* withdraw a negative amount,
  which silently deposits)

**Transfer preconditions:**
- `amount > 0` — all observed transfers are positive
- `to != nil` — the target account is always non-nil

**Account invariant (across all methods):**
- `a.Balance >= 0` — the balance is never observed as negative
  (this is the *most important* discovery — it's an invariant that the
  code mostly maintains but doesn't enforce)

### What This Reveals

The proposals expose bugs we didn't know we had:

1. **Negative deposits**: `Deposit(-500)` silently subtracts from balance
2. **Negative withdrawals**: `Withdraw(-500)` silently adds to balance
3. **Negative initial balance**: `NewAccount("X", -100)` creates an
   account in an invalid state
4. **Missing nil check**: `Transfer(nil, 100)` panics

These aren't edge cases — they're contract violations that the code
*should* enforce. The inference engine discovers them by observing that
they never happen in normal usage and proposing them as invariants.

## Step 3: Accept Proposals

```
$ rog propose

  5 invariants proposed.

  [1] bank.NewAccount
      Require: initialDeposit >= 0
      name: initialDeposit.nonnegative
      seen: 107 executions, confidence: 1.000

      accept? [y/n] y
      accepted.

  [2] bank.(*Account).Deposit
      Require: amount > 0
      name: amount.positive
      seen: 84 executions, confidence: 1.000

      accept? [y/n] y
      accepted.

  [3] bank.(*Account).Withdraw
      Require: amount > 0
      name: amount.positive
      seen: 91 executions, confidence: 1.000

      accept? [y/n] y
      accepted.

  [4] bank.(*Account).Transfer
      Require: amount > 0
      name: amount.positive
      seen: 76 executions, confidence: 1.000

      accept? [y/n] y
      accepted.

  [5] bank.(*Account).Transfer
      Require: to != nil
      name: to.nonnil
      seen: 76 executions, confidence: 1.000

      accept? [y/n] y
      accepted.

  5 accepted, 0 rejected.
```

## Step 4: Review the Hardened Code

After accepting, rogare writes the contracts into the source:

```go
func NewAccount(name string, initialDeposit int) *Account {
    rogare.Require(initialDeposit >= 0, "initialDeposit.nonnegative")
    return &Account{
        Name:    name,
        Balance: initialDeposit,
    }
}

func (a *Account) Deposit(amount int) {
    rogare.Require(amount > 0, "amount.positive")
    a.Balance += amount
}

func (a *Account) Withdraw(amount int) bool {
    rogare.Require(amount > 0, "amount.positive")
    if amount > a.Balance {
        return false
    }
    a.Balance -= amount
    return true
}

func (a *Account) Transfer(to *Account, amount int) bool {
    rogare.Require(amount > 0, "amount.positive")
    rogare.Require(to != nil, "to.nonnil")
    if !a.Withdraw(amount) {
        return false
    }
    to.Deposit(amount)
    return true
}
```

## Step 5: Add Manual Contracts

The inference engine discovers per-function preconditions, but some
contracts require domain knowledge. We add these manually:

```go
// Account-level invariant — balance is always non-negative.
func (a *Account) Invariant() bool {
    return a.Balance >= 0
}

// Transfer postcondition — total money is conserved.
func (a *Account) Transfer(to *Account, amount int) bool {
    rogare.Require(amount > 0, "amount.positive")
    rogare.Require(to != nil, "to.nonnil")
    rogare.Ensure(func() bool {
        return a.Balance + to.Balance == rogare.Old(a.Balance) + rogare.Old(to.Balance)
    }, "transfer.conservation")
    // ...
}
```

These are the contracts that statistical inference can't discover
because they involve relationships between multiple values across
time (Old) or cross-cutting invariants.

## Step 6: Run Again

```
$ rog test ./...
ok  bank  0.025s
```

All contracts are now enforced. The rapid state machine drives
random operations; any violation triggers a panic with the contract
name and location.

## Summary

| Step | Command | What Happens |
|------|---------|-------------|
| 0 | `go test` | Tests pass — no contracts |
| 1 | `rog test` | Observe execution, produce traces |
| 2 | `rog propose --dry-run` | Show discovered invariants |
| 3 | `rog propose` | Accept/reject, write to source |
| 4 | review | Human adds domain-specific contracts |
| 5 | `rog test` | Enforce all contracts under test |

The workflow is iterative: as code evolves, new observations produce
new proposals. Contracts that were valid may drift, and `rog check`
catches that.
