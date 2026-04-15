// Package infer implements Daikon-style statistical invariant inference
// over execution traces.
package infer

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/apg/rogare/internal/trace"
)

// Candidate represents a proposed invariant discovered by the inference engine.
type Candidate struct {
	// Function is the fully qualified function name (pkg.Type.Method or pkg.Func).
	Function string

	// Kind is the contract kind: "Require" for preconditions, "Ensure" for postconditions.
	Kind string

	// Expression is the proposed invariant as a Go expression string.
	Expression string

	// Name is a suggested stable name for the contract (dot notation).
	Name string

	// Confidence is the statistical confidence that this is a true invariant.
	Confidence float64

	// Observations is the number of executions the invariant was checked against.
	Observations int

	// ParamName is the parameter or return name this invariant applies to.
	ParamName string
}

// Config controls inference behavior.
type Config struct {
	// ConfidenceThreshold is the minimum confidence to propose an invariant.
	// Default: 0.99
	ConfidenceThreshold float64
}

// DefaultConfig returns an inference config with default values.
func DefaultConfig() Config {
	return Config{
		ConfidenceThreshold: 0.99,
	}
}

// Infer runs the invariant inference engine over trace data and returns
// candidate invariants.
func Infer(data *trace.TraceData, cfg Config) []Candidate {
	if cfg.ConfidenceThreshold == 0 {
		cfg.ConfidenceThreshold = 0.99
	}

	traces := data.FuncTraces()
	var candidates []Candidate

	for _, ft := range traces {
		funcCandidates := inferFunction(ft, cfg)
		candidates = append(candidates, funcCandidates...)
	}

	// Sort by function name, then kind, then expression.
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Function != candidates[j].Function {
			return candidates[i].Function < candidates[j].Function
		}
		if candidates[i].Kind != candidates[j].Kind {
			return candidates[i].Kind < candidates[j].Kind
		}
		return candidates[i].Expression < candidates[j].Expression
	})

	return candidates
}

func inferFunction(ft *trace.FuncTrace, cfg Config) []Candidate {
	funcName := trace.FuncKey(ft.Package, ft.Receiver, ft.Name)
	var candidates []Candidate

	// Collect parameter values across all calls.
	paramValues := collectParamValues(ft)

	// Single-variable detectors on parameters (preconditions).
	for paramName, values := range paramValues {
		detected := detectSingleVariable(paramName, values, cfg)
		for _, d := range detected {
			d.Function = funcName
			d.Kind = "Require"
			candidates = append(candidates, d)
		}
	}

	// Collect return values across all calls.
	returnValues := collectReturnValues(ft)

	// Single-variable detectors on returns (postconditions).
	for retName, values := range returnValues {
		detected := detectSingleVariable(retName, values, cfg)
		for _, d := range detected {
			d.Function = funcName
			d.Kind = "Ensure"
			candidates = append(candidates, d)
		}
	}

	// Two-variable detectors: param vs return relationships.
	for paramName, pVals := range paramValues {
		for retName, rVals := range returnValues {
			detected := detectTwoVariable(paramName, pVals, retName, rVals, cfg)
			for _, d := range detected {
				d.Function = funcName
				d.Kind = "Ensure"
				candidates = append(candidates, d)
			}
		}
	}

	// Filter redundant candidates.
	candidates = filterRedundant(candidates)

	return candidates
}

func collectParamValues(ft *trace.FuncTrace) map[string][]interface{} {
	result := make(map[string][]interface{})
	for _, call := range ft.Calls {
		for _, p := range call.Entry.Params {
			if p.Name != "" {
				result[p.Name] = append(result[p.Name], p.Data)
			}
		}
	}
	return result
}

func collectReturnValues(ft *trace.FuncTrace) map[string][]interface{} {
	result := make(map[string][]interface{})
	for _, call := range ft.Calls {
		if call.Exit == nil {
			continue
		}
		for i, r := range call.Exit.Returns {
			name := r.Name
			if name == "" {
				name = fmt.Sprintf("ret%d", i)
			}
			result[name] = append(result[name], r.Data)
		}
	}
	return result
}

// detectSingleVariable runs all single-variable detectors on a value set.
func detectSingleVariable(name string, values []interface{}, cfg Config) []Candidate {
	var candidates []Candidate
	n := len(values)
	if n == 0 {
		return nil
	}

	// Try to extract numeric values.
	nums, allNumeric := toFloat64s(values)

	if allNumeric && n > 0 {
		// Constant detector.
		if c := detectConstant(name, nums, n); c != nil && c.Confidence >= cfg.ConfidenceThreshold {
			candidates = append(candidates, *c)
		}

		// Non-zero detector.
		if c := detectNonZero(name, nums, n); c != nil && c.Confidence >= cfg.ConfidenceThreshold {
			candidates = append(candidates, *c)
		}

		// Positive detector.
		if c := detectPositive(name, nums, n); c != nil && c.Confidence >= cfg.ConfidenceThreshold {
			candidates = append(candidates, *c)
		}

		// Non-negative detector.
		if c := detectNonnegative(name, nums, n); c != nil && c.Confidence >= cfg.ConfidenceThreshold {
			candidates = append(candidates, *c)
		}

		// Range detector.
		if c := detectRange(name, nums, n); c != nil && c.Confidence >= cfg.ConfidenceThreshold {
			candidates = append(candidates, *c)
		}
	}

	// Non-nil detector (for interface/pointer values).
	if c := detectNonNil(name, values, n); c != nil && c.Confidence >= cfg.ConfidenceThreshold {
		candidates = append(candidates, *c)
	}

	return candidates
}

