// Package runtime provides the observation API injected into rogare-rewritten
// code. This package is public because rewritten code uses the original module
// path and cannot import internal packages.
//
// This package is not intended for direct use by engineers. It is called by
// code generated during rogare's AST rewriting phase.
package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	mu       sync.Mutex
	logFile  *os.File
	logDir   string
	entrySeq atomic.Uint64
	enabled  bool
)

// Init initializes the observation runtime. Called from injected init() code.
func Init(dir string) {
	mu.Lock()
	defer mu.Unlock()

	logDir = dir
	if err := os.MkdirAll(dir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "rogare runtime: failed to create log dir: %v\n", err)
		return
	}

	path := filepath.Join(dir, fmt.Sprintf("%d.log", time.Now().UnixNano()))
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rogare runtime: failed to create log file: %v\n", err)
		return
	}

	logFile = f
	enabled = true
}

// Flush writes any buffered data and closes the log.
func Flush() {
	mu.Lock()
	defer mu.Unlock()

	if logFile != nil {
		logFile.Close()
		logFile = nil
	}
	enabled = false
}

// Entry records a function entry and returns an ID for correlation with Exit.
// paramNames is a comma-separated list of parameter names (e.g., "name,amount").
// params are the corresponding values.
func Entry(pkg, receiver, name, paramNames string, params ...interface{}) uint64 {
	id := entrySeq.Add(1)
	if !enabled {
		return id
	}

	gid := GoroutineID()

	// Format the line BEFORE acquiring the lock. fmt.Sprintf may invoke
	// String() methods on parameter values, which may themselves contain
	// probes that call Entry() — holding the lock here would deadlock.
	var paramParts []string
	names := strings.Split(paramNames, ",")
	for i, v := range params {
		pname := fmt.Sprintf("arg%d", i)
		if i < len(names) && names[i] != "" {
			pname = names[i]
		}
		paramParts = append(paramParts, fmt.Sprintf("%s=%v", pname, v))
	}

	line := fmt.Sprintf("ENTRY %d gid=%d %s.%s%s %s\n",
		id, gid, pkg, receiverPrefix(receiver), name, strings.Join(paramParts, " "))

	mu.Lock()
	defer mu.Unlock()

	if logFile == nil {
		return id
	}

	fmt.Fprint(logFile, line)
	return id
}

// Exit records a function exit.
func Exit(entryID uint64, returns ...interface{}) {
	if !enabled {
		return
	}

	gid := GoroutineID()

	// Format before locking — same reason as Entry.
	line := fmt.Sprintf("EXIT %d gid=%d returns=%v\n", entryID, gid, returns)

	mu.Lock()
	defer mu.Unlock()

	if logFile == nil {
		return
	}

	fmt.Fprint(logFile, line)
}

func receiverPrefix(receiver string) string {
	if receiver == "" {
		return ""
	}
	return receiver + "."
}

// GoroutineID returns the current goroutine's ID by parsing runtime.Stack().
// This is slow but correct and avoids go:linkname fragility.
func GoroutineID() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	s := string(buf[:n])

	// Format: "goroutine 123 [..."
	if !strings.HasPrefix(s, "goroutine ") {
		return -1
	}
	s = s[len("goroutine "):]
	idx := strings.IndexByte(s, ' ')
	if idx < 0 {
		return -1
	}
	id, err := strconv.ParseInt(s[:idx], 10, 64)
	if err != nil {
		return -1
	}
	return id
}
