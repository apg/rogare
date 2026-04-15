package rogare

import "testing"

func TestSum(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want int
	}{
		{"nil", nil, 0},
		{"empty", []int{}, 0},
		{"single", []int{5}, 5},
		{"multiple", []int{1, 2, 3, 4}, 10},
		{"negative", []int{-1, -2, 3}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sum(tt.in); got != tt.want {
				t.Errorf("Sum(%v) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestSumFloat(t *testing.T) {
	got := Sum([]float64{1.5, 2.5, 3.0})
	if got != 7.0 {
		t.Errorf("Sum([]float64{1.5, 2.5, 3.0}) = %f, want 7.0", got)
	}
}

func TestSorted(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want bool
	}{
		{"nil", nil, true},
		{"empty", []int{}, true},
		{"single", []int{1}, true},
		{"sorted", []int{1, 2, 3}, true},
		{"equal", []int{1, 1, 1}, true},
		{"unsorted", []int{3, 1, 2}, false},
		{"descending", []int{3, 2, 1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sorted(tt.in); got != tt.want {
				t.Errorf("Sorted(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestContains(t *testing.T) {
	if !Contains([]int{1, 2, 3}, 2) {
		t.Error("Contains([1,2,3], 2) = false, want true")
	}
	if Contains([]int{1, 2, 3}, 4) {
		t.Error("Contains([1,2,3], 4) = true, want false")
	}
	if Contains([]int{}, 1) {
		t.Error("Contains([], 1) = true, want false")
	}
	if !Contains([]string{"a", "b"}, "b") {
		t.Error("Contains([a,b], b) = false, want true")
	}
}

func TestDistinct(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want bool
	}{
		{"nil", nil, true},
		{"empty", []int{}, true},
		{"single", []int{1}, true},
		{"distinct", []int{1, 2, 3}, true},
		{"duplicates", []int{1, 2, 1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Distinct(tt.in); got != tt.want {
				t.Errorf("Distinct(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestMin(t *testing.T) {
	if got := Min([]int{3, 1, 2}); got != 1 {
		t.Errorf("Min([3,1,2]) = %d, want 1", got)
	}
	if got := Min([]int{5}); got != 5 {
		t.Errorf("Min([5]) = %d, want 5", got)
	}
}

func TestMinPanicsOnEmpty(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Min(nil) did not panic")
		}
	}()
	Min([]int{})
}

func TestMax(t *testing.T) {
	if got := Max([]int{3, 1, 2}); got != 3 {
		t.Errorf("Max([3,1,2]) = %d, want 3", got)
	}
	if got := Max([]int{5}); got != 5 {
		t.Errorf("Max([5]) = %d, want 5", got)
	}
}

func TestMaxPanicsOnEmpty(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Max(nil) did not panic")
		}
	}()
	Max([]int{})
}
