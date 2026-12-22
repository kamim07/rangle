package motion

import (
	"math"
	"slices"
	"sort"
)

// Pose detectors sometimes exchange left and right, for a few frames or for
// most of a take, typically when a person leans or turns away. Within one
// picture nothing looks wrong, but the phones then contradict each other.
//
// Two facts undo it. A real limb moves smoothly, so an exchange shows as a jump
// of every pair at once (followSides). Once the places of the phones are known,
// they vote on the stretches that smoothness could not decide (settleSides).

// halves can be exchanged separately: a detector that confuses the legs in a
// side view often still has the arms right.
var halves = [2][][2]int{
	{{LeftShoulder, RightShoulder}, {LeftElbow, RightElbow}, {LeftWrist, RightWrist}, {LeftHand, RightHand}},
	{{LeftHip, RightHip}, {LeftKnee, RightKnee}, {LeftAnkle, RightAnkle}, {LeftHeel, RightHeel}, {LeftToe, RightToe}},
}

const (
	sideKnee     = 60.0 // image units; a single joint cannot argue louder than this
	sideChange   = 4.5  // image units; an exchange needs at least this much evidence
	sidePrior    = 0.02 // image units per frame; prefers the labels as they came
	sideTogether = 0.25 // image units per frame; arms and legs are mostly exchanged together
	sideCertain  = 8.0  // image units; below this an exchange may go unnoticed. Less than two
	//                     changes, because one odd frame says nothing about the rest.
	sideRough    = 30.0 // image units for both sides of a pair; smooth movement costs less
	sideMinority = 0.20 // share of exchanged frames above which the majority proves little
)

// stretch is a run of frames within which sides cannot have been exchanged
// unnoticed. hold is what it costs, in image units, to exchange it against the
// stretch before it.
type stretch struct {
	from, to int
	hold     float64
}

// exchange swaps the two sides of one body half in frames [from, to).
func (v *view) exchange(half, from, to int) {
	for k := from; k < to; k++ {
		v.exchanged[half][k] = !v.exchanged[half][k]
		for _, p := range halves[half] {
			v.xy[k][p[0]], v.xy[k][p[1]] = v.xy[k][p[1]], v.xy[k][p[0]]
			v.conf[k][p[0]], v.conf[k][p[1]] = v.conf[k][p[1]], v.conf[k][p[0]]
		}
	}
}

// labels keeps the sides of some views as they are, to return to them.
type labels struct {
	views []*view
	kept  []view
}

func remember(views []*view) *labels {
	l := &labels{views: views, kept: make([]view, len(views))}
	for i, v := range views {
		l.kept[i] = *v
		l.kept[i].xy, l.kept[i].conf = slices.Clone(v.xy), slices.Clone(v.conf)
		for half := range halves {
			l.kept[i].stretches[half], l.kept[i].exchanged[half] = slices.Clone(v.stretches[half]), slices.Clone(v.exchanged[half])
		}
	}
	return l
}

func (l *labels) restore() {
	for i, v := range l.views {
		*v = l.kept[i]
	}
}

// sideCost says how badly frame k continues frames a and b before it (b < a)
// when their sides are exchanged relative to frame k as told by back1 and
// back2. b may be -1.
func (v *view) sideCost(half, k, a, b int, back1, back2 int) float64 {
	step := v.times[k] - v.times[a]
	if step > maxFrameHole {
		return 0
	}
	second := b >= 0 && v.times[a]-v.times[b] <= maxFrameHole
	total := 0.0
	for _, p := range halves[half] {
		if v.conf[k][p[0]]*v.conf[k][p[1]]*v.conf[a][p[0]]*v.conf[a][p[1]] == 0 {
			continue
		}
		moving := second && v.conf[b][p[0]]*v.conf[b][p[1]] != 0
		for side := range 2 {
			now, before := v.xy[k][p[side]], v.xy[a][p[side^back1]]
			dx, dy := now[0]-before[0], now[1]-before[1]
			if moving {
				// Fast legs cross within one frame; only their speed tells that
				// this was a step and not an exchange.
				earlier, r := v.xy[b][p[side^back2]], step/(v.times[a]-v.times[b])
				dx -= (before[0] - earlier[0]) * r
				dy -= (before[1] - earlier[1]) * r
			}
			d := math.Hypot(dx, dy)
			total += d / (1 + d/sideKnee)
		}
	}
	return total / float64(len(halves[half]))
}

