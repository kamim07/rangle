package compare

import (
	"math"
	"slices"
	"strings"

	"github.com/Hosi121/rangle/motion"
)

// series is one thing that is compared over all matched instants.
type series struct {
	joint, measure string
	limb           string
	limit          float64 // metres or degrees, for typical conditions
	least          float64 // no smaller difference is ever shown
	settling       float64 // power by which a longer window lowers the limit
	value          []vec   // learner minus teacher; what is not a direction uses the first entry
	known          []bool
	speed          []float64 // of the faster of the two, metres per second
	loose          []float64 // by how much the limit grows at each instant, nil for not at all
}

// How large a difference has to be before it can be told from an error. The
// numbers follow from pairs of movements that were computed from the same
// performance as seen by other phones, so that every difference in them is an
// error (docs/motion-compare.md, go test -compare.dancers).
const (
	quickly     = 0.5   // power by which a longer window lowers the limit of a height
	slowly      = 0.35  // and of everything else, whose errors last longer
	fast        = 5.0   // metres per second at which the limit doubles
	usual       = 0.045 // metres of person.error up to which the table holds, a claim of 54 mm
	enoughTime  = 10.0  // seconds of matched movement up to which it holds
	lengthening = 0.25  // power by which longer recordings raise the limit
	broken      = 4.0   // growth of the limit when a joint was not measured at all around
	around      = 0.25  // seconds before and after a window that count for it
	covered     = 0.7   // share of a window in which a joint has to be measured
	nearby      = 2.0   // seconds before and after from which the floor is taken
	standing    = 0.25  // metres above the floor of its own recording that a foot may be to stand on it
)

var windows = [...]float64{0.3, 0.6, 1.2} // seconds over which a difference is averaged

// base are the limits for a joint that both saw without a break and that hardly
// moves, over the shortest window: metres, and degrees for a bend of 45. Every one
// is passed by about the same share of comparisons. Hands and feet, head and nose
// were hardly ever measured in those recordings. They take the limits of wrist,
// ankle and shoulder, enlarged as far as the errors of artificial athletes and of a
// laboratory recording are larger there.
type base struct{ height, place, degrees float64 }

var limits = map[string]base{
	"head": {0.12, 0.29, 0}, "nose": {0.20, 0.29, 0}, "shoulder": {0.092, 0.23, 0},
	"elbow": {0.08, 0.30, 64}, "wrist": {0.113, 0.33, 0}, "hand": {0.14, 0.34, 0},
	"knee": {0.134, 0.253, 28}, "ankle": {0.132, 0.275, 0}, "heel": {0.132, 0.30, 0}, "toe": {0.132, 0.30, 0},
	"hips": {0.096, 0.172, 28},
}

// No smaller difference is shown however long it lasts. This is a margin, not a
// measurement: the pairs above share the person and the detector, so they cannot
// show how differently a detector sees two people. Two people of different build
// who touch the same place of their own body also differ by some centimetres on
// the standard body.
const (
	leastPlace = 0.05
	leastBend  = 10.0
)

