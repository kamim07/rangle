package compare

import (
	"math"
	"slices"

	"github.com/Hosi121/rangle/motion"
)

const (
	moving   = 0.3  // metres by which a joint leaves its place as seen from the hips, or the hips in the room, in somebody who does something
	staying  = 0.1  // metres in which every joint stays, as seen from the hips, in somebody who waits. In between nobody can tell
	rooted   = 0.05 // and in which the hips stay in the room, which are known better than any joint
	movingIn = 0.2  // seconds that it stays away at least; a detector errs for shorter
	partly   = 0.6  // seconds that something of one's own has to last to be told
	unsaid   = 0.3  // seconds of a gap that need no word
	upright  = 1.0  // metres from both ankles up to the shoulders, at least, in somebody who stands at ease; 1.24 if quite straight, 0.84 in a deep squat
)

// deed is what somebody does while the other one was not matched.
type deed int

const (
	nothing   deed = iota // waits, or the time is too short to matter
	eases                 // waits as well, but at ease and not in the pose the movement stopped in
	something             // of their own
	unclear               // hardly seen, too short to tell, or too much for a wait and too little for something
)

// scene is a part of the movement of one of them, in seconds, that was not
// matched, and the matched moment beside it.
type scene struct {
	*person
	from, to, beside float64
}

func (s scene) lasts() float64 { return s.to - s.from }

// places are the joints, and after them the middle of the hips.
type places [motion.Joints + 1]bool

var (
	arms = places{motion.LeftElbow: true, motion.RightElbow: true, motion.LeftWrist: true, motion.RightWrist: true}
	legs = places{motion.LeftKnee: true, motion.RightKnee: true, motion.LeftAnkle: true, motion.RightAnkle: true}
)

// shares tells whether a place is in both.
func (p places) shares(q places) bool {
	for place := range p {
		if p[place] && q[place] {
			return true
		}
	}
	return false
}

// does tells what a person does in a scene, what of the body leaves its place for
// it, and what was seen for at least half of it. Whoever does something leaves the
// pose of the moment beside the scene. Whoever waits stays in one pose, the one two
// steps inside: a path may be off by as much.
func (s scene) does() (done deed, gone, seen places) {
	inside := min(2*step, s.lasts()/2)
	start, stay := s.when(s.beside), s.when(min(max(s.beside, s.from+inside), s.to-inside))
	samples := 0
	var away, aside, looked [len(gone)]int
	for t := s.from; t <= s.to; t += step {
		now := s.when(t)
		if samples++; !now.here() {
			continue
		}
		look := func(place int, now, start, stay vec, still float64) {
			looked[place]++
			if now.sub(start).norm() > moving {
				away[place]++
			}
			if now.sub(stay).norm() > still {
				aside[place]++
			}
		}
		// Whoever walks or sinks moves the hips, however still the limbs are as seen from them.
		look(motion.Joints, now.hips, start.hips, stay.hips, rooted)
		for _, j := range outline {
			if min(start.state[j], stay.state[j], now.state[j]) != motion.Missing {
				look(j, now.at[j], start.at[j], stay.at[j], staying)
			}
		}
	}
	short := s.lasts() <= unsaid // nothing can have been missed
	for place := range seen {
		seen[place], gone[place] = short || 2*looked[place] >= samples, float64(away[place])*step >= movingIn
	}
	stays := float64(slices.Max(aside[:]))*step < movingIn
	switch {
	case short:
		return nothing, gone, seen
	case !start.here() || !stay.here() || !seen[motion.Joints]:
		return unclear, gone, seen
	case stays && seen.shares(arms) && seen.shares(legs):
		return nothing, gone, seen
	case stays || gone == places{} || s.lasts() < partly: // unseen arms may have waved
		return unclear, gone, seen
	case !gone[motion.Joints] && s.relaxes(&start):
		return eases, gone, seen
	}
	return something, gone, seen
}

// relaxes tells whether somebody goes from another pose to standing at ease and
// back again, and stands for at least half of a scene. At an end of the recording
// they stand to its very end.
func (s scene) relaxes(start *pose) bool {
	middle := (s.from + s.to) / 2
	ease := s.when(middle)
	if !ease.atEase() || ease.off(start) < staying {
		return false
	}
	until := func(t, by float64) float64 {
		for next := t + by; s.from <= next && next <= s.to; next += by {
			if now := s.when(next); now.off(&ease) >= staying {
				break
			}
			t = next
		}
		return t
	}
	from, to := until(middle, -step), until(middle, step)
	return 2*(to-from) >= s.lasts() && (s.from > 0 || from < step) && (s.to < s.seconds() || to > s.to-step)
}

