package compare

import (
	"cmp"
	"math"
	"slices"
)

// An event is a stretch of one series in which a difference can be told.
type event struct {
	s        *series
	from, to int // matched instants
	peak     int // the middle of the clearest window
	half     int // and its reach
	size     vec
	limit    float64
	ratio    float64
}

const gap = 0.3 // seconds between two stretches of one difference

// events finds the stretches in which a series differs.
func (s *series) events(dt, scale float64) []event {
	halves := make([]int, len(windows))
	for w, seconds := range windows {
		halves[w] = halfOf(seconds, dt)
	}
	return s.pick(int(gap/dt), halves, func(known []bool) []judged {
		views := make([]judged, len(windows))
		for w, seconds := range windows {
			views[w] = s.judge(known, seconds, dt, scale)
		}
		return views
	})
}

// pick takes out the clearest difference, which reaches as far as at least half
// of it lasts, and judges the rest again without it, until nothing is left above
// its limit. halves are the reaches of the windows that judge looks through.
//
// It ends because every round takes away at least the instant in the middle of
// the clearest window: only a known one may win, and no instant becomes known
// again. So there are never more rounds than instants, and with whole windows
// taken out there are far fewer.
func (s *series) pick(reach int, halves []int, judge func(known []bool) []judged) []event {
	known := slices.Clone(s.known)
	var out []event
	for range known {
		best := event{s: s, ratio: 1}
		var view *judged
		views := judge(known)
		for w := range views {
			for i, r := range views[w].ratio {
				// A window may bridge a gap, but its middle has to be there: that is
				// the moment a page goes to.
				if known[i] && r > best.ratio {
					best.peak, best.ratio, view, best.half = i, r, &views[w], halves[w]
				}
			}
		}
		if view == nil {
			break
		}
		best.size, best.limit = view.size[best.peak], view.limit[best.peak]
		size := best.size.dot(best.size) / 2
		best.from, best.to = best.peak, best.peak
		for best.from > 0 && view.size[best.from-1].dot(best.size) > size {
			best.from--
		}
		for best.to < len(known)-1 && view.size[best.to+1].dot(best.size) > size {
			best.to++
		}
		for i := max(min(best.from, best.peak-best.half), 0); i <= min(max(best.to, best.peak+best.half), len(known)-1); i++ {
			known[i] = false
		}
		out = join(out, best, reach)
	}
	return out
}

// join adds what an event left at its borders to it.
func join(all []event, e event, reach int) []event {
	for i := range all {
		if a := &all[i]; e.from <= a.to+reach && a.from <= e.to+reach && a.size.dot(e.size) > 0 {
			a.from, a.to = min(a.from, e.from), max(a.to, e.to)
			return all
		}
	}
	return append(all, e)
}

// tempo lists the parts in which the learner is faster or slower than at the
// usual pace by more than the instants can be told.
func tempo(found []match, dt, usual float64) []event {
	s := &series{measure: "tempo", known: make([]bool, len(found))}
	for i := range found {
		s.known[i] = !found[i].fresh && !found[i].vague // a window must not reach across a gap
	}
	// Where a gap begins and ends is only known roughly, unless both rest there.
	// Next to it, that would look like another tempo.
	for i := 1; i < len(found); i++ {
		if reach := int(blurred / dt); found[i].fresh && !(found[i].rest && found[i-1].rest) {
			for k := max(i-reach, 0); k < min(i+reach, len(found)); k++ {
				s.known[k] = false
			}
		}
	}
	halves := make([]int, len(paces))
	for w, seconds := range paces {
		halves[w] = halfOf(seconds*max(1/usual, 1), dt) // of whoever is faster
	}
	timing := timing * growth(found)
	out := s.pick(int(gap/dt), halves, func(known []bool) []judged {
		views := make([]judged, len(paces))
		for w := range paces {
			views[w] = pace(found, known, halves[w], usual, timing)
		}
		return views
	})
	for i := range out {
		e := &out[i]
		p, q := &found[e.from], &found[e.to]
		part := passed((*match).movingTime, p, q)
		if e.to == e.from || 2*part.mine < q.at-p.at {
			// An instant, or mostly a rest, has no tempo of its own: the part is the
			// window that showed it.
			e.from, e.to = max(e.peak-e.half, 0), min(e.peak+e.half, len(found)-1)
			part = passed((*match).movingTime, &found[e.from], &found[e.to])
		}
		e.size[0] = 100 * (part.mine*usual/max(part.theirs, dt*usual) - 1)
	}
	out = slices.DeleteFunc(out, func(e event) bool { return math.Abs(e.size[0]) < e.limit })
	slices.SortFunc(out, func(a, b event) int { return a.from - b.from })
	return out
}