const (
	apart      = 40.0 // image units; closer pairs tell little about their sides
	blendShare = 0.7  // of the distance between the sides just before and after
)

// dropBlends removes frames in which the detector could not decide between two
// answers and reported something in between: nearly every pair is suddenly
// closer together than just before and after. Such a frame would make an
// exchange look like a quick turn.
func (v *view) dropBlends() {
	n := len(v.times)
	for half := range halves {
		var blends []int
		for k := 1; k < n-1; k++ {
			if v.times[k+1]-v.times[k-1] > 2*maxFrameHole {
				continue
			}
			wide, short := 0, 0
			for _, p := range halves[half] {
				if v.conf[k-1][p[0]]*v.conf[k-1][p[1]]*v.conf[k][p[0]]*v.conf[k][p[1]]*v.conf[k+1][p[0]]*v.conf[k+1][p[1]] == 0 {
					continue
				}
				around := min(distance2(v.xy[k-1][p[0]], v.xy[k-1][p[1]]), distance2(v.xy[k+1][p[0]], v.xy[k+1][p[1]]))
				if around < apart {
					continue
				}
				wide++
				if distance2(v.xy[k][p[0]], v.xy[k][p[1]]) < blendShare*around {
					short++
				}
			}
			if wide >= 3 && 4*short >= 3*wide {
				blends = append(blends, k)
			}
		}
		for _, k := range blends {
			for _, p := range halves[half] {
				v.conf[k][p[0]], v.conf[k][p[1]] = 0, 0
				v.xy[k][p[0]], v.xy[k][p[1]] = [2]float64{}, [2]float64{}
			}
		}
	}
}

func distance2(a, b [2]float64) float64 { return math.Hypot(a[0]-b[0], a[1]-b[1]) }

