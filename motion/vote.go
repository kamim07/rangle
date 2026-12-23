package motion

import (
	"context"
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
	voteClose   = 1.5  // image units; two answers that differ by less in how well views agree are compared by their figures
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
// sides are not as the detector named them. When ctx ends, the sides stay as
// they are.
func settleSides(ctx context.Context, views []*view, cameras []camera, body lengths) int {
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
	best, next := make([]float64, 1<<width), make([]float64, 1<<width)
	turned := make([]bitset, len(rows)*width) // per span and bit: the states that came from the other value
	var smooth []bool
	for w, s := range rows {
		if ctx.Err() != nil {
			before.restore()
			return 0
		}
		now, price := make([]bool, width), make([]float64, width)
		for c, v := range views {
			for half := range halves {
				now[bit(c, half)], price[bit(c, half)] = v.preference(half, s, cameras[c].offset)
			}
		}
		if w > 0 {
			for b := range width {
				staying, changing := 0.0, price[b]
				if smooth[b] != now[b] { // smooth movement wants the bit to change here
					staying, changing = price[b], 0
				}
				from := newBitset(len(best))
				for state := range best {
					keep, change := best[state]+staying, best[state^1<<b]+changing
					if next[state] = keep; change < keep {
						next[state] = change
						from.set(state)
					}
				}
				best, next, turned[w*width+b] = next, best, from
			}
		}
		smooth = now
		count(views, cameras, body, s).add(best)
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
		for b := width - 1; b >= 0 && w > 0; b-- {
			if turned[w*width+b].has(state) {
				state ^= 1 << b
			}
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

type bitset []uint64

func newBitset(n int) bitset    { return make(bitset, (n+63)/64) }
func (b bitset) set(i int)      { b[i/64] |= 1 << (i % 64) }
func (b bitset) has(i int) bool { return b[i/64]>>(i%64)&1 == 1 }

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
	frames  float64
	views   int
	apart   [2][][2]float64 // per half and pair of views: named alike, named differently
	figures []figureOf
}

// figureOf is what the views show together when their sides are named in one
// way. together holds, per half, the bits of the views that make them agree,
// first view unchanged.
type figureOf struct {
	together [2]int
	posture  posture
}

// add adds the cost of this span to that of every state.
func (b *ballot) add(costs []float64) {
	all := 1<<b.views - 1
	// What the pairs of views say depends on one half at a time.
	var pairs [2][]float64
	for half := range halves {
		pairs[half] = make([]float64, all+1)
		for sides := range pairs[half] {
			pair := 0
			for c := range b.views {
				for d := range c {
					pairs[half][sides] += b.apart[half][pair][(sides>>c^sides>>d)&1] / float64(b.views-1)
					pair++
				}
			}
		}
	}
	for state := range costs {
		var sides [2]int
		for c := range b.views {
			sides[0] |= state >> (2 * c) & 1 << c
			sides[1] |= state >> (2*c + 1) & 1 << c
		}
		cost := voteNamed*float64(bits.OnesCount(uint(state))) + sideTogether*float64(bits.OnesCount(uint(sides[0]^sides[1])))
		cost += pairs[0][sides[0]] + pairs[1][sides[1]]
		// The figure that has these sides, or else the one whose views agree best.
		var arms, feet float64
		var shown posture
		for i, f := range b.figures {
			a, l := f.agrees(0, sides[0], all), f.agrees(1, sides[1], all)
			if i == 0 || a*l != 0 {
				arms, feet, shown = a, l, f.posture
			}
		}
		costs[state] += (cost - voteFront*shown.nose*arms - voteFront*(shown.toes+shown.knees)*feet - voteTwist*shown.twist*arms*feet) * b.frames
	}
}

// agrees is 1 if the sides of one half are those of the figure, -1 if all views
// show them exchanged, and 0 if the views contradict each other.
func (f *figureOf) agrees(half, sides, all int) float64 {
	switch sides {
	case f.together[half]:
		return 1
	case f.together[half] ^ all:
		return -1
	}
	return 0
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
	}
	var together [2]int
	for half := range halves {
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
				least, together[half] = total, s
			}
		}
	}
	b.figures = []figureOf{{together, figureWith(sights, cameras, together)}}
	if !mirrored(views) {
		return b
	}
	// Somebody who hardly moves shows the same error of the detector all the time,
	// and that can make the views agree a little better with sides that are wrong.
	// Then the figure has to tell.
	const other = 2 // the bit of the second view
	var close [2]bool
	for half := range halves {
		close[half] = math.Abs(b.apart[half][0][0]-b.apart[half][0][1]) < voteClose
	}
	for choice := 1; choice < 4; choice++ {
		t := together
		if choice&1 != 0 {
			t[0] ^= other
		}
		if choice&2 != 0 {
			t[1] ^= other
		}
		if (choice&1 == 0 || close[0]) && (choice&2 == 0 || close[1]) {
			b.figures = append(b.figures, figureOf{t, figureWith(sights, cameras, t)})
		}
	}
	return b
}

// figureWith judges the figure with these sides exchanged.
func figureWith(sights [][]sighting, cameras []camera, sides [2]int) posture {
	turn := func() {
		for half := range halves {
			for c := range sights {
				if sides[half]>>c&1 == 1 {
					for i := range sights[c] {
						sights[c][i].exchange(half)
					}
				}
			}
		}
	}
	turn()
	defer turn()
	return stand(sights, cameras)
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
