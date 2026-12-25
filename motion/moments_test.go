package motion

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Without errors the joints and two phones lie in common planes at the true
// heading, whatever the places are, and at no other.
func TestMomentsKnowTheHeading(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 2))
	some := func(size float64) vec3 {
		return vec3{size * r.NormFloat64(), size * r.NormFloat64(), size * r.NormFloat64()}
	}
	for range 20 {
		heading := 2 * math.Pi * r.Float64()
		first, second, turn := some(3), some(3), yaw(heading).transpose()
		var m moments
		for range 60 {
			joint := some(1)
			a, b := squareRay(joint.sub(first).unit(vec3{})), squareRay(turn.apply(joint.sub(second)).unit(vec3{}))
			m.add(&a, &b, 1)
		}
		if v := m.misfit(heading); math.Abs(v) > 1e-9 {
			t.Errorf("misfit %g at the true heading", v)
		}
		for _, off := range []float64{0.1, 1, 3, -0.1, -2} {
			if v := m.misfit(heading + off); v < 1e-5 {
				t.Errorf("misfit %g with a heading %g away", v, off)
			}
		}
		n := m.normals(heading + 1)
		axis := smallestAxis(n)
		if want, got := axis.dot(n.apply(axis)), smallestValue(n); math.Abs(got-want) > 1e-9*(n[0]+n[4]+n[8]) {
			t.Errorf("smallest eigenvalue %g, want %g", got, want)
		}
	}
}
