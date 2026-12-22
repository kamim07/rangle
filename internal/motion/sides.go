package motion

import (
	"math"
	"slices"
)

// Pose detectors sometimes exchange left and right, for a few frames or for
// most of a take, typically when a person leans or turns away. Within one
// picture nothing looks wrong, but the phones then contradict each other.
//
// Two facts undo it. A real limb moves smoothly, so an exchange shows as a jump
// of every pair at once (followSides). Once the places of the phones are known,
// all signs are weighed together (settleSides in vote.go).

// halves can be exchanged separately: a detector that confuses the legs in a
// side view often still has the arms right.
var halves = [2][][2]int{
	{{LeftShoulder, RightShoulder}, {LeftElbow, RightElbow}, {LeftWrist, RightWrist}, {LeftHand, RightHand}},
	{{LeftHip, RightHip}, {LeftKnee, RightKnee}, {LeftAnkle, RightAnkle}, {LeftHeel, RightHeel}, {LeftToe, RightToe}},
}

const (
	sideKnee     = 60.0 // image units; a single joint cannot argue louder than this
	sideChange   = 4.5  // image units at 30 pictures a second; an exchange needs at least this much evidence
	sidePrior    = 0.02 // image units per frame; prefers the labels as they came
	sideTogether = 0.25 // image units per frame; arms and legs are mostly exchanged together
	sideCertain  = 8.0  // image units; below this an exchange may go unnoticed. Less than two
	//                     changes, because one odd frame says nothing about the rest.
	sideRough    = 30.0 // image units for both sides of a pair; smooth movement costs less
	sideMinority = 0.20 // share of exchanged frames above which the majority proves little

	fastestSubject = 6000.0 // image units per second, about 12 m/s seen from 2.5 m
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
		if step := v.times[at] - v.times[a]; step <= maxFrameHole {
			// Where a limb goes is guessed from its speed. How far that is off
			// grows with the square of the time between two pictures.
			change[k] = sideChange * max(1, step*step*900)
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
		v.smooth[half] = slices.Clone(v.exchanged[half])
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

// oneSubject drops stretches in which the detector had jumped to another
// person. Raised arms move some joints far between two frames, and somebody who
// sprints past a phone all of them, but most of the body then arrives where its
// movement so far was leading.
func (v *view) oneSubject() {
	n := len(v.times)
	seen := make([]bool, n)
	for k := range n {
		joints := 0
		for _, c := range v.conf[k] {
			if c > 0 {
				joints++
			}
		}
		seen[k] = joints >= 6
	}
	// moved is how far most of the body went between two frames. Joint by joint,
	// because the middle of the visible joints also moves when others are seen.
	var xs, ys []float64
	moved := func(a, b int) (x, y float64, ok bool) {
		xs, ys = xs[:0], ys[:0]
		for j := range Joints {
			if v.conf[a][j] > 0 && v.conf[b][j] > 0 {
				xs, ys = append(xs, v.xy[b][j][0]-v.xy[a][j][0]), append(ys, v.xy[b][j][1]-v.xy[a][j][1])
			}
		}
		if len(xs) < 4 {
			return 0, 0, false
		}
		return median(xs), median(ys), true
	}
	// drift is the movement per second at frame k, looking to one side.
	drift := func(k, step int) (x, y float64) {
		o := k + step
		if o < 0 || o >= n || !seen[o] || math.Abs(v.times[k]-v.times[o]) > maxFrameHole {
			return 0, 0
		}
		x, y, _ = moved(o, k)
		dt := v.times[k] - v.times[o]
		if math.Hypot(x, y) > fastestSubject*math.Abs(dt) { // that was a jump itself
			return 0, 0
		}
		return x / dt, y / dt
	}
	near := func(a, b int) bool {
		x, y, ok := moved(a, b)
		if !ok {
			return true // nothing speaks against it
		}
		dt := v.times[b] - v.times[a]
		allowed := imageUnit/8 + 1500*max(dt-1.0/15, 0)
		if math.Hypot(x, y) < allowed {
			return true
		}
		reach := min(dt, maxFrameHole)
		before, up := drift(a, -1)
		after, down := drift(b, 1)
		return math.Hypot(x-before*reach, y-up*reach) < allowed || math.Hypot(x-after*reach, y-down*reach) < allowed
	}
	type run struct{ from, to, size int } // first and last seen frame
	var runs []run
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
