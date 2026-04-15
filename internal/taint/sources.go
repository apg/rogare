package taint

// SourcePattern describes a known taint source.
type SourcePattern struct {
	// Package is the import path (e.g., "encoding/json").
	Package string
	// Func is a package-level function name (e.g., "Unmarshal").
	// Empty if this is a method.
	Func string
	// Method is a method name (e.g., "Decode"). Receiver type is
	// matched loosely — any type in the package with this method.
	Method string
	// Type marks all values of this type as tainted (e.g., http.Request).
	Type string

	// What gets tainted:

	// TaintsArg is the 0-based index of the argument that becomes tainted.
	// -1 means not applicable.
	TaintsArg int
	// TaintsReturn is the 0-based index of the return value that is tainted.
	// -1 means not applicable.
	TaintsReturn int
	// TaintsReceiver is true if the receiver becomes tainted.
	TaintsReceiver bool
}

// DefaultSources returns the built-in catalog of known taint sources.
func DefaultSources() []SourcePattern {
	return []SourcePattern{
		// --- JSON ---
		{Package: "encoding/json", Func: "Unmarshal", TaintsArg: 1, TaintsReturn: -1},
		{Package: "encoding/json", Method: "Decode", TaintsArg: 0, TaintsReturn: -1},
		{Package: "encoding/json", Func: "NewDecoder", TaintsArg: -1, TaintsReturn: 0},

		// --- XML ---
		{Package: "encoding/xml", Func: "Unmarshal", TaintsArg: 1, TaintsReturn: -1},
		{Package: "encoding/xml", Method: "Decode", TaintsArg: 0, TaintsReturn: -1},

		// --- Gob ---
		{Package: "encoding/gob", Method: "Decode", TaintsArg: 0, TaintsReturn: -1},

		// --- Protobuf ---
		{Package: "google.golang.org/protobuf/proto", Func: "Unmarshal", TaintsArg: 1, TaintsReturn: -1},
		{Package: "github.com/golang/protobuf/proto", Func: "Unmarshal", TaintsArg: 1, TaintsReturn: -1},

		// --- OS inputs ---
		{Package: "os", Func: "Getenv", TaintsArg: -1, TaintsReturn: 0},
		{Package: "os", Func: "ReadFile", TaintsArg: -1, TaintsReturn: 0},
		{Package: "os", Func: "Open", TaintsArg: -1, TaintsReturn: 0},

		// --- IO ---
		{Package: "io", Method: "Read", TaintsArg: 0, TaintsReturn: -1},
		{Package: "io", Func: "ReadAll", TaintsArg: -1, TaintsReturn: 0},

		// --- HTTP (type-level: all fields of *http.Request are tainted) ---
		{Package: "net/http", Type: "Request", TaintsArg: -1, TaintsReturn: -1},

		// --- Flag ---
		{Package: "flag", Func: "String", TaintsArg: -1, TaintsReturn: 0},
		{Package: "flag", Func: "Int", TaintsArg: -1, TaintsReturn: 0},
		{Package: "flag", Func: "Bool", TaintsArg: -1, TaintsReturn: 0},
		{Package: "flag", Func: "Float64", TaintsArg: -1, TaintsReturn: 0},
	}
}

// BoundaryPattern describes a known trust boundary function signature.
type BoundaryPattern struct {
	// Package is the import path.
	Package string
	// Interface is an interface name that, if implemented, makes all
	// methods of the implementing type trust boundaries.
	Interface string
	// ParamType marks functions that accept this type as a parameter
	// as trust boundaries (e.g., http.ResponseWriter).
	ParamType string
}

// DefaultBoundaries returns the built-in catalog of trust boundary patterns.
func DefaultBoundaries() []BoundaryPattern {
	return []BoundaryPattern{
		// HTTP handlers.
		{Package: "net/http", Interface: "Handler"},
		{Package: "net/http", ParamType: "ResponseWriter"},

		// gRPC service implementations are detected by their
		// generated interface, but we can't enumerate all gRPC
		// interfaces. Instead, detect by parameter pattern:
		// functions taking context.Context + *SomeRequest returning
		// (*SomeResponse, error) are likely gRPC handlers.
		// This is handled by heuristic in the analyzer, not here.
	}
}
