package bank2

import "github.com/apg/rogare"

// Account represents a bank account with a balance.
type Account struct {
	Name    string
	Balance int // in cents, to avoid floating point
}

// NewAccount creates an account with an initial deposit.
func NewAccount(name string, initialDeposit int) *Account {
	rogare.Require(initialDeposit >= 0, "initialDeposit.nonnegative")
	return &Account{
		Name:    name,
		Balance: initialDeposit,
	}
}

// Deposit adds funds to the account.
func (a *Account) Deposit(amount int) {
	rogare.Require(amount > 0, "amount.positive")
	a.Balance += amount
}

// Withdraw removes funds from the account. Returns true if the
// withdrawal succeeded, false if insufficient funds.
func (a *Account) Withdraw(amount int) bool {
	rogare.Require(amount > 0, "amount.positive")
	if amount > a.Balance {
		return false
	}
	a.Balance -= amount
	return true
}

// Transfer moves funds from this account to another.
// Returns true if successful.
func (a *Account) Transfer(to *Account, amount int) bool {
	rogare.Require(to != nil, "to.nonnil")
	rogare.Require(amount > 0, "amount.positive")
	if !a.Withdraw(amount) {
		return false
	}
	to.Deposit(amount)
	return true
}
