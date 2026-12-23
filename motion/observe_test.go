package motion

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func TestMedianIsTheMiddleOfTheSortedValues(t *testing.T) {
	r := rand.New(rand.NewPCG(8, 1))
	for range 5000 {
		values := make([]float64, 1+r.IntN(40))
		for i := range values {
			// Few different values, because a search by halves easily stumbles over equal ones.
			values[i] = []float64{math.Inf(-1), -1, 0, 0.5, 2, r.Float64(), math.Inf(1)}[r.IntN(7)]
		}
		given := slices.Clone(values)
		if got := median(values); got != slices.Sorted(slices.Values(given))[len(given)/2] {
			t.Fatalf("%v is not the median of %v", got, given)
		}
	}
	started := time.Now()
	if median(make([]float64, 1<<20)); time.Since(started) > 5*time.Second {
		t.Error("equal values take longer the more there are of them")
	}
}
