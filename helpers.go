package rogare

import "cmp"

// Numeric is a constraint for types that support arithmetic operations.
type Numeric interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64
}

// Sum returns the sum of all elements in s.
func Sum[N Numeric](s []N) N {
	var total N
	for _, v := range s {
		total += v
	}
	return total
}

// Sorted reports whether s is sorted in ascending order.
func Sorted[T cmp.Ordered](s []T) bool {
	for i := 1; i < len(s); i++ {
		if s[i] < s[i-1] {
			return false
		}
	}
	return true
}

// Contains reports whether s contains val.
func Contains[T comparable](s []T, val T) bool {
	for _, v := range s {
		if v == val {
			return true
		}
	}
	return false
}

// Distinct reports whether all elements of s are unique.
func Distinct[T comparable](s []T) bool {
	seen := make(map[T]struct{}, len(s))
	for _, v := range s {
		if _, ok := seen[v]; ok {
			return false
		}
		seen[v] = struct{}{}
	}
	return true
}

// Min returns the minimum element of s. It panics if s is empty.
func Min[N cmp.Ordered](s []N) N {
	if len(s) == 0 {
		panic("rogare.Min: empty slice")
	}
	m := s[0]
	for _, v := range s[1:] {
		if v < m {
			m = v
		}
	}
	return m
}

// Max returns the maximum element of s. It panics if s is empty.
func Max[N cmp.Ordered](s []N) N {
	if len(s) == 0 {
		panic("rogare.Max: empty slice")
	}
	m := s[0]
	for _, v := range s[1:] {
		if v > m {
			m = v
		}
	}
	return m
}