func detectConstant(name string, values []float64, n int) *Candidate {
	if n < 3 {
		return nil
	}
	first := values[0]
	for _, v := range values[1:] {
		if v != first {
			return nil
		}
	}
	// Confidence: 1 - 1/domainSize^n. Use conservative domain size of 100.
	confidence := 1.0 - math.Pow(1.0/100.0, float64(n))
	return &Candidate{
		Expression:   fmt.Sprintf("%s == %g", name, first),
		Name:         name + ".constant",
		Confidence:   confidence,
		Observations: n,
		ParamName:    name,
	}
}

func detectNonZero(name string, values []float64, n int) *Candidate {
	if n < 3 {
		return nil
	}
	for _, v := range values {
		if v == 0 {
			return nil
		}
	}
	confidence := 1.0 - math.Pow(0.5, float64(n))
	return &Candidate{
		Expression:   fmt.Sprintf("%s != 0", name),
		Name:         name + ".nonzero",
		Confidence:   confidence,
		Observations: n,
		ParamName:    name,
	}
}

func detectPositive(name string, values []float64, n int) *Candidate {
	if n < 3 {
		return nil
	}
	for _, v := range values {
		if v <= 0 {
			return nil
		}
	}
	confidence := 1.0 - math.Pow(0.5, float64(n))
	return &Candidate{
		Expression:   fmt.Sprintf("%s > 0", name),
		Name:         name + ".positive",
		Confidence:   confidence,
		Observations: n,
		ParamName:    name,
	}
}

func detectNonnegative(name string, values []float64, n int) *Candidate {
	if n < 3 {
		return nil
	}
	for _, v := range values {
		if v < 0 {
			return nil
		}
	}
	confidence := 1.0 - math.Pow(0.5, float64(n))
	return &Candidate{
		Expression:   fmt.Sprintf("%s >= 0", name),
		Name:         name + ".nonnegative",
		Confidence:   confidence,
		Observations: n,
		ParamName:    name,
	}
}

