package motion

import (
	"context"
	"math"
	"slices"
	"sort"
)

// Phones without a network cannot compare their clocks, and people press record
// seconds apart. The movement then has to tell which moments belong together.
//
// Seen from two places, a joint and both phones lie in one plane. At the right
// shift between two recordings, one place and heading of the second phone puts
// the joints of all moments into such planes: gravity is known, so nothing else
// is free. At a wrong shift no place does, unless the person repeats what they
// did. A repetition within the recordings shows as a second shift that fits as
// well, and then there is no answer.
//
// One in another recording does not show. Of 1254 pairs of recordings in which a
// dancer did the same steps twice, 27 fit so well that all that is asked below
// without clocks lets them pass. No limit on the movement keeps these apart, but
// any clock does. The clock of a phone that had a network some days ago is right
// to a few seconds, so recordings say what it showed (Track.ClockSigma), and only
// shifts that these clocks allow are tried.
const (
	shiftStep     = 1.0 / 30 // seconds between two shifts
	shiftInstants = 80       // moments compared for one shift
	shiftHeadings = 45
	shiftRivals   = 6    // shifts that are looked at closely
	sameShift     = 3    // steps; closer shifts are one answer
	foundSigma    = 0.01 // seconds, what the solver still has to find

	// clockReach is how many standard deviations a phone's own clock may be off.
	clockReach = 3
	// Phones that shared no moment look alike only at a shift of commonSeconds and
	// more, so clocks that would have to differ by more than clockTrust prove nothing.
	clockTrust = 4.0
	// clockTells is the widest window, in seconds, in which clocks say more than the
	// movement. A wider one leaves all shifts of two recordings.
	clockTells = 15.0

	// Shifts that leave only a second in common are compared, but not believed:
	// people repeat something for that long all the time. Of the wrong shifts that
	// look right, most leave about three seconds.
	rivalSeconds  = 1.0
	commonSeconds = 4.0
	// In sharedSeconds of them both have to see half of the body move, or all of it
	// in half the time.
	sharedSeconds = 1.5

	// A person who stands still looks the same at any time, so moments in which
	// both phones see that count for nothing. Still is who moves all joints but one
	// by less than a fifth of the size of the body in stillSteps.
	stillSteps, stillMove = 8, 0.2

	// shiftKnee is where a joint starts to lose its vote, as a share of the size
	// of the body in the picture.
	shiftKnee = 0.13

	// Of the right shifts of real dancers nine in ten cost 0.04 to 0.13. The best
	// shift of two recordings that have nothing in common typically costs 0.3, but
	// one in twenty less than 0.1, so a low cost alone proves nothing. A shift that
	// costs less than shiftFits is a repetition when others fit as well, and one
	// that costs more than shiftMost is no answer.
	shiftFits, shiftMost = 0.2, 0.3
	// shiftNoise keeps differences below the noise of the detector from counting.
	shiftNoise = 0.03
	// partClear is what counts as much as being 1.5 times worse everywhere: one part
	// of the recording may show the shift alone, a jump for example, but then has to
	// show it more clearly.
	partClear = 2.5 / 1.5

	// maxLooks bounds the time for recordings that were made to waste it. It is a
	// number and no time, so that every device gives the same answer.
	maxLooks = 1500
)

// demand is how many times worse all other shifts have to fit: least, and more
// for one that fits less well itself. People who do something twice never do it
// exactly alike, so such a shift is somewhat worse than a right one.
//
// Clocks leave few shifts and few mistakes, so demandClocks is lower. But the
// further a clock would have to be off, the less it says for a shift, and at the
// limit as much is asked as without any clock. The numbers were set with 205
// recordings of dancers, cut at random; what they do on others is in
// docs/motion-free-clocks.md.
type demand struct{ least, slope float64 }

var demandAlone, demandClocks = demand{1.5, 15}, demand{1.3, 7.5}

func (d demand) met(rival, cost float64) bool {
	return rival >= max(d.least, 0.5+d.slope*cost)
}

// square holds the products of the coordinates of a ray in the order of
// squareOf. It is zero for a joint that was not seen.
type square [6]float64

var (
	squareOf = [6][2]int{{0, 0}, {1, 1}, {2, 2}, {0, 1}, {0, 2}, {1, 2}}
	placeOf  = [3][3]int{{0, 3, 4}, {3, 1, 5}, {4, 5, 2}}
)