// followSides makes the sides of a view consistent over time and notes where
// that was not certain.
//
// A state holds the labels of the last two frames, for arms and legs together:
// bit 0 is the label of the arms now, bit 1 of the arms one frame earlier, bits
// 2 and 3 are the same for the legs. Forward and backward sums over all states
// give, for every step, the best explanation with and without an exchange there.
func (v *view) followSides() {
	// Frames without anything to compare are stepped over.
	var frames []int
	for k := range v.times {
		pairs := 0
		for half := range halves {
			for _, p := range halves[half] {
				if v.conf[k][p[0]]*v.conf[k][p[1]] > 0 {
					pairs++
				}
			}
		}
		if pairs > 0 {
			frames = append(frames, k)
		}
	}
	n := len(frames)
	if n < 3 {
		return
	}
	const states = 16
	now := func(state, half int) int { return state >> (2 * half) & 1 }
	last := func(state, half int) int { return state >> (2*half + 1) & 1 }

	cost := make([][2][2][2]float64, n) // half, then sides of the two frames before relative to this one
	change := make([]float64, n)
	for k := 1; k < n; k++ {
		at, a, b := frames[k], frames[k-1], -1
		if k > 1 {
			b = frames[k-2]
		}
		if v.times[at]-v.times[a] <= maxFrameHole {
			change[k] = sideChange
		}
		for half := range halves {
			for b1 := range 2 {
				for b2 := range 2 {
					cost[k][half][b1][b2] = v.sideCost(half, at, a, b, b1, b2)
				}
			}
		}
	}
	// enter is the price of being in a state at frame k, given the labels two
	// frames earlier.
	enter := func(k int, earlier [2]int, state int) float64 {
		total := 0.0
		for half := range halves {
			l, m := last(state, half), now(state, half)
			total += cost[k][half][l^m][earlier[half]^m] + sidePrior*float64(m)
			if l != m {
				total += change[k]
			}
		}
		if now(state, 0) != now(state, 1) {
			total += sideTogether
		}
		return total
	}
	// before lists the states that can come before one, after those that can follow.
	before := func(state, choice int) int {
		return last(state, 0) | choice&1<<1 | last(state, 1)<<2 | choice>>1<<3
	}
	after := func(state, choice int) int {
		return choice&1 | now(state, 0)<<1 | choice>>1<<2 | now(state, 1)<<3
	}
	ahead, behind := make([][states]float64, n), make([][states]float64, n)
	for s := range states {
		ahead[1][s] = enter(1, [2]int{last(s, 0), last(s, 1)}, s) + sidePrior*float64(last(s, 0)+last(s, 1))
	}
	for k := 2; k < n; k++ {
		for s := range states {
			ahead[k][s] = math.Inf(1)
			for choice := range 4 {
				b := before(s, choice)
				ahead[k][s] = min(ahead[k][s], ahead[k-1][b]+enter(k, [2]int{last(b, 0), last(b, 1)}, s))
			}
		}
	}
	for k := n - 2; k >= 1; k-- {
		for s := range states {
			behind[k][s] = math.Inf(1)
			for choice := range 4 {
				a := after(s, choice)
				behind[k][s] = min(behind[k][s], behind[k+1][a]+enter(k+1, [2]int{last(s, 0), last(s, 1)}, a))
			}
		}
	}

	label, margin := make([][2]int, n), make([][2]float64, n)
	for k := 1; k < n; k++ {
		best := 0
		var with, without [2]float64
		for half := range halves {
			with[half], without[half] = math.Inf(1), math.Inf(1)
		}
		for s := range states {
			total := ahead[k][s] + behind[k][s]
			if total < ahead[k][best]+behind[k][best] {
				best = s
			}
			for half := range halves {
				if last(s, half) != now(s, half) {
					with[half] = min(with[half], total)
				} else {
					without[half] = min(without[half], total)
				}
			}
		}
		for half := range halves {
			if k == 1 {
				label[0][half] = last(best, half)
			}
			label[k][half] = now(best, half)
			margin[k][half] = math.Abs(with[half] - without[half])
		}
	}
	for half := range halves {
		exchanged := 0
		for k := range label {
			if label[k][half] == 1 {
				v.exchange(half, frames[k], frames[k]+1)
				exchanged++
			}
		}
		v.uncertain = v.uncertain || float64(exchanged) > sideMinority*float64(n)

		// Cut wherever this can be wrong: at the least certain step of every
		// uncertain run, where an exchange was undone, and where no labels make
		// the movement smooth.
		rough := make([]float64, n)
		for k := 1; k < n; k++ {
			l, m, e := label[k-1][half], label[k][half], label[max(k-2, 0)][half]
			rough[k] = cost[k][half][l^m][e^m]
		}
		usual := median(append([]float64(nil), rough[1:]...))
		v.stretches[half] = v.stretches[half][:0]
		from, hold := 0, 0.0
		cut := func(k int, price float64) {
			v.stretches[half] = append(v.stretches[half], stretch{from, frames[k], hold})
			from, hold = frames[k], price
		}
		for k := 1; k < n; {
			changed, jump := label[k][half] != label[k-1][half], rough[k] > sideRough && rough[k] > 2*usual
			if margin[k][half] >= sideCertain || changed || jump {
				if jump {
					cut(k, min(margin[k][half], sideCertain))
				} else if changed {
					cut(k, margin[k][half])
				}
				k++
				continue
			}
			at := k
			for ; k < n && margin[k][half] < sideCertain && label[k][half] == label[k-1][half]; k++ {
				if margin[k][half] < margin[at][half] {
					at = k
				}
			}
			cut(at, margin[at][half])
		}
		v.stretches[half] = append(v.stretches[half], stretch{from, len(v.times), hold})
	}
}

// certain leaves only the longest part of each half whose stretches surely
// belong together, and returns a function that brings the rest back.
func (v *view) certain() (restore func()) {
	kept := append([][Joints]float64(nil), v.conf...)
	for half, rows := range v.stretches {
		var from, to, start int
		for i, s := range rows {
			if s.hold < sideCertain {
				start = s.from
			}
			if i == 0 || s.to-start > to-from {
				from, to = start, s.to
			}
		}
		for k := range v.conf {
			if k >= from && k < to {
				continue
			}
			for _, p := range halves[half] {
				v.conf[k][p[0]], v.conf[k][p[1]] = 0, 0
			}
		}
	}
	return func() { v.conf = kept }
}