// differences lists what is compared: the joints as seen from the hips, the legs
// by their height above the floor, the bend of elbows and knees, and what the
// view from the hips leaves out.
func differences(found []match) []series {
	n := len(found)
	dt := found[1].at - found[0].at
	floor, level := floorGaps(found, dt)
	heading := headings(found, dt)
	// Where a wait begins and ends is only known to a step. Within a rest of both
	// that does not matter: a pose that is held can be compared at any moment.
	settled := slices.Repeat([]bool{true}, n)
	for i := 1; i < n; i++ {
		if found[i].fresh && !(found[i].rest && found[i-1].rest) {
			reach := int(math.Round(2 * step / dt))
			for k := max(i-reach, 0); k < min(i+reach, n); k++ {
				settled[k] = false
			}
		}
	}
	whole := speeds(found, func(p *pose) (vec, bool) { return p.hips, p.here() })
	var all []series
	add := func(joint, measure, limb string, limit, least float64, speed []float64, value func(m *match, i int) (vec, bool)) {
		s := series{joint: joint, measure: measure, limb: limb, limit: limit, least: least, settling: slowly, value: make([]vec, n), known: make([]bool, n), speed: speed}
		if measure == "height" {
			s.settling = quickly
		}
		for i := range found {
			s.value[i], s.known[i] = value(&found[i], i)
			s.known[i] = s.known[i] && settled[i]
		}
		all = append(all, s)
	}
	for j, name := range motion.JointNames {
		if j == motion.LeftHip || j == motion.RightHip {
			continue
		}
		side, part, paired := strings.Cut(name, "_")
		if !paired {
			part = name
		}
		limb := limbs[part]
		if strings.HasPrefix(limb, "_") {
			limb = side + limb
		}
		out := 1.0 // to the left, for joints of the right side to the right
		if side == "right" {
			out = -1
		}
		leg := j >= motion.LeftKnee
		limit, speed := limits[part], speeds(found, func(p *pose) (vec, bool) { return p.at[j], p.state[j] != motion.Missing })
		upwards := speed
		if leg { // whose height is not measured from the hips, so it moves with them
			upwards = make([]float64, n)
			for i := range upwards {
				upwards[i] = max(speed[i], whole[i])
			}
		}
		add(name, "height", limb, limit.height, leastPlace, upwards, func(m *match, i int) (vec, bool) {
			gap := m.b.at[j][2] - m.a.at[j][2]
			if leg {
				gap += m.b.hips[2] - m.a.hips[2] - floor[i]
			}
			return vec{gap}, both(&m.a, &m.b, j) && (level || !leg)
		})
		add(name, "place", limb, limit.place, leastPlace, speed, func(m *match, i int) (vec, bool) {
			gap := m.b.at[j].sub(m.a.at[j]).turned(-heading[i][0], heading[i][1])
			return vec{gap[0], out * gap[1]}, both(&m.a, &m.b, j)
		})
		if limit.degrees > 0 {
			loose := make([]float64, n)
			add(name, "bend", limb, limit.degrees, leastBend, speeds(found, func(p *pose) (vec, bool) { return p.at[j+2], p.state[j+2] != motion.Missing }), func(m *match, i int) (vec, bool) {
				upper, a, b := j-2, bend(&m.a, j), bend(&m.b, j)
				loose[i] = looseness(a, b)
				return vec{b - a}, both(&m.a, &m.b, upper) && both(&m.a, &m.b, j) && both(&m.a, &m.b, j+2)
			})
			all[len(all)-1].loose = loose
		}
	}
	hips := func(m *match) bool { return both(&m.a, &m.b, motion.LeftHip) && both(&m.a, &m.b, motion.RightHip) }
	add("hips", "height", "body", limits["hips"].height, leastPlace, whole, func(m *match, i int) (vec, bool) {
		return vec{m.b.hips[2] - m.a.hips[2] - floor[i]}, level && hips(m)
	})
	turn, shift := common(found)
	sin, cos := math.Sincos(turn)
	add("hips", "place", "body", limits["hips"].place, leastPlace, whole, func(m *match, i int) (vec, bool) {
		gap := m.b.hips.turned(sin, cos).add(shift).sub(m.a.hips).turned(-heading[i][0], heading[i][1])
		return vec{gap[0], gap[1]}, hips(m)
	})
	add("hips", "turn", "body", limits["hips"].degrees, leastBend, whole, func(m *match, _ int) (vec, bool) {
		// The learner was turned by m.turn to face like the teacher, so it had
		// turned that much less.
		return vec{math.Remainder(turn-m.turn, 2*math.Pi) * 180 / math.Pi}, hips(m)
	})
	return all
}

var limbs = map[string]string{"head": "trunk", "nose": "trunk", "shoulder": "trunk", "elbow": "_arm", "wrist": "_arm", "hand": "_arm",
	"knee": "_leg", "ankle": "_leg", "heel": "_leg", "toe": "_leg"}