func squareRay(r vec3) (s square) {
	for k, p := range squareOf {
		s[k] = r[p[0]] * r[p[1]]
	}
	return s
}

// moments sums the products of the squares of two rays to the same joint. No
// more has to be known about the sightings to judge every heading, so a shift
// costs little more than reading them once.
type moments [6]square

func (m *moments) add(a, b *square, weight float64) {
	for k := range m {
		w := weight * a[k]
		for l := range b {
			m[k][l] += w * b[l]
		}
	}
}

// normals sums the squares of the normals of the planes through a joint and
// both phones, with the second phone turned by heading.
func (m *moments) normals(heading float64) mat3 {
	s, c := math.Sincos(heading)
	var r moments
	for k := range m {
		q := &m[k]
		r[k] = square{c*c*q[0] - 2*s*c*q[3] + s*s*q[1], s*s*q[0] + 2*s*c*q[3] + c*c*q[1], q[2],
			s*c*(q[0]-q[1]) + (c*c-s*s)*q[3], c*q[4] - s*q[5], s*q[4] + c*q[5]}
	}
	var n mat3
	for i := range 3 {
		p, q := (i+1)%3, (i+2)%3
		for k := i; k < 3; k++ {
			u, v := (k+1)%3, (k+2)%3
			n[3*i+k] = r[placeOf[p][u]][placeOf[q][v]] - r[placeOf[p][v]][placeOf[q][u]] - r[placeOf[q][u]][placeOf[p][v]] + r[placeOf[q][v]][placeOf[p][u]]
			n[3*k+i] = n[3*i+k]
		}
	}
	return n
}

// misfit is the share of the normals that points along the line between the
// phones, for the best such line. Without errors it is zero at the right shift.
func (m *moments) misfit(heading float64) float64 {
	n := m.normals(heading)
	return smallestValue(n) / (n[0] + n[4] + n[8])
}

// shifts holds what two recordings say about every shift from first on: the
// smallest misfit, NaN where they hardly saw the same joints, and its heading.
// The clocks of the phones allow the shifts from low to high.
type shifts struct {
	first, low, high int
	misfit, heading  []float64
}

// at is less than any misfit for a shift that the clocks do not allow. Nobody
// knows how that one fits, so the one beside it is not the best around it.
func (s *shifts) at(shift int) float64 {
	k := shift - s.first
	switch {
	case shift < s.low || shift > s.high:
		return math.Inf(-1)
	case k < 0 || k >= len(s.misfit):
		return math.NaN()
	}
	return s.misfit[k]
}

// matcher looks for the shifts between recordings. The first of a pair is always
// the one with the smaller number.
type matcher struct {
	ctx     context.Context
	views   []*view
	level   []mat3
	size    []float64          // of the body in the pictures, as an angle
	squares [][][Joints]square // per view and step
	pairs   map[[2]int]*shifts
	fits    map[[3]int]fitted // by pair and shift
	// unclocked tells to pay no attention to the clocks of the phones.
	unclocked bool
	left      int // how many more shifts may be looked at closely
}

func newMatcher(ctx context.Context, views []*view) *matcher {
	m := &matcher{ctx: ctx, views: views, pairs: map[[2]int]*shifts{}, fits: map[[3]int]fitted{}, left: maxLooks}
	for c, v := range views {
		m.level = append(m.level, levelled(v.up))
		rays, sizes := make([][Joints]vec3, int(v.end()/shiftStep)+1), []float64{}
		squares := make([][Joints]square, len(rays))
		v.still = make([]bool, len(rays))
		for i := range rays {
			var size float64
			if rays[i], size = m.look(c, float64(i)*shiftStep); size > 0 {
				sizes = append(sizes, size)
			}
			for j, r := range rays[i] {
				squares[i][j] = squareRay(r)
			}
		}
		size := 0.1 // of no importance: never was enough of the body seen
		if len(sizes) > 0 {
			size = max(median(sizes), 1e-3)
		}
		for i := range rays {
			before, after := &rays[max(i-stillSteps/2, 0)], &rays[min(i+stillSteps/2, len(rays)-1)]
			var moved []float64
			for j := range Joints {
				if before[j] != (vec3{}) && after[j] != (vec3{}) {
					moved = append(moved, before[j].distance(after[j])/size)
				}
			}
			sort.Float64s(moved)
			v.still[i] = len(moved) > 0 && quantile(moved, 0.9) < stillMove
		}
		m.squares, m.size = append(m.squares, squares), append(m.size, size)
	}
	return m
}

