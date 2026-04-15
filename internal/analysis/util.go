package analysis

import "reflect"

// resultType returns the reflect.Type of the pointed-to value.
// Used to set analysis.Analyzer.ResultType.
func resultType(ptr interface{}) reflect.Type {
	return reflect.TypeOf(ptr)
}
