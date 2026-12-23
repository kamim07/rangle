package motion_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

// Somebody runs 4 m past two phones that film with their wide cameras. As long
// as both were taken for usual ones, the first of these was 178 mm off at a claim
// of 79 and the second one 134 mm at 75.
func TestTwoWidePhonesFindTheirLenses(t *testing.T) {
	for _, c := range []struct {
		bearings []float64
		focal    float64
		seed     uint64
	}{{[]float64{0, 60}, 0.5, 3}, {[]float64{20, 150}, 0.58, 1}} {
		t.Run(fmt.Sprint(c.bearings, c.focal), func(t *testing.T) {
			t.Parallel()
			a := motiontest.NewAthlete(motiontest.Jump, 1.45+0.05*float64(c.seed), c.seed)
			phones := motiontest.Place(c.bearings, 3.5, c.seed)
			for i := range phones {
				phones[i].Focal = c.focal * 1280
			}
			m, report, err := motion.Solve(motiontest.Film(a, phones, 4, motiontest.Typical, c.seed), motion.Options{Stature: a.Stature})
			if err != nil {
				t.Fatal(err)
			}
			best := math.Inf(1)
			for start := -0.3; start < 0.6; start += 0.01 {
				mean, _ := compare(m, a, start)
				best = min(best, mean)
			}
			if best > 1.5*report.ErrorMM {
				t.Errorf("mean error %.0f mm, claimed %.0f mm", best, report.ErrorMM)
			}
		})
	}
}
