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
	if s.lasts() <= unsaid {
		for place := range seen {
			seen[place] = true // nothing can have been missed
		}
		return nothing, gone, seen
	}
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
	for place := range seen {
		seen[place], gone[place] = 2*looked[place] >= samples, float64(away[place])*step >= movingIn
	}
	stays := float64(slices.Max(aside[:]))*step < movingIn
	switch {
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
	first, last, ends := &found[0], &found[len(found)-1], [2]int{len(a.poses) - 1, len(b.poses) - 1}

	// At an end nobody is told to wait, so going to stand at ease has to be noted.
	mine, theirs := deeds(scene{a, 0, first.at, first.at}, scene{b, 0, first.time, first.time})
	everything = everything && explained(mine, theirs, first.at, first.time) && max(mine, theirs) != eases
	at, to := [2]int{first.frame, first.learner(b.rate)}, [2]int{first.frame, first.learner(b.rate)}
	if mine == something {
		at[0] = 0
	}
	if theirs == something {
		at[1] = 0
	}
	row(at[0], at[1], first.turn)
	r.tell(mine, theirs, at, to, walk, first.turn)

	for i := 1; i < len(found); i++ {
		p, q := &found[i-1], &found[i]
		if !q.fresh {
			row(q.frame, q.learner(b.rate), q.turn)
			continue
		}
		mine, theirs = deeds(scene{a, p.at, q.at, p.at}, scene{b, p.time, q.time, p.time})
		everything = everything && explained(mine, theirs, q.at-p.at, q.time-p.time)
		at, to = [2]int{p.frame, p.learner(b.rate)}, [2]int{q.frame, q.learner(b.rate)}
		if max(mine, theirs) <= eases && !r.wait(found, i, a, b, pace) {
			everything = false
		}
		r.tell(mine, theirs, at, to, walk, p.turn)
		walk(to[0], to[1], q.turn)
	}

	mine, theirs = deeds(scene{a, last.at, a.seconds(), last.at}, scene{b, last.time, b.seconds(), last.time})
	everything = everything && explained(mine, theirs, a.seconds()-last.at, b.seconds()-last.time) && max(mine, theirs) != eases
	at = [2]int{last.frame, last.learner(b.rate)}
	to = at
	if mine == something {
		to[0] = ends[0]
	}
	if theirs == something {
		to[1] = ends[1]
	}
	r.tell(mine, theirs, at, to, walk, last.turn)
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

// explained tells whether the deeds in a gap of some seconds of the teacher and
// of the learner leave nothing open.
func explained(mine, theirs deed, teacher, learner float64) bool {
	if min(teacher, learner) > unsaid && mine != something && theirs != something {
		return false // both go on, but not alike: perhaps they stand still in different ways
	}
	return mine != unclear && theirs != unclear
}
