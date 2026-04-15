package infer

import (
	"testing"
	"time"

	"github.com/apg/rogare/internal/trace"
)

func makeTraceData(entries []*trace.FuncEntry, exits []*trace.FuncExit) *trace.TraceData {
	td := &trace.TraceData{
		Header: &trace.Header{
			Version:   1,
			Module:    "test",
			Package:   "pkg",
			Timestamp: time.Now(),
		},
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
	return td
}

func TestInferPositive(t *testing.T) {
	// 10 observations of amount > 0.
	var entries []*trace.FuncEntry
	var exits []*trace.FuncExit
	for i := 0; i < 10; i++ {
		id := uint64(i + 1)
		entries = append(entries, &trace.FuncEntry{
			ID:      id,
			Package: "pkg",
			Name:    "Withdraw",
			Params: []trace.Value{
				{Name: "amount", Type: "int", Data: (i + 1) * 10},
			},
		})
		exits = append(exits, &trace.FuncExit{
			EntryID:  id,
			ErrorNil: true,
		})
	}

	td := makeTraceData(entries, exits)
	candidates := Infer(td, DefaultConfig())

	found := false
	for _, c := range candidates {
		if c.ParamName == "amount" && c.Expression == "amount > 0" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected to find 'amount > 0' invariant, got: %v", candidates)
	}
}

func TestInferConstant(t *testing.T) {
	var entries []*trace.FuncEntry
	var exits []*trace.FuncExit
	for i := 0; i < 20; i++ {
		id := uint64(i + 1)
		entries = append(entries, &trace.FuncEntry{
			ID:      id,
			Package: "pkg",
			Name:    "GetStatus",
			Params: []trace.Value{
				{Name: "code", Type: "int", Data: 200},
			},
		})
		exits = append(exits, &trace.FuncExit{EntryID: id, ErrorNil: true})
	}

	td := makeTraceData(entries, exits)
	candidates := Infer(td, DefaultConfig())

	found := false
	for _, c := range candidates {
		if c.ParamName == "code" && c.Expression == "code == 200" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected to find 'code == 200' invariant, got: %v", candidates)
	}
}

func TestInferNonZero(t *testing.T) {
	var entries []*trace.FuncEntry
	var exits []*trace.FuncExit
	for i := 0; i < 15; i++ {
		id := uint64(i + 1)
		vals := []int{-5, -3, -1, 1, 3, 5, 7, 9, 11, 13, -7, -9, 2, 4, 6}
		entries = append(entries, &trace.FuncEntry{
			ID:      id,
			Package: "pkg",
			Name:    "Process",
			Params: []trace.Value{
				{Name: "delta", Type: "int", Data: vals[i]},
			},
		})
		exits = append(exits, &trace.FuncExit{EntryID: id, ErrorNil: true})
	}

	td := makeTraceData(entries, exits)
	candidates := Infer(td, DefaultConfig())

	found := false
	for _, c := range candidates {
		if c.ParamName == "delta" && c.Expression == "delta != 0" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected to find 'delta != 0' invariant, got: %v", candidates)
	}
}

func TestInferNoFalsePositive(t *testing.T) {
	// Include a zero value — should NOT propose non-zero.
	var entries []*trace.FuncEntry
	var exits []*trace.FuncExit
	for i := 0; i < 10; i++ {
		id := uint64(i + 1)
		entries = append(entries, &trace.FuncEntry{
			ID:      id,
			Package: "pkg",
			Name:    "Foo",
			Params: []trace.Value{
				{Name: "x", Type: "int", Data: i}, // includes 0
			},
		})
		exits = append(exits, &trace.FuncExit{EntryID: id, ErrorNil: true})
	}

	td := makeTraceData(entries, exits)
	candidates := Infer(td, DefaultConfig())

	for _, c := range candidates {
		if c.ParamName == "x" && c.Expression == "x != 0" {
			t.Error("should not propose x != 0 when 0 was observed")
		}
		if c.ParamName == "x" && c.Expression == "x > 0" {
			t.Error("should not propose x > 0 when 0 was observed")
		}
	}
}
