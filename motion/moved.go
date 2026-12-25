package motion

import (
	"math"
	"slices"
)

// A phone that is turned or pushed during the recording is not where it was
// before. What it sees then lies beside the place where the other phones expect
// it, and the direction of that changes at one moment. Two phones alone cannot
// notice: for them the person has moved.
const (
	movedStep = 4.0 // image units; it stays below 3 for real dancers, and 3 degrees make 4 to 30
	movedRest = 0.6 // seconds before and after that moment, at least
)

// tooNear tells that the hips came nearer to a phone than nearest.
func (a *adjustment) tooNear() bool {
	for c := range a.cameras {
		if slices.Min(a.depths(c)) < nearest*a.stature {
			return true
		}
	}
	return false
}

// moved is the reason to give when a phone seems to have moved: somebody who comes
// too near to one that stands still looks the same.
func (a *adjustment) moved() error {
	if a.tooNear() {
		return problem("person_cut")
	}
	return problem("phone_moved")
}

// step returns the largest such change of any phone, in image units.
func (a *adjustment) step() float64 {
	largest := 0.0
	var xs, ys []float64
	for c := range a.cameras {
		// Sums over the frames so far of how far most joints lie beside their place.
		at, sums := []float64{}, [][2]float64{{}}
		for i := range a.points {
			s := &a.sights[c][i]
			xs, ys = xs[:0], ys[:0]
			for j, confidence := range s.conf {
				if confidence == 0 {
					continue
				}
				if x, y, depth := a.cameras[c].project(a.points[i][j]); depth > 0 {
					xs, ys = append(xs, x-s.xy[j][0]), append(ys, y-s.xy[j][1])
				}
			}
			if len(xs) >= 6 {
				last := sums[len(sums)-1]
				at, sums = append(at, a.times[i]), append(sums, [2]float64{last[0] + median(xs), last[1] + median(ys)})
			}
		}
		n := len(at)
		for k := 6; k <= n-6; k++ {
			if at[k]-at[0] < movedRest || at[n-1]-at[k] < movedRest {
				continue
			}
			before, after := float64(k), float64(n-k)
			x := sums[k][0]/before - (sums[n][0]-sums[k][0])/after
			y := sums[k][1]/before - (sums[n][1]-sums[k][1])/after
			largest = max(largest, math.Hypot(x, y))
		}
	}
	return largest
}

// withoutMoved leaves out the phone that was moved. It is found when the others
// agree throughout only without this one, which takes four phones. Where two of
// them face each other even four may not tell: what a third one saw then fits a
// person who moved towards one of them.
func (p *placer) withoutMoved() (*adjustment, []*view) {
	var best *adjustment
	var steady []*view
	for k := range p.views {
		rest := without(p.views, k)
		a, cost, err := p.try(rest)
		if err == nil && a.step() > movedStep {
			continue // the moved one is still among them
		}
		if err != nil || best != nil || cost > poorFit*p.seen(rest) {
			return nil, nil
		}
		best, steady = a, rest
	}
	return best, steady
}

// fitsWithout tells whether leaving out one of these phones, instead of the one
// they were found without, would explain the recording as well, at about the
// same cost per sighting. Somebody who filmed another person is the only one
// that does not fit. A phone that was moved is not, if two others face each
// other.
func (p *placer) fitsWithout(rest []*view, cost float64) bool {
	for _, v := range rest {
		others := without(p.views, slices.Index(p.views, v))
		if a, c, err := p.try(others); err == nil && c < 1.5*cost*p.seen(others) && a.step() <= movedStep && a.oddOne() < 0 {
			return true
		}
	}
	return false
}
