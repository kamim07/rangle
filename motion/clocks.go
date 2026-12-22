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
// did. Every shift is tried. A repetition therefore shows as a second shift that
// fits as well, and then there is no answer.
const (
	shiftStep     = 1.0 / 30 // seconds between two shifts
	shiftInstants = 80       // moments compared for one shift
	shiftHeadings = 45
	shiftRivals   = 6    // shifts that are looked at closely
	sameShift     = 3    // steps; closer shifts are one answer
	foundSigma    = 0.01 // seconds, what the solver still has to find

	// Shifts that leave only a second in common are compared, but not believed:
	// people repeat something for that long all the time.
	rivalSeconds  = 1.0
	commonSeconds = 2.9
	// In sharedSeconds of them both have to see half of the body move, or all of it
	// in half the time.
	sharedSeconds = 2.5

	// A person who stands still looks the same at any time, so moments in which
	// both phones see that count for nothing. Still is who moves all joints but one
	// by less than a fifth of the size of the body in stillSteps.
	stillSteps, stillMove = 8, 0.2

	// shiftKnee is where a joint starts to lose its vote, as a share of the size
	// of the body in the picture.
	shiftKnee = 0.13

	// Of the right shifts of real dancers nine in ten cost 0.04 to 0.15. The best
	// shift of two recordings that have nothing in common typically costs 0.3, but
	// one in twenty less than 0.1, so a low cost alone proves nothing.
	shiftFits = 0.2
	// clearShift is how many times worse all other shifts have to fit. One part of
	// the recording may show it alone, a jump for example, but then has to show it
	// more clearly. shiftNoise keeps differences below the noise of the detector
	// from counting. All of this was set with 70 recordings of dancers, cut at
	// random.
	clearShift, clearPart = 1.5, 2.5
	shiftNoise            = 0.03
)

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
type shifts struct {
	first           int
	misfit, heading []float64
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
}

func newMatcher(ctx context.Context, views []*view) *matcher {
	m := &matcher{ctx: ctx, views: views, pairs: map[[2]int]*shifts{}, fits: map[[3]int]fitted{}}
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
	out = &shifts{first: least - len(p)}
	m.pairs[[2]int{a, b}] = out
	for shift := out.first; shift <= len(q)-least && m.ctx.Err() == nil; shift++ {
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
	return max((c.cost+shiftNoise)/(best.cost+shiftNoise), (c.worst+shiftNoise)/(best.worst+shiftNoise)*clearShift/clearPart)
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
			k := p.base + p.sign*shift - p.first
			if k < 0 || k >= len(p.misfit) {
				return math.NaN()
			}
			sum += p.misfit[k]
		}
		return sum
	}
	// Only shifts that fit better than those next to them are of interest.
	var rows []choice
	before, now := math.NaN(), misfit(-reach)
	for shift := -reach; shift <= reach; shift++ {
		after := misfit(shift + 1)
		if !math.IsNaN(now) && !(before < now) && !(after < now) {
			rows = append(rows, choice{shift: shift, cost: now})
		}
		before, now = now, after
	}
	better := func(i, j int) bool { return rows[i].cost < rows[j].cost }
	sort.SliceStable(rows, better)
	rows = rows[:min(len(rows), shiftRivals)]
	for i, r := range rows {
		if m.ctx.Err() != nil {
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
func (a *alignment) doubt() string {
	if a != nil && a.rival < clearShift && a.cost < shiftFits {
		return "same_again"
	}
	// Some detectors are worse than others, so a shift that stands out more may fit
	// less well.
	if a == nil || a.rival < clearShift || !(a.cost <= shiftFits*min(a.rival/clearShift, 1.5)) || a.common < commonSeconds || a.shared < sharedSeconds {
		return "not_together"
	}
	return ""
}

// align returns nil when a phone has nothing in common with the others.
func (m *matcher) align(phones []int) *alignment {
	out := &alignment{offsets: make([]int, len(m.views)), shared: math.Inf(1), rival: math.Inf(1)}
	// Add the phone that fits best to those that have an offset.
	group, left := phones[:1:1], slices.Clone(phones[1:])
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
	for set, moves := 1, 0; set < 1<<(len(phones)-1) && m.ctx.Err() == nil; set++ {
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

// shareClock puts recordings whose times begin at zero on the clock of the first
// one. A phone that recorded something else than the others is left out if there
// are enough of them.
func shareClock(ctx context.Context, views []*view) ([]*view, error) {
	for _, v := range views {
		if v.uncertain {
			defer v.certain()()
		}
	}
	m := newMatcher(ctx, views)
	phones := everyone(len(views))
	found := m.align(phones)
	reason := found.doubt()
	for k := 0; reason == "not_together" && k < len(views) && len(views) > 2; k++ {
		rest := slices.Delete(everyone(len(views)), k, k+1)
		if a := m.align(rest); a.doubt() == "" && (found.doubt() != "" || a.cost < found.cost) {
			phones, found = rest, a
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if found.doubt() != "" {
		return nil, problem(reason)
	}
	exact := m.exact(phones, found.offsets)
	out := make([]*view, len(phones))
	for k, c := range phones {
		v := views[c]
		shift := exact[c] - exact[phones[0]]
		for i := range v.times {
			v.times[i] -= shift
		}
		v.shift, v.clockSigma, out[k] = v.shift+shift, foundSigma, v
	}
	return out, nil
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