const (
	sideSamples = 16
	sideCap     = 40.0 // image units, largest disagreement one joint can report
)

// settleSides chooses the sides of all stretches again, now that the phones can
// be compared, and reports how many frames changed.
func settleSides(views []*view, cameras []camera, body lengths) int {
	total := 0
	for half := range halves {
		// When two phones contradict each other, exchanging either one explains
		// about the same. The one whose own pictures object least gives way, and
		// then all are judged again.
		plans := make([]plan, len(views))
		for c := range views {
			plans[c] = views[c].plan(half, func(s stretch) (float64, float64, int) { return disagreement(views, cameras, body, c, half, s) })
		}
		for range 3 * len(views) {
			most := 0.0
			for _, p := range plans {
				most = max(most, p.gain)
			}
			if most <= sideCertain {
				break
			}
			best := -1
			for c, p := range plans {
				if p.gain >= 0.5*most && (best < 0 || p.price < plans[best].price) {
					best = c
				}
			}
			total += views[best].follow(half, plans[best])
			for c := range views {
				plans[c] = views[c].plan(half, func(s stretch) (float64, float64, int) { return disagreement(views, cameras, body, c, half, s) })
			}
		}
	}
	return total
}

// plan says which stretches of one half to exchange, how much better that
// explains the other phones, and what it costs in this one.
type plan struct {
	exchange    []bool
	gain, price float64
}

// plan finds the best sides for all stretches together. Exchanging one stretch
// against the one before it still costs what the pictures of this view said.
func (v *view) plan(half int, judge func(stretch) (given, turned float64, frames int)) plan {
	rows := v.stretches[half]
	best := make([][2]float64, len(rows)) // keep, exchange
	back := make([][2]int, len(rows))
	if len(rows) > 0 {
		back[0] = [2]int{0, 1}
	}
	kept := 0.0
	for i, s := range rows {
		given, turned, frames := judge(s)
		if turned > 0.75*given && given > 0.75*turned {
			given, turned = 0, 0 // no clear answer
		}
		best[i] = [2]float64{given * float64(frames), turned * float64(frames)}
		// A detector mostly exchanges the whole body at once.
		for k := s.from; k < s.to; k++ {
			if v.exchanged[half][k] != v.exchanged[1-half][k] {
				best[i][0] += sideTogether
			} else {
				best[i][1] += sideTogether
			}
		}
		kept += best[i][0]
		if i == 0 {
			continue
		}
		var from [2]float64
		for now := range 2 {
			from[now], back[i][now] = best[i-1][now], now
			if other := best[i-1][1-now] + s.hold; other < from[now] {
				from[now], back[i][now] = other, 1-now
			}
		}
		best[i][0] += from[0]
		best[i][1] += from[1]
	}
	last := best[len(rows)-1]
	out := plan{exchange: make([]bool, len(rows))}
	now := 0
	if last[1] < last[0] {
		now = 1
	}
	out.gain = kept - last[now]
	for i := len(rows) - 1; i >= 0; i-- {
		out.exchange[i] = now == 1
		if back[i][now] != now {
			out.price += rows[i].hold
		}
		if now == 1 {
			for k := rows[i].from; k < rows[i].to; k++ {
				if v.exchanged[half][k] == v.exchanged[1-half][k] {
					out.price += sideTogether
				} else {
					out.price -= sideTogether
				}
			}
		}
		now = back[i][now]
	}
	return out
}

// follow carries out a plan and returns the number of frames that changed.
func (v *view) follow(half int, p plan) int {
	changed := 0
	rows := v.stretches[half]
	for i, turn := range p.exchange {
		if turn {
			v.exchange(half, rows[i].from, rows[i].to)
			changed += rows[i].to - rows[i].from
		}
		if i > 0 && turn != p.exchange[i-1] {
			rows[i].hold = 0 // now joined the other way round
		}
	}
	return changed
}