// off is how far the joints of two poses are apart on average, as seen from the hips.
func (p *pose) off(q *pose) float64 {
	o := lay(p, q)
	return math.Sqrt(float64(max(o.square-2*o.cos, 0) / max(o.weight, guess)))
}

// atEase tells whether somebody stands on both legs with the arms hanging or the
// hands on the hips.
func (p *pose) atEase() bool {
	for side := range 2 {
		shoulder, elbow, wrist, ankle := motion.LeftShoulder+side, motion.LeftElbow+side, motion.LeftWrist+side, motion.LeftAnkle+side
		if min(p.state[shoulder], p.state[elbow], p.state[wrist], p.state[ankle]) == motion.Missing || p.at[wrist][2] > p.at[elbow][2] || p.at[shoulder][2]-p.at[ankle][2] < upright {
			return false
		}
	}
	return true
}

// deeds are what the teacher and the learner do in a gap. That one of them alone
// does something is only said if the other one cannot have done the same.
func deeds(teacher, learner scene) (mine, theirs deed) {
	mine, what, seen := teacher.does()
	theirs, that, shown := learner.does()
	if mine == something && !what.shares(shown) {
		mine = unclear
	}
	if theirs == something && !that.shares(seen) {
		theirs = unclear
	}
	// Whoever moved for about as long, but too little or too briefly to tell what it
	// was, may have done it.
	if mine == unclear && 2*teacher.lasts() >= learner.lasts() || theirs == unclear && 2*learner.lasts() >= teacher.lasts() {
		return unclear, unclear
	}
	return mine, theirs
}

// gaps fills Matches and Turns, and tells what happens where nothing was matched:
// one of the two waits, or does something that the other one does not. pace is about
// how many seconds the learner takes for one of the teacher. It returns false if
// there is a gap that it cannot explain.
func (r *Result) gaps(found []match, a, b *person, pace float64) bool {
	everything := true
	// row adds one pair of frames, walk goes on to a pair without leaving out a frame.
	row := func(teacher, learner int, turn float64) {
		r.Matches, r.Turns = append(r.Matches, [2]int{teacher, learner}), append(r.Turns, int(math.Round(turn*180/math.Pi)))
	}
	walk := func(teacher, learner int, turn float64) {
		last := r.Matches[len(r.Matches)-1]
		rows := max(teacher-last[0], learner-last[1])
		for k := 1; k <= rows; k++ {
			row(last[0]+k*(teacher-last[0])/rows, last[1]+k*(learner-last[1])/rows, turn)
		}
	}
	for i := range len(found) + 1 {
		// Before the first and after the last matched instant there is a gap as well,
		// with the same instant on both sides.
		p, q := &found[max(i-1, 0)], &found[min(i, len(found)-1)]
		if p != q && !q.fresh {
			row(q.frame, q.learner(b.rate), q.turn)
			continue
		}
		teacher, learner := scene{a, p.at, q.at, p.at}, scene{b, p.time, q.time, p.time}
		if i == 0 {
			teacher.from, learner.from = 0, 0
		} else if p == q {
			teacher.to, learner.to = a.seconds(), b.seconds()
		}
		mine, theirs := deeds(teacher, learner)
		at, to := p.frames(b.rate), q.frames(b.rate)
		if mine == something {
			at[0], to[0] = int(math.Round(teacher.from*a.rate)), int(math.Round(teacher.to*a.rate))
		}
		if theirs == something {
			at[1], to[1] = int(math.Round(learner.from*b.rate)), int(math.Round(learner.to*b.rate))
		}
		if i == 0 {
			row(at[0], at[1], p.turn)
		}
		if mine == unclear || theirs == unclear {
			everything = false
		} else if done := max(mine, theirs); done != something {
			// Nobody is told to wait at an end, so going to stand at ease has to be noted
			// there. If both go on but not alike, perhaps they stand still in different ways.
			if p != q && !r.wait(found, i, a, b, pace) || p == q && done == eases || min(teacher.lasts(), learner.lasts()) > unsaid {
				everything = false
			}
		}
		r.tell(mine, theirs, at, to, walk, p.turn)
		walk(to[0], to[1], q.turn)
	}
	return everything
}

