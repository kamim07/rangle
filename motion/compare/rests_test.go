package compare

import (
	"math"
	"slices"
	"testing"

	"github.com/Hosi121/rangle/motion"
)

// groove is a dance whose steps resemble each other but never repeat.
func groove(t float64) figure {
	swing := func(base, by, speed, start float64) float64 { return base + by*math.Sin(speed*t+start) }
	bent := swing(25, 20, 6.3, 0)
	return figure{
		aside: [2]float64{swing(45, 40, 3.1, 0), swing(45, 40, 2.3, 2)},
		ahead: [2]float64{swing(20, 35, 4.1, 1), swing(20, 35, 3.7, 4)},
		elbow: [2]float64{swing(50, 40, 2.9, 2), swing(50, 40, 3.3, 5)},
		hip:   [2]float64{bent / 2, bent/2 + swing(15, 15, 3.1, 0)},
		knee:  [2]float64{bent, bent + swing(20, 20, 3.1, 0)},
		lean:  swing(5, 8, 2.1, 1),
	}
}

// stopped lets somebody stand still for some seconds in the middle of a movement.
// sinking is how far the arms go down to the sides meanwhile.
func stopped(whole func(float64) figure, at, long, sinking float64) func(float64) figure {
	return func(t float64) figure {
		f := whole(t - min(max(t-at, 0), long))
		down := sinking * (between(t, at, at+0.4) - between(t, at+long-0.4, at+long))
		for side := range 2 {
			for _, angle := range []*float64{&f.aside[side], &f.ahead[side], &f.elbow[side]} {
				*angle += (5 - *angle) * down
			}
		}
		return f
	}
}

func TestAStopIsNoDifference(t *testing.T) {
	// A stop near an end leaves little movement on one side of it, which a path
	// would rather drop, or lay on another moment, than pay for a long wait.
	const whole = 6.0
	told, all := 0, 0
	for seed, at := range []float64{0.8, 1.1, 1.6, 3, 4.4, 4.9, 5.2} {
		for _, long := range []float64{1, 2, 3} {
			for _, sinking := range []float64{0, 1} {
				teacher := taken(30, whole, uint64(seed), groove)
				learner := taken(30, whole+long, uint64(seed+20), stopped(groove, at, long, sinking))
				r := compared(t, teacher, learner)
				inside := func(frames [2]int) bool {
					return float64(frames[0])/30 > at-0.4 && float64(frames[1])/30 < at+long+0.4
				}
				if len(r.Findings) > 0 || r.Pace != nil || slices.ContainsFunc(r.Only, func(o Only) bool { return o.Learner[0] == o.Learner[1] || !inside(o.Learner) }) ||
					slices.ContainsFunc(r.Tempo, func(p Tempo) bool { return p.Wait <= 0 || !inside(p.Learner) }) || slices.Contains(r.Notes, "nothing_larger") {
					t.Errorf("a stop of %.0f s at %.1f s, arms down %.0f: findings %+v, pace %+v, tempo %+v, only %+v, notes %v", long, at, sinking, r.Findings, r.Pace, r.Tempo, r.Only, r.Notes)
				}
				if all++; len(r.Tempo)+len(r.Only) > 0 {
					told++
				} else if !slices.Contains(r.Notes, "part_only") {
					t.Errorf("a stop of %.0f s at %.1f s, arms down %.0f is neither told nor noted", long, at, sinking)
				}
			}
		}
	}
	if told < all*9/10 {
		t.Errorf("only %d of %d stops were told", told, all)
	}
}