// floorGaps are how much higher the floor of the learner was found to be, and
// whether that can be told: the difference between the lower feet of both, in
// most of the moments nearby in which both stand. The two may stand on different
// legs, so both feet have to be seen. A floor that was found slightly tilted is
// another one at the other end.
func floorGaps(found []match, dt float64) (floor []float64, told bool) {
	gaps, feet := make([]float64, len(found)), 0
	var all []float64
	for i := range found {
		m := &found[i]
		lowA, lowB, seen := math.Inf(1), math.Inf(1), [2]bool{}
		for j := motion.LeftAnkle; j < motion.Joints; j++ {
			if both(&m.a, &m.b, j) {
				lowA, lowB, seen[j&1] = min(lowA, m.a.at[j][2]+m.a.hips[2]), min(lowB, m.b.at[j][2]+m.b.hips[2]), true
			}
		}
		gaps[i] = math.NaN()
		if seen[0] && seen[1] {
			feet++
			if max(lowA, lowB) < standing {
				gaps[i] = lowB - lowA
				all = append(all, gaps[i])
			}
		}
	}
	reach := int(nearby / dt)
	usual := median(all)
	out := make([]float64, len(found))
	var part []float64
	for i := range found {
		part = part[:0]
		for _, gap := range gaps[max(i-reach, 0):min(i+reach+1, len(gaps))] {
			if !math.IsNaN(gap) {
				part = append(part, gap)
			}
		}
		if out[i] = usual; len(part) > 0 {
			out[i] = median(part)
		}
	}
	return out, 2*len(all) > feet // else one of the floors was found wrongly
}

// headings are sine and cosine of the way the teacher faces, taken from hips and
// shoulders and steadied over a moment.
func headings(found []match, dt float64) [][2]float64 {
	reach := int(math.Round(0.2 / dt))
	raw := make([][2]float64, len(found))
	for i := range found {
		p := &found[i].a
		across := p.at[motion.LeftHip].sub(p.at[motion.RightHip])
		if p.state[motion.LeftShoulder] != motion.Missing && p.state[motion.RightShoulder] != motion.Missing {
			across = across.add(p.at[motion.LeftShoulder].sub(p.at[motion.RightShoulder]))
		}
		raw[i] = [2]float64{-across[0], across[1]} // forward is across turned by 90 degrees
	}
	out := make([][2]float64, len(found))
	last := [2]float64{0, 1}
	for i := range found {
		var s [2]float64
		for k := max(i-reach, 0); k <= min(i+reach, len(found)-1); k++ {
			s[0], s[1] = s[0]+raw[k][0], s[1]+raw[k][1]
		}
		if size := math.Hypot(s[0], s[1]); size > 0.05 {
			last = [2]float64{s[0] / size, s[1] / size}
		}
		out[i] = last
	}
	return out
}

// common is the one turn and shift that lays the learner's way over the floor on
// the teacher's for most of the time.
func common(found []match) (turn float64, shift vec) {
	sin, cos := 0.0, 0.0
	for i := range found {
		s, c := math.Sincos(found[i].turn)
		sin, cos = sin+s, cos+c
	}
	turn = math.Atan2(sin, cos)
	off := make([]float64, 0, len(found))
	for i := range found {
		off = append(off, math.Remainder(found[i].turn-turn, 2*math.Pi))
	}
	turn += median(off)
	sin, cos = math.Sincos(turn)
	for k := range 2 {
		off = off[:0]
		for i := range found {
			if m := &found[i]; m.a.here() && m.b.here() {
				off = append(off, m.a.hips[k]-m.b.hips.turned(sin, cos)[k])
			}
		}
		shift[k] = median(off)
	}
	return turn, shift
}

// bend is how far elbow or knee is away from straight, in degrees.
func bend(p *pose, j int) float64 {
	u, v := p.at[j].sub(p.at[j-2]), p.at[j+2].sub(p.at[j])
	return math.Acos(min(max(u.dot(v)/max(u.norm()*v.norm(), 1e-9), -1), 1)) * 180 / math.Pi
}

