package history

import (
	"testing"
	"time"

	"github.com/apg/rogare/internal/trace"
)

func TestLoadSaveHistory(t *testing.T) {
	dir := t.TempDir()
	funcName := "pkg.Ledger.Withdraw"

	// Initially empty.
	h, err := Load(dir, funcName)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Events) != 0 {
		t.Errorf("expected 0 events, got %d", len(h.Events))
	}

	// Add an event.
	h.Events = append(h.Events, Event{
		Timestamp: time.Now(),
		Kind:      "added",
		Contract:  "amount > 0",
		Name:      "amount.positive",
	})
	if err := Save(dir, h); err != nil {
		t.Fatal(err)
	}

	// Reload.
	h2, err := Load(dir, funcName)
	if err != nil {
		t.Fatal(err)
	}
	if len(h2.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(h2.Events))
	}
	if h2.Events[0].Contract != "amount > 0" {
		t.Errorf("expected 'amount > 0', got %q", h2.Events[0].Contract)
	}
}

func TestRecordAdded(t *testing.T) {
	dir := t.TempDir()
	err := RecordAdded(dir, "pkg.Foo", "x > 0", "x.positive", "abc123")
	if err != nil {
		t.Fatal(err)
	}

	h, err := Load(dir, "pkg.Foo")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(h.Events))
	}
	if h.Events[0].Kind != "added" {
		t.Errorf("expected kind 'added', got %q", h.Events[0].Kind)
	}
}

func TestCheckContracts(t *testing.T) {
	// Create trace data where amount is sometimes <= 0.
	var entries []*trace.FuncEntry
	var exits []*trace.FuncExit
	for i := 0; i < 10; i++ {
		id := uint64(i + 1)
		entries = append(entries, &trace.FuncEntry{
			ID:      id,
			Package: "pkg",
			Name:    "Withdraw",
			Params: []trace.Value{
				{Name: "amount", Type: "int", Data: i - 2}, // includes -2, -1, 0
			},
		})
		exits = append(exits, &trace.FuncExit{EntryID: id, ErrorNil: true})
	}

	td := &trace.TraceData{
		Entries:   make(map[uint64]*trace.FuncEntry),
		Exits:     make(map[uint64]*trace.FuncExit),
		EntryList: entries,
		ExitList:  exits,
	}
	for _, e := range entries {
		td.Entries[e.ID] = e
	}
	for _, e := range exits {
		td.Exits[e.EntryID] = e
	}

	// Lock a contract that requires amount > 0.
	locked := []LockedContract{{
		Function:   "pkg.Withdraw",
		Expression: "amount > 0",
		Kind:       "Require",
	}}

	violations := CheckContracts(locked, td)
	if len(violations) == 0 {
		t.Error("expected violations when amount <= 0 was observed")
	}
	if len(violations) > 0 && violations[0].Violations != 3 {
		t.Errorf("expected 3 violations (amount = -2, -1, 0), got %d", violations[0].Violations)
	}
}