func TestWhoeverWasNotSeenMayHaveDoneTheSame(t *testing.T) {
	every := make([]int, motion.Joints)
	for j := range every {
		every[j] = j
	}
	teacher, learner := taken(30, 8, 1, groove), taken(30, 8, 2, groove)
	for _, c := range []struct {
		name     string
		from, to int
	}{{"end", 180, 241}, {"beginning", 0, 60}, {"middle", 90, 150}} {
		hidden := hide(learner, motion.Missing, c.from, c.to, every...)
		for _, pair := range [][2]*motion.Motion{{teacher, hidden}, {hidden, teacher}} {
			r := compared(t, pair[0], pair[1])
			if len(r.Only)+len(r.Findings)+len(r.Tempo) > 0 || slices.Contains(r.Notes, "nothing_larger") || !slices.Contains(r.Notes, "part_only") && !slices.Contains(r.Notes, "body_unseen") {
				t.Errorf("nobody there for two seconds at the %s: only %v, findings %+v, tempo %v, notes %v", c.name, r.Only, r.Findings, r.Tempo, r.Notes)
			}
		}
	}
	// The teacher waves with both arms, and the arms of the learner are never seen.
	waving := inserted(squats(4), 9, 2.2, func(t float64) figure {
		f, s := squat(0), between(t, 0, 0.4)-between(t, 1.8, 2.2)
		f.aside = [2]float64{8 + 110*s, 8 + 110*s}
		return f
	})
	arms := []int{motion.LeftElbow, motion.RightElbow, motion.LeftWrist, motion.RightWrist, motion.LeftHand, motion.RightHand}
	r := compared(t, taken(30, 11.2, 1, waving), hide(taken(30, 11.2, 2, waving), motion.Missing, 0, 1<<20, arms...))
	if len(r.Only) > 0 {
		t.Errorf("a wave of unseen arms: only %v", r.Only)
	}
}

func TestWhoeverWaitsStandsStill(t *testing.T) {
	stand := squat(0)
	small := map[string]func(t float64) figure{
		"plies": func(t float64) figure {
			s := (1 - math.Cos(2*math.Pi*t/1.5)) / 2
			f := stand
			f.hip, f.knee = [2]float64{4 + 35*s, 4 + 35*s}, [2]float64{8 + 70*s, 8 + 70*s}
			return f
		},
		"a bow": func(t float64) figure {
			f := stand
			f.lean = 12.5 * (1 - math.Cos(2*math.Pi*t/3))
			return f
		},
		"the forearms raised": func(t float64) figure {
			f, s := stand, (1-math.Cos(2*math.Pi*t/3))/2
			f.elbow = [2]float64{10 + 60*s, 10 + 60*s}
			return f
		},
		"slightly bent knees": func(t float64) figure {
			s := (1 - math.Cos(2*math.Pi*t/3)) / 2
			f := stand
			f.hip, f.knee = [2]float64{4 + 22*s, 4 + 22*s}, [2]float64{8 + 44*s, 8 + 44*s}
			return f
		},
	}
	plain := squats(4)
	for name, move := range small {
		for _, c := range []struct {
			where        string
			at           float64
			long, longer float64
		}{{"in the middle", 4.5, 12, 9}, {"at the end, where the other one stops", 8.7, 12, 9}} {
			more, less := taken(30, c.long, 1, inserted(plain, c.at, 3, move)), taken(30, c.longer, 2, plain)
			for _, pair := range [][2]*motion.Motion{{more, less}, {less, more}} {
				r := compared(t, pair[0], pair[1])
				if len(r.Tempo) > 0 || slices.Contains(r.Notes, "nothing_larger") {
					t.Errorf("%s %s: tempo %+v, notes %v", name, c.where, r.Tempo, r.Notes)
				}
				if len(r.Only) == 0 && !slices.Contains(r.Notes, "part_only") {
					t.Errorf("%s %s: neither told nor noted: %v", name, c.where, r.Notes)
				}
			}
		}
	}
	// Two steps to the side and back move the hips, but no joint as seen from them.
	aside := func(m *motion.Motion, from, to float64) *motion.Motion {
		out := *m
		out.Frames = slices.Clone(m.Frames)
		for i := range out.Frames {
			at := float64(i) / m.FrameRate
			for j := range out.Frames[i] {
				out.Frames[i][j].Position[1] += between(at, from, from+1) - between(at, to-1, to)
			}
		}
		return &out
	}
	r := compared(t, aside(taken(30, 12, 1, inserted(plain, 4.5, 3, func(float64) figure { return stand })), 4.6, 7.4), taken(30, 9, 2, plain))
	if len(r.Only) != 1 || len(r.Tempo) > 0 || !near(r.Only[0].Teacher, 138, 222, 15) {
		t.Errorf("steps aside: only %v, tempo %+v, notes %v", r.Only, r.Tempo, r.Notes)
	}
}

