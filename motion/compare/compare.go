// Package compare shows where a learner moves differently from a teacher, both
// recorded with rangle, and shows nothing that may be an error of measurement.
//
// It measures, it does not judge. A difference is not a mistake: that is for the
// teacher to say. There is no score, because one would hide which differences
// were measured, which were too small to tell and which joints nobody saw.
//
// Both movements are laid on the same standard body, so a difference in size
// between two people is no difference in movement.
package compare

import (
	"math"
	"slices"

	"github.com/Hosi121/rangle/motion"
)

// Result is made for a page that draws both figures at matched moments. Frames
// count from 0 in their own file.
type Result struct {
	// Matches pairs every frame of the teacher in the common part with the frame
	// of the learner that shows the same instant. The numbers never fall; while one
	// of the two waits, its number stays.
	Matches [][2]int `json:"matches"`
	// Turns has one entry per match: by how many degrees to turn the learner
	// about the vertical, counterclockwise from above, so that it lies on the
	// teacher once the middles of the hips are in one place.
	Turns []int `json:"turns"`
	// Findings are the differences that can be told, the clearest first.
	Findings []Finding `json:"findings"`
	// Tempo has the parts in which the learner is faster or slower, in time order.
	Tempo []Tempo `json:"tempo"`
	// Limits tell for every joint how much of it was compared and how large a
	// difference had to be, so that silence about a joint can be understood.
	Limits []Limit  `json:"limits"`
	Notes  []string `json:"notes"` // keys of Reasons
}

// Finding is a stretch of time in which one limb moves differently.
type Finding struct {
	Limb        string       `json:"limb"`    // left_arm, right_arm, left_leg, right_leg, trunk or body
	Teacher     [2]int       `json:"teacher"` // first and last frame
	Learner     [2]int       `json:"learner"`
	At          [2]int       `json:"at"` // where it is clearest: teacher's and learner's frame
	Differences []Difference `json:"differences"`
}

// Difference is the learner minus the teacher, averaged over the 0.3 to 1.2
// seconds in which it is clearest.
type Difference struct {
	Joint string `json:"joint"` // of motion.JointNames, or hips for the middle of both
	// Measure is one of
	//   height  millimetres, positive when the learner is higher; from the hips for
	//           head and arms, from the floor for legs and hips
	//   place   millimetres in the plane of the floor, from the hips; for the hips
	//           themselves the way over the floor
	//   bend    degrees, positive when elbow or knee are more bent
	//   turn    degrees, positive when the body has turned further to its left
	Measure string `json:"measure"`
	Size    int    `json:"size"`
	// Limit is the size up to which it could have been an error of measurement.
	Limit int `json:"limit"`
	// Forward and Out are the parts of a place: in the direction the teacher
	// faces, and away from the middle of the body, for head and hips to the left.
	Forward int `json:"forward,omitempty"`
	Out     int `json:"out,omitempty"`
}

// Tempo is a part in which the learner is faster (positive) or slower, or a
// moment at which one of the two waits and the other does not.
type Tempo struct {
	Teacher [2]int `json:"teacher"`
	Learner [2]int `json:"learner"`
	Percent int    `json:"percent"`
	Limit   int    `json:"limit"`
	// Wait is by how many milliseconds longer the learner waits; negative where
	// the teacher does. Percent and Limit are 0 then.
	Wait int `json:"wait,omitempty"`
}

// Limit is how large a difference of 0.3 seconds had to be, in half of the
// moments. A measure that was never compared is missing.
type Limit struct {
	Joint   string `json:"joint"`
	Percent int    `json:"percent"`          // of the matched moments in which the joint was compared
	Height  int    `json:"height,omitempty"` // millimetres
	Place   int    `json:"place,omitempty"`
	Bend    int    `json:"bend,omitempty"` // degrees
	Turn    int    `json:"turn,omitempty"`
}

// pathOf lays the movements side by side if that can be done.
func pathOf(a, b *person) (alignment, error) {
	rough := align(a, b)
	if other := align(a, b.opposite()); other.gain > mirrorGain*rough.gain && other.comparable(a, b) {
		return rough, problem("mirrored")
	}
	if !rough.comparable(a, b) {
		return rough, problem("other_movement")
	}
	return rough, nil
}

const whole = 0.9 // of a movement, less is called a part