// pace judges the tempo from half before to half after every instant.
func pace(found []match, known []bool, half int, usual, timing float64) judged {
	n := len(found)
	out := judged{make([]vec, n), make([]float64, n), make([]float64, n)}
	since := 0 // the first instant after the last unknown one
	for i := range found {
		if !known[i] {
			since = i + 1
		}
		if i-2*half < since {
			continue
		}
		mid := i - half
		p, q := &found[i-2*half], &found[i]
		part := passed((*match).movingTime, p, q)
		if 2*part.mine < q.at-p.at {
			continue // they hardly moved, and a rest has no tempo
		}
		wanted := part.mine * usual // seconds the learner should have taken
		took := max(part.theirs, wanted/steep)
		out.size[mid] = vec{100 * (wanted/took - 1)}
		out.limit[mid] = max(100*timing*part.loose*wanted/(took*took), leastTempo)
		out.ratio[mid] = math.Abs(out.size[mid][0]) / out.limit[mid]
	}
	return out
}

// usualPace is the pace at which the learner moves for most of the time, in seconds
// for one of the teacher, and by how many percent of the tempo it can be off.
// Without such a pace, or when it cannot be told from the teacher's, it is 1.
//
// To hold a pose for longer is no pace, so only the movement counts. If there is
// too little of it, the rests count as well as long as the movement agrees, and
// then the pace is known no better than that. And if the parts that go at another
// pace than the usual one last longer than those that go at another one than the
// teacher's, then a part was taken for the whole.
func usualPace(found []match, dt float64) (pace, limit float64) {
	if pace, limit = commonest(found, dt, (*match).movingTime); limit == 0 {
		pace, limit = commonest(found, dt, (*match).allTime)
		limit = max(limit, 100*even/pace)
		moving := passed((*match).movingTime, &found[0], &found[len(found)-1])
		if math.Abs(moving.theirs/max(moving.mine*pace, dt)-1) > even || 100*math.Abs(1/pace-1) < limit {
			return 1, 0
		}
	}
	others := func(usual float64) (seconds float64) {
		for _, e := range tempo(found, dt, usual) {
			seconds += found[e.to].at - found[e.from].at
		}
		return seconds
	}
	if pace != 1 && others(1) < others(pace) {
		return 1, 0
	}
	return pace, limit
}