// poses holds one pose after another. To change takes a second, however long they are held.
func poses(hold float64) (seconds float64, at func(t float64) figure) {
	all := []figure{squat(0), {aside: [2]float64{90, 90}, hip: [2]float64{4, 4}, knee: [2]float64{8, 8}}, {aside: [2]float64{90, 90}, hip: [2]float64{4, 70}, knee: [2]float64{8, 80}},
		{ahead: [2]float64{170, 170}, hip: [2]float64{4, 4}, knee: [2]float64{8, 8}}, {ahead: [2]float64{90, 90}, hip: [2]float64{70, 70}, knee: [2]float64{80, 80}, lean: 25}, squat(0)}
	return hold*6 + 5, func(t float64) figure {
		k := min(int(t/(hold+1)), len(all)-1)
		f, g, s := all[k], all[min(k+1, len(all)-1)], between(t-float64(k)*(hold+1), hold, hold+1)
		for side := range 2 {
			for _, pair := range [][2]*float64{{&f.aside[side], &g.aside[side]}, {&f.ahead[side], &g.ahead[side]}, {&f.elbow[side], &g.elbow[side]}, {&f.hip[side], &g.hip[side]}, {&f.knee[side], &g.knee[side]}} {
				*pair[0] += (*pair[1] - *pair[0]) * s
			}
		}
		f.lean += (g.lean - f.lean) * s
		return f
	}
}

func TestHoldingAPoseLongerIsNoPace(t *testing.T) {
	for _, c := range [][2]float64{{3, 1}, {1, 3}, {2, 3.5}, {3.5, 2}, {2, 2.6}, {2, 2}} {
		teacherLong, teacher := poses(c[0])
		learnerLong, learner := poses(c[1])
		r := compared(t, taken(30, teacherLong, 1, teacher), taken(30, learnerLong, 2, learner))
		if r.Pace != nil || len(r.Findings)+len(r.Only) > 0 {
			t.Errorf("held for %.1f and %.1f s: pace %+v, findings %+v, only %v", c[0], c[1], r.Pace, r.Findings, r.Only)
		}
		if c[0] == c[1] {
			silent(t, r)
			continue
		}
		// The first and the last pose are at the ends of the recordings, so that
		// only four rests lie between two movements of both.
		between := 0
		for _, p := range r.Tempo {
			if longer := 1000 * (c[1] - c[0]); p.Wait == 0 || float64(p.Wait)*longer < 0 || math.Abs(float64(p.Wait)) > math.Abs(longer)+250 {
				t.Errorf("held for %.1f and %.1f s: %+v", c[0], c[1], p)
			} else if math.Abs(float64(p.Wait)-longer) < 250 {
				between++
			}
		}
		if between < 4 {
			t.Errorf("held for %.1f and %.1f s: %d of 4 rests were told: %+v", c[0], c[1], between, r.Tempo)
		}
	}
	// Whoever does everything at half the speed also rests for twice as long. That
	// is one pace. If only the movements are slower, nobody waits either.
	long, at := poses(2)
	for name, slow := range map[string]func(t float64) float64{
		"everything": func(t float64) float64 { return t / 2 },
		"the movements": func(t float64) float64 {
			k := math.Floor(t / 4)
			return 3*k + min(t-4*k, 2) + max(t-4*k-2, 0)/2
		},
	} {
		seconds := map[string]float64{"everything": 2 * long, "the movements": 22}[name]
		r := compared(t, taken(30, long, 1, at), taken(30, seconds, 2, func(t float64) figure { return at(slow(t)) }))
		half := func(percent, limit int) bool { return percent < 0 && math.Abs(float64(percent+50)) <= float64(limit) }
		if name == "everything" && (r.Pace == nil || !half(r.Pace.Percent, r.Pace.Limit) || len(r.Tempo) > 0) || r.Pace == nil && len(r.Tempo) < 4 ||
			slices.ContainsFunc(r.Tempo, func(p Tempo) bool { return p.Wait != 0 || !half(p.Percent, p.Limit) }) || len(r.Findings)+len(r.Only) > 0 {
			t.Errorf("%s at half the speed: pace %+v, findings %+v, tempo %+v, only %v", name, r.Pace, r.Findings, r.Tempo, r.Only)
		}
	}
}

