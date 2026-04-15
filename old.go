package rogare

// Old captures the value of an expression at function entry for comparison
// at function exit. It is only meaningful inside an Ensure or CriticalEnsure
// closure.
//
// Under standard go build, Old is the identity function — it returns its
// argument unchanged. Under rog, the call site is rewritten to capture the
// value at function entry and substitute it when the Ensure closure executes
// at function exit.
//
//	rogare.Ensure(func() bool {
//	    return account.Balance == rogare.Old(account.Balance) - amount
//	}, "balance.conservation")
func Old[T any](val T) T { return val }