// commonest is the commonest pace by one of the clocks. The limit is 0 if it
// cannot tell any.
func commonest(found []match, dt float64, clockOf func(*match) elapsed) (pace, limit float64) {
	total := passed(clockOf, &found[0], &found[len(found)-1])
	// Windows for whoever is faster.
	faster := max(total.mine/max(total.theirs, dt), 1)
	var each, limits []float64
	// A slow movement tells its pace only over longer ones, and one with many rests
	// only roughly. Most of three parts are more than the one that may be slower.
	for k := range 2 * len(paces) {
		long, roughly := max(min(paces[k%len(paces)]*faster, total.mine/3), 2*dt), even*float64(1+k/len(paces))
		each, limits = each[:0], limits[:0]
		windows, from := 0, 0
		for i := 1; i < len(found); i++ {
			if found[i].rest {
				continue
			}
			for now := clockOf(&found[i]).mine; now-clockOf(&found[from+1]).mine >= long-dt/2; {
				from++
			}
			// At which moment of a rest somebody is cannot be told, so a window begins
			// and ends while they move.
			first := from
			for first > 0 && found[first].rest {
				first--
			}
			part := passed(clockOf, &found[first], &found[i])
			if part.mine < long-dt/2 || found[first].rest {
				continue
			}
			windows++
			if off := timing * growth(found) * part.loose / max(part.theirs, 1e-3); off < roughly {
				each, limits = append(each, part.theirs/part.mine), append(limits, off)
			}
		}
		if 2*len(each) > windows {
			break
		}
		each = each[:0]
	}
	if len(each) == 0 {
		return 1, 0
	}
	// The commonest pace, not the mean: a slower part is no pace.
	slices.Sort(each)
	most := 0
	for from, to := 0, 0; to < len(each); to++ {
		for each[to] > each[from]*(1+even/4) {
			from++
		}
		if to-from >= most {
			most, pace = to-from, each[(from+to)/2]
		}
	}
	share := 0
	for _, p := range each {
		if math.Abs(p/pace-1) < even {
			share++
		}
	}
	// A pace that is kept all along also gives the whole time. If it does not, then
	// it is that of a part, and it is known no better than it does.
	whole := total.theirs / max(total.mine*pace, dt)
	limit = max(100*median(limits)/pace, 100*math.Abs(whole-1)/pace, leastTempo)
	if float64(share) < mostly*float64(len(each)) || math.Abs(whole-1) > even || 100*math.Abs(1/pace-1) < limit {
		pace = 1
	}
	return pace, limit
}

// halfOf is the reach of a window of some seconds to either side.
func halfOf(seconds, dt float64) int { return max(int(math.Round(seconds/dt))/2, 1) }

const (
	timing     = 2.0 // how many times the expected error of an instant it may be off
	leastTempo = 5.0 // percent
	blurred    = 1.0 // seconds beside a gap in which no tempo is told
	even       = 0.1 // by which share the pace may be another one and still count for it
	mostly     = 0.6 // of the moments that tell a pace have to, to call it the usual one
)

var paces = [...]float64{1, 2, 4} // seconds over which the tempo is taken

// grouped joins what happens in one limb at one time, strongest first. Of every
// measure it keeps the clearest joint: a hand that follows its elbow is not news.
func grouped(all []event, found []match, rate float64) []Finding {
	slices.SortStableFunc(all, func(a, b event) int { return cmp.Compare(b.ratio, a.ratio) })
	type part struct {
		Finding
		from, to int
	}
	var parts []*part
	for _, e := range all {
		var home *part
		for _, p := range parts {
			shared := min(p.to, e.to) - max(p.from, e.from) + 1
			if p.Limb == e.s.limb && 2*shared >= min(p.to-p.from, e.to-e.from)+1 {
				home = p
				break
			}
		}
		if home == nil {
			home = &part{Finding: Finding{Limb: e.s.limb, Teacher: [2]int{found[e.from].frame, found[e.to].frame},
				Learner: [2]int{found[e.from].learner(rate), found[e.to].learner(rate)}, At: [2]int{found[e.peak].frame, found[e.peak].learner(rate)}}, from: e.from, to: e.to}
			parts = append(parts, home)
		} else if slices.ContainsFunc(home.Differences, func(d Difference) bool { return d.Measure == e.s.measure }) {
			continue
		}
		home.Differences = append(home.Differences, e.difference())
	}
	out := make([]Finding, len(parts))
	for i, p := range parts {
		out[i] = p.Finding
	}
	return out
}

func (m *match) learner(rate float64) int { return int(math.Round(m.time * rate)) }

func (m *match) frames(rate float64) [2]int { return [2]int{m.frame, m.learner(rate)} }

func (e *event) difference() Difference {
	d := Difference{Joint: e.s.joint, Measure: e.s.measure}
	unit := 1000.0 // millimetres
	if e.s.measure == "bend" || e.s.measure == "turn" {
		unit = 1
	}
	d.Size, d.Limit = int(math.Round(e.size[0]*unit)), int(math.Round(e.limit*unit))
	if e.s.measure == "place" {
		d.Size = int(math.Round(e.size.norm() * unit))
		d.Forward, d.Out = int(math.Round(e.size[0]*unit)), int(math.Round(e.size[1]*unit))
	}
	return d
}
