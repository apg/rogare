package trace

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAndRead(t *testing.T) {
	dir := t.TempDir()

	w, err := NewWriter(dir, "example.com/mod", "pkg")
	if err != nil {
		t.Fatal(err)
	}

	// Write some entries and exits.
	id1 := w.Entry("pkg", "", "Foo", 1, []Value{
		{Name: "x", Type: "int", Data: 42},
	}, nil)
	w.Exit(id1, 1, []Value{
		{Name: "", Type: "error", Data: nil},
	}, nil, true)

	id2 := w.Entry("pkg", "Bar", "Method", 1, []Value{
		{Name: "s", Type: "string", Data: "hello"},
	}, &Value{Name: "self", Type: "Bar", Data: "state"})
	w.Exit(id2, 1, []Value{
		{Name: "", Type: "int", Data: 5},
	}, &Value{Name: "self", Type: "Bar", Data: "newstate"}, true)

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	// Find the trace file.
	entries, err := os.ReadDir(filepath.Join(dir, "example.com_mod", "pkg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no trace files written")
	}

	tracePath := filepath.Join(dir, "example.com_mod", "pkg", entries[0].Name())

	// Read it back.
	r, err := NewReader(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Should get: header, entry, exit, entry, exit.
	var count int
	for {
		rec, err := r.ReadRecord()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		count++
		_ = rec
	}

	// 1 header + 2 entries + 2 exits = 5
	if count != 5 {
		t.Errorf("expected 5 records, got %d", count)
	}
}

func TestReadAll(t *testing.T) {
	dir := t.TempDir()

	w, err := NewWriter(dir, "example.com/mod", "pkg")
	if err != nil {
		t.Fatal(err)
	}

	id := w.Entry("pkg", "", "Foo", 1, []Value{
		{Name: "x", Type: "int", Data: 10},
	}, nil)
	w.Exit(id, 1, []Value{
		{Name: "", Type: "int", Data: 20},
	}, nil, true)

	w.Close()

	entries, _ := os.ReadDir(filepath.Join(dir, "example.com_mod", "pkg"))
	tracePath := filepath.Join(dir, "example.com_mod", "pkg", entries[0].Name())

	data, err := ReadAll(tracePath)
	if err != nil {
		t.Fatal(err)
	}

	if data.Header == nil {
		t.Error("header is nil")
	}
	if len(data.EntryList) != 1 {
		t.Errorf("expected 1 entry, got %d", len(data.EntryList))
	}
	if len(data.ExitList) != 1 {
		t.Errorf("expected 1 exit, got %d", len(data.ExitList))
	}

	traces := data.FuncTraces()
	ft, ok := traces["pkg.Foo"]
	if !ok {
		t.Fatal("expected trace for pkg.Foo")
	}
	if len(ft.Calls) != 1 {
		t.Errorf("expected 1 call, got %d", len(ft.Calls))
	}
	if ft.Calls[0].Exit == nil {
		t.Error("expected exit to be paired with entry")
	}
}
