package compare

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/Hosi121/rangle/motion"
)

// paused lets a real learner stand still for a while, with a sway of a centimetre
// as people have it. sinking is how far the arms go down to the sides meanwhile.
func paused(m *motion.Motion, at, long, sinking, sway float64) *motion.Motion {
	out := *m
	out.Frames = nil
	for i := 0; float64(i) <= (m.Duration()+long)*m.FrameRate; i++ {
		now := float64(i) / m.FrameRate
		before := &m.Frames[min(int((now-min(max(now-at, 0), long))*m.FrameRate), len(m.Frames)-1)]
		f, down := *before, sinking*(between(now, at, at+0.4)-between(now, at+long-0.4, at+long))
		for side := range 2 {
			for j := motion.LeftElbow + side; j <= motion.RightHand && down > 0; j += 2 {
				if f[j-2].State == motion.Missing || f[j].State == motion.Missing {
					break
				}
				arm := vec(before[j].Position).sub(before[j-2].Position)
				way := arm.mul((1 - down) / max(arm.norm(), 1e-6)).add(vec{0.05, 0, -down})
				f[j].Position = vec(f[j-2].Position).add(way.mul(arm.norm() / max(way.norm(), 1e-6)))
			}
		}
		for j := range f {
			if p := &f[j]; p.State != motion.Missing {
				p.Position = vec(p.Position).add(vec{0.012 * math.Sin(2*now+sway), 0.012 * math.Sin(1.5*now-sway)}.mul(min(p.Position[2], 1.5)))
			}
		}
		out.Frames = append(out.Frames, f)
	}
	return &out
}

// TestDancersStops lets real learners stop once for one to three seconds, at any
// place or near an end, and leaves them unseen for a while. Neither is a
// difference of posture, a tempo, or something that only one of them does, but
// for the arms that sink.
func TestDancersStops(t *testing.T) {
	for _, kind := range []string{"short", "long", "mirror"} {
		for _, held := range []bool{false, true} {
			t.Run(kind+map[bool]string{false: "/calibration", true: "/heldout"}[held], func(t *testing.T) { stops(t, kind, held) })
		}
	}
}

func stops(t *testing.T, kind string, held bool) {
	type tally struct{ n, refused, posture, only, tempo, wrong, told, noted, silent int }
	names := []string{"a stop at any place", "a stop at any place, arms sinking", "a stop near an end", "a stop near an end, arms sinking", "2 s unseen at the end", "2 s unseen at any place"}
	count := map[string]*tally{}
	for _, name := range names {
		count[name] = &tally{}
	}
	every := make([]int, motion.Joints)
	for j := range every {
		every[j] = j
	}
	for _, k := range twins(t, kind) {
		if k.heldOut() != held || kind != "mirror" && k.layouts != "137/248" {
			continue
		}
		if base, err := Movements(k.x, k.y); err != nil || base.anything() {
			continue // it shows something by itself
		}
		hash := fnv.New64a()
		hash.Write([]byte(k.name + k.layouts))
		random := rand.New(rand.NewPCG(hash.Sum64(), 21))
		whole := k.y.Duration()
		for i, name := range names {
			at, long := 0.7+random.Float64()*(whole-1.4), 1+2*random.Float64()
			if i == 2 || i == 3 {
				if at = 0.7 + 1.5*random.Float64(); random.IntN(2) == 0 {
					at = whole - at
				}
			}
			var learner *motion.Motion
			if i < 4 {
				learner = paused(k.y, at, long, float64(i%2), 7*random.Float64())
			} else {
				from := (whole - 2) * k.y.FrameRate
				if long = 0; i == 5 {
					from *= random.Float64()
				}
				learner = hide(k.y, motion.Missing, int(from), int(from+2*k.y.FrameRate)+1, every...)
			}
			c := count[name]
			c.n++
			r, err := Movements(k.x, learner)
			if err != nil {
				c.refused++
				continue
			}
			seconds := func(frames [2]int) (from, to float64) {
				return float64(frames[0]) / k.y.FrameRate, float64(frames[1]) / k.y.FrameRate
			}
			// The wait is told for the whole of a rest that both have there.
			waits := func(p Tempo) bool {
				from, to := seconds(p.Learner)
				return long > 0 && p.Wait > 0 && from < at+long && to > at
			}
			does := func(o Only) bool {
				from, to := seconds(o.Learner)
				return long > 0 && to > from && from > at-0.5 && to < at+long+0.5
			}
			told := slices.ContainsFunc(r.Tempo, waits) || slices.ContainsFunc(r.Only, does)
			posture, only, tempo := len(r.Findings) > 0, slices.ContainsFunc(r.Only, func(o Only) bool { return !does(o) }), r.Pace != nil || slices.ContainsFunc(r.Tempo, func(p Tempo) bool { return !waits(p) })
			if posture || only || tempo {
				t.Logf("   %s at %.1f for %.1f s, %s %s: %+v %v %v %v", name, at, long, k.name, k.layouts, r.Findings, r.Pace, r.Tempo, r.Only)
			}
			for _, what := range []struct {
				n  *int
				so bool
			}{{&c.posture, posture}, {&c.only, only}, {&c.tempo, tempo}, {&c.wrong, posture || only || tempo}, {&c.told, told},
				{&c.noted, !told && (slices.Contains(r.Notes, "part_only") || slices.Contains(r.Notes, "body_unseen"))}, {&c.silent, slices.Contains(r.Notes, "nothing_larger")}} {
				if what.so {
					*what.n++
				}
			}
		}
	}
	for _, name := range names {
		c := count[name]
		t.Logf("%-36s %3d, refused %d: a false difference of posture in %d, something only one does in %d, another tempo or wait in %d, any of them in %d; the stop is told in %d and else noted in %d; nothing larger in %d",
			name, c.n, c.refused, c.posture, c.only, c.tempo, c.wrong, c.told, c.noted, c.silent)
	}
}
