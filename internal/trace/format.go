// Package trace defines the observation log format for rogare.
// The trace format is binary, append-only, and length-prefixed.
// It is modeled on Daikon's .dtrace format, adapted for Go.
package trace

import "time"

// RecordType identifies the type of trace record.
type RecordType uint8

const (
	RecordHeader    RecordType = 1
	RecordFuncEntry RecordType = 2
	RecordFuncExit  RecordType = 3
)

// Header is written once at the start of each trace file.
type Header struct {
	Version   uint8
	Module    string
	Package   string
	Timestamp time.Time
}

// FuncEntry records a function call entry.
type FuncEntry struct {
	ID          uint64
	Package     string
	Receiver    string // empty for non-methods
	Name        string
	GoroutineID int64
	Timestamp   time.Time
	Params      []Value
	RecvState   *Value // receiver snapshot, nil for non-methods
}

// FuncExit records a function return.
type FuncExit struct {
	EntryID     uint64 // matches FuncEntry.ID
	GoroutineID int64
	Timestamp   time.Time
	Returns     []Value
	RecvState   *Value // receiver state at exit, nil for non-methods
	ErrorNil    bool   // true if error return is nil
}

// Value captures a named, typed value from the execution.
type Value struct {
	Name string
	Type string
	Data interface{} // the actual value; must be gob-encodable
}
