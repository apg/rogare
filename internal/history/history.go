// Package history tracks contract evolution over time.
package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Event records a change in a function's contracts.
type Event struct {
	Timestamp  time.Time `json:"timestamp"`
	Kind       string    `json:"kind"`     // "added", "retired", "updated"
	Contract   string    `json:"contract"` // expression text
	Name       string    `json:"name"`     // contract name
	Reason     string    `json:"reason"`   // why it changed
	GitRef     string    `json:"git_ref"`  // commit hash, if available
}

// FuncHistory holds the contract evolution timeline for a function.
type FuncHistory struct {
	Function string  `json:"function"`
	Events   []Event `json:"events"`
}

// historyDir returns the path to .observe/history/.
func historyDir(projectDir string) string {
	return filepath.Join(projectDir, ".observe", "history")
}

// historyPath returns the path for a function's history file.
func historyPath(projectDir, funcName string) string {
	return filepath.Join(historyDir(projectDir), sanitize(funcName)+".json")
}

// Load reads the history for a function.
func Load(projectDir, funcName string) (*FuncHistory, error) {
	path := historyPath(projectDir, funcName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &FuncHistory{Function: funcName}, nil
		}
		return nil, err
	}
	var h FuncHistory
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, err
	}
	return &h, nil
}

// Save writes the history for a function.
func Save(projectDir string, h *FuncHistory) error {
	dir := historyDir(projectDir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(historyPath(projectDir, h.Function), data, 0644)
}

// RecordAdded records that a contract was added.
func RecordAdded(projectDir, funcName, expression, name, gitRef string) error {
	h, err := Load(projectDir, funcName)
	if err != nil {
		return err
	}
	h.Events = append(h.Events, Event{
		Timestamp: time.Now(),
		Kind:      "added",
		Contract:  expression,
		Name:      name,
		GitRef:    gitRef,
	})
	return Save(projectDir, h)
}

// RecordRetired records that a contract was retired.
func RecordRetired(projectDir, funcName, expression, name, reason, gitRef string) error {
	h, err := Load(projectDir, funcName)
	if err != nil {
		return err
	}
	h.Events = append(h.Events, Event{
		Timestamp: time.Now(),
		Kind:      "retired",
		Contract:  expression,
		Name:      name,
		Reason:    reason,
		GitRef:    gitRef,
	})
	return Save(projectDir, h)
}

// RecordUpdated records that a contract was updated.
func RecordUpdated(projectDir, funcName, oldExpr, newExpr, name, reason, gitRef string) error {
	h, err := Load(projectDir, funcName)
	if err != nil {
		return err
	}
	h.Events = append(h.Events, Event{
		Timestamp: time.Now(),
		Kind:      "updated",
		Contract:  newExpr,
		Name:      name,
		Reason:    fmt.Sprintf("was: %s; %s", oldExpr, reason),
		GitRef:    gitRef,
	})
	return Save(projectDir, h)
}

// PrintTimeline prints the history in a human-readable format.
func PrintTimeline(h *FuncHistory) {
	fmt.Printf("\n  Contract history: %s\n", h.Function)
	fmt.Println("  " + repeatDash(len(h.Function)+20))

	if len(h.Events) == 0 {
		fmt.Println("  No history recorded.")
		return
	}

	for _, e := range h.Events {
		fmt.Printf("  %s  %-8s  %s\n", e.Timestamp.Format("2006-01-02"), e.Kind, e.Contract)
		if e.Name != "" {
			fmt.Printf("              name: %s\n", e.Name)
		}
		if e.Reason != "" {
			fmt.Printf("              reason: %s\n", e.Reason)
		}
		if e.GitRef != "" {
			fmt.Printf("              ref: %s\n", e.GitRef)
		}
		fmt.Println()
	}
}

func sanitize(s string) string {
	result := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			result = append(result, c)
		} else {
			result = append(result, '_')
		}
	}
	return string(result)
}

func repeatDash(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = '-'
	}
	return string(b)
}