func TestRestsOfTheSameLengthDoNotBlurThePace(t *testing.T) {
	// Exercises whose movements take longer or shorter while the rests between them
	// last as long: squats that are held, and the arms raised aside and forward.
	held := func(moving, rest float64) (seconds float64, at func(t float64) figure) {
		round := 2*moving + rest + 1
		return 0.5 + 6*round, func(t float64) figure {
			p := math.Mod(max(t-0.5, 0), round)
			return squat((between(p, 0, moving) + between(p, moving+rest, 2*moving+rest)) / 2)
		}
	}
	raised := func(moving, rest float64) (seconds float64, at func(t float64) figure) {
		round := 2*moving + rest
		return 0.5 + 6*round, func(t float64) figure {
			k, p := math.Modf(max(t-0.5, 0) / round)
			s := (1 - math.Cos(2*math.Pi*min(p*round/(2*moving), 1))) / 2
			f := squat(0)
			if int(k)%2 == 0 {
				f.aside = [2]float64{8 + 90*s, 8 + 90*s}
			} else {
				f.ahead = [2]float64{150 * s, 150 * s}
			}
			return f
		}
	}
	for name, exercise := range map[string]func(moving, rest float64) (float64, func(float64) figure){"squats": held, "arms": raised} {
		for _, moving := range []float64{0.8, 1.2} {
			for _, rest := range []float64{0.8, 2} {
				for _, factor := range []float64{2, 1.3} {
					long, slow := exercise(moving*factor, rest)
					short, quick := exercise(moving, rest)
					slower, faster := taken(30, long, 1, slow), taken(30, short, 2, quick)
					for _, c := range []struct {
						teacher, learner *motion.Motion
						want             float64
					}{{faster, slower, 100 * (1/factor - 1)}, {slower, faster, 100 * (factor - 1)}} {
						r := compared(t, c.teacher, c.learner)
						if r.Pace == nil || math.Abs(float64(r.Pace.Percent)-c.want) > float64(r.Pace.Limit) || math.Abs(float64(r.Pace.Percent)/c.want-1) > 0.15 || len(r.Tempo)+len(r.Only)+len(r.Findings) > 0 {
							t.Errorf("%s of %.1f s with rests of %.1f s: pace %+v, want %.0f %%; tempo %+v, only %v, findings %+v", name, moving, rest, r.Pace, c.want, r.Tempo, r.Only, r.Findings)
						}
					}
				}
			}
		}
	}
	// One of three squats that takes longer is not the pace of all.
	const slower = 1.4
	for _, moving := range []float64{0.8, 1, 1.2} {
		_, at := held(moving, 2)
		down, second := moving*slower, 0.5+2*moving+3
		for seed := range uint64(3) {
			r := compared(t, taken(30, 3*second-1, seed+1, at), taken(30, 3*second-1+2*(down-moving), seed+9, func(t float64) figure {
				late := min(max(t-second, 0), down) + min(max(t-second-down-2, 0), down)
				return at(t - late*(1-1/slower))
			}))
			if r.Pace != nil {
				t.Errorf("one slower squat of %.1f s: pace %+v, tempo %+v", moving, r.Pace, r.Tempo)
			}
		}
	}
}

func TestAPartHasALength(t *testing.T) {
	// The learner is slower, and what is matched is just as long as one window, so
	// that only the instant in its middle can be judged.
	const dt, slower = 1.0 / 30, 1.4
	found := make([]match, 32)
	for i := range found {
		found[i] = match{at: float64(i) * dt, time: float64(i) * dt * slower, doubt: 1e-5, fresh: i == 0}
	}
	wind(found)
	parts := tempo(found, dt, 1)
	if len(parts) != 1 || parts[0].to-parts[0].from != 30 || math.Abs(parts[0].size[0]-100*(1/slower-1)) > 1 {
		t.Errorf("%d parts: %+v", len(parts), parts)
	}
}