// end is the time of the last frame.
func (v *view) end() float64 { return v.times[len(v.times)-1] }

// over tells that there is no more time, or not enough of it for so much work.
func (m *matcher) over() bool { return m.ctx.Err() != nil || m.left <= 0 }

// stated is the shift between two recordings by the clocks of their phones and
// how far it may be off, both in seconds. It is not ok if one of them says
// nothing.
func (m *matcher) stated(a, b int) (shift, reach float64, ok bool) {
	p, q := m.views[a], m.views[b]
	if m.unclocked || !p.own || !q.own {
		return 0, 0, false
	}
	return sameHour(p.shift - q.shift), clockReach * math.Hypot(p.clockSigma, q.clockSigma), true
}

// sameHour is the difference of two times within the hour, across its end if
// that is shorter.
func sameHour(seconds float64) float64 { return seconds - hour*math.Round(seconds/hour) }

// apart tells that by their clocks two phones did not record together for long
// enough, although each of them recorded for so long.
func (m *matcher) apart(a, b int) bool {
	shift, reach, ok := m.stated(a, b)
	if !ok {
		return false
	}
	// Of the shifts that the clocks allow, the one that leaves most in common.
	p, q := m.views[a].end(), m.views[b].end()
	whole := min(max(shift, min(0, q-p)), max(0, q-p))
	best := min(max(whole, shift-reach), shift+reach)
	return min(p, q-best)-max(0, -best) < min(commonSeconds, p, q)-1e-6
}

// rests tells that the person hardly moves at a time since the first frame.
func (v *view) rests(time float64) bool {
	return v.still[min(max(int(time/shiftStep), 0), len(v.still)-1)]
}

// look returns the levelled rays at one moment, zero for joints that were not
// seen, and the typical angle between a joint and the middle of the body, zero
// when only a part of it was seen.
func (m *matcher) look(c int, time float64) (rays [Joints]vec3, size float64) {
	var s sighting
	m.views[c].at(time, &s)
	var middle vec3
	n := 0.0
	for j := range Joints {
		if s.conf[j] > 0.4 {
			rays[j] = m.level[c].apply(vec3{s.xy[j][0] / focalPrior, s.xy[j][1] / focalPrior, 1}).unit(vec3{})
			middle, n = middle.add(rays[j]), n+1
		}
	}
	if n < 8 {
		return rays, 0
	}
	for _, r := range rays {
		if r != (vec3{}) {
			d := r.sub(middle.mul(1 / n))
			size += d.dot(d) / n
		}
	}
	return rays, math.Sqrt(size)
}

// pair tries every shift between two recordings.
func (m *matcher) pair(a, b int) *shifts {
	const least = int(rivalSeconds / shiftStep)
	p, q := m.squares[a], m.squares[b]
	out := m.pairs[[2]int{a, b}]
	if out != nil {
		return out
	}
	out = &shifts{first: least - len(p), low: math.MinInt, high: math.MaxInt}
	if shift, reach, ok := m.stated(a, b); ok {
		out.low, out.high = int(math.Ceil((shift-reach)/shiftStep)), int(math.Floor((shift+reach)/shiftStep))
		out.first = max(out.first, out.low)
	}
	m.pairs[[2]int{a, b}] = out
	for shift := out.first; shift <= min(len(q)-least, out.high) && m.ctx.Err() == nil; shift++ {
		var sum moments
		joints, from, to := 0, max(0, -shift), min(len(p), len(q)-shift)
		every := max(1, (to-from)/shiftInstants)
		for i := from; i < to; i += every {
			if m.views[a].still[i] && m.views[b].still[i+shift] {
				continue
			}
			for j := range Joints {
				if r, s := &p[i][j], &q[i+shift][j]; *r != (square{}) && *s != (square{}) {
					sum.add(r, s, 1)
					joints++
				}
			}
		}
		best, at := math.NaN(), 0.0
		if joints*every*2 >= least*Joints/2 {
			for h := range shiftHeadings {
				heading := float64(h) * 2 * math.Pi / shiftHeadings
				if v := sum.misfit(heading); !(v >= best) {
					best, at = v, heading
				}
			}
		}
		out.misfit, out.heading = append(out.misfit, best), append(out.heading, at)
	}
	return out
}