// settleFigure finds times at which all phones agree on the wrong sides. No
// picture contradicts that, but the figure then has its toes or its nose
// behind it, or its hips turned against its shoulders.
func settleFigure(views []*view, cameras []camera) int {
	// Windows end wherever any view could have changed its sides.
	var edges []float64
	for c, v := range views {
		for half := range halves {
			for _, s := range v.stretches[half] {
				edges = append(edges, v.times[s.from]-cameras[c].offset, v.times[s.to-1]-cameras[c].offset+1e-4)
			}
		}
	}
	sort.Float64s(edges)
	changed := 0
	for i := 1; i < len(edges); i++ {
		from, to := edges[i-1], edges[i]
		if to-from < 0.05 {
			continue
		}
		nose, toes, twist := posture(views, cameras, from, to)
		// Nose and toes point along the view of a phone in front, where their
		// direction is least certain, so neither decides alone.
		turnArms, turnLegs := false, false
		switch {
		case nose < -0.3 && toes < -0.3 && twist > 0:
			turnArms, turnLegs = true, true
		case twist < -0.5 && nose < toes-0.5:
			turnArms = true
		case twist < -0.5 && toes < nose-0.5:
			turnLegs = true
		default:
			continue
		}
		for c, v := range views {
			for k, time := range v.times {
				if at := time - cameras[c].offset; at < from || at >= to {
					continue
				}
				if turnArms {
					v.exchange(0, k, k+1)
				}
				if turnLegs {
					v.exchange(1, k, k+1)
				}
				changed++
			}
		}
	}
	return changed
}

// posture looks at the figure during a time. nose and toes are near 1 when they
// point to where left and right say the front is, twist when hips and shoulders
// face the same way; all are near -1 when the sides are exchanged, and 0 when
// too little was seen.
func posture(views []*view, cameras []camera, from, to float64) (nose, toes, twist float64) {
	times := make([]float64, sideSamples)
	for k := range times {
		times[k] = from + (to-from)*(float64(k)+0.5)/sideSamples
	}
	r, _, _ := triangulate(views, cameras, everyone(len(views)), times)
	var noses, feet, twists []float64
	for i := range r.points {
		p, s := &r.points[i], &r.seen[i]
		if !s[LeftHip] || !s[RightHip] || !s[LeftShoulder] || !s[RightShoulder] {
			continue
		}
		up := p[LeftShoulder].mid(p[RightShoulder]).sub(p[LeftHip].mid(p[RightHip]))
		chest, pelvis := p[LeftShoulder].sub(p[RightShoulder]).cross(up).unit(vec3{}), p[LeftHip].sub(p[RightHip]).cross(up).unit(vec3{})
		twists = append(twists, chest.dot(pelvis))
		if s[Head] && s[Nose] {
			noses = append(noses, p[Nose].sub(p[Head]).unit(vec3{}).dot(chest))
		}
		for _, foot := range [2][2]int{{LeftHeel, LeftToe}, {RightHeel, RightToe}} {
			if s[foot[0]] && s[foot[1]] {
				feet = append(feet, p[foot[1]].sub(p[foot[0]]).unit(vec3{}).dot(pelvis))
			}
		}
	}
	typical := func(rows []float64) float64 {
		if len(rows) < 5 {
			return 0
		}
		return median(rows)
	}
	return typical(noses), typical(feet), typical(twists)
}

