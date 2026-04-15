package bank2

import (
	"testing"

	"pgregory.net/rapid"
)

func TestNewAccount(t *testing.T) {
	a := NewAccount("Alice", 1000)
	if a.Name != "Alice" {
		t.Errorf("Name = %q, want %q", a.Name, "Alice")
	}
	if a.Balance != 1000 {
		t.Errorf("Balance = %d, want 1000", a.Balance)
	}
}

func TestDeposit(t *testing.T) {
	a := NewAccount("Bob", 500)
	a.Deposit(300)
	if a.Balance != 800 {
		t.Errorf("Balance = %d, want 800", a.Balance)
	}
}

func TestWithdrawSuccess(t *testing.T) {
	a := NewAccount("Carol", 1000)
	ok := a.Withdraw(400)
	if !ok {
		t.Error("expected withdrawal to succeed")
	}
	if a.Balance != 600 {
		t.Errorf("Balance = %d, want 600", a.Balance)
	}
}

func TestWithdrawInsufficientFunds(t *testing.T) {
	a := NewAccount("Dave", 100)
	ok := a.Withdraw(200)
	if ok {
		t.Error("expected withdrawal to fail")
	}
	if a.Balance != 100 {
		t.Errorf("Balance = %d, want 100 (unchanged)", a.Balance)
	}
}

func TestTransferSuccess(t *testing.T) {
	alice := NewAccount("Alice", 1000)
	bob := NewAccount("Bob", 500)
	ok := alice.Transfer(bob, 300)
	if !ok {
		t.Error("expected transfer to succeed")
	}
	if alice.Balance != 700 {
		t.Errorf("alice.Balance = %d, want 700", alice.Balance)
	}
	if bob.Balance != 800 {
		t.Errorf("bob.Balance = %d, want 800", bob.Balance)
	}
}

func TestTransferInsufficientFunds(t *testing.T) {
	alice := NewAccount("Alice", 100)
	bob := NewAccount("Bob", 500)
	ok := alice.Transfer(bob, 200)
	if ok {
		t.Error("expected transfer to fail")
	}
	if alice.Balance != 100 {
		t.Errorf("alice.Balance = %d, want 100", alice.Balance)
	}
	if bob.Balance != 500 {
		t.Errorf("bob.Balance = %d, want 500", bob.Balance)
	}
}

// accountMachine drives an Account through random operations.
// No contracts exist yet — this is pure behavioral exploration.
type accountMachine struct {
	account *Account
}

func (sm *accountMachine) Init(t *rapid.T) {
	name := rapid.StringMatching(`[A-Z][a-z]+`).Draw(t, "name")
	deposit := rapid.IntRange(0, 100000).Draw(t, "initial_deposit")
	sm.account = NewAccount(name, deposit)
}

func (sm *accountMachine) Deposit(t *rapid.T) {
	amount := rapid.IntRange(1, 50000).Draw(t, "deposit_amount")
	sm.account.Deposit(amount)
}

func (sm *accountMachine) Withdraw(t *rapid.T) {
	amount := rapid.IntRange(1, 50000).Draw(t, "withdraw_amount")
	sm.account.Withdraw(amount)
}

func (sm *accountMachine) Transfer(t *rapid.T) {
	amount := rapid.IntRange(1, 50000).Draw(t, "transfer_amount")
	other := NewAccount("Other", rapid.IntRange(0, 100000).Draw(t, "other_balance"))
	sm.account.Transfer(other, amount)
}

func (sm *accountMachine) Check(t *rapid.T) {
	// No invariants to check yet — that's what we're trying to discover.
}

func TestAccountStateMachine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var sm accountMachine
		sm.Init(t)
		t.Repeat(rapid.StateMachineActions(&sm))
	})
}