// fitted is one shift between two recordings after a closer look. The cost is a
// mean over all joints and moments; worst is that of the worst tenth of the
// common time, or of the worst second if that is longer. shared counts seconds,
// see sharedSeconds, and lag is the shift in seconds.
type fitted struct{ cost, worst, joints, shared, lag float64 }

// fit allows for errors of both phones and for joints that are plainly wrong,
// and finds heading and time more exactly.
func (m *matcher) fit(a, b, shift int) fitted {
	key := [3]int{a, b, shift}
	if f, ok := m.fits[key]; ok {
		return f
	}
	if m.over() {
		return fitted{cost: math.Inf(1)}
	}
	m.left--
	table := m.pair(a, b)
	heading := table.heading[shift-table.first]
	best := fitted{cost: math.Inf(1), lag: float64(shift) * shiftStep}
	try := func(lag float64) (better bool) {
		from, to := max(0, -lag), min(m.views[a].end(), m.views[b].end()-lag)
		type match struct {
			rays    [2]vec3
			squares [2]square
			weight  float64
			part    int
		}
		var rows []match
		parts, step := make([]struct{ cost, joints float64 }, min(max(int(to-from), 1), 10)), max((to-from)/shiftInstants, shiftStep)
		for t := from; t < to; t += step {
			if m.views[a].rests(t) && m.views[b].rests(t+lag) {
				continue
			}
			p, _ := m.look(a, t)
			q, _ := m.look(b, t+lag)
			for j := range Joints {
				if p[j] != (vec3{}) && q[j] != (vec3{}) {
					part := min(int((t-from)/(to-from)*float64(len(parts))), len(parts)-1)
					rows = append(rows, match{[2]vec3{p[j], q[j]}, [2]square{squareRay(p[j]), squareRay(q[j])}, 1, part})
				}
			}
		}
		turn, now := heading, fitted{joints: float64(len(rows)), shared: float64(len(rows)) * step * 2 / Joints, lag: lag}
		for range 4 {
			var sum moments
			for i := range rows {
				sum.add(&rows[i].squares[0], &rows[i].squares[1], rows[i].weight)
			}
			for width, low := 4*math.Pi/180, math.Inf(1); width > 0.0005; width /= 3 {
				centre := turn
				for _, d := range spaced(width, width/2) {
					if v := sum.misfit(centre + d); v < low {
						low, turn = v, centre+d
					}
				}
			}
			line, back := smallestAxis(sum.normals(turn)), yaw(turn)
			now.cost, now.worst = 0, 0
			clear(parts)
			for i := range rows {
				r := &rows[i]
				u, w := line.cross(back.apply(r.rays[1])), line.cross(r.rays[0])
				d := r.rays[0].dot(u)
				allowed := (u.dot(u)*m.size[a]*m.size[a] + w.dot(w)*m.size[b]*m.size[b]) * shiftKnee * shiftKnee
				r.weight = 1 / (allowed + d*d)
				cost := math.Log1p(d * d / allowed)
				now.cost += cost / now.joints
				parts[r.part].cost += cost
				parts[r.part].joints++
			}
			for _, p := range parts {
				if p.joints >= 30 {
					now.worst = max(now.worst, p.cost/p.joints)
				}
			}
		}
		if len(rows) > 0 && now.cost < best.cost {
			best, heading = now, turn
			return true
		}
		return false
	}
	try(best.lag)
	for width := shiftStep / 2; width > 0.004; width /= 2 {
		if centre := best.lag; !try(centre - width) {
			try(centre + width)
		}
	}
	m.fits[key] = best
	return best
}

// choice is a shift of some phones against others, in steps.
type choice struct {
	shift               int
	cost, worst, shared float64
}

// against tells how many times worse than the best shift this one fits.
func (c choice) against(best choice) float64 {
	return max((c.cost+shiftNoise)/(best.cost+shiftNoise), (c.worst+shiftNoise)/(best.worst+shiftNoise)/partClear)
}

