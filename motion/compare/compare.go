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
	"strings"

	"github.com/Hosi121/rangle/motion"
)

// Result is made for a page that draws both figures at matched moments. Frames
// count from 0 in their own file.
type Result struct {
	// Matches pairs every frame of the teacher in the common part with the frame
	// of the learner that shows the same instant. The numbers never fall; while one
	// of the two waits, its number stays, and also while the other one does
	// something that Only names, before and after the common part as well. Where
	// steps repeat, they are one of several ways that fit about as well.
	Matches [][2]int `json:"matches"`
	// Turns has one entry per match: by how many degrees to turn the learner
	// about the vertical, counterclockwise from above, so that it lies on the
	// teacher once the middles of the hips are in one place.
	Turns []int `json:"turns"`
	// Findings are the differences that can be told, the clearest first.
	Findings []Finding `json:"findings"`
	// Pace is there when the learner moves faster or slower for most of the time.
	Pace *Pace `json:"pace,omitempty"`
	// Tempo has the parts in which the learner is faster or slower than that, in
	// time order.
	Tempo []Tempo `json:"tempo"`
	// Only has what one of the two does and the other one, who was seen meanwhile,
	// does not, in time order.
	Only []Only `json:"only"`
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

// Only is something that one of the two leaves out: the frames of the one who
// does it, and the frame at which the other one goes on, twice. Between two
// matched moments or at the beginning or end.
type Only struct {
	Teacher [2]int `json:"teacher"`
	Learner [2]int `json:"learner"`
	// About is there when steps repeat and nobody can tell which of them it was.
	// Then somewhere between these frames of both, one of the two goes on for about so
	// many milliseconds of their own longer, positive the learner, besides the pace and
	// the waits that are told.
	About int `json:"about,omitempty"`
}

// Pace is how much faster (positive) or slower the learner moves, in percent of
// the teacher's tempo. How long poses are held is not in it.
type Pace struct {
	Percent int `json:"percent"`
	Limit   int `json:"limit"`
}

// Tempo is a part in which the learner is faster (positive) or slower, compared
// with Pace if there is one, or a rest that one of the two holds for longer.
// Whoever waits stands still in the pose the movement stopped in, or goes to stand
// at ease, with the arms hanging or the hands on the hips, and back again. An arm
// and a leg were seen meanwhile, at least.
type Tempo struct {
	Teacher [2]int `json:"teacher"`
	Learner [2]int `json:"learner"`
	Percent int    `json:"percent"`
	Limit   int    `json:"limit"`
	// Wait is by how many milliseconds longer the learner waits; negative where
	// the teacher does. Percent and Limit are 0 then, and Teacher and Learner reach
	// from the beginning to the end of the rest in either, which may be one instant.
	// What the pace explains is not in it.
	Wait int `json:"wait,omitempty"`
}

// Limit is how large a difference of 0.3 seconds had to be, in half of the
// moments. A measure that was never compared is missing.
type Limit struct {
	Joint   string `json:"joint"`
	Percent int    `json:"percent"`          // of the matched moments in which the joint could be compared
	Height  int    `json:"height,omitempty"` // millimetres
	Place   int    `json:"place,omitempty"`
	Bend    int    `json:"bend,omitempty"` // degrees
	Turn    int    `json:"turn,omitempty"`
}

const (
	whole    = 0.9 // of a movement, less is called a part
	hopeless = 100 // millimetres; the solver refuses recordings that are worse
)

// Movements compares two movements of the same kind. It fails with a
// *motion.Problem, whose reason is a key of Reasons, when they cannot be laid
// side by side.
func Movements(teacher, learner *motion.Motion) (*Result, error) {
	for _, m := range []*motion.Motion{teacher, learner} {
		if m.Duration() < shortest || m.FrameRate < fewest {
			return nil, problem("too_short")
		}
		if m.Duration() > longest {
			return nil, problem("over_a_minute")
		}
		if m.ErrorMM > hopeless {
			return nil, problem("too_uncertain")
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
	r := &Result{Tempo: []Tempo{}, Only: []Only{}}
	pace, limit := usualPace(found, dt)
	everything := r.gaps(found, a, b, pace)
	everything = r.somewhere(found, a, b, pace, rough.tempo) && everything
	all := differences(found)
	scale := strictness(a, b, found, rough.tempo)
	r.Limits = told(all, dt, scale)
	var events []event
	for i := range all {
		for k := range found {
			all[i].known[k] = all[i].known[k] && !found[k].vague
		}
		events = append(events, all[i].events(dt, scale)...)
	}
	r.Findings = grouped(events, found, b.rate)
	r.tempo(found, dt, b.rate, pace, limit)
	r.Notes = r.notes(a, b, everything)
	return r, nil
}

// tempo adds the pace and the parts of another tempo, all in the order of time.
func (r *Result) tempo(found []match, dt, rate, pace, limit float64) {
	if pace != 1 {
		r.Pace = &Pace{int(math.Round(100 * (1/pace - 1))), int(math.Ceil(limit))}
	}
	for _, e := range tempo(found, dt, pace) {
		p, q := &found[e.from], &found[e.to]
		r.Tempo = append(r.Tempo, Tempo{Teacher: [2]int{p.frame, q.frame}, Learner: [2]int{p.learner(rate), q.learner(rate)},
			Percent: int(math.Round(e.size[0])), Limit: int(math.Ceil(e.limit))})
	}
	slices.SortStableFunc(r.Tempo, func(a, b Tempo) int { return a.Teacher[0] - b.Teacher[0] })
}

// enough is the share of the matched moments, in percent, in which a joint has to
// be compared before its silence says anything.
const enough = 50

// notes says what silence means: how much of the body and of the time it covers.
func (r *Result) notes(a, b *person, everything bool) []string {
	sum, bodies, ends := 0, false, false
	for _, l := range r.Limits {
		switch part := l.Joint[strings.Index(l.Joint, "_")+1:]; part {
		case "shoulder", "elbow", "wrist", "knee", "ankle":
			sum, bodies = sum+l.Percent, bodies || l.Percent < enough
		case "hips": // are part of every comparison
		default: // many detectors do not report them at all
			ends = ends || l.Percent < enough
		}
	}
	// In a stretch without one of the two, something could have been done that
	// would have been told had it been seen.
	unseen := max(a.away, b.away) > partly || a.shown < whole*a.seconds() || b.shown < whole*b.seconds()
	notes := []string{}
	add := func(note string, so bool) {
		if so {
			notes = append(notes, note)
		}
	}
	little := sum < 10*enough // ten joints
	add("little_compared", little)
	add("nothing_larger", everything && !little && !unseen && len(r.Findings)+len(r.Tempo)+len(r.Only) == 0 && r.Pace == nil)
	add("part_only", !everything)
	add("body_unseen", unseen)
	add("joints_unseen", bodies)
	add("ends_unseen", ends)
	return notes
}

// told sums up what a difference of 0.3 seconds had to exceed.
func told(all []series, dt, scale float64) []Limit {
	var out []Limit
	for i := range all {
		s := &all[i]
		if len(out) == 0 || out[len(out)-1].Joint != s.joint {
			out = append(out, Limit{Joint: s.joint})
		}
		row := &out[len(out)-1]
		v := s.judge(s.known, windows[0], dt, scale)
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
			row.Height = int(math.Ceil(usual * 1000))
		case "place":
			row.Percent, row.Place = 100*len(known)/len(v.limit), int(math.Ceil(usual*1000))
		case "bend":
			row.Bend = int(math.Ceil(usual))
		case "turn":
			row.Turn = int(math.Ceil(usual))
		}
	}
	return out
}