// looseness is by how much a bend is known worse than one of 45 degrees. A limb
// that is a bit too short in the measurement looks bent, and most of all when it
// is nearly straight: its length changes with the sine of half the bend.
func looseness(a, b float64) float64 {
	half := func(degrees float64) float64 { return math.Sin(degrees / 2 * math.Pi / 180) }
	return half(45) / max(half((a+b)/2), half(30))
}

// speeds of a place on the body, of whoever is faster.
func speeds(found []match, place func(p *pose) (vec, bool)) []float64 {
	out := make([]float64, len(found))
	dt := found[1].at - found[0].at
	speed := func(p, q *pose, seconds float64) float64 {
		from, known := place(p)
		to, too := place(q)
		if !known || !too {
			return 0
		}
		return to.sub(from).norm() / seconds
	}
	for i := 1; i < len(found)-1; i++ {
		p, q := &found[i-1], &found[i+1]
		out[i] = max(speed(&p.a, &q.a, 2*dt), speed(&p.b, &q.b, max(q.time-p.time, dt/4)))
	}
	return out
}

// strictness is by how much the limits are larger than those of the table: for
// recordings that claim larger errors, for longer ones, and for a learner who does
// it faster, because a window of the teacher's time is a shorter one then. The
// error of a difference is that of both recordings together.
func strictness(a, b *person, found []match, tempo float64) float64 {
	claimed := math.Hypot(max(a.error/usual, 1), max(b.error/usual, 1)) / math.Sqrt2
	return claimed * growth(found) * math.Pow(max(1/tempo, 1), slowly)
}

// growth makes up for the length. Every second is another chance to be wrong. The
// share of comparisons with an error above the limits falls with about the fourth
// power of the limits, so limits that grow with the fourth root of the time keep it
// the same.
func growth(found []match) float64 {
	seconds := found[len(found)-1].at - found[0].at
	return math.Pow(max(seconds, enoughTime)/enoughTime, lengthening)
}

// judged is a series averaged over one window around every instant.
type judged struct {
	size  []vec
	limit []float64 // infinite where nothing can be told
	ratio []float64
}

// judge averages the known part of a series around every instant and works out
// the limit for it. scale is by how much both recordings enlarge it.
func (s *series) judge(known []bool, seconds, dt, scale float64) judged {
	n := len(s.value)
	half := halfOf(seconds, dt)
	margin := int(math.Round(around / dt))
	out := judged{make([]vec, n), make([]float64, n), make([]float64, n)}
	base := s.limit * math.Pow(windows[0]/seconds, s.settling) * scale
	var sum vec
	inside, near, quick, loose := 0.0, 0.0, 0.0, 0.0
	is := func(i int) bool { return i >= 0 && i < n && known[i] }
	for i := -half - margin; i < n; i++ {
		if is(i + half + margin) {
			near++
		}
		if is(i - half - margin - 1) {
			near--
		}
		if k := i + half; is(k) {
			sum, inside, quick = sum.add(s.value[k]), inside+1, quick+s.speed[k]*s.speed[k]
			if s.loose != nil {
				loose += s.loose[k]
			}
		}
		if k := i - half - 1; is(k) {
			sum, inside, quick = sum.sub(s.value[k]), inside-1, quick-s.speed[k]*s.speed[k]
			if s.loose != nil {
				loose -= s.loose[k]
			}
		}
		if i < 0 {
			continue
		}
		out.limit[i] = math.Inf(1)
		if inside < covered*float64(2*half+1) {
			continue
		}
		unseen := 1 - near/float64(2*(half+margin)+1)
		out.size[i] = sum.mul(1 / inside)
		limit := base * (1 + math.Sqrt(max(quick, 0)/inside)/fast) * (1 + broken*unseen)
		if s.loose != nil {
			limit *= loose / inside
		}
		out.limit[i] = max(limit, s.least)
		out.ratio[i] = out.size[i].norm() / out.limit[i]
	}
	return out
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[len(v)/2]
}
