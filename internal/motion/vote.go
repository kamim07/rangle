package motion

import (
	"math"
	"math/bits"
	"sort"
)

// Once the places of the phones are known, the sides of all views are chosen
// together. For every span of time the vote weighs
//
//   - whether two phones see the same limb at the same place, and one that fits
//     the body,
//   - how the detectors named the sides, because most of the time they are right,
//   - whether nose, toes and knees point to where left and right say the front
//     is, and whether hips and shoulders face the same way,
//   - and what it costs to exchange the sides of one view from one span to the
//     next, where its own pictures move smoothly.
//
// Deciding view by view is not enough: phones that are wrong together never
// contradict each other.
const (
	voteSamples = 16   // instants looked at per span
	voteCap     = 40.0 // image units, largest disagreement one joint can report
	voteNamed   = 1.0  // image units per frame, view and half: sides are not as the detector named them
	voteFront   = 3.0  // image units per frame for each sign of the front
	voteTwist   = 6.0  // image units per frame: hips against shoulders
	voteWhole   = 32.0 // image units: exchange within a stretch of smooth movement
	bentKnee    = 0.12 // of the trunk's length in front of the line from hip to ankle
	voteRate    = 30.0 // frames per second in which the costs above are counted
)

// span is a time in which no view can have changed its sides.
type span struct{ from, to float64 }

func spans(views []*view, cameras []camera) []span {
	var edges []float64
	for c, v := range views {
		for half := range halves {
			for _, s := range v.stretches[half] {
				edges = append(edges, v.times[s.from]-cameras[c].offset, v.times[s.to-1]-cameras[c].offset+1e-4)
			}
		}
	}
	sort.Float64s(edges)
	var out []span
	for i := 1; i < len(edges); i++ {
		if edges[i]-edges[i-1] > 1e-6 {
			out = append(out, span{edges[i-1], edges[i]})
		}
	}
	return out
}

// within calls visit for the frames of a view that lie in a span.
func (v *view) within(s span, offset float64, visit func(k int)) {
	for k := sort.SearchFloat64s(v.times, s.from+offset); k < len(v.times) && v.times[k]-offset < s.to; k++ {
		if v.times[k]-offset >= s.from {
			visit(k)
		}
	}
}

// settleSides chooses the sides of all views again and returns how many frames
// changed. A state has one bit per view and body half, which is set when the
// sides are not as the detector named them.
func settleSides(views []*view, cameras []camera, body lengths) int {
	before := remember(views)
	for _, v := range views {
		for half := range halves {
			for k, e := range v.exchanged[half] {
				if e {
					v.exchange(half, k, k+1)
				}
			}
		}
	}
	rows := spans(views, cameras)
	bit := func(c, half int) int { return 2*c + half }
	width := 2 * len(views)
	best := make([]float64, 1<<width)
	came := make([][]uint8, len(rows)*width) // per span and bit: the bit's value one span earlier
	var smooth []bool
	for w, s := range rows {
		now, price := make([]bool, width), make([]float64, width)
		for c, v := range views {
			for half := range halves {
				now[bit(c, half)], price[bit(c, half)] = v.preference(half, s, cameras[c].offset)
			}
		}
		if w > 0 {
			for b := range width {
				turns := smooth[b] != now[b] // smooth movement wants the bit to change here
				from, next := make([]uint8, len(best)), make([]float64, len(best))
				for state := range best {
					value := state >> b & 1
					keep, change := best[state], best[state^1<<b]
					if turns {
						keep += price[b]
					} else {
						change += price[b]
					}
					next[state], from[state] = keep, uint8(value)
					if change < keep {
						next[state], from[state] = change, uint8(1-value)
					}
				}
				best, came[w*width+b] = next, from
			}
		}
		smooth = now
		ballot := count(views, cameras, body, s)
		for state := range best {
			best[state] += ballot.cost(state)
		}
	}
	state := 0
	for s := range best {
		if best[s] < best[state] {
			state = s
		}
	}
	for w := len(rows) - 1; w >= 0; w-- {
		for c, v := range views {
			for half := range halves {
				if state>>bit(c, half)&1 == 1 {
					v.within(rows[w], cameras[c].offset, func(k int) { v.exchange(half, k, k+1) })
				}
			}
		}
		if w == 0 {
			break
		}
		for b := width - 1; b >= 0; b-- {
			state = state&^(1<<b) | int(came[w*width+b][state])<<b
		}
	}
	changed := 0
	for c, v := range views {
		for half := range halves {
			for k, e := range v.exchanged[half] {
				if e != before.kept[c].exchanged[half][k] {
					changed++
				}
			}
		}
	}
	return changed
}

