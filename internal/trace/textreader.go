package trace

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ReadTextLog reads a text-format observation log produced by the rogare runtime.
// The format is line-oriented:
//
//	ENTRY <id> gid=<goroutine_id> <pkg>.<recv>.<name> params=[<values>]
//	EXIT <id> gid=<goroutine_id> returns=[<values>]
func ReadTextLog(path string) (*TraceData, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data := &TraceData{
		Header: &Header{
			Version:   1,
			Timestamp: time.Now(),
		},
		Entries: make(map[uint64]*FuncEntry),
		Exits:   make(map[uint64]*FuncExit),
	}

	scanner := bufio.NewScanner(f)
	// Increase buffer for long lines (param lists can be large).
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "ENTRY ") {
			entry, err := parseEntryLine(line)
			if err != nil {
				continue // skip malformed lines
			}
			data.Entries[entry.ID] = entry
			data.EntryList = append(data.EntryList, entry)
		} else if strings.HasPrefix(line, "EXIT ") {
			exit, err := parseExitLine(line)
			if err != nil {
				continue
			}
			data.Exits[exit.EntryID] = exit
			data.ExitList = append(data.ExitList, exit)
		}
	}

	return data, scanner.Err()
}

var (
	// New format: ENTRY <id> gid=<gid> <func> name=value name=value ...
	entryRe = regexp.MustCompile(`^ENTRY (\d+) gid=(-?\d+) (\S+)\s*(.*)$`)
	exitRe  = regexp.MustCompile(`^EXIT (\d+) gid=(-?\d+) returns=\[(.*)]\s*$`)
)

func parseEntryLine(line string) (*FuncEntry, error) {
	m := entryRe.FindStringSubmatch(line)
	if m == nil {
		return nil, fmt.Errorf("malformed entry line")
	}

	id, _ := strconv.ParseUint(m[1], 10, 64)
	gid, _ := strconv.ParseInt(m[2], 10, 64)
	funcIdent := m[3] // e.g. "bank.NewAccount" or "bank.*Account.Deposit"
	paramStr := strings.TrimSpace(m[4])

	pkg, recv, name := parseFuncIdent(funcIdent)

	var params []Value
	if strings.HasPrefix(paramStr, "params=") {
		// Legacy format: params=[v1 v2 ...]
		inner := strings.TrimPrefix(paramStr, "params=")
		inner = strings.TrimPrefix(inner, "[")
		inner = strings.TrimSuffix(inner, "]")
		params = parseTextValues(inner)
	} else {
		// New format: name=value name=value ...
		params = parseNamedParams(paramStr)
	}

	entry := &FuncEntry{
		ID:          id,
		Package:     pkg,
		Receiver:    recv,
		Name:        name,
		GoroutineID: gid,
		Timestamp:   time.Now(),
		Params:      params,
	}

	return entry, nil
}

func parseExitLine(line string) (*FuncExit, error) {
	m := exitRe.FindStringSubmatch(line)
	if m == nil {
		return nil, fmt.Errorf("malformed exit line")
	}

	id, _ := strconv.ParseUint(m[1], 10, 64)
	gid, _ := strconv.ParseInt(m[2], 10, 64)
	returnStr := m[3]

	exit := &FuncExit{
		EntryID:     id,
		GoroutineID: gid,
		Timestamp:   time.Now(),
		Returns:     parseTextValues(returnStr),
	}

	return exit, nil
}

// parseNamedParams parses "name=value name2=value2 ..." into Values.
// Values may contain spaces if they represent structs (e.g., &{Bob 500}).
func parseNamedParams(s string) []Value {
	if s == "" {
		return nil
	}

	var values []Value
	for s != "" {
		s = strings.TrimLeft(s, " ")
		if s == "" {
			break
		}

		// Find "name=" prefix.
		eqIdx := strings.IndexByte(s, '=')
		if eqIdx < 0 {
			break
		}
		name := s[:eqIdx]
		s = s[eqIdx+1:]

		// Extract the value, respecting braces/brackets for struct values.
		val, rest := extractValue(s)
		s = rest

		values = append(values, Value{
			Name: name,
			Type: inferType(val),
			Data: parseValue(val),
		})
	}
	return values
}

// extractValue reads one value from the string, handling nested braces.
// Returns the value and the remaining string.
func extractValue(s string) (string, string) {
	if s == "" {
		return "", ""
	}

	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
		case ' ':
			if depth == 0 {
				return s[:i], s[i:]
			}
		}
	}
	return s, ""
}

// parseFuncIdent splits "bank.*Account.Deposit" into ("bank", "*Account", "Deposit")
// or "bank.NewAccount" into ("bank", "", "NewAccount").
func parseFuncIdent(s string) (pkg, recv, name string) {
	// Find the first dot — separates package from the rest.
	idx := strings.IndexByte(s, '.')
	if idx < 0 {
		return s, "", ""
	}
	pkg = s[:idx]
	rest := s[idx+1:]

	// If rest starts with '*' or '(' it's a receiver.
	if strings.HasPrefix(rest, "*") || strings.HasPrefix(rest, "(") {
		// Find next dot.
		idx2 := strings.IndexByte(rest, '.')
		if idx2 < 0 {
			return pkg, "", rest
		}
		return pkg, rest[:idx2], rest[idx2+1:]
	}

	return pkg, "", rest
}

// parseTextValues converts the space-separated value list from fmt %v format
// into trace Values. Since the runtime uses fmt.Sprintf("%v", params), we get
// basic Go values. This parser handles common cases.
func parseTextValues(s string) []Value {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	// The runtime prints params as space-separated %v values.
	// For simple cases (ints, strings, bools) we can parse them back.
	parts := splitValues(s)
	var values []Value
	for i, part := range parts {
		values = append(values, Value{
			Name: fmt.Sprintf("arg%d", i),
			Type: inferType(part),
			Data: parseValue(part),
		})
	}
	return values
}

// splitValues splits a space-separated value string, respecting braces and quotes.
func splitValues(s string) []string {
	var parts []string
	var current strings.Builder
	depth := 0

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '{', '[', '(':
			depth++
			current.WriteByte(c)
		case '}', ']', ')':
			depth--
			current.WriteByte(c)
		case ' ':
			if depth == 0 {
				if current.Len() > 0 {
					parts = append(parts, current.String())
					current.Reset()
				}
			} else {
				current.WriteByte(c)
			}
		default:
			current.WriteByte(c)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}

func inferType(s string) string {
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return "int"
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return "float64"
	}
	if s == "true" || s == "false" {
		return "bool"
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "&") || s == "<nil>" {
		return "pointer"
	}
	return "string"
}

func parseValue(s string) interface{} {
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v
	}
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	return s
}
