package motion_test

import (
	"math"
	"slices"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

func TestOwnSizeCanBecomeStandard(t *testing.T) {
	a := motiontest.NewAthlete(motiontest.Jump, 1.85, 4)
	tracks := motiontest.Film(a, motiontest.Place([]float64{20, 95, 175}, 4.6, 4), 3.5, motiontest.Typical, 4)
	own, _, err := motion.Solve(tracks, motion.Options{Stature: 1.85})
	if err != nil {
		t.Fatal(err)
	}
	want, _, err := motion.Solve(tracks, motion.Options{Stature: 1.85, Standard: true})
	if err != nil {
		t.Fatal(err)
	}
	got := own.OnStandardBody()
	if _, err := got.AppendBinary(nil); err != nil || !got.Standard || own.Standard {
		t.Fatal("the result is no standard body: ", err)
	}
	if want.OnStandardBody() != want {
		t.Error("a standard body was changed")
	}
	hips := func(p *motion.Pose) (at [3]float64) {
		for k := range at {
			at[k] = (p[motion.LeftHip].Position[k] + p[motion.RightHip].Position[k]) / 2
		}
		return at
	}
	var gaps []float64
	for i := range want.Frames {
		g, w := hips(&got.Frames[i]), hips(&want.Frames[i])
		gaps = append(gaps, math.Hypot(math.Hypot(g[0]-w[0], g[1]-w[1]), g[2]-w[2]))
		for j := range motion.Joints {
			p, q := got.Frames[i][j], want.Frames[i][j]
			if p.State != q.State {
				t.Fatalf("frame %d %s is %d, want %d", i, motion.JointNames[j], p.State, q.State)
			}
			for k := range 3 {
				if p.State != motion.Missing && math.Abs(p.Position[k]-g[k]-q.Position[k]+w[k]) > 1e-9 {
					t.Fatalf("frame %d %s has another place on the body", i, motion.JointNames[j])
				}
			}
		}
	}
	// Solve moved the own size a little to spread the corrections of its lengths
	// over all joints, so the body as a whole does not stand in the same place.
	if slices.Sort(gaps); gaps[len(gaps)/2] > 0.03 || gaps[len(gaps)-1] > 0.08 {
		t.Errorf("the body stands %.0f mm away from where Solve puts it, at most %.0f mm", gaps[len(gaps)/2]*1000, gaps[len(gaps)-1]*1000)
	}
}