// preference says which sides smooth movement gives a span, and the price of
// another choice than for the span before.
func (v *view) preference(half int, s span, offset float64) (exchanged bool, price float64) {
	middle := (s.from+s.to)/2 + offset
	k := min(max(sort.SearchFloat64s(v.times, middle)-1, 0), len(v.times)-1)
	for _, r := range v.stretches[half] {
		if k >= r.from && k < r.to {
			exchanged, price = v.smooth[half][r.from], voteWhole
			// The span begins where the stretch does.
			if v.times[r.from]-offset > s.from-1e-6 {
				price = r.hold
			}
		}
	}
	return exchanged, price
}

// ballot holds everything that speaks for or against a state in one span.
type ballot struct {
	frames   float64
	views    int
	apart    [2][][2]float64 // per half and pair of views: named alike, named differently
	together [2]int          // per half: the bits of the views that make all agree, first view unchanged
	posture  posture
}

func (b *ballot) cost(state int) float64 {
	total := voteNamed * float64(bits.OnesCount(uint(state)))
	var sides [2]int
	for c := range b.views {
		arms, legs := state>>(2*c)&1, state>>(2*c+1)&1
		sides[0] |= arms << c
		sides[1] |= legs << c
		if arms != legs {
			total += sideTogether
		}
	}
	all := 1<<b.views - 1
	var agrees [2]float64
	for half, s := range sides {
		pair := 0
		for c := range b.views {
			for d := range c {
				total += b.apart[half][pair][(s>>c^s>>d)&1] / float64(b.views-1)
				pair++
			}
		}
		switch s {
		case b.together[half]:
			agrees[half] = 1
		case b.together[half] ^ all:
			agrees[half] = -1
		}
	}
	total -= voteFront * (b.posture.nose*agrees[0] + (b.posture.toes+b.posture.knees)*agrees[1])
	total -= voteTwist * b.posture.twist * agrees[0] * agrees[1]
	return total * b.frames
}

// count compares the phones during one span, with the sides as they were named.
func count(views []*view, cameras []camera, body lengths, s span) *ballot {
	b := &ballot{frames: (s.to - s.from) * voteRate, views: len(views)}
	if s.to-s.from < 0.02 {
		for half := range b.apart {
			b.apart[half] = make([][2]float64, len(views)*(len(views)-1)/2)
		}
		return b
	}
	times := make([]float64, min(voteSamples, max(int(b.frames), 3)))
	for i := range times {
		times[i] = s.from + (s.to-s.from)*(float64(i)+0.5)/float64(len(times))
	}
	sights := make([][]sighting, len(views))
	for c, v := range views {
		sights[c] = make([]sighting, len(times))
		for i, time := range times {
			v.at(time+cameras[c].offset, &sights[c][i])
		}
	}
	for half := range halves {
		for c := range views {
			for d := range c {
				b.apart[half] = append(b.apart[half], disagreement(sights[c], sights[d], &cameras[c], &cameras[d], body, half))
			}
		}
		least := math.Inf(1)
		for s := 0; s < 1<<len(views); s += 2 {
			total, pair := 0.0, 0
			for c := range views {
				for d := range c {
					total += b.apart[half][pair][(s>>c^s>>d)&1]
					pair++
				}
			}
			if total < least {
				least, b.together[half] = total, s
			}
		}
		for c := range views {
			if b.together[half]>>c&1 == 1 {
				for i := range times {
					sights[c][i].exchange(half)
				}
			}
		}
	}
	b.posture = stand(sights, cameras)
	return b
}

func (s *sighting) exchange(half int) {
	for _, p := range halves[half] {
		s.xy[p[0]], s.xy[p[1]] = s.xy[p[1]], s.xy[p[0]]
		s.conf[p[0]], s.conf[p[1]] = s.conf[p[1]], s.conf[p[0]]
	}
}

