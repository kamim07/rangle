package motion

import (
	"context"
	"math"
	"sort"
)

const (
	lensStep            = 1.15                               // from one focal length that is tried to the next
	lensLeast, lensMost = 0.30 * imageUnit, 1.60 * imageUnit // 120 and 35 degrees along the long side
	lensMargin          = 0.02                               // logarithm; closer than this nothing is gained
	lensNearer          = 1.4                                // two phones are asked only if somebody comes so many times closer to one
	lensRounds          = 6                                  // of further adjustment for two phones, which take longer to arrive
)

// lens finds the focal length. The adjustment alone leaves it close to where it
// began: another length bends the way to every point, so any straight step soon
// makes the pictures fit worse, although a solution farther off fits much
// better. Somebody who comes 3 m closer then seems to come 4 m. So other lengths
// are tried from there, each with the cameras turned so that they still see each
// other, or their reflection, in the same place of the picture.
func lens(ctx context.Context, views []*view, best *adjustment, cost float64, times []float64, stature float64) (*adjustment, float64) {
	length := func(a *adjustment) float64 {
		sum := 0.0
		for i := range a.cameras {
			sum += math.Log(a.cameras[i].focal) / float64(len(a.cameras))
		}
		return sum
	}
	// Two phones know less about their lenses than one with a mirror, and what they
	// know shows only after they have settled.
	settle := func(a *adjustment, cost float64) float64 {
		for round := 0; !mirrored(views) && round < lensRounds; round++ {
			a.measureBody()
			before := cost
			if cost = a.run(12); cost > 0.99*before {
				break
			}
		}
		return cost
	}
	if !mirrored(views) {
		if !best.comesCloser() {
			return best, cost
		}
		cost = settle(best, cost)
	}
	start := best
	tried := []lensTrial{{length(best), cost}}
	try := func(at float64) (lensTrial, bool) {
		cameras := refocused(start.cameras, portableExp(at-tried[0].at), mirrored(views))
		for i := range cameras {
			if cameras[i].focal < lensLeast || cameras[i].focal > lensMost {
				return lensTrial{}, false
			}
		}
		a, c, err := bestPlacement(ctx, views, []*rig{{cameras: cameras}}, times, stature)
		if err != nil {
			return lensTrial{}, false
		}
		if c = settle(a, c); c < cost {
			best, cost = a, c
		}
		out := lensTrial{length(a), c}
		tried = append(tried, out)
		return out, true
	}
	if first, step := tried[0], math.Log(lensStep); !farther(first, -step, try) {
		farther(first, step, try)
	}
	// The lowest point of a parabola through the best one and its neighbours.
	sort.Slice(tried, func(i, j int) bool { return tried[i].at < tried[j].at })
	low := 0
	for i := range tried {
		if tried[i].cost < tried[low].cost {
			low = i
		}
	}
	if low > 0 && low < len(tried)-1 {
		a, b, c := tried[low-1], tried[low], tried[low+1]
		if b.at-a.at < lensMargin || c.at-b.at < lensMargin {
			return best, cost
		}
		left, right := (b.cost-a.cost)/(b.at-a.at), (c.cost-b.cost)/(c.at-b.at)
		if bend := (right - left) / (c.at - a.at); bend > 1e-9 {
			if at := (a.at+b.at)/2 - left/(2*bend); math.Abs(at-b.at) > lensMargin {
				try(at)
			}
		}
	}
	return best, cost
}

// lensTrial is the logarithm of a focal length and how badly the pictures fit with it.
type lensTrial struct{ at, cost float64 }

// farther tries one length after the other for as long as that gets on, and tells
// whether it did. The adjustment can bring a trial back to where the one before
// it was, so a fit that is no worse is not enough to go on.
func farther(last lensTrial, way float64, try func(at float64) (lensTrial, bool)) (found bool) {
	for ; ; found = true {
		next, ok := try(last.at + way)
		if !ok || !(next.cost <= last.cost && math.Abs(next.at-last.at) > lensMargin && (next.at > last.at) == (way > 0)) {
			return found
		}
		last = next
	}
}

// comesCloser tells whether somebody is much nearer to a phone at one time than
// at another. Only that shows how long the lens is, and only then a wrong length
// does harm: it stretches the way there and back.
func (a *adjustment) comesCloser() bool {
	for c := range a.cameras {
		depths := a.depths(c)
		sort.Float64s(depths)
		if quantile(depths, 0.9) > lensNearer*quantile(depths, 0.1) {
			return true
		}
	}
	return false
}

// depths is how far the hips are from a phone at all times.
func (a *adjustment) depths(c int) []float64 {
	out := make([]float64, len(a.points))
	for i := range a.points {
		_, _, out[i] = a.cameras[c].project(hipsOf(&a.points[i]))
	}
	return out
}

// refocused gives two cameras a focal length that is longer by a factor. A
// direction that was seen at a point of the picture is then nearer to the middle
// of the view, so every camera is turned until the other one is where it was, or
// the mirror until its normal is.
func refocused(cameras []camera, by float64, mirror bool) []camera {
	moved := func(v vec3) vec3 { return vec3{v.x / by, v.y / by, v.z}.unit(v) }
	out := append([]camera(nil), cameras...)
	if mirror {
		normal, distance := mirrorOf(cameras)
		out[0].focal *= by
		out[1] = behind(out[0], moved(normal), distance)
		return out
	}
	for i := range out {
		centre := cameras[i].centre()
		other := cameras[i].r.apply(cameras[1-i].centre().sub(centre)).unit(vec3{0, 0, 1})
		to := moved(other)
		axis := other.cross(to)
		out[i].r = rotation(axis.unit(vec3{}).mul(math.Atan2(axis.norm(), other.dot(to)))).times(cameras[i].r)
		out[i].t = out[i].r.apply(centre).mul(-1)
		out[i].focal *= by
	}
	return out
}