// disagreement measures one stretch of one phone against all others, with the
// sides as they are and exchanged: how far the common points miss the images
// and how badly they fit the body.
func disagreement(views []*view, cameras []camera, body lengths, c, half int, s stretch) (given, turned float64, frames int) {
	var sums [2]float64
	var counts [2]int
	sights := make([]sighting, len(views))
	origins, rays, weights := make([]vec3, len(views)), make([]vec3, len(views)), make([]float64, len(views))
	for o := range cameras {
		origins[o] = cameras[o].centre()
	}
	n := s.to - s.from
	for i := range min(n, sideSamples) {
		k := s.from + (2*i+1)*n/(2*min(n, sideSamples))
		time := views[c].times[k] - cameras[c].offset
		for o, v := range views {
			if o != c {
				v.at(time+cameras[o].offset, &sights[o])
			}
		}
		mine := &sights[c]
		mine.xy, mine.conf = views[c].xy[k], views[c].conf[k]
		for turn := range 2 {
			var points [Joints]vec3
			var known [Joints]bool
			scale := 0.0
			for _, p := range halves[half] {
				for side, j := range p {
					seen, from := 0, p[side^turn]
					for o := range views {
						weights[o] = 0
						at, conf := sights[o].xy[j], sights[o].conf[j]
						if o == c {
							at, conf = mine.xy[from], mine.conf[from]
						}
						if conf > 0.4 {
							rays[o], weights[o] = cameras[o].ray(at), 1
							seen++
						}
					}
					if weights[c] == 0 || seen < 2 {
						continue
					}
					point, ok := nearestPoint(origins, rays, weights)
					if !ok {
						continue
					}
					points[j], known[j] = point, true
					for o := range views {
						if weights[o] == 0 {
							continue
						}
						at := sights[o].xy[j]
						if o == c {
							at = mine.xy[from]
						}
						x, y, depth := cameras[o].project(point)
						d := sideCap
						if depth > 0 {
							d = min(math.Hypot(x-at[0], y-at[1]), sideCap)
						}
						if o == c {
							scale = cameras[o].focal / max(depth, 0.5)
						}
						sums[turn] += d
						counts[turn]++
					}
				}
			}
			for _, l := range links {
				if known[l.from[0]] && known[l.from[1]] && known[l.to[0]] && known[l.to[1]] {
					p, q := l.ends(func(j int) vec3 { return points[j] })
					sums[turn] += min(math.Abs(p.distance(q)-body[l.segment])*scale, sideCap)
					counts[turn]++
				}
			}
		}
	}
	if counts[0] < 12 || counts[1] < 12 {
		return 0, 0, 0
	}
	return sums[0] / float64(counts[0]), sums[1] / float64(counts[1]), n
}

// oneSubject drops stretches in which the detector had jumped to another
// person: nobody crosses an eighth of the picture between two frames.
func (v *view) oneSubject() {
	n := len(v.times)
	middle := make([][2]float64, n)
	seen := make([]bool, n)
	var xs, ys []float64
	for k := range n {
		xs, ys = xs[:0], ys[:0]
		for j, c := range v.conf[k] {
			if c > 0 {
				xs, ys = append(xs, v.xy[k][j][0]), append(ys, v.xy[k][j][1])
			}
		}
		if seen[k] = len(xs) >= 6; seen[k] {
			middle[k] = [2]float64{median(xs), median(ys)}
		}
	}
	type run struct{ from, to, size int } // first and last seen frame
	var runs []run
	near := func(a, b int) bool {
		allowed := imageUnit/8 + 1500*max(v.times[b]-v.times[a]-1.0/15, 0)
		return math.Hypot(middle[a][0]-middle[b][0], middle[a][1]-middle[b][1]) < allowed
	}
	for k := range n {
		if !seen[k] {
			continue
		}
		if last := len(runs) - 1; last >= 0 && near(runs[last].to, k) {
			runs[last].to = k
			runs[last].size++
		} else {
			runs = append(runs, run{k, k, 1})
		}
	}
	if len(runs) < 2 {
		return
	}
	keep, longest := make([]bool, len(runs)), 0
	for i, r := range runs {
		if r.size > runs[longest].size {
			longest = i
		}
	}
	keep[longest] = true
	for i, last := longest+1, longest; i < len(runs); i++ {
		if near(runs[last].to, runs[i].from) {
			keep[i], last = true, i
		}
	}
	for i, next := longest-1, longest; i >= 0; i-- {
		if near(runs[i].to, runs[next].from) {
			keep[i], next = true, i
		}
	}
	for i, r := range runs {
		if !keep[i] {
			for k := r.from; k <= r.to; k++ {
				v.conf[k], v.xy[k] = [Joints]float64{}, [Joints][2]float64{}
			}
		}
	}
}