// tell says what only one of the two does between two pairs of frames. When both
// do something of their own, the teacher goes first; the other one stands still
// meanwhile, so that a page shows one after the other.
func (r *Result) tell(mine, theirs deed, at, to [2]int, walk func(teacher, learner int, turn float64), turn float64) {
	if mine == something {
		r.Only = append(r.Only, Only{Teacher: [2]int{at[0], to[0]}, Learner: [2]int{at[1], at[1]}})
		walk(to[0], at[1], turn)
	}
	if theirs == something {
		walk(to[0], at[1], turn)
		r.Only = append(r.Only, Only{Teacher: [2]int{to[0], to[0]}, Learner: [2]int{at[1], to[1]}})
		walk(to[0], to[1], turn)
	}
}

// wait tells how much longer the learner rests around the gap that ends at a
// matched instant. Whoever does everything slowly may also rest slowly, so what
// either the same time or the same pace explains is no difference. It returns
// false if somebody drifts too far in that time to call it a rest.
func (r *Result) wait(found []match, gap int, a, b *person, pace float64) bool {
	from, to := gap-1, gap
	for from > 0 && found[from].rest && !found[from].fresh {
		from--
	}
	for to+1 < len(found) && found[to].rest && !found[to+1].fresh {
		to++
	}
	p, q := &found[from], &found[to]
	last := &found[len(found)-1]
	if p == &found[0] && p.rest || q == last && q.rest {
		return true // how long that lasts depends on when they were recorded
	}
	if min(p.moving.mine, last.moving.mine-q.moving.mine) < resting*step {
		return false // too little movement before or after it to tell when it was
	}
	teacher, learner := q.at-p.at, q.time-p.time
	longer := learner - teacher
	if paced := learner - pace*teacher; paced*longer <= 0 {
		return true
	} else if math.Abs(paced) < math.Abs(longer) {
		longer = paced
	}
	if math.Abs(longer) < max(waiting*step*max(pace, 1), timing*math.Sqrt(p.doubt+q.doubt)) {
		return true
	}
	mine, _, _ := scene{a, p.at, q.at, p.at}.does()
	theirs, _, _ := scene{b, p.time, q.time, p.time}.does()
	if max(mine, theirs) > eases {
		return false
	}
	r.Tempo = append(r.Tempo, Tempo{Teacher: [2]int{p.frame, q.frame}, Learner: [2]int{p.learner(b.rate), q.learner(b.rate)}, Wait: int(math.Round(longer * 1000))})
	return true
}

// somewhere takes back what was told where the learner may as well be at another
// moment of the teacher. What is left are the most likely moments on both sides, and
// with them by how much longer one of the two goes on in between, if neither the tempo
// nor a wait explains it. It returns false if anything was not compared.
func (r *Result) somewhere(found []match, a, b *person, pace, tempo float64) bool {
	everything := true
	if pace != 1 {
		tempo = pace // or no pace is told, and what the tempo of the paths explains is no difference
	}
	for i := 0; i < len(found); i++ {
		p, q, from := r.Matches[0], r.Matches[len(r.Matches)-1], i
		if i > 0 {
			p = found[i-1].frames(b.rate)
		}
		for i < len(found) && found[i].vague {
			i++
		}
		if i < len(found) {
			q = found[i].frames(b.rate)
		}
		undecided := float64(i-from) / a.rate
		everything = everything && undecided <= partly
		if undecided <= blurred {
			continue // nowhere, or only where something else begins or ends
		}
		inside := func(teacher, learner [2]int) bool {
			return p[0] <= teacher[0] && teacher[1] <= q[0] && p[1] <= learner[0] && learner[1] <= q[1]
		}
		r.Only = slices.DeleteFunc(r.Only, func(o Only) bool { return inside(o.Teacher, o.Learner) })
		long, longer := float64(q[0]-p[0])/a.rate, float64(q[1]-p[1])/b.rate
		for _, o := range r.Tempo {
			if inside(o.Teacher, o.Learner) {
				longer -= float64(o.Wait) / 1000
			}
		}
		longer -= min(max(longer, long*min(pace, tempo)), long*max(pace, tempo))
		if longer < 0 {
			longer /= min(pace, tempo) // seconds of the teacher
		}
		if math.Abs(longer) > partly && i-from < len(found) { // or it could be anywhere
			r.Only = append(r.Only, Only{Teacher: [2]int{p[0], q[0]}, Learner: [2]int{p[1], q[1]}, About: int(math.Round(longer * 1000))})
		}
	}
	slices.SortStableFunc(r.Only, func(a, b Only) int { return a.Teacher[0] - b.Teacher[0] })
	return everything
}