// disagreement measures how far two phones are apart about one body half when
// both name the sides alike, and when they name them differently: how far their
// common points miss the images, and how badly these fit the body.
func disagreement(first, second []sighting, a, b *camera, body lengths, half int) [2]float64 {
	var sums, counts [2]float64
	origins := []vec3{a.centre(), b.centre()}
	add := func(turn int, d float64) {
		sums[turn] += min(d, voteCap)
		counts[turn]++
	}
	for i := range first {
		for turn := range 2 {
			var points [Joints]vec3
			var known [Joints]bool
			scale := 0.0
			for _, p := range halves[half] {
				for side, j := range p {
					other := p[side^turn]
					if first[i].conf[j] <= 0.4 || second[i].conf[other] <= 0.4 {
						continue
					}
					at, to := first[i].xy[j], second[i].xy[other]
					point, ok := nearestPoint(origins, []vec3{a.ray(at), b.ray(to)}, []float64{1, 1})
					if !ok {
						continue
					}
					x, y, near := a.project(point)
					u, v, far := b.project(point)
					if near <= 0 || far <= 0 {
						add(turn, voteCap)
						continue
					}
					add(turn, math.Hypot(x-at[0], y-at[1]))
					add(turn, math.Hypot(u-to[0], v-to[1]))
					points[j], known[j], scale = point, true, a.focal/max(near, 0.5)
				}
			}
			for _, l := range links {
				if known[l.from[0]] && known[l.from[1]] && known[l.to[0]] && known[l.to[1]] {
					p, q := l.ends(func(j int) vec3 { return points[j] })
					add(turn, math.Abs(p.distance(q)-body[l.segment])*scale)
				}
			}
		}
	}
	if counts[0] < 12 || counts[1] < 12 {
		return [2]float64{}
	}
	return [2]float64{sums[0] / counts[0], sums[1] / counts[1]}
}

// posture says how well a figure and its sides fit. All values lie between -1,
// the sides are exchanged, and 1, they are right; 0 means that too little was
// seen.
type posture struct {
	nose, toes, knees float64 // do they point to where left and right say the front is
	twist             float64 // do hips and shoulders face the same way
}

func stand(sights [][]sighting, cameras []camera) posture {
	centres := make([]vec3, len(cameras))
	for c := range cameras {
		centres[c] = cameras[c].centre()
	}
	rays, weights := make([]vec3, len(cameras)), make([]float64, len(cameras))
	var noses, feet, knees, twists []float64
	for i := range sights[0] {
		var p [Joints]vec3
		var s [Joints]bool
		for j := range Joints {
			n := 0
			for c := range cameras {
				if weights[c] = 0; sights[c][i].conf[j] > 0.4 {
					rays[c], weights[c] = cameras[c].ray(sights[c][i].xy[j]), 1
					n++
				}
			}
			if n >= 2 {
				p[j], s[j] = nearestPoint(centres, rays, weights)
			}
		}
		if !s[LeftHip] || !s[RightHip] || !s[LeftShoulder] || !s[RightShoulder] {
			continue
		}
		neck := p[LeftShoulder].mid(p[RightShoulder])
		up := neck.sub(p[LeftHip].mid(p[RightHip]))
		chest, pelvis := p[LeftShoulder].sub(p[RightShoulder]).cross(up).unit(vec3{}), p[LeftHip].sub(p[RightHip]).cross(up).unit(vec3{})
		twists = append(twists, chest.dot(pelvis))
		switch {
		case s[Head] && s[Nose]:
			noses = append(noses, p[Nose].sub(p[Head]).unit(vec3{}).dot(chest))
		case s[Nose]:
			// It lies a third of the trunk's length in front of the neck.
			noses = append(noses, min(max(3*p[Nose].sub(neck).dot(chest)/up.norm(), -1), 1))
		}
		for _, leg := range [2][5]int{{LeftHip, LeftKnee, LeftAnkle, LeftHeel, LeftToe}, {RightHip, RightKnee, RightAnkle, RightHeel, RightToe}} {
			if s[leg[3]] && s[leg[4]] {
				feet = append(feet, p[leg[4]].sub(p[leg[3]]).unit(vec3{}).dot(pelvis))
			}
			if s[leg[1]] && s[leg[2]] {
				bend := p[leg[1]].sub(p[leg[0]].mid(p[leg[2]])).dot(pelvis) / up.norm()
				knees = append(knees, min(max(bend/bentKnee, -1), 1))
			}
		}
	}
	typical := func(rows []float64) float64 {
		if len(rows) < 3 {
			return 0
		}
		return median(rows)
	}
	return posture{nose: typical(noses), toes: typical(feet), knees: typical(knees), twist: typical(twists)}
}
