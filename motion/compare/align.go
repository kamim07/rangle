package compare

import (
	"math"
	"slices"

	"github.com/Hosi121/rangle/motion"
)

// The movements are laid side by side in time by what the body does, wherever it
// stands and faces: two instants are alike when one turn about the vertical puts
// a short stretch of one movement on top of the other. A turn of its own for
// every instant would hide a pirouette, so a stretch shares one.
const (
	step    = 1.0 / 15  // seconds between the instants that are looked at
	stretch = 2         // steps before and after an instant that belong to it
	alike   = 0.22      // metres from which on two instants speak against each other
	steep   = 2         // how many times faster or slower a part may be
	guess   = 0.2       // weight of a joint that was filled in
	detour  = alike / 2 // price in metres of leaving the common speed, per step: waiting is no likeness
	waiting = 4         // steps that one stands still while the other goes on, to call it a wait
)

// outline are the joints every detector knows.
var outline = [...]int{motion.Head, motion.LeftShoulder, motion.RightShoulder, motion.LeftElbow, motion.RightElbow, motion.LeftWrist, motion.RightWrist,
	motion.LeftHip, motion.RightHip, motion.LeftKnee, motion.RightKnee, motion.LeftAnkle, motion.RightAnkle}

// overlap says how one pose lies on the other as sums from which the best turn
// and the distance left after it follow.
type overlap struct{ cos, sin, square, weight float32 }

func (o *overlap) add(p overlap) {
	o.cos, o.sin, o.square, o.weight = o.cos+p.cos, o.sin+p.sin, o.square+p.square, o.weight+p.weight
}

func (o overlap) distance() float64 {
	if o.weight < stretch*float32(len(outline))/2 {
		return alike // too little is known to speak for or against
	}
	return math.Sqrt(max(float64(o.square)-2*math.Hypot(float64(o.cos), float64(o.sin)), 0) / float64(o.weight))
}

func lay(a, b *pose) overlap {
	var o overlap
	for _, j := range outline {
		if a.state[j] == motion.Missing || b.state[j] == motion.Missing {
			continue
		}
		w := 1.0
		if !both(a, b, j) {
			w = guess
		}
		p, q := &a.at[j], &b.at[j]
		up := p[2] - q[2]
		o.cos += float32(w * (q[0]*p[0] + q[1]*p[1]))
		o.sin += float32(w * (q[0]*p[1] - q[1]*p[0]))
		o.square += float32(w * (p[0]*p[0] + p[1]*p[1] + q[0]*q[0] + q[1]*q[1] + up*up))
		o.weight += float32(w)
	}
	return o
}

// alignment lists matched instants in steps, rising in both movements.
type alignment struct {
	pairs [][2]int
	gain  float64
	mean  float64 // distance
}

// align finds the longest common stretch: the path on which likeness outweighs
// unlikeness most. It may begin and end anywhere, so seconds before and after
// that only one movement has do not matter.
func align(a, b *person) alignment {
	sample := func(p *person) []pose {
		out := make([]pose, int(p.seconds()/step)+1)
		for i := range out {
			out[i] = p.when(float64(i) * step)
		}
		return out
	}
	p, q := sample(a), sample(b)
	n, m := len(p), len(q)
	laid := make([]overlap, n*m)
	for i := range p {
		for j := range q {
			laid[i*m+j] = lay(&p[i], &q[j])
		}
	}
	distance := make([]float32, n*m)
	for i := range n {
		for j := range m {
			var o overlap
			for k := -stretch; k <= stretch; k++ {
				if i+k >= 0 && i+k < n && j+k >= 0 && j+k < m {
					o.add(laid[(i+k)*m+j+k])
				}
			}
			distance[i*m+j] = float32(o.distance())
		}
	}
	best, from := make([]float32, n*m), make([]int8, n*m)
	end := 0
	for i := range n {
		for j := range m {
			at := i*m + j
			here := float32(max(alike-float64(distance[at]), -alike))
			best[at] = max(here, 0)
			for way := range moves {
				di, dj := moves[way][0], moves[way][1]
				if i < di || j < dj {
					continue
				}
				if total := best[at-di*m-dj] + here*float32(di+dj)/2 - float32(max(di-dj, dj-di))*detour; total > best[at] {
					best[at], from[at] = total, int8(way+1)
				}
			}
			if best[at] > best[end] {
				end = at
			}
		}
	}
	out := alignment{gain: float64(best[end])}
	for at := end; ; {
		out.pairs = append(out.pairs, [2]int{at / m, at % m})
		out.mean += float64(distance[at])
		if from[at] == 0 {
			break
		}
		way := moves[from[at]-1]
		at -= way[0]*m + way[1]
	}
	slices.Reverse(out.pairs)
	out.mean /= float64(len(out.pairs))
	return out
}

// comparable tells whether enough of the movements is alike.
func (a alignment) comparable(p, q *person) bool {
	first, last := a.pairs[0], a.pairs[len(a.pairs)-1]
	common := float64(min(last[0]-first[0], last[1]-first[1])) * step
	return a.mean < sameKind && common >= max(shortest*0.8, commonPart*min(p.seconds(), q.seconds()))
}

const (
	sameKind   = 0.14 // metres between matched poses on average
	commonPart = 0.33 // of the shorter movement
	mirrorGain = 1.25 // how much more alike the mirror image has to be
	shortest   = 1.0  // seconds
	fewest     = 10   // poses per second
)

// moves are the steps of a path: both go on by one, or one of them by two, or
// one waits.
var moves = [...][2]int{{1, 1}, {2, 1}, {1, 2}, {1, 0}, {0, 1}}

// stretches cuts the path where one of the two waits. Between the cuts both move.
func (a alignment) stretches() [][][2]int {
	waits := func(i int) int { // 1 for the teacher, 2 for the learner
		for side := range 2 {
			if i > 0 && i < len(a.pairs) && a.pairs[i][side] == a.pairs[i-1][side] {
				return side + 1
			}
		}
		return 0
	}
	var out [][][2]int
	from, since := 0, 0
	for i := 1; i <= len(a.pairs); i++ {
		if waits(i) == waits(i-1) && i < len(a.pairs) {
			continue
		}
		if waits(i-1) != 0 && i-since >= waiting {
			out = append(out, a.pairs[from:since])
			from = i - 1
		}
		since = i
	}
	return append(out, a.pairs[from:])
}
