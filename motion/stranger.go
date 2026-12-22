package motion

import (
	"context"
	"math"
)

// Somebody else who does the same at about the same time, as in a class before
// one mirror, can take the place of the reflection. A figure that fits both a
// little is then found, and it is neither. How far the two miss each other says
// little by itself, because every detector errs by another amount. Two things do
// not depend on the detector:
//
//   - A reflection misses the person much less at the same moment than at any
//     other one. Somebody else never comes that close.
//   - A reflection is never late. Dancers in step still are, by some hundredths
//     of a second and for seconds on end.
//
// The limits were set with 134 reflections of real dancers and 37 of others who
// did the same steps to the same music, all of which gave a movement without
// them (docs/motion-mirror.md).
const (
	strangeChance = 0.5   // miss at the same moment, as a share of that at another moment
	strangeMiss   = 0.010 // least miss, as a share of the body's height in the picture; detectors of all kinds come closer
	strangeMoves  = 1.25  // how much larger the miss at another moment has to be, or else nobody moved
	otherMoment   = 0.5   // seconds, at least
	lateBy        = 0.020 // seconds
	lateMoves     = 0.45  // miss at the same moment, as a share of that at another one, up to which the time is certain
	lateParts     = 5     // of the take, looked at one by one
	lateSame      = 2     // so many parts late, and none early, or the other way round
)

// passes measures how far a sighting of the person and one of the reflection
// miss a common plane with the normal of the mirror, in image units and with a
// sign. The reflection is given as it is after unflip.
func passes(normal vec3, focal float64, person, reflection [2]float64) float64 {
	p, q := vec3{person[0] / focal, person[1] / focal, 1}, vec3{-reflection[0] / focal, reflection[1] / focal, 1}
	u, v := normal.cross(q), normal.cross(p)
	return focal * p.dot(u) / math.Sqrt(u[0]*u[0]+u[1]*u[1]+v[0]*v[0]+v[1]*v[1]+1e-12)
}

// strange tells whether the reflection is that of somebody else.
func (a *adjustment) strange(times []float64) bool {
	normal, _ := mirrorOf(a.cameras)
	focal := a.cameras[0].focal
	n := len(times)
	person, reflection := make([]sighting, n), make([]sighting, n)
	for i, time := range times {
		a.views[0].at(time+a.cameras[0].offset, &person[i])
		a.views[1].at(time+a.cameras[1].offset, &reflection[i])
	}
	var same, other []float64
	least := int(otherMoment/(times[n-1]-times[0])*float64(n-1)) + 1
	for i := range times {
		p, q := &person[i], &reflection[i]
		// Steps by the golden ratio meet all distances between two moments alike.
		_, share := math.Modf(float64(i) * 0.618)
		far := &reflection[(i+least+int(share*float64(max(n-2*least, 1))))%n]
		for j := range Joints {
			if p.conf[j]*q.conf[j] > 0 {
				same = append(same, math.Abs(passes(normal, focal, p.xy[j], q.xy[j])))
			}
			if p.conf[j]*far.conf[j] > 0 {
				other = append(other, math.Abs(passes(normal, focal, p.xy[j], far.xy[j])))
			}
		}
	}
	missed, chance, tall := median(same), median(other), (a.tall(0)+a.tall(1))/2
	if missed > strangeMiss*tall && chance > strangeMoves*strangeMiss*tall && missed > strangeChance*chance {
		return true
	}
	if missed > lateMoves*chance {
		return false
	}
	early, late := 0, 0
	for _, by := range a.lateness(normal, focal) {
		if by > lateBy {
			late++
		} else if by < -lateBy {
			early++
		}
	}
	return max(early, late) >= lateSame && min(early, late) == 0
}

const (
	lateMost = 3    // pictures by which the reflection is looked for earlier and later
	lateBend = 0.05 // least rise of the misses one picture beside the best, as a share, or else nothing moved enough
)

