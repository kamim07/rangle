package motion

import (
	"math"
	"testing"
)

// One recording was adjusted back to the same length every time, and its
// calculation never ended.
func TestTheSearchForALengthEnds(t *testing.T) {
	for name, settle := range map[string]func(at float64) lensTrial{
		"back to the same length": func(float64) lensTrial { return lensTrial{0, 1} },
		"hardly any farther":      func(at float64) lensTrial { return lensTrial{at - 0.139, 1} },
		"back past the last one":  func(at float64) lensTrial { return lensTrial{at - 0.2, 1} },
		"no number":               func(float64) lensTrial { return lensTrial{math.NaN(), math.NaN()} },
	} {
		tries := 0
		farther(lensTrial{0, 1}, math.Log(lensStep), func(at float64) (lensTrial, bool) { tries++; return settle(at), tries < 100 })
		if tries > 2 {
			t.Errorf("%s: tried %d times", name, tries)
		}
	}
	tries := 0
	found := farther(lensTrial{0, 9}, -math.Log(lensStep), func(at float64) (lensTrial, bool) { tries++; return lensTrial{at, math.Abs(at + 0.5)}, true })
	if !found || tries != 5 {
		t.Errorf("a better length was found: %v, after %d trials", found, tries)
	}
}
