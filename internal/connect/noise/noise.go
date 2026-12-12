// Package noise is deterministic noise for demo data: the same inputs
// always give the same values, so demo panes are a function of the query
// and the time only.
package noise

import (
	"hash/fnv"
	"math"
	"time"
)

// Seed hashes text into a seed.
func Seed(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

// Mix is splitmix64's finalizer.
func Mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// U01 is a value in [0, 1) for seed s and slot k.
func U01(s uint64, k int64) float64 {
	return float64(Mix(s^Mix(uint64(k)))>>11) / (1 << 53)
}

// Smooth is noise in [-1, 1] that drifts over about 20 minutes.
func Smooth(s uint64, t time.Time) float64 {
	const lattice = 20 * 60
	x := float64(t.Unix()) / lattice
	i := math.Floor(x)
	f := (1 - math.Cos((x-i)*math.Pi)) / 2
	a, b := 2*U01(s, int64(i))-1, 2*U01(s, int64(i)+1)-1
	return a + (b-a)*f
}
