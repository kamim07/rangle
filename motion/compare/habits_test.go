package compare

import (
	"math"
	"slices"
	"testing"

	"github.com/Hosi121/rangle/motion"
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

func TestWhoeverStopsToThinkWaits(t *testing.T) {
	// The learner leaves the dance for a pose, stays in it and goes on where the
	// dance was left. To stand there with the arms down or the hands on the hips is
	// a wait. To hold the arms up, a leg, or the body bent is a movement of its own.
	hips := squat(0)
	hips.aside, hips.elbow = [2]float64{40, 40}, [2]float64{-35, -35}
	up, leg, bent := squat(0), squat(0), squat(0)
	up.aside = [2]float64{150, 150}
	leg.hip[0], leg.knee[0] = 80, 80
	bent.lean, bent.ahead = 100, [2]float64{10, 10}
	told := map[bool]int{}
	grooves(func(seed uint64, dance func(float64) figure) {
		teacher := taken(30, 9, seed+1, dance)
		for _, until := range []float64{3, 5} {
			for name, pose := range map[string]figure{"arms down": squat(0), "hands on the hips": hips, "arms up": up, "a leg up": leg, "bent forward": bent} {
				const stays = 1.6
				rests, extra := pose == squat(0) || pose == hips, stays+2*turning
				r := compared(t, teacher, taken(30, 9+extra, seed+50, resumed(dance, until, pose, stays, until)))
				if len(r.Findings) > 0 || r.Pace != nil || slices.Contains(r.Notes, "nothing_larger") ||
					slices.ContainsFunc(r.Tempo, func(p Tempo) bool { return !rests || math.Abs(float64(p.Wait)/1000-extra) > 0.4 }) ||
					slices.ContainsFunc(r.Only, func(o Only) bool { return rests || o.Teacher[1] > o.Teacher[0] }) {
					t.Errorf("dance %d, %s after %.0f s: findings %+v, pace %+v, tempo %+v, only %v, notes %v", seed, name, until, r.Findings, r.Pace, r.Tempo, r.Only, r.Notes)
				}
				if len(r.Tempo)+len(r.Only) > 0 {
					told[rests]++
				} else {
					t.Log("noted only:", seed, name, until, r.Notes)
				}
			}
		}
	})
	if told[true] < 15 || told[false] < 22 {
		t.Errorf("%d of 16 waits and %d of 24 movements were told", told[true], told[false])
	}
	// Whoever stands there already does not get there by waving, however long they
	// stand afterwards.
	plain := squats(4)
	r := compared(t, taken(30, 9, 1, plain), taken(30, 12.5, 2, inserted(plain, 4.5, 3.5, func(t float64) figure { return salute(squat(0), t, 0.2, 1.4) })))
	if len(r.Only) != 1 || len(r.Tempo) > 0 {
		t.Errorf("a wave and then standing: only %v, tempo %+v, notes %v", r.Only, r.Tempo, r.Notes)
	}
}

func TestUnseenArmsDoNotStandStill(t *testing.T) {
	// One of the two waves with both arms between two squats, but nobody saw them.
	waving := inserted(squats(4), 4.5, 2.2, func(t float64) figure {
		f, s := squat(0), between(t, 0, 0.4)-between(t, 1.8, 2.2)
		f.aside = [2]float64{8 + 110*s, 8 + 110*s}
		return f
	})
	unseen := []int{motion.LeftElbow, motion.RightElbow, motion.LeftWrist, motion.RightWrist, motion.LeftHand, motion.RightHand}
	more, less := hide(taken(30, 11.2, 1, waving), motion.Missing, 135, 201, unseen...), taken(30, 9, 2, squats(4))
	for _, pair := range [][2]*motion.Motion{{more, less}, {less, more}} {
		if r := compared(t, pair[0], pair[1]); len(r.Tempo)+len(r.Only) > 0 || !slices.Contains(r.Notes, "part_only") {
			t.Errorf("tempo %+v, only %v, notes %v", r.Tempo, r.Only, r.Notes)
		}
	}
}

// styled is how somebody else does it, up to so many degrees differently.
func styled(f figure, t, by float64) figure {
	for side := range 2 {
		s := float64(side)
		f.aside[side] += by * math.Sin(0.7*t+3*s)
		f.elbow[side] += by * math.Sin(0.9*t+2*s+1)
		f.ahead[side] += by * math.Sin(0.5*t+2*s+2)
	}
	return f
}

func TestWhichOfSeveralLikeStepsWasRepeatedIsNotGuessed(t *testing.T) {
	// Somebody else does a part of the dance twice. If its steps resemble those before
	// and after them, likeness does not always tell which of them it was.
	const whole, again = 9.6, 2.4
	for _, c := range []struct {
		own                    float64 // share of a step that no other step has
		wrong, placed, spanned int     // of 16: at most, and at least
	}{{0.35, 4, 4, 11}, {0.5, 2, 8, 8}, {1, 0, 15, 0}} {
		wrong, placed, spanned := 0, 0, 0
		for seed := range uint64(4) {
			start := 11 * float64(seed)
			dance := func(t float64) figure { return mixed(groove(start+math.Mod(t, again)), groove(start+t), c.own) }
			other := func(t float64) figure { return styled(dance(t), start+t, 35) }
			teacher := taken(30, whole, seed+1, dance)
			for _, until := range []float64{5, 6, 7, 8} {
				r := compared(t, teacher, taken(30, whole+again+turning, seed+50, resumed(other, until, squat(0), 0, until-again)))
				off := slices.ContainsFunc(r.Findings, func(f Finding) bool {
					at := float64(f.At[1]) / 30
					if at > until+turning/2 {
						at -= again + turning
					}
					return math.Abs(at-float64(f.At[0])/30) > 0.6
				})
				for _, o := range r.Only {
					from, to := float64(o.Learner[0])/30, float64(o.Learner[1])/30
					if o.About == 0 {
						off = off || from < until-again-1 || to > until+turning+again+1
						placed++
					} else {
						off = off || math.Abs(float64(o.About)/1000-again-turning) > 0.6 || from > until || to < until+turning
						spanned++
					}
				}
				if off {
					wrong++
				}
			}
		}
		if wrong > c.wrong || placed < c.placed || spanned < c.spanned {
			t.Errorf("%.2f of every step its own: %d of 16 answers wrong, %d with a place, %d with a span", c.own, wrong, placed, spanned)
		}
	}
}

func TestTenSquatsAreTheSameTen(t *testing.T) {
	// One squat is like another, but whoever does all of them did each in its turn.
	ten := squats(10)
	teacher := taken(30, 21, 1, ten)
	silent(t, compared(t, teacher, taken(30, 21, 2, ten)))
	r := compared(t, teacher, taken(30, 21, 2, func(t float64) figure {
		f := ten(t)
		if t > 8.5 && t < 10.5 {
			f = mixed(f, squat(0), 0.4)
		}
		return f
	}))
	if len(r.Findings) == 0 || len(r.Only) > 0 || slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.At[0] < 255 || f.At[0] > 315 }) {
		t.Errorf("a shallower fifth squat gave %+v, only %v", r.Findings, r.Only)
	}
	// Nobody can tell which two are missing, only for how long.
	r = compared(t, teacher, taken(30, 17, 2, squats(8)))
	if len(r.Only) != 1 || r.Only[0].About > -3500 || r.Only[0].About < -4500 || len(r.Findings)+len(r.Tempo) > 0 || !slices.Equal(r.Notes, []string{"part_only"}) {
		t.Errorf("two squats fewer: only %v, findings %+v, tempo %v, notes %v", r.Only, r.Findings, r.Tempo, r.Notes)
	}
}