// Movements compares two movements of the same kind. It fails with a
// *motion.Problem, whose reason is a key of Reasons, when they cannot be laid
// side by side.
func Movements(teacher, learner *motion.Motion) (*Result, error) {
	for _, m := range []*motion.Motion{teacher, learner} {
		if m.Duration() < shortest || m.FrameRate < fewest {
			return nil, problem("too_short")
		}
	}
	a, b := newPerson(teacher), newPerson(learner)
	rough, err := pathOf(a, b)
	if err != nil {
		return nil, err
	}
	found := refine(a, b, rough)
	if len(found) < 3 {
		return nil, problem("other_movement")
	}
	dt := 1 / a.rate
	mistake := math.Sqrt((a.error*a.error + b.error*b.error) / 2)
	r := &Result{Tempo: []Tempo{}, Notes: []string{}}
	r.matches(found, b.rate)
	all := differences(b, found)
	var events []event
	for i := range all {
		events = append(events, all[i].events(dt, mistake)...)
	}
	r.Findings = grouped(events, found, b.rate)
	r.Limits = told(all, dt, mistake)
	r.tempo(found, dt, b.rate)
	if len(r.Findings) == 0 && len(r.Tempo) == 0 {
		r.Notes = append(r.Notes, "nothing_larger")
	}
	if last := &found[len(found)-1]; last.at-found[0].at < whole*a.seconds() || last.time-found[0].time < whole*b.seconds() {
		r.Notes = append(r.Notes, "part_only")
	}
	if slices.ContainsFunc(r.Limits, func(l Limit) bool { return l.Percent < 50 }) {
		r.Notes = append(r.Notes, "joints_unseen")
	}
	return r, nil
}

// matches fills Matches and Turns. While one of the two waits, only the other
// goes on.
func (r *Result) matches(found []match, rate float64) {
	for i := range found {
		m := &found[i]
		now, turn := [2]int{m.frame, m.learner(rate)}, int(math.Round(m.turn*180/math.Pi))
		if m.fresh && i > 0 {
			last := r.Matches[len(r.Matches)-1]
			rows := max(now[0]-last[0], now[1]-last[1])
			for k := 1; k < rows; k++ {
				r.Matches = append(r.Matches, [2]int{last[0] + k*(now[0]-last[0])/rows, last[1] + k*(now[1]-last[1])/rows})
				r.Turns = append(r.Turns, r.Turns[len(r.Turns)-1])
			}
		}
		r.Matches, r.Turns = append(r.Matches, now), append(r.Turns, turn)
	}
}

// tempo lists waits and parts of another speed in the order of time.
func (r *Result) tempo(found []match, dt, rate float64) {
	for _, e := range tempo(found, dt) {
		p, q := &found[e.from], &found[e.to]
		r.Tempo = append(r.Tempo, Tempo{Teacher: [2]int{p.frame, q.frame}, Learner: [2]int{p.learner(rate), q.learner(rate)},
			Percent: int(math.Round(e.size[0])), Limit: int(math.Ceil(e.limit))})
	}
	for i := 1; i < len(found); i++ {
		if p, q := &found[i-1], &found[i]; q.fresh {
			longer := q.time - p.time - (q.at - p.at)
			if math.Abs(longer) < waiting*step {
				continue
			}
			r.Tempo = append(r.Tempo, Tempo{Teacher: [2]int{p.frame, q.frame}, Learner: [2]int{p.learner(rate), q.learner(rate)}, Wait: int(math.Round(longer * 1000))})
		}
	}
	slices.SortStableFunc(r.Tempo, func(a, b Tempo) int { return a.Teacher[0] - b.Teacher[0] })
}

// told sums up what a difference of 0.3 seconds had to exceed.
func told(all []series, dt, mistake float64) []Limit {
	var out []Limit
	for i := range all {
		s := &all[i]
		if len(out) == 0 || out[len(out)-1].Joint != s.joint {
			out = append(out, Limit{Joint: s.joint})
		}
		row := &out[len(out)-1]
		v := s.judge(s.known, windows[0], dt, mistake)
		var known []float64
		for _, limit := range v.limit {
			if !math.IsInf(limit, 1) {
				known = append(known, limit)
			}
		}
		if len(known) == 0 {
			continue
		}
		usual := median(known)
		switch s.measure {
		case "height":
			row.Percent, row.Height = 100*len(known)/len(v.limit), int(math.Ceil(usual*1000))
		case "place":
			row.Place = int(math.Ceil(usual * 1000))
		case "bend":
			row.Bend = int(math.Ceil(usual))
		case "turn":
			row.Turn = int(math.Ceil(usual))
		}
	}
	return out
}