func detectRange(name string, values []float64, n int) *Candidate {
	if n < 5 { // Need more observations for range to be meaningful.
		return nil
	}
	lo := values[0]
	hi := values[0]
	for _, v := range values[1:] {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	if lo == hi {
		return nil // Covered by constant detector.
	}

	// Only propose if the range is reasonably tight.
	// Confidence based on how many observations we have.
	confidence := 1.0 - math.Pow(0.5, float64(n-2))
	if confidence < 0.99 {
		return nil
	}

	return &Candidate{
		Expression:   fmt.Sprintf("%g <= %s && %s <= %g", lo, name, name, hi),
		Name:         name + ".range",
		Confidence:   confidence,
		Observations: n,
		ParamName:    name,
	}
}

func detectNonNil(name string, values []interface{}, n int) *Candidate {
	if n < 3 {
		return nil
	}
	// Skip if all values are numeric — these types can't be nil.
	_, allNumeric := toFloat64s(values)
	if allNumeric {
		return nil
	}

	// Check if values look like pointer/interface values.
	// Text-parsed values may be strings like "&{...}", "0x...", or "<nil>".
	hasPointerLike := false
	for _, v := range values {
		if v == nil {
			return nil // observed nil — not a non-nil invariant
		}
		if s, ok := v.(string); ok {
			if s == "<nil>" {
				return nil
			}
			if strings.HasPrefix(s, "&") || strings.HasPrefix(s, "0x") {
				hasPointerLike = true
			}
		}
	}

	// Only propose non-nil for values that look like pointers.
	if !hasPointerLike {
		return nil
	}

	confidence := 1.0 - math.Pow(0.5, float64(n))
	return &Candidate{
		Expression:   fmt.Sprintf("%s != nil", name),
		Name:         name + ".nonnil",
		Confidence:   confidence,
		Observations: n,
		ParamName:    name,
	}
}

// detectTwoVariable runs two-variable detectors.
func detectTwoVariable(xName string, xVals []interface{}, yName string, yVals []interface{}, cfg Config) []Candidate {
	n := min(len(xVals), len(yVals))
	if n < 5 {
		return nil
	}

	xNums, xOk := toFloat64s(xVals[:n])
	yNums, yOk := toFloat64s(yVals[:n])
	if !xOk || !yOk {
		return nil
	}

	var candidates []Candidate

	// Ordering detector: x < y, x <= y, x == y.
	if c := detectOrdering(xName, xNums, yName, yNums, n, cfg); c != nil {
		candidates = append(candidates, *c)
	}

	// Linear relationship: y == x + c.
	if c := detectLinearOffset(xName, xNums, yName, yNums, n, cfg); c != nil {
		candidates = append(candidates, *c)
	}

	return candidates
}

func detectOrdering(xName string, xs []float64, yName string, ys []float64, n int, cfg Config) *Candidate {
	allLT := true
	allLE := true
	allEQ := true

	for i := 0; i < n; i++ {
		if xs[i] >= ys[i] {
			allLT = false
		}
		if xs[i] > ys[i] {
			allLE = false
		}
		if xs[i] != ys[i] {
			allEQ = false
		}
	}

	confidence := 1.0 - math.Pow(0.5, float64(n))
	if confidence < cfg.ConfidenceThreshold {
		return nil
	}

	if allEQ {
		return &Candidate{
			Expression:   fmt.Sprintf("%s == %s", xName, yName),
			Name:         xName + ".eq." + yName,
			Confidence:   confidence,
			Observations: n,
		}
	}
	if allLT {
		return &Candidate{
			Expression:   fmt.Sprintf("%s < %s", xName, yName),
			Name:         xName + ".lt." + yName,
			Confidence:   confidence,
			Observations: n,
		}
	}
	if allLE {
		return &Candidate{
			Expression:   fmt.Sprintf("%s <= %s", xName, yName),
			Name:         xName + ".le." + yName,
			Confidence:   confidence,
			Observations: n,
		}
	}

	return nil
}

func detectLinearOffset(xName string, xs []float64, yName string, ys []float64, n int, cfg Config) *Candidate {
	if n < 3 {
		return nil
	}

	// Check if y == x + c for some constant c.
	c := ys[0] - xs[0]
	for i := 1; i < n; i++ {
		if ys[i]-xs[i] != c {
			return nil
		}
	}

	if c == 0 {
		return nil // Covered by equality detector.
	}

	confidence := 1.0 - math.Pow(1.0/100.0, float64(n))

	sign := "+"
	absC := c
	if c < 0 {
		sign = "-"
		absC = -c
	}

	return &Candidate{
		Expression:   fmt.Sprintf("%s == %s %s %g", yName, xName, sign, absC),
		Name:         yName + ".linear." + xName,
		Confidence:   confidence,
		Observations: n,
	}
}

func toFloat64s(values []interface{}) ([]float64, bool) {
	result := make([]float64, len(values))
	for i, v := range values {
		switch n := v.(type) {
		case int:
			result[i] = float64(n)
		case int8:
			result[i] = float64(n)
		case int16:
			result[i] = float64(n)
		case int32:
			result[i] = float64(n)
		case int64:
			result[i] = float64(n)
		case uint:
			result[i] = float64(n)
		case uint8:
			result[i] = float64(n)
		case uint16:
			result[i] = float64(n)
		case uint32:
			result[i] = float64(n)
		case uint64:
			result[i] = float64(n)
		case float32:
			result[i] = float64(n)
		case float64:
			result[i] = n
		default:
			return nil, false
		}
	}
	return result, true
}

// filterRedundant removes invariants that are subsumed by stronger ones.
func filterRedundant(candidates []Candidate) []Candidate {
	// Build sets of what invariants exist per parameter.
	constants := make(map[string]bool)
	positives := make(map[string]bool)
	nonnegatives := make(map[string]bool)
	for _, c := range candidates {
		if c.ParamName == "" {
			continue
		}
		if isConstantInvariant(c.Expression) {
			constants[c.ParamName] = true
		}
		if strings.HasSuffix(c.Name, ".positive") {
			positives[c.ParamName] = true
		}
		if strings.HasSuffix(c.Name, ".nonnegative") {
			nonnegatives[c.ParamName] = true
		}
	}

	var result []Candidate
	for _, c := range candidates {
		if c.ParamName != "" {
			// Constant subsumes everything else.
			if constants[c.ParamName] && !isConstantInvariant(c.Expression) {
				continue
			}
			// Positive subsumes nonzero and nonnegative.
			if positives[c.ParamName] && strings.HasSuffix(c.Name, ".nonzero") {
				continue
			}
			if positives[c.ParamName] && strings.HasSuffix(c.Name, ".nonnegative") {
				continue
			}
			// Positive or nonnegative subsumes range.
			if (positives[c.ParamName] || nonnegatives[c.ParamName]) && strings.HasSuffix(c.Name, ".range") {
				continue
			}
			// Nonnegative subsumes nonzero (>= 0 is a different statement than != 0, but in practice the range is more precise).
			// Keep both — they mean different things.
		}
		result = append(result, c)
	}

	return result
}

func isConstantInvariant(expr string) bool {
	// Simple heuristic: contains "==" and a numeric literal.
	for i := 0; i < len(expr)-1; i++ {
		if expr[i] == '=' && expr[i+1] == '=' {
			return true
		}
	}
	return false
}
