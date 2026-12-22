package motion

import (
	"math"
	"testing"
)

// The step of the reflection is worked out by hand in moves and in lean, so it
// is compared with what a small step does.
func TestReflectionFollowsThePhone(t *testing.T) {
	phone := camera{r: rotation(vec3{0.3, -0.5, 0.2}).times(levelled(vec3{0, -1, 0}.unit(vec3{})).transpose()), focal: 1000}
	normal := vec3{0.7, 0.1, 0.6}.unit(vec3{})
	const distance, small = 2.4, 1e-5
	cameras := []camera{phone, behind(phone, normal, distance)}
	if n, d := mirrorOf(cameras); n.distance(normal) > 1e-12 || math.Abs(d-distance) > 1e-12 {
		t.Fatal("the mirror is not found again", n, d)
	}
	// What the reflected phone sees of a point is the flipped picture of the reflected point.
	p := vec3{0.4, -0.3, 0.2}
	seen := phone.r.apply(p)
	behindMirror := reflect(seen, normal).add(normal.mul(2 * distance))
	if got := cameras[1].r.apply(p).add(cameras[1].t); got.distance(flip(behindMirror)) > 1e-12 {
		t.Fatal("the reflected phone sees something else", got, behindMirror)
	}
	rows := moves(cameras)
	value, change := lean(cameras)
	for k := range mirrorParams {
		unknowns := make([]float64, mirrorParams)
		unknowns[k] = small
		step := fromMirror(&rows, unknowns)
		after := []camera{phone, {}}
		after[0].r = rotation(vec3{step[0], step[1], step[2]}).times(phone.r)
		after[0].focal *= math.Exp(step[6])
		follow(cameras, after, step)
		if n, d := mirrorOf(after); (k < 4) != (n.distance(normal) < small/10 && math.Abs(d-distance) < small/10) {
			t.Errorf("unknown %d moves the mirror to %v, %v", k, n, d)
		}
		// The same step without the mirror's rule, as the adjustment sees it.
		s := step[cameraParams:]
		r := rotation(vec3{s[0], s[1], s[2]}).times(cameras[1].r)
		at := cameras[1].t.add(vec3{s[3], s[4], s[5]})
		for i := range r {
			if math.Abs(r[i]-after[1].r[i]) > 10*small*small {
				t.Fatalf("unknown %d: the reflection turns to %v, not to %v", k, r, after[1].r)
			}
		}
		if at.distance(after[1].t) > 20*small*small || math.Abs(cameras[1].focal*math.Exp(s[6])-after[1].focal) > 1e-6 {
			t.Errorf("unknown %d: the reflection moves to %v, not to %v", k, at, after[1].t)
		}
		if moved, _ := lean(after); math.Abs(moved-value-small*change[k]) > 10*small*small {
			t.Errorf("unknown %d: leans by %g more, want %g", k, moved-value, small*change[k])
		}
	}
}
