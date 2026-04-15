package trace

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Writer writes trace records to an append-only binary log.
type Writer struct {
	mu      sync.Mutex
	f       *os.File
	enc     *gob.Encoder
	nextID  uint64
	module  string
	pkg     string
}

// NewWriter creates a trace writer for the given package.
// Files are stored at logDir/<module>/<package>/<timestamp>.trace.
func NewWriter(logDir, module, pkg string) (*Writer, error) {
	dir := filepath.Join(logDir, sanitizePath(module), sanitizePath(pkg))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("creating trace dir: %w", err)
	}

	filename := fmt.Sprintf("%d.trace", time.Now().UnixNano())
	path := filepath.Join(dir, filename)

	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("creating trace file: %w", err)
	}

	w := &Writer{
		f:      f,
		enc:    gob.NewEncoder(f),
		module: module,
		pkg:    pkg,
	}

	// Write header.
	err = w.enc.Encode(record{
		Type: RecordHeader,
		Header: &Header{
			Version:   1,
			Module:    module,
			Package:   pkg,
			Timestamp: time.Now(),
		},
	})
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("writing header: %w", err)
	}

	return w, nil
}

// record is the envelope type for gob encoding.
type record struct {
	Type   RecordType
	Header *Header
	Entry  *FuncEntry
	Exit   *FuncExit
}

// Entry writes a function entry record and returns a unique ID for correlation.
func (w *Writer) Entry(pkg, receiver, name string, goroutineID int64, params []Value, recvState *Value) uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.nextID++
	id := w.nextID

	w.enc.Encode(record{
		Type: RecordFuncEntry,
		Entry: &FuncEntry{
			ID:          id,
			Package:     pkg,
			Receiver:    receiver,
			Name:        name,
			GoroutineID: goroutineID,
			Timestamp:   time.Now(),
			Params:      params,
			RecvState:   recvState,
		},
	})

	return id
}

// Exit writes a function exit record.
func (w *Writer) Exit(entryID uint64, goroutineID int64, returns []Value, recvState *Value, errorNil bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.enc.Encode(record{
		Type: RecordFuncExit,
		Exit: &FuncExit{
			EntryID:     entryID,
			GoroutineID: goroutineID,
			Timestamp:   time.Now(),
			Returns:     returns,
			RecvState:   recvState,
			ErrorNil:    errorNil,
		},
	})
}

// Close flushes and closes the trace file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Close()
}

func sanitizePath(s string) string {
	// Replace characters that are problematic in file paths.
	result := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '/' || c == '\\' || c == ':' {
			result = append(result, '_')
		} else {
			result = append(result, c)
		}
	}
	return string(result)
}
