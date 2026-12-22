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
	peak     int
	size     vec
	limit    float64
	ratio    float64
}

const gap = 0.3 // seconds between two stretches of one difference

// events finds the stretches in which a series differs.
func (s *series) events(dt, mistake float64) []event {
	return s.pick(int(gap/dt), func(known []bool) []judged {
		views := make([]judged, len(windows))
		for w, seconds := range windows {
			views[w] = s.judge(known, seconds, dt, mistake)
		}
		return views
	})
}

// pick takes out the clearest difference, which reaches as far as at least half
// of it lasts, and judges the rest again without it, until nothing is left above
// its limit.
func (s *series) pick(reach int, judge func(known []bool) []judged) []event {
	known := slices.Clone(s.known)
	var out []event
	for {
		best := event{s: s, ratio: 1}
		var view *judged
		views := judge(known)
		for w := range views {
			for i, r := range views[w].ratio {
				if r > best.ratio {
					best.peak, best.ratio, view = i, r, &views[w]
				}
			}
		}
		if view == nil {
			return out
		}
		best.size, best.limit = view.size[best.peak], view.limit[best.peak]
		half := best.size.dot(best.size) / 2
		best.from, best.to = best.peak, best.peak
		for best.from > 0 && view.size[best.from-1].dot(best.size) > half {
			best.from--
		}
		for best.to < len(known)-1 && view.size[best.to+1].dot(best.size) > half {
			best.to++
		}
		for i := best.from; i <= best.to; i++ {
			known[i] = false
		}
		out = join(out, best, reach)
	}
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

// tempo lists the parts in which the learner is faster or slower than the
// teacher by more than the instants can be told.
func tempo(found []match, dt float64) []event {
	s := &series{measure: "tempo", known: make([]bool, len(found))}
	for i := range found {
		s.known[i] = !found[i].fresh // a window must not reach across a wait
	}
	out := s.pick(int(gap/dt), func(known []bool) []judged {
		views := make([]judged, len(paces))
		for w, seconds := range paces {
			views[w] = pace(found, known, max(int(math.Round(seconds/dt))/2, 1))
		}
		return views
	})
	for i := range out {
		p, q := &found[out[i].from], &found[out[i].to]
		out[i].size[0] = 100 * ((q.at-p.at)/max(q.time-p.time, dt) - 1)
	}
	out = slices.DeleteFunc(out, func(e event) bool { return math.Abs(e.size[0]) < e.limit })
	slices.SortFunc(out, func(a, b event) int { return a.from - b.from })
	return out
}

// pace judges the tempo from half before to half after every instant.
func pace(found []match, known []bool, half int) judged {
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
		passed := q.at - p.at
		out.size[mid] = vec{100 * (passed/max(q.time-p.time, passed/steep) - 1)}
		out.limit[mid] = max(100*timing*math.Sqrt(p.doubt+q.doubt)/passed, leastTempo)
		out.ratio[mid] = math.Abs(out.size[mid][0]) / out.limit[mid]
	}
	return out
}

const (
	timing     = 2.0 // how many times the expected error of an instant it may be off
	leastTempo = 5.0 // percent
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