// rank lists the best shifts of the phones in movers against those in rest, in
// addition to the offsets they have already, best first.
func (m *matcher) rank(offsets []int, rest, movers []int) []choice {
	type pair struct {
		*shifts
		a, b, base, sign int
	}
	var pairs []pair
	reach := 0
	for _, c := range rest {
		for _, d := range movers {
			p := pair{a: c, b: d, sign: 1}
			if d < c {
				p = pair{a: d, b: c, sign: -1}
			}
			p.shifts, p.base = m.pair(p.a, p.b), offsets[p.b]-offsets[p.a]
			pairs, reach = append(pairs, p), max(reach, 2*len(m.squares[c]), 2*len(m.squares[d]))
		}
	}
	misfit := func(shift int) (sum float64) {
		for _, p := range pairs {
			sum += p.at(p.base + p.sign*shift)
		}
		return sum
	}
	// Only shifts that fit better than those next to them are of interest.
	var rows []choice
	before, now := math.NaN(), misfit(-reach)
	for shift := -reach; shift <= reach; shift++ {
		after := misfit(shift + 1)
		if now >= 0 && !(before < now) && !(after < now) {
			rows = append(rows, choice{shift: shift, cost: now})
		}
		before, now = now, after
	}
	better := func(i, j int) bool { return rows[i].cost < rows[j].cost }
	sort.SliceStable(rows, better)
	rows = rows[:min(len(rows), shiftRivals)]
	for i, r := range rows {
		if m.over() {
			return nil
		}
		sum, joints := 0.0, 0.0
		for _, p := range pairs {
			f := m.fit(p.a, p.b, p.base+p.sign*r.shift)
			sum, joints = sum+f.cost*f.joints, joints+f.joints
			rows[i].worst = max(rows[i].worst, f.worst)
			rows[i].shared += f.shared / float64(len(pairs))
		}
		if rows[i].cost = sum / joints; joints == 0 {
			rows[i].cost = math.Inf(1)
		}
	}
	sort.SliceStable(rows, better)
	return rows
}

func far(shift int) bool { return shift > sameShift || shift < -sameShift }

// alignment is how the clocks of some phones may belong together.
type alignment struct {
	offsets []int   // steps to take off the times of every phone
	common  float64 // seconds that all recorded
	// shared, cost and rival belong to the phones that fit the others worst. rival
	// is how many times worse their next best shift fits.
	shared, cost, rival float64
}

// doubt says why an alignment is not used. It is a key of Reasons, or empty.
func (a *alignment) doubt(asked demand) string {
	switch {
	case a == nil:
		return "not_together"
	case !asked.met(a.rival, a.cost) && a.cost < shiftFits:
		return "same_again"
	case !asked.met(a.rival, a.cost) || !(a.cost <= shiftMost) || a.common < commonSeconds:
		return "not_together"
	case a.shared < sharedSeconds:
		return "little_seen"
	}
	return ""
}

// align returns nil when a phone has nothing in common with the others.
func (m *matcher) align(phones []int) *alignment {
	out := &alignment{offsets: make([]int, len(m.views)), shared: math.Inf(1), rival: math.Inf(1)}
	// Begin with the two that fit best, then add the one that fits best to those
	// that have an offset.
	var group []int
	best := choice{cost: math.Inf(1)}
	for i, a := range phones {
		for _, b := range phones[i+1:] {
			if r := m.rank(out.offsets, []int{a}, []int{b}); len(r) > 0 && r[0].cost < best.cost {
				group, best = []int{a, b}, r[0]
			}
		}
	}
	if group == nil || best.cost > shiftMost {
		return nil // no two of them fit
	}
	out.offsets[group[1]] = best.shift
	left := slices.DeleteFunc(slices.Clone(phones), func(c int) bool { return slices.Contains(group, c) })
	for len(left) > 0 {
		next, best := -1, choice{cost: math.Inf(1)}
		for k, c := range left {
			if r := m.rank(out.offsets, group, []int{c}); len(r) > 0 && r[0].cost < best.cost {
				next, best = k, r[0]
			}
		}
		if next < 0 {
			return nil
		}
		out.offsets[left[next]] = best.shift
		group, left = append(group, left[next]), slices.Delete(left, next, next+1)
	}
	// Then try to shift any of them, alone or together, against the rest.
	for set, moves := 1, 0; set < 1<<(len(phones)-1) && !m.over(); set++ {
		var rest, movers []int
		for k, c := range phones {
			if set>>k&1 == 1 {
				movers = append(movers, c)
			} else {
				rest = append(rest, c)
			}
		}
		r := m.rank(out.offsets, rest, movers)
		if len(r) == 0 {
			return nil
		}
		if far(r[0].shift) {
			if moves++; moves > 2*len(phones) {
				out.rival = 0
				break
			}
			for _, c := range movers {
				out.offsets[c] += r[0].shift
			}
			set, out.cost, out.shared, out.rival = 0, 0, math.Inf(1), math.Inf(1) // begin again
			continue
		}
		out.cost, out.shared = max(out.cost, r[0].cost), min(out.shared, r[0].shared)
		for _, other := range r[1:] {
			if far(other.shift - r[0].shift) {
				out.rival = min(out.rival, other.against(r[0]))
			}
		}
	}
	if m.over() {
		return nil
	}
	from, to := math.Inf(-1), math.Inf(1)
	for _, c := range phones {
		start := float64(out.offsets[c]) * shiftStep
		from, to = max(from, -start), min(to, m.views[c].end()-start)
	}
	out.common = to - from
	return out
}

