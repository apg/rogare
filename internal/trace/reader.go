package trace

import (
	"encoding/gob"
	"fmt"
	"io"
	"os"
	"strings"
)

// Reader reads trace records from a trace file.
type Reader struct {
	f   *os.File
	dec *gob.Decoder
}

// NewReader opens a trace file for reading.
func NewReader(path string) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &Reader{
		f:   f,
		dec: gob.NewDecoder(f),
	}, nil
}

// ReadRecord reads the next record from the trace file.
// Returns io.EOF when no more records are available.
func (r *Reader) ReadRecord() (*record, error) {
	var rec record
	if err := r.dec.Decode(&rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

// Close closes the trace file.
func (r *Reader) Close() error {
	return r.f.Close()
}

// ReadAll reads all records from a trace file and returns organized data.
// It auto-detects the file format: gob-encoded binary (.trace) or text (.log).
func ReadAll(path string) (*TraceData, error) {
	// Text logs produced by the runtime use .log extension and start with "ENTRY" or "EXIT".
	if strings.HasSuffix(path, ".log") {
		return ReadTextLog(path)
	}

	// Try gob format first; fall back to text on decode error.
	r, err := NewReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	data := &TraceData{
		Entries: make(map[uint64]*FuncEntry),
		Exits:   make(map[uint64]*FuncExit),
	}

	for {
		rec, err := r.ReadRecord()
		if err == io.EOF {
			break
		}
		if err != nil {
			// If first record fails, try text format.
			if len(data.EntryList) == 0 && data.Header == nil {
				r.Close()
				return ReadTextLog(path)
			}
			return nil, fmt.Errorf("reading record: %w", err)
		}

		switch rec.Type {
		case RecordHeader:
			data.Header = rec.Header
		case RecordFuncEntry:
			data.Entries[rec.Entry.ID] = rec.Entry
			data.EntryList = append(data.EntryList, rec.Entry)
		case RecordFuncExit:
			data.Exits[rec.Exit.EntryID] = rec.Exit
			data.ExitList = append(data.ExitList, rec.Exit)
		}
	}

	return data, nil
}

// TraceData holds all records from a trace file, organized for analysis.
type TraceData struct {
	Header    *Header
	Entries   map[uint64]*FuncEntry // keyed by entry ID
	Exits     map[uint64]*FuncExit  // keyed by entry ID
	EntryList []*FuncEntry
	ExitList  []*FuncExit
}

// FuncTraces groups entries and exits by function identity.
func (td *TraceData) FuncTraces() map[string]*FuncTrace {
	result := make(map[string]*FuncTrace)

	for _, entry := range td.EntryList {
		key := FuncKey(entry.Package, entry.Receiver, entry.Name)
		ft, ok := result[key]
		if !ok {
			ft = &FuncTrace{
				Package:  entry.Package,
				Receiver: entry.Receiver,
				Name:     entry.Name,
			}
			result[key] = ft
		}

		exit := td.Exits[entry.ID]
		ft.Calls = append(ft.Calls, FuncCall{
			Entry: entry,
			Exit:  exit,
		})
	}

	return result
}

// FuncTrace holds all observed calls to a single function.
type FuncTrace struct {
	Package  string
	Receiver string
	Name     string
	Calls    []FuncCall
}

// FuncCall pairs an entry with its corresponding exit.
type FuncCall struct {
	Entry *FuncEntry
	Exit  *FuncExit // nil if function didn't return (e.g., panic)
}

// FuncKey produces a canonical key for a function: pkg.Type.Method or pkg.Func.
func FuncKey(pkg, recv, name string) string {
	if recv != "" {
		return pkg + "." + recv + "." + name
	}
	return pkg + "." + name
}
