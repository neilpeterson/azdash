package render

import "testing"

// TestNiceRangePercent: a percent range reaching 99% or 100% tops out at
// 100%, not 200% (#142); one well under 100 keeps its fitted range; other
// units are unchanged.
func TestNiceRangePercent(t *testing.T) {
	cases := []struct {
		mn, mx  float64
		percent bool
		lo, top float64
	}{
		{0, 99, true, 0, 100},
		{10, 99, true, 0, 100},
		{0, 100, true, 0, 100},
		{5, 100, true, 0, 100},
		{20, 60, true, 0, 80},
		{0, 99, false, 0, 200},
		{0, 40, false, 0, 80},
	}
	for _, c := range cases {
		lo, step := NiceRange(c.mn, c.mx, c.percent)
		if lo != c.lo || lo+4*step != c.top {
			t.Errorf("NiceRange(%v, %v, percent %v) = %v to %v, want %v to %v", c.mn, c.mx, c.percent, lo, lo+4*step, c.lo, c.top)
		}
	}
}