func TestAnErrorOfOneInstantIsNoTempo(t *testing.T) {
	// For a third of a second the instants are off by 60 ms. A window that ends just
	// there shows 6 %, but the part around its middle has the same tempo.
	const dt = 1.0 / 30
	found := make([]match, 200)
	for i := range found {
		off := 0.06 * max(1-math.Abs(float64(i-100))/5, 0)
		found[i] = match{at: float64(i) * dt, time: float64(i)*dt + off, doubt: 1e-6, fresh: i == 0}
	}
	wind(found)
	if parts := tempo(found, dt, 1); len(parts) > 0 {
		t.Errorf("%+v", parts)
	}
}

func TestStandingBeforeTheBeginningIsNoWait(t *testing.T) {
	// Both stand, and one recording was started a second later. In the middle of a
	// recording the same second is a wait. Where they hardly moved before it, nobody
	// can tell, and that has to be noted.
	still := func(float64) figure { return squat(0) }
	a, b := newPerson(taken(30, 5, 1, still)), newPerson(taken(30, 5, 2, still))
	for _, moved := range []int{0, 5, 20} {
		found := make([]match, 60)
		for i := range found {
			at := float64(i) / 30
			found[i] = match{frame: i, at: at, time: at, doubt: 1e-6, fresh: i == 0 || i == 30, rest: i >= moved && i < len(found)-moved}
			if i >= 30 {
				found[i].time++
			}
		}
		r := &Result{}
		wind(found)
		if clear := r.wait(found, 30, a, b, 1); clear != (moved != 5) || len(r.Tempo) != moved/20 {
			t.Errorf("with %d moments of movement on either side: %+v, noted %v", moved, r.Tempo, !clear)
		}
	}
}

func TestTheTempoFitsWhatIsMoved(t *testing.T) {
	// Small movements with a rest after each, done evenly slower or faster, rests as
	// well, are one pace. A path that passes rests for nothing also finds a way at a
	// wrong tempo.
	for seed := range uint64(2) {
		for _, period := range []float64{1.5, 3} {
			dance := func(t float64) figure {
				k := math.Floor(t / period)
				f, g := squat(0), groove(float64(seed)+k+min(t-period*k, 1))
				for side := range 2 {
					for _, pair := range [][2]*float64{{&f.aside[side], &g.aside[side]}, {&f.ahead[side], &g.ahead[side]}, {&f.elbow[side], &g.elbow[side]}, {&f.hip[side], &g.hip[side]}, {&f.knee[side], &g.knee[side]}} {
						*pair[0] += (*pair[1] - *pair[0]) / 4
					}
				}
				return f
			}
			for _, factor := range []float64{0.4, 0.67, 1.5, 2.5, 4} {
				seconds, at := 11.0, dance
				if factor < 1 {
					seconds, at = seconds/factor, func(t float64) figure { return dance(t * factor) }
				}
				r := compared(t, taken(30, seconds, 2*seed+1, at), taken(30, seconds*factor, 2*seed+2, func(t float64) figure { return at(t / factor) }))
				if want := 100 * (1/factor - 1); r.Pace == nil || math.Abs(float64(r.Pace.Percent)-want) > float64(r.Pace.Limit) || len(r.Tempo)+len(r.Only)+len(r.Findings) > 0 {
					t.Errorf("a rest every %.1f s, %.2f times as long: pace %+v, want %.0f %%; tempo %+v, only %v, findings %+v", period, factor, r.Pace, want, r.Tempo, r.Only, r.Findings)
				}
			}
		}
	}
	// Two slow seconds that make up most of a short dance are not all of it.
	const dt = 1.0 / 30
	found := make([]match, 121)
	for i := range found {
		slow := max(i-45, 0)
		found[i] = match{at: float64(i) * dt, time: float64(i)*dt + 0.4*float64(slow)*dt, doubt: 1e-6, fresh: i == 0}
	}
	wind(found)
	if pace, _ := usualPace(found, dt); pace != 1 {
		t.Errorf("the slower part was taken for the pace of all: %.2f", pace)
	}
	if parts := tempo(found, dt, 1); len(parts) != 1 || parts[0].from < 30 || math.Abs(parts[0].size[0]+29) > 4 {
		t.Errorf("the slower part is %+v", parts)
	}
}
