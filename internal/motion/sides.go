package motion

import "math"

// Pose detectors sometimes exchange left and right, for a few frames or for
// most of a take, typically when a person leans or turns away. Within one
// picture nothing looks wrong, but the phones then contradict each other.
//
// Two facts undo it. A real limb moves smoothly, so an exchange shows as a jump
// of every pair at once (followSides). Once the places of the phones are known,
// they vote on the stretches that smoothness could not decide (settleSides).

// halves are followed separately: a detector that confuses the legs in a side
// view often still has the arms right.
var halves = [2][][2]int{
	{{LeftShoulder, RightShoulder}, {LeftElbow, RightElbow}, {LeftWrist, RightWrist}, {LeftHand, RightHand}},
	{{LeftHip, RightHip}, {LeftKnee, RightKnee}, {LeftAnkle, RightAnkle}, {LeftHeel, RightHeel}, {LeftToe, RightToe}},
}

const (
	sideKnee     = 60.0 // image units; a single joint cannot argue louder than this
	sideChange   = 3.0  // image units; an exchange needs at least this much evidence
	sidePrior    = 0.02 // image units per frame; prefers the labels as they came
	sideCertain  = 8.0  // image units; below this an exchange may go unnoticed
	sideMinority = 0.20 // share of exchanged frames above which the majority proves little
)

// stretch is a run of frames within which sides cannot have been exchanged
// unnoticed. hold is what it costs, in image units, to exchange the stretch
// against its neighbours.
type stretch struct {
	from, to int
	hold     float64
}

// exchange swaps the two sides of one body half in frames [from, to).
func (v *view) exchange(half, from, to int) {
	for k := from; k < to; k++ {
		for _, p := range halves[half] {
			v.xy[k][p[0]], v.xy[k][p[1]] = v.xy[k][p[1]], v.xy[k][p[0]]
			v.conf[k][p[0]], v.conf[k][p[1]] = v.conf[k][p[1]], v.conf[k][p[0]]
		}
	}
}

// sideCost says how badly frame k continues the two frames before it when
// their sides are exchanged relative to frame k as told by back1 and back2.
func (v *view) sideCost(half, k int, back1, back2 int) float64 {
	step := v.times[k] - v.times[k-1]
	if step > maxFrameHole {
		return 0
	}
	second := k >= 2 && v.times[k-1]-v.times[k-2] <= maxFrameHole
	total := 0.0
	for _, p := range halves[half] {
		if v.conf[k][p[0]]*v.conf[k][p[1]]*v.conf[k-1][p[0]]*v.conf[k-1][p[1]] == 0 {
			continue
		}
		moving := second && v.conf[k-2][p[0]]*v.conf[k-2][p[1]] != 0
		for side := range 2 {
			now, before := v.xy[k][p[side]], v.xy[k-1][p[side^back1]]
			dx, dy := now[0]-before[0], now[1]-before[1]
			if moving {
				// Fast legs cross within one frame; only their speed tells that
				// this was a step and not an exchange.
				earlier, r := v.xy[k-2][p[side^back2]], step/(v.times[k-1]-v.times[k-2])
				dx -= (before[0] - earlier[0]) * r
				dy -= (before[1] - earlier[1]) * r
			}
			d := math.Hypot(dx, dy)
			total += d / (1 + d/sideKnee)
		}
	}
	return total / float64(len(halves[half]))
}

// followSides makes the sides of a view consistent over time and notes where
// that was not certain.
func (v *view) followSides() {
	n := len(v.times)
	for half := range halves {
		// State = 2*label(k-1) + label(k). Forward and backward sums give, for
		// every step, the best explanation with and without an exchange there.
		ahead, behind := make([][4]float64, n), make([][4]float64, n)
		cost := make([][2][2]float64, n) // [back1][back2] relative to frame k
		for k := 1; k < n; k++ {
			for b1 := range 2 {
				for b2 := range 2 {
					cost[k][b1][b2] = v.sideCost(half, k, b1, b2)
				}
			}
		}
		change := func(k int) float64 {
			if v.times[k]-v.times[k-1] > maxFrameHole {
				return 0
			}
			return sideChange
		}
		enter := func(k, before, last, now int) float64 {
			c := cost[k][last^now][before^now] + sidePrior*float64(now)
			if last != now {
				c += change(k)
			}
			return c
		}
		for s := range 4 {
			last, now := s>>1, s&1
			ahead[1][s] = enter(1, last, last, now) + sidePrior*float64(last)
		}
		for k := 2; k < n; k++ {
			for s := range 4 {
				last, now := s>>1, s&1
				ahead[k][s] = min(ahead[k-1][last]+enter(k, 0, last, now), ahead[k-1][2+last]+enter(k, 1, last, now))
			}
		}
		for k := n - 2; k >= 1; k-- {
			for s := range 4 {
				last, now := s>>1, s&1
				behind[k][s] = min(behind[k+1][2*now]+enter(k+1, last, now, 0), behind[k+1][2*now+1]+enter(k+1, last, now, 1))
			}
		}
		label, margin := make([]int, n), make([]float64, n)
		exchanged := 0
		for k := 1; k < n; k++ {
			var total [4]float64
			best := 0
			for s := range 4 {
				total[s] = ahead[k][s] + behind[k][s]
				if total[s] < total[best] {
					best = s
				}
			}
			if k == 1 {
				label[0] = best >> 1
				exchanged += label[0]
			}
			label[k] = best & 1
			exchanged += label[k]
			margin[k] = math.Abs(min(total[0], total[3]) - min(total[1], total[2]))
		}
		for from := 0; from < n; {
			to := from + 1
			for to < n && label[to] == label[from] {
				to++
			}
			if label[from] == 1 {
				v.exchange(half, from, to)
			}
			from = to
		}
		v.uncertain[half] = float64(exchanged) > sideMinority*float64(n)

		// Cut at the least certain step of every uncertain run and at every
		// exchange that was undone.
		cuts := []int{0}
		for k := 1; k < n; {
			if margin[k] >= sideCertain && label[k] == label[k-1] {
				k++
				continue
			}
			at := k
			for ; k < n && (margin[k] < sideCertain || label[k] != label[k-1]); k++ {
				if margin[k] < margin[at] {
					at = k
				}
				if label[k] != label[k-1] && margin[k] >= sideCertain {
					at = k
					k++
					break
				}
			}
			cuts = append(cuts, at)
		}
		cuts = append(cuts, n)
		v.stretches[half] = v.stretches[half][:0]
		for i := 1; i < len(cuts); i++ {
			s := stretch{from: cuts[i-1], to: cuts[i]}
			if s.from > 0 {
				s.hold += margin[s.from]
			}
			if s.to < n {
				s.hold += margin[s.to]
			}
			if s.to > s.from {
				v.stretches[half] = append(v.stretches[half], s)
			}
		}
	}
}

const (
	sideSamples = 16
	sideCap     = 40.0 // image units, largest disagreement one joint can report
)

// settleSides exchanges every stretch that agrees with the other phones only
// the other way round. It reports how many frames changed.
func settleSides(views []*view, cameras []camera, body lengths) int {
	changed := 0
	for range 4 {
		again := false
		for c, v := range views {
			for half := range halves {
				for _, s := range v.stretches[half] {
					given, turned, frames := disagreement(views, cameras, body, c, half, s)
					if frames == 0 || turned > 0.75*given {
						continue
					}
					if gain := (given - turned) * float64(frames); gain > s.hold+2*sideCertain {
						v.exchange(half, s.from, s.to)
						changed += s.to - s.from
						again = true
					}
				}
			}
		}
		if !again {
			break
		}
	}
	return changed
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