// lateness is by how many seconds the reflection comes after the person, for each
// part of the take, or 0 where too little moved to tell. Whole pictures are
// compared with those before and after, so that the noise of the detector is the
// same for every answer; the lowest point of a parabola says the rest.
func (a *adjustment) lateness(normal vec3, focal float64) (out [lateParts]float64) {
	person, reflection := a.views[0], a.views[1]
	var pictures [][2]int
	var steps []float64
	together(person.times, reflection.times, func(i, j int) {
		if i < 0 || j < 0 {
			return
		}
		if k := len(pictures); k > 0 {
			steps = append(steps, person.times[i]-person.times[pictures[k-1][0]])
		}
		pictures = append(pictures, [2]int{i, j})
	})
	if len(pictures) < 6*lateParts {
		return out
	}
	step := median(steps)
	for part := range out {
		from, to := max(part*len(pictures)/lateParts, lateMost), min((part+1)*len(pictures)/lateParts, len(pictures)-lateMost)
		// One row per joint and picture: how far it misses each of the reflections.
		var rows [][2*lateMost + 1]float64
		for j := range Joints {
			first := len(rows)
			var usual []float64
			for i := from; i < to; i++ {
				p, all := pictures[i][0], true
				var row [2*lateMost + 1]float64
				for k := range row {
					q := pictures[i+k-lateMost][1]
					all = all && person.conf[p][j]*reflection.conf[q][j] > 0
					row[k] = passes(normal, focal, person.xy[p][j], reflection.xy[q][j])
				}
				if all {
					rows, usual = append(rows, row), append(usual, row[lateMost])
				}
			}
			if first == len(rows) {
				continue
			}
			// What a joint always misses is an error of the detector.
			always := median(usual)
			for i := first; i < len(rows); i++ {
				for k := range rows[i] {
					rows[i][k] -= always
				}
			}
		}
		if len(rows) < 60 {
			continue
		}
		now := make([]float64, len(rows))
		for i := range rows {
			now[i] = math.Abs(rows[i][lateMost])
		}
		scale := 2*median(now) + 1e-6
		var costs [2*lateMost + 1]float64
		best := 1
		for k := range costs {
			for i := range rows {
				costs[k] += math.Log1p(rows[i][k] * rows[i][k] / (scale * scale))
			}
		}
		for k := 1; k < len(costs)-1; k++ {
			if costs[k] < costs[best] {
				best = k
			}
		}
		before, at, after := costs[best-1], costs[best], costs[best+1]
		if bend := (before+after)/2 - at; bend > lateBend*at {
			out[part] = (float64(best-lateMost) + min(max((before-after)/(4*bend), -1), 1)) * step
		}
	}
	return out
}

// whyStrange names what can be put right. From a bad place, and for a detector
// that sees a small body, the own reflection looks like that of somebody else.
func (a *adjustment) whyStrange() *Problem {
	const small = 0.16 * imageUnit // as in apps/web/viewer/src/any-two.js
	if p := badAngle(a.mirror()); p != nil {
		return p
	}
	if a.tall(1) < small {
		return problem("reflection_small")
	}
	return problem("mirror_unfit")
}

// tall is the usual height of the body in the pictures of a view, in image units.
func (a *adjustment) tall(view int) float64 {
	cam := &a.cameras[view]
	heights := make([]float64, len(a.points))
	for i := range a.points {
		_, _, depth := cam.project(a.points[i][LeftHip].mid(a.points[i][RightHip]))
		heights[i] = a.stature * cam.focal / depth
	}
	return median(heights)
}

const (
	flippedAlready = 0.8  // a reflection that was turned back before fits better than this much when it is taken as such
	flippedDoubt   = 0.15 // cost per sighting below which nobody has to ask
	flippedFrames  = 24   // looked at; a rough answer is enough to compare
	flippedFits    = 0.22 // cost per sighting that is good enough where nothing fits as it was given; other bad takes show 0.31 and more
)

var errFlipped = problem("mirror_flipped")

// flipped tells whether the reflection was turned back already: by whoever
// flipped the pictures or the coordinates, or by a second mirror in a corner.
// Turned once more it often still fits
// somehow, but never as well as without. found is the answer for the tracks as
// they were given, or nil if there was none; the tracks here are the ones that
// were solved.
func flipped(ctx context.Context, found *adjustment, tracks []*Track, origin float64, times []float64, stature float64) bool {
	limit, focal := flippedFits, focalPrior
	if found != nil {
		cost := found.cost(found.cameras, found.points) / sightings(found.views, found.times)
		if cost < flippedDoubt {
			return false
		}
		limit, focal = flippedAlready*cost, found.cameras[0].focal
	}
	turned := unflip(tracks[1])
	renamed := *turned
	renamed.Frames = make([]TrackFrame, len(turned.Frames))
	for i, f := range turned.Frames {
		renamed.Frames[i].Time = f.Time
		for j, p := range f.Points {
			renamed.Frames[i].Points[otherSide(j)] = p
		}
	}
	for _, t := range []*Track{turned, &renamed} {
		views := []*view{newView(tracks[0], origin), newView(t, origin)}
		views[1].track, views[1].reflection = 1, true
		p := &placer{ctx: ctx, views: views, busy: thin(busiest(views, times), flippedFrames), stature: stature, focal: focal}
		if a, cost, err := p.atMirror(views); err == nil && cost < limit*sightings(views, a.times) && !a.strange(times) {
			return true
		}
	}
	return false
}
