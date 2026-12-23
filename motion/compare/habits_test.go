package compare

import (
	"slices"
	"testing"
)

// mixed goes from one figure to another.
func mixed(f, g figure, s float64) figure {
	for side := range 2 {
		for _, pair := range [][2]*float64{{&f.aside[side], &g.aside[side]}, {&f.ahead[side], &g.ahead[side]}, {&f.elbow[side], &g.elbow[side]}, {&f.hip[side], &g.hip[side]}, {&f.knee[side], &g.knee[side]}} {
			*pair[0] += (*pair[1] - *pair[0]) * s
		}
	}
	f.lean += (g.lean - f.lean) * s
	return f
}

// turning is how long somebody takes to go to another pose, in seconds.
const turning = 0.6

// resumed dances until a moment, stays in a pose for some seconds if any, and
// dances on from another moment.
func resumed(whole func(float64) figure, until float64, pose figure, stays, on float64) func(float64) figure {
	return func(t float64) figure {
		stayed := until + turning + stays
		switch {
		case t < until:
			return whole(t)
		case stays == 0 && t < until+turning:
			return mixed(whole(until), whole(on), between(t, until, until+turning))
		case stays == 0:
			return whole(t - until - turning + on)
		case t < stayed:
			return mixed(whole(until), pose, between(t, until, until+turning))
		case t < stayed+turning:
			return mixed(pose, whole(on), between(t, stayed, stayed+turning))
		}
		return whole(t - stayed - turning + on)
	}
}

// grooves are dances of nine seconds, as different as they get.
func grooves(each func(seed uint64, dance func(float64) figure)) {
	for seed := range uint64(4) {
		each(seed, func(t float64) figure { return groove(11*float64(seed) + t) })
	}
}

func TestToDoAPartTwiceIsNoDifference(t *testing.T) {
	// Whoever goes back and does a part again does all of it as the teacher.
	const whole = 9.0
	grooves(func(seed uint64, dance func(float64) figure) {
		teacher := taken(30, whole, seed+1, dance)
		for _, until := range []float64{3.5, 4.5, 5.5, 6.5, 7.5} {
			for _, back := range []float64{2, 3} {
				for _, stands := range []float64{0, 1} {
					extra := back + turning
					if stands > 0 {
						extra += turning + stands
					}
					r := compared(t, teacher, taken(30, whole+extra, seed+50, resumed(dance, until, squat(0), stands, until-back)))
					wrong := func(o Only) bool {
						return o.Teacher[1] > o.Teacher[0] || float64(o.Learner[0])/30 < until-back-0.5 || float64(o.Learner[1])/30 > until+extra+0.5
					}
					if len(r.Findings) > 0 || r.Pace != nil || slices.ContainsFunc(r.Only, wrong) || slices.Contains(r.Notes, "nothing_larger") {
						t.Errorf("dance %d, %.0f s again after %.1f s, stands %.0f s: findings %+v, pace %+v, only %v, notes %v", seed, back, until, stands, r.Findings, r.Pace, r.Only, r.Notes)
					}
				}
			}
		}
	})
}

func TestToWatchAPartChangesNothingElse(t *testing.T) {
	// The learner stands while the teacher goes on, and comes in again in time.
	const whole = 9.0
	grooves(func(seed uint64, dance func(float64) figure) {
		teacher := taken(30, whole, seed+1, dance)
		for _, until := range []float64{2, 3, 4, 5} {
			for _, stands := range []float64{1, 2} {
				on := until + 2*turning + stands
				r := compared(t, teacher, taken(30, whole, seed+50, resumed(dance, until, squat(0), stands, on)))
				outside := func(frames [2]int) bool {
					return float64(frames[0])/30 < until-0.5 || float64(frames[1])/30 > on+0.5
				}
				if slices.ContainsFunc(r.Findings, func(f Finding) bool { return outside(f.Teacher) }) || slices.ContainsFunc(r.Only, func(o Only) bool { return outside(o.Teacher) }) ||
					len(r.Tempo) > 0 || r.Pace != nil || slices.Contains(r.Notes, "nothing_larger") {
					t.Errorf("dance %d, stands from %.1f to %.1f s: findings %+v, pace %+v, tempo %+v, only %v, notes %v", seed, until, on, r.Findings, r.Pace, r.Tempo, r.Only, r.Notes)
				}
			}
		}
	})
}