// exact returns the offsets in seconds that agree best with what every two
// phones say.
func (m *matcher) exact(phones, offsets []int) []float64 {
	out := make([]float64, len(m.views))
	for _, c := range phones {
		out[c] = float64(offsets[c]) * shiftStep
	}
	for range 10 {
		for _, c := range phones {
			sum, joints := 0.0, 0.0
			for _, d := range phones {
				if c == d {
					continue
				}
				a, b, sign := min(c, d), max(c, d), 1.0
				if c < d {
					sign = -1
				}
				if f := m.fit(a, b, offsets[b]-offsets[a]); f.joints > 0 {
					sum, joints = sum+(out[d]+sign*f.lag)*f.joints, joints+f.joints
				}
			}
			if joints > 0 {
				out[c] = sum / joints
			}
		}
	}
	return out
}

// judge puts phones on one clock, or says with a key of Reasons why not.
func (m *matcher) judge(phones []int) (*alignment, string) {
	for i, a := range phones {
		if slices.ContainsFunc(phones[i+1:], func(b int) bool { return m.apart(a, b) }) {
			return nil, "other_time"
		}
	}
	found := m.align(phones)
	reason := found.doubt(m.asked(phones, found))
	if reason != "" || m.unclocked || m.clocksDiffer(phones, found) <= clockTrust {
		return found, reason
	}
	// The movement has to say the same against all shifts, not only those that the
	// clocks allow: the right one may lie outside.
	pairs, fits := m.pairs, m.fits
	m.pairs, m.fits, m.unclocked = map[[2]int]*shifts{}, map[[3]int]fitted{}, true
	alone := m.align(phones)
	reason = alone.doubt(demandAlone)
	m.pairs, m.fits, m.unclocked = pairs, fits, false
	for _, c := range phones {
		if reason == "" && far(alone.offsets[c]-alone.offsets[phones[0]]-found.offsets[c]+found.offsets[phones[0]]) {
			reason = "clock_off"
		}
	}
	return found, reason
}

// clocksDiffer is how many seconds the clocks of two of the phones differ if an
// alignment is right.
func (m *matcher) clocksDiffer(phones []int, found *alignment) (most float64) {
	for i, a := range phones {
		for _, b := range phones[i+1:] {
			if shift, _, ok := m.stated(a, b); ok {
				most = max(most, math.Abs(float64(found.offsets[b]-found.offsets[a])*shiftStep-shift))
			}
		}
	}
	return most
}

// asked is what a shift has to show, given what the clocks say about it.
func (m *matcher) asked(phones []int, found *alignment) demand {
	off := 0.0 // of what a clock may be off
	for i, a := range phones {
		for _, b := range phones[i+1:] {
			if shift, reach, ok := m.stated(a, b); !ok || found == nil || reach > clockTells {
				off = 1
			} else {
				off = max(off, math.Abs(float64(found.offsets[b]-found.offsets[a])*shiftStep-shift)/reach)
			}
		}
	}
	off = min(off, 1)
	return demand{(1-off)*demandClocks.least + off*demandAlone.least, (1-off)*demandClocks.slope + off*demandAlone.slope}
}

