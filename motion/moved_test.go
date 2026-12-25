package motion_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

// nudged films an athlete while somebody turns the second phone sideways by
// some degrees halfway through.
func nudged(move motiontest.Move, bearings []float64, degrees float64, seed uint64) (*motiontest.Athlete, []*motion.Track) {
	const seconds, focal = 4.0, 0.80 * 1280 // as motiontest films
	a := motiontest.NewAthlete(move, 1.7, seed)
	tracks := motiontest.Film(a, motiontest.Place(bearings, 4.6, seed), seconds, motiontest.Typical, seed)
	t, shift := tracks[1], focal*math.Tan(degrees*math.Pi/180)
	for i := len(t.Frames) / 2; i < len(t.Frames); i++ {
		for j := range t.Frames[i].Points {
			if p := &t.Frames[i].Points[j]; p.Confidence > 0 {
				if p.X += shift; p.X >= float64(t.Width) {
					*p = motion.Point{}
				}
			}
		}
	}
	return a, tracks
}

func TestPhoneMovedDuringTheRecording(t *testing.T) {
	for _, move := range []motiontest.Move{motiontest.Throw, motiontest.Run} {
		a, three := nudged(move, []float64{20, 95, 175}, 4, 3)
		_, _, err := motion.Solve(three, motion.Options{Stature: a.Stature})
		var p *motion.Problem
		if !errors.As(err, &p) || p.Code != motion.CodeFit || !strings.Contains(p.Message, "動きました") {
			t.Errorf("%s, three phones: %v", move, err)
		}
		// Somebody too near to one of them is told that: it looks the same.
		three[2] = motiontest.Film(a, motiontest.Place([]float64{175}, 1.5, 3), 4, motiontest.Typical, 3)[0]
		if _, _, err := motion.Solve(three, motion.Options{Stature: a.Stature}); !errors.As(err, &p) || p.Reason != "person_cut" {
			t.Errorf("%s, near to one phone: %v", move, err)
		}
		// The three that stood still are enough.
		a, four := nudged(move, []float64{20, 95, 175, 270}, 4, 3)
		m, report, err := motion.Solve(four, motion.Options{Stature: a.Stature})
		if err != nil {
			t.Errorf("%s, four phones: %v", move, err)
			continue
		}
		if m.Cameras != 3 || len(report.Warnings) != 1 {
			t.Errorf("%s: used %d phones, warnings %q", move, m.Cameras, report.Warnings)
		}
	}
}
