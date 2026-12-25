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
	step      = 1.0 / 15      // seconds between the instants that are looked at
	stretch   = 2             // steps before and after an instant that belong to it
	alike     = 0.22          // metres from which on two instants speak against each other
	steep     = 2             // how many times faster or slower than the rest a part may be
	guess     = 0.2           // weight of a joint that was filled in
	detour    = alike / 2     // price in metres of leaving the common speed, per step: waiting is no likeness
	stopping  = 3 * alike     // and of beginning to wait: who stands still looks alike whenever that is
	waiting   = 4             // steps that one stands still while the other goes on, to call it a wait
	nearly    = 3 * alike     // by how much less a path may gain than the best one and still be the true one, in metres
	elsewhere = 1.0           // of beginning anywhere, about half a second of what is well alike
	inTime    = elsewhere / 2 // and of going on in time while nothing is alike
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
var tempos = [...]float64{1.6, 1 / 1.6, 2.5, 1 / 2.5, longestTime, 1 / longestTime}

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
	mean  float64 // distance, at most alike
	gain  float64 // the likeness while somebody moves: rests are alike at every tempo
}

func (p path) first() [2]int { return p.pairs[0] }
func (p path) last() [2]int  { return p.pairs[len(p.pairs)-1] }

// steps is how many a stretch has in both movements.
func (p path) steps() float64 {
	first, last := p.first(), p.last()
	return float64(min(last[0]-first[0], last[1]-first[1]))
}

