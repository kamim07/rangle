package compare

import (
	"maps"
	"math"
	"slices"

	"github.com/Hosi121/rangle/motion"
)

// The movements are laid side by side in time by what the body does, wherever it
// stands and faces: two instants are alike when one turn about the vertical puts
// a short stretch of one movement on top of the other. A turn of its own for
// every instant would hide a pirouette, so a stretch shares one.
const (
	step     = 1.0 / 15  // seconds between the instants that are looked at
	stretch  = 2         // steps before and after an instant that belong to it
	alike    = 0.22      // metres from which on two instants speak against each other
	steep    = 2         // how many times faster or slower than the rest a part may be
	guess    = 0.2       // weight of a joint that was filled in
	detour   = alike / 2 // price in metres of leaving the common speed, per step: waiting is no likeness
	stopping = 3 * alike // and of beginning to wait: who stands still looks alike whenever that is
	waiting  = 4         // steps that one stands still while the other goes on, to call it a wait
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

// tempos are the seconds a learner takes for one second of the teacher that are
// tried when the movements do not fit at the same tempo. A path bridges what lies
// between them. Practising at a third of the speed is nothing unusual, and nor is
// a teacher who shows it slowly.
var tempos = [...]float64{1.6, 1 / 1.6, 2.5, 1 / 2.5, 4, 1.0 / 4}

// sampled is the movement at equal distances in time.
func (p *person) sampled(every float64) []pose {
	out := make([]pose, int(p.seconds()/every)+1)
	for i := range out {
		out[i] = p.when(float64(i) * every)
	}
	return out
}

// path is one stretch the movements have in common: matched instants in steps,
// rising in both movements.
type path struct {
	pairs [][2]int
	gain  float64
	mean  float64 // distance
}

func (p path) first() [2]int { return p.pairs[0] }
func (p path) last() [2]int  { return p.pairs[len(p.pairs)-1] }

// alignment is what two movements have in common, in the order of time. main is
// the stretch that says most for it.
type alignment struct {
	path         // main
	paths []path // all of them
	tempo float64
	steps [2]float64 // seconds of a step of the teacher and of the learner
	near  distances
	// What the main stretch says about the tempo, without the rests: the gain, and
	// how many seconds the learner takes for one of the teacher.
	moving, slope float64
}

// distances says for every pair of instants how far the bodies are apart.
type distances struct {
	of    []float32
	n, m  int
	still [2][]bool // whether the teacher and the learner stand still at each of their instants
}

func distancesOf(p, q []pose) distances {
	d := distances{of: make([]float32, len(p)*len(q)), n: len(p), m: len(q)}
	// Along a diagonal both go on together, so only the overlaps of one stretch
	// have to be kept.
	const long = 2*stretch + 1
	for start := 1 - d.m; start < d.n; start++ {
		var near [long]overlap
		from := max(start, 0)
		until := min(d.n, d.m+start)
		for i := from; i < until+stretch; i++ {
			near[i%long] = overlap{}
			if i < until {
				near[i%long] = lay(&p[i], &q[i-start])
			}
			if at := i - stretch; at >= from {
				var o overlap
				for k := range long {
					o.add(near[k])
				}
				d.of[at*d.m+at-start] = float32(o.distance())
			}
		}
	}
	return d
}

// What a path did last: both went on, or one of the two waited for the other.
const (
	goes = iota
	teacherGoes
	learnerGoes
	ways
)

// moves are the steps of a path in which both go on: by one, or one of them by two.
var moves = [...][2]int{{1, 1}, {2, 1}, {1, 2}}

// best finds the longest common stretch from one pair of instants to another: the
// path on which likeness outweighs unlikeness most. It may begin and end
// anywhere, so seconds before and after that only one movement has do not matter.
func (d *distances) best(from, to [2]int) path {
	n, m := to[0]-from[0], to[1]-from[1]
	if n < 1 || m < 1 {
		return path{}
	}
	// The gain up to every pair for each last step, and which step and last step
	// before it lead there: 0 is the beginning.
	var gain [ways][]float32
	var way [ways][]int8
	for w := range ways {
		gain[w], way[w] = make([]float32, n*m), make([]int8, n*m)
	}
	const never = -1e9
	end := 0
	for i := range n {
		row := d.of[(from[0]+i)*d.m+from[1]:]
		for j := range m {
			at := i*m + j
			here := float32(max(alike-float64(row[j]), -alike))
			both := here
			if d.still[0][from[0]+i] != d.still[1][from[1]+j] {
				both -= detour // to move a little is not like standing still
			}
			gain[goes][at] = max(both, 0)
			for k, move := range moves {
				if i < move[0] || j < move[1] {
					continue
				}
				price := both*float32(move[0]+move[1])/2 - float32(k&1|k>>1)*detour
				for w := range ways {
					if total := gain[w][at-move[0]*m-move[1]] + price; total > gain[goes][at] {
						gain[goes][at], way[goes][at] = total, int8(1+k*ways+w)
					}
				}
			}
			for w := teacherGoes; w <= learnerGoes; w++ {
				gain[w][at] = never
				before := at - m
				if w == learnerGoes {
					before = at - 1
				}
				if w == teacherGoes && i == 0 || w == learnerGoes && j == 0 {
					continue
				}
				// Whoever passes a rest while the other one waits does nothing that the
				// other one could be like or unlike. Only to begin a wait has its price, or
				// a path would skip rests wherever that makes it a little more alike.
				price := here/2 - detour
				if w == teacherGoes && d.still[0][from[0]+i] || w == learnerGoes && d.still[1][from[1]+j] {
					price = 0
				}
				for last := range ways {
					total := gain[last][before] + price
					if last != w {
						total -= stopping
					}
					if total > gain[w][at] {
						gain[w][at], way[w][at] = total, int8(1+last)
					}
				}
			}
			if gain[goes][at] > gain[goes][end] {
				end = at
			}
		}
	}
	out := path{gain: float64(gain[goes][end])}
	for at, w := end, goes; ; {
		pair := [2]int{from[0] + at/m, from[1] + at%m}
		out.pairs = append(out.pairs, pair)
		out.mean += float64(d.of[pair[0]*d.m+pair[1]])
		step := int(way[w][at]) - 1
		if step < 0 {
			break
		}
		switch w {
		case goes:
			at -= moves[step/ways][0]*m + moves[step/ways][1]
		case teacherGoes:
			at -= m
		case learnerGoes:
			at--
		}
		w = step % ways
	}
	slices.Reverse(out.pairs)
	out.mean /= float64(len(out.pairs))
	return out
}

// again looks for more that is common before and after a stretch that was found:
// somebody who did something else in between comes back to the same movement.
func (d *distances) again(found path, from, to [2]int, deeper int) []path {
	out := []path{found}
	if deeper == 0 {
		return out
	}
	first, last := found.first(), found.last()
	if p := d.best(from, first); p.enough() {
		out = append(d.again(p, from, first, deeper-1), out...)
	}
	last[0], last[1] = last[0]+1, last[1]+1
	if p := d.best(last, to); p.enough() {
		out = append(out, d.again(p, last, to, deeper-1)...)
	}
	return out
}

const (
	returns = 1.5  // seconds that have to be alike again to say that both came back
	surely  = 0.10 // metres between matched poses there, at most
	folds   = 3    // how often a rest is looked through again
)

func (p path) enough() bool {
	if len(p.pairs) == 0 || p.mean > surely {
		return false
	}
	first, last := p.first(), p.last()
	return float64(min(last[0]-first[0], last[1]-first[1]))*step >= returns
}

// align lays the movements side by side for a learner who takes tempo seconds for
// one of the teacher. The steps of the slower one are longer.
func align(a, b *person, tempo float64) alignment {
	out := alignment{tempo: tempo, steps: [2]float64{step * max(1/tempo, 1), step * max(tempo, 1)}}
	d := distancesOf(a.sampled(out.steps[0]), b.sampled(out.steps[1]))
	for i := range d.n {
		d.still[0] = append(d.still[0], a.still(float64(i)*out.steps[0]))
	}
	for i := range d.m {
		d.still[1] = append(d.still[1], b.still(float64(i)*out.steps[1]))
	}
	out.near, out.path = d, d.best([2]int{}, [2]int{d.n, d.m})
	out.paths = d.again(out.path, [2]int{}, [2]int{d.n, d.m}, folds)
	var way [2]int
	for i := 1; i < len(out.pairs); i++ {
		if out.idle(i, d.still) {
			continue
		}
		pair, before := out.pairs[i], out.pairs[i-1]
		mine, theirs := pair[0]-before[0], pair[1]-before[1]
		way[0], way[1] = way[0]+mine, way[1]+theirs
		out.moving += max(alike-float64(d.of[pair[0]*d.m+pair[1]]), -alike) * float64(mine+theirs) / 2
		if mine != theirs {
			out.moving -= detour
		}
	}
	out.slope = float64(max(way[1], 1)) * out.steps[1] / (float64(max(way[0], 1)) * out.steps[0])
	return out
}

// steps both movements have, at most.
func (a alignment) shorter(p, q *person) float64 {
	return min(p.seconds()/a.steps[0], q.seconds()/a.steps[1])
}

// common is how many steps the main stretch has in both movements.
func (a alignment) common() float64 {
	first, last := a.first(), a.last()
	return float64(min(last[0]-first[0], last[1]-first[1]))
}

// comparable tells whether enough of the movements is alike.
func (a alignment) comparable(p, q *person) bool {
	return a.mean < sameKind && a.common()*step >= max(shortest*0.8, commonPart*a.shorter(p, q)*step)
}

const (
	sameKind   = 0.14 // metres between matched poses on average
	commonPart = 0.33 // of the shorter movement
	mirrorGain = 1.25 // how much more alike the mirror image has to be
	tempoGain  = 1.10 // up to which two tempos make the movements about as alike
	shortest   = 1.0  // seconds
	longest    = 60.5 // seconds, more than any phone records
	fewest     = 10   // poses per second
)

// atBestTempo tries other tempos unless the movements fit well as they are. It
// takes the one that makes them most alike, or one that makes them about as alike
// and is closer to how fast that path really goes. Poses that are held fit at
// every tempo, so only the movement between them counts: whoever holds them for
// half as long is not twice as fast.
func atBestTempo(a, b *person) alignment {
	out := align(a, b, 1)
	if out.mean < surely && out.common() >= whole*max(a.seconds(), b.seconds())/step {
		return out
	}
	tried := map[float64]float64{1: out.moving}
	try := func(tempo float64) {
		other := align(a, b, tempo)
		if tried[tempo] = other.moving; other.moving > out.moving {
			out = other
		}
	}
	for _, tempo := range tempos {
		try(tempo)
	}
	// Whoever does everything evenly slower, rests as well, is just as much slower
	// from the beginning to the end.
	first, last := out.first(), out.last()
	if even := float64(last[1]-first[1]) * out.steps[1] / max(float64(last[0]-first[0])*out.steps[0], step); even > tempos[5] && even < tempos[4] {
		try(even)
	}
	off := func(tempo float64) float64 { return math.Abs(math.Log(out.slope / tempo)) }
	closest := out.tempo
	for _, tempo := range slices.Sorted(maps.Keys(tried)) {
		if tried[tempo] > out.moving/tempoGain && off(tempo) < off(closest) {
			closest = tempo
		}
	}
	if closest != out.tempo {
		return align(a, b, closest)
	}
	return out
}

// pathOf lays the movements side by side if that can be done.
func pathOf(a, b *person) (alignment, error) {
	rough := atBestTempo(a, b)
	if rough.comparable(a, b) {
		if other := align(a, b.opposite(), rough.tempo); other.gain <= mirrorGain*rough.gain || !other.comparable(a, b) {
			return rough, nil
		}
		return rough, problem("mirrored")
	}
	if other := atBestTempo(a, b.opposite()); other.gain > mirrorGain*rough.gain && other.comparable(a, b) {
		return rough, problem("mirrored")
	}
	return rough, problem("other_movement")
}

// stretches cuts the paths where one of the two waits. Between the cuts both move.
func (a alignment) stretches() [][][2]int {
	var out [][][2]int
	for _, p := range a.paths {
		out = append(out, p.gathered(a.near.still).stretches()...)
	}
	return out
}

func (p path) stretches() [][][2]int {
	waits := func(i int) int { // 1 for the teacher, 2 for the learner
		for side := range 2 {
			if i > 0 && i < len(p.pairs) && p.pairs[i][side] == p.pairs[i-1][side] {
				return side + 1
			}
		}
		return 0
	}
	var out [][][2]int
	from, since := 0, 0
	for i := 1; i <= len(p.pairs); i++ {
		if waits(i) == waits(i-1) && i < len(p.pairs) {
			continue
		}
		if waits(i-1) != 0 && i-since >= waiting {
			out = append(out, p.pairs[from:since])
			from = i - 1
		}
		since = i
	}
	return append(out, p.pairs[from:])
}