func TestSquatsMoreOrFewerAtAnotherPace(t *testing.T) {
	// The pace is told by itself, so what is said to be longer must not count it again.
	for _, c := range []struct {
		done  int
		speed float64
		about int // milliseconds of whoever does more
	}{{9, 0.9, 2200}, {7, 0.9, -2000}, {9, 1.12, 1800}, {5, 0.7, -6000}} {
		learner := func(t float64) figure { return squats(c.done)(t * c.speed) }
		r := compared(t, taken(30, 17, 1, squats(8)), taken(30, float64(2*c.done+1)/c.speed, 2, learner))
		if r.Pace == nil || len(r.Only) != 1 || math.Abs(float64(r.Only[0].About-c.about)) > 300 {
			t.Errorf("%d of 8 squats at %.2f of the speed: pace %+v, only %+v", c.done, c.speed, r.Pace, r.Only)
		}
	}
}

func TestWhoeverDoesEverythingLeavesNothingOut(t *testing.T) {
	// The steps resemble the ones 2.4 s before, and the learner does all of them,
	// slowly and in a style of their own.
	const slower = 1.6
	for seed := range uint64(6) {
		start := 11 * float64(seed)
		dance := func(t float64) figure { return mixed(groove(math.Mod(start+t, 2.4)), groove(start+t), 0.35) }
		learner := func(t float64) figure { return styled(dance(t/slower), start+t/slower, 45) }
		if r := compared(t, taken(30, 9, seed+1, dance), taken(30, 9*slower, seed+50, learner)); len(r.Only) > 0 {
			t.Errorf("dance %d: only %v", seed, r.Only)
		}
	}
}

func TestLittleMoreThanHalfAMovementIsAnotherMovement(t *testing.T) {
	other := func(t float64) figure {
		f := squat(0)
		f.aside, f.lean = [2]float64{90 + 60*math.Sin(3*t), 90 - 60*math.Sin(2*t)}, 30*between(t, 0, 1)
		return f
	}
	same := func(until float64) *motion.Motion { return taken(30, 10, 2, inserted(groove, until, 9, other)) }
	refused(t, "other_movement", taken(30, 10, 1, groove), same(5.3))
	if r := compared(t, taken(30, 10, 1, groove), same(7)); len(r.Only) == 0 {
		t.Errorf("of the last three seconds, which differ, only %v and findings %+v were told", r.Only, r.Findings)
	}
}