// alignment is what two movements have in common, in the order of time.
type alignment struct {
	paths []path
	tempo float64
	steps [2]float64 // seconds of a step of the teacher and of the learner
	near  distances
	gain  float64 // of all paths
	vague []bool  // see doubted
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

// What a path does: both go on, one of the two waits for the other, both go on in
// time but nothing is alike, or there is no path.
const (
	goes = iota
	teacherGoes
	learnerGoes
	apart
	nowhere
	ways
)

// hops are all that a path can do next: what it does and did before, by how many
// steps the teacher and the learner go on, how many that is on average, and the
// price in metres. To leave what is common and to come back to it anywhere, or in
// time, costs the same however long that takes. Whoever does a part twice or stands
// and watches does no less of the rest, and a path that went on over it would run
// into whatever is a little alike.
// Of two that are worth the same the first one is taken, so a path begins as late
// and ends as early as it can: where nobody was seen, going on costs nothing.
var hops = [...]struct {
	does, did int
	by        [2]int
	long      float32
	price     float32
}{
	{goes, nowhere, [2]int{1, 1}, 1, 0},
	{goes, goes, [2]int{1, 1}, 1, 0},
	{goes, goes, [2]int{2, 1}, 1.5, detour},
	{goes, goes, [2]int{1, 2}, 1.5, detour},
	{goes, teacherGoes, [2]int{1, 1}, 1, 0},
	{goes, learnerGoes, [2]int{1, 1}, 1, 0},
	{goes, apart, [2]int{1, 1}, 1, 0},
	{teacherGoes, teacherGoes, [2]int{1, 0}, 0.5, 0},
	{teacherGoes, goes, [2]int{1, 0}, 0.5, stopping},
	{learnerGoes, learnerGoes, [2]int{0, 1}, 0.5, 0},
	{learnerGoes, goes, [2]int{0, 1}, 0.5, stopping},
	{apart, apart, [2]int{1, 1}, 1, 0},
	{apart, goes, [2]int{1, 1}, 1, inTime},
	{nowhere, nowhere, [2]int{1, 0}, 0.5, 0},
	{nowhere, nowhere, [2]int{0, 1}, 0.5, 0},
	{nowhere, goes, [2]int{0, 0}, 0, elsewhere},
}

// chain finds what is common: the paths, in the order of time, on which likeness
// outweighs unlikeness most, if both do the same on them. They may begin and end
// anywhere, so seconds that only one movement has do not matter. until, if there is
// one, takes the gain up to the middle of every pair on which both go on.
func (d *distances) chain(until []float32) []path {
	// Row and column 0 are before the first instant. The gain up to a pair is only
	// asked for up to two rows later, the hop that led there until the end.
	n, m := d.n+1, d.m+1
	const rows, never = 3, -1e9
	gain, hop := make([]float32, rows*m*ways), make([]int8, n*m*ways) // hops count from 1
	for i := range n {
		var before [len(hops)]int
		for k, h := range hops {
			before[k] = ((i+rows-h.by[0])%rows*m-h.by[1])*ways + h.did
		}
		for j := range m {
			var worth [ways]float32
			if i > 0 && j > 0 {
				here := max(alike-d.of[(i-1)*d.m+j-1], -alike)
				mine, theirs := d.still[0][i-1], d.still[1][j-1]
				worth[goes] = here
				if mine != theirs {
					worth[goes] -= detour // to move a little is not like standing still
				}
				// Whoever passes a rest while the other one waits does nothing that the
				// other one could be like or unlike. Only to begin a wait has its price, or
				// a path would skip rests wherever that makes it a little more alike.
				if !mine {
					worth[teacherGoes] = here - 2*detour
				}
				if !theirs {
					worth[learnerGoes] = here - 2*detour
				}
			}
			now, led := gain[(i%rows*m+j)*ways:][:ways], hop[(i*m+j)*ways:][:ways]
			for w := range now {
				now[w] = never
			}
			if i == 0 || j == 0 {
				now[nowhere] = 0
				continue
			}
			for k := range hops {
				h := &hops[k]
				if i < h.by[0] || j < h.by[1] {
					continue
				}
				if total := gain[before[k]+j*ways] - h.price + worth[h.does]*h.long; total > now[h.does] {
					now[h.does], led[h.does] = total, int8(k+1)
				}
			}
			if until != nil {
				until[(i-1)*d.m+j-1] = now[goes] - worth[goes]/2
			}
		}
	}
	var out []path
	known := 0.0
	for i, j, w := n-1, m-1, nowhere; hop[(i*m+j)*ways+w] > 0; {
		h := &hops[hop[(i*m+j)*ways+w]-1]
		if w == nowhere && h.did == goes {
			out = append(out, path{})
		}
		if w != nowhere {
			p, apart := &out[len(out)-1], d.of[(i-1)*d.m+j-1]
			off := min(float64(apart), alike)
			p.pairs = append(p.pairs, [2]int{i - 1, j - 1})
			if apart != alike { // that is what distance says when somebody was not seen
				p.mean, known = p.mean+off, known+1
			}
			if mine, theirs := d.still[0][i-1], d.still[1][j-1]; !(mine && theirs || mine && h.by[1] == 0 || theirs && h.by[0] == 0) {
				p.gain += (alike - off) * float64(h.long)
				if h.by[0] != h.by[1] {
					p.gain -= detour
				}
			}
			if h.did == nowhere {
				p.mean, known = p.mean/known, 0
				slices.Reverse(p.pairs)
			}
		}
		i, j, w = i-h.by[0], j-h.by[1], h.did
	}
	slices.Reverse(out)
	return slices.DeleteFunc(out, func(p path) bool { return p.mean > sameKind })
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
	out.near, out.paths = d, d.chain(nil)
	for _, p := range out.paths {
		out.gain += p.gain - elsewhere
	}
	return out
}

// common is how many steps all paths have in both movements, and how far the
// bodies are apart on them.
func (a alignment) common() (steps, mean float64) {
	for _, p := range a.paths {
		steps, mean = steps+p.steps(), mean+p.mean*p.steps()
	}
	return steps, mean / max(steps, 1)
}

// likeness is by how much likeness outweighs unlikeness, rests as well.
func (a alignment) likeness() float64 {
	steps, mean := a.common()
	return steps * (alike - mean)
}

// comparable tells whether enough of what was seen of either is alike.
func (a alignment) comparable(p, q *person) bool {
	steps, _ := a.common()
	return steps >= max(shortest*0.8/step, commonPart*min(p.shown/a.steps[0], q.shown/a.steps[1]))
}

const (
	sameKind    = 0.14 // metres between matched poses on average
	surely      = 0.10 // and in movements that fit well as they are
	commonPart  = 0.6  // of the shorter movement; less is often alike in two different dances
	mirrorGain  = 1.25 // how much more alike the mirror image has to be
	longestTime = 4.0  // times as long as the other one that either may take
	shortest    = 1.0  // seconds
	longest     = 60.5 // seconds, more than any phone records
	fewest      = 10   // poses per second
)

// atBestTempo tries other tempos unless the movements fit well as they are, and
// takes the one in which they are most alike. Poses that are held fit at every
// tempo, so only the movement between them counts: whoever holds them for half as
// long is not twice as fast.
func atBestTempo(a, b *person) alignment {
	out := align(a, b, 1)
	if steps, mean := out.common(); mean < surely && steps >= whole*max(a.seconds(), b.seconds())/step {
		return out
	}
	try := func(tempo float64) {
		if other := align(a, b, tempo); other.gain > out.gain {
			out = other
		}
	}
	for _, tempo := range tempos {
		try(tempo)
	}
	// Whoever does everything evenly slower, rests as well, is just as much slower
	// from the beginning to the end.
	if len(out.paths) == 0 {
		return out
	}
	first, last := out.paths[0].first(), out.paths[len(out.paths)-1].last()
	try(min(max(float64(last[1]-first[1])*out.steps[1]/max(float64(last[0]-first[0])*out.steps[0], step), 1/longestTime), longestTime))
	return out
}

// doubted finds the instants of the learner that another path, which gains nearly as
// much as the best one, joins to a moment of the teacher more than partly away.
// Steps repeat, and two people never look quite alike, so likeness alone does not
// tell then which of them it was. What a path gains is what it gains until a pair
// and, on the reversed movements, from there on. Within a rest nothing is away.
func (a *alignment) doubted() []bool {
	d := &a.near
	gain, moved, out := [2][]float32{}, make([]int, d.n), make([]bool, d.m)
	for side := range gain {
		gain[side] = make([]float32, len(d.of))
		d.chain(gain[side])
		slices.Reverse(d.of)
		slices.Reverse(d.still[0])
		slices.Reverse(d.still[1])
	}
	slices.Reverse(gain[1])
	for k, more := range gain[1] {
		gain[0][k] += more
	}
	for i := 1; i < d.n; i++ {
		if moved[i] = moved[i-1]; !d.still[0][i] {
			moved[i]++
		}
	}
	enough := slices.Max(gain[0]) - nearly
	for _, p := range a.paths {
		for _, at := range p.pairs {
			for i := range d.n {
				if gain[0][i*d.m+at[1]] >= enough && math.Abs(float64(moved[i]-moved[at[0]])) > partly/step {
					out[at[1]] = true
				}
			}
		}
	}
	return out
}

// pathOf lays the movements side by side if that can be done.
func pathOf(a, b *person) (alignment, error) {
	rough, other := atBestTempo(a, b), alignment{}
	fits := rough.comparable(a, b)
	if fits {
		other = align(a, b.opposite(), rough.tempo)
	} else {
		other = atBestTempo(a, b.opposite())
	}
	// If they do not fit as they are, any mirror image that just does would win. To
	// send somebody back to dance on the other side takes one that fits well.
	_, off := other.common()
	switch {
	case (fits || off < surely) && other.likeness() > mirrorGain*rough.likeness() && other.comparable(a, b):
		return rough, problem("mirrored")
	case !fits:
		return rough, problem("other_movement")
	}
	return rough, nil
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