// shareClock puts recordings whose times begin at zero on the clock of the first
// one. A phone that recorded something else than the others is left out if there
// are enough of them. unclocked tells to pay no attention to what the clocks of
// the phones say. missing is a key of Reasons that says why a phone was left out.
func shareClock(ctx context.Context, views []*view, unclocked bool) (shared []*view, missing string, err error) {
	for _, v := range views {
		if v.uncertain {
			defer v.certain()()
		}
	}
	m := newMatcher(ctx, views)
	m.unclocked = unclocked
	phones := everyone(len(views))
	found, reason := m.judge(phones)
	if len(views) > 2 && reason != "" && reason != "same_again" {
		for k := range views {
			rest := slices.Delete(everyone(len(views)), k, k+1)
			if a, doubt := m.judge(rest); doubt == "" && (reason != "" || a.cost < found.cost) {
				phones, found, reason = rest, a, ""
			}
		}
	}
	if (reason == "not_together" || reason == "little_seen") && slices.ContainsFunc(views, slow) {
		reason = "few_pictures"
	}
	if reason == "not_together" && !unclocked && slices.ContainsFunc(views, func(v *view) bool { return v.own }) {
		// Perhaps the clock of a phone is far off. The movement alone is not enough to
		// go on with, but people have to know where to look.
		m.unclocked = true
		clear(m.pairs)
		clear(m.fits)
		if _, doubt := m.judge(phones); doubt == "" {
			reason = "clock_off"
		}
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if reason != "" {
		return nil, "", problem(reason)
	}
	exact := m.exact(phones, found.offsets)
	if len(phones) < len(views) {
		missing = "one_other_time"
		if !unclocked && slices.ContainsFunc(views, func(v *view) bool { return v.own }) {
			// Perhaps it recorded with the others and only its clock is far off. Whoever
			// is told to look for a file of another take would not find one.
			m.unclocked = true
			clear(m.pairs)
			clear(m.fits)
			if _, doubt := m.judge(everyone(len(views))); doubt == "" {
				missing = "one_clock_off"
			}
		}
	}
	out := make([]*view, len(phones))
	for k, c := range phones {
		v := views[c]
		shift := exact[c] - exact[phones[0]]
		for i := range v.times {
			v.times[i] -= shift
		}
		v.shift, v.clockSigma, out[k] = v.shift+shift, foundSigma, v
	}
	first := slices.MinFunc(out, func(a, b *view) int { return a.track - b.track })
	for _, v := range out {
		if v.own && first.own {
			v.shift = first.shift + sameHour(v.shift-first.shift)
		}
	}
	return out, missing, nil
}

// clocked tells that the clocks of all phones say enough to confirm a shift.
func clocked(views []*view, sigma func(*view) float64) bool {
	worst := 0.0
	for _, v := range views {
		if !v.own {
			return false
		}
		worst = max(worst, sigma(v))
	}
	return clockReach*math.Sqrt2*worst <= clockTells
}

// slow tells that most pictures come too late after the one before to follow a
// movement between them.
func slow(v *view) bool {
	last := len(v.times) - 1
	steps := make([]float64, last)
	for i := range steps {
		steps[i] = v.times[i+1] - v.times[i]
	}
	return median(steps) > maxFrameHole
}

// inOrder compares two recordings by what the phones saw, which has nothing to
// do with the order in which somebody chose the files.
func inOrder(a, b *view) int {
	for i := range min(len(a.xy), len(b.xy)) {
		for j := range Joints {
			if c := slices.Compare(a.xy[i][j][:], b.xy[i][j][:]); c != 0 {
				return c
			}
		}
	}
	return len(a.xy) - len(b.xy)
}

// byTrack puts the phones back in the order of the tracks and compares their
// clocks with that of the first one.
func (r *Report) byTrack() {
	slices.SortFunc(r.Cameras, func(a, b CameraReport) int { return a.Track - b.Track })
	for i := len(r.Cameras) - 1; i >= 0; i-- { // the first one last
		r.Cameras[i].ClockShiftMS = round1(r.Cameras[i].ClockShiftMS - r.Cameras[0].ClockShiftMS)
	}
}

// clocksDiffer is the largest difference between two clocks in milliseconds.
func (r *Report) clocksDiffer() float64 {
	low, high := math.Inf(1), math.Inf(-1)
	for _, c := range r.Cameras {
		low, high = min(low, c.ClockShiftMS), max(high, c.ClockShiftMS)
	}
	return high - low
}

// inMotion leaves out the times at which all phones saw the person rest. They
// say nothing about the clocks, and a short throw in a long recording would
// hardly count beside them.
func inMotion(views []*view, times []float64) []float64 {
	var out []float64
	for _, t := range times {
		if slices.ContainsFunc(views, func(v *view) bool { return !v.rests(t - v.times[0]) }) {
			out = append(out, t)
		}
	}
	if len(out) < searchFrames {
		return times
	}
	return out
}
