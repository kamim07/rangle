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
)

// deed is what somebody does while the other one was not matched.
type deed int

const (
	nothing   deed = iota // waits, or the time is too short to matter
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

// does tells what a person does in a scene, and what of the body leaves its place
// for it. Whoever does something leaves the pose of the moment beside the scene.
// Whoever waits stays in one pose, the one two steps inside: a path may be off by
// as much.
func (s scene) does() (deed, places) {
	var gone places
	if s.lasts() <= unsaid {
		return nothing, gone
	}
	inside := min(2*step, s.lasts()/2)
	start, stay := s.when(s.beside), s.when(min(max(s.beside, s.from+inside), s.to-inside))
	samples, seen, stays := 0, 0, true
	var away, aside [len(gone)]int
	for t := s.from; t <= s.to; t += step {
		now := s.when(t)
		if samples++; !now.here() {
			continue
		}
		seen++
		look := func(place int, now, start, stay vec, still float64) {
			if now.sub(start).norm() > moving {
				away[place]++
			}
			if now.sub(stay).norm() > still {
				aside[place]++
			}
			gone[place] = gone[place] || float64(away[place])*step >= movingIn
			stays = stays && float64(aside[place])*step < movingIn
		}
		// Whoever walks or sinks moves the hips, however still the limbs are as seen from them.
		look(motion.Joints, now.hips, start.hips, stay.hips, rooted)
		for _, j := range outline {
			if min(start.state[j], stay.state[j], now.state[j]) != motion.Missing {
				look(j, now.at[j], start.at[j], stay.at[j], staying)
			}
		}
	}
	switch {
	case !start.here() || !stay.here() || 2*seen < samples:
		return unclear, gone
	case stays:
		return nothing, gone
	case gone == places{} || s.lasts() < partly:
		return unclear, gone
	}
	return something, gone
}

// shows tells whether any of some places of the body is seen for at least half of
// a scene.
func (s scene) shows(asked places) bool {
	if s.lasts() <= unsaid {
		return true // nothing can have been missed
	}
	samples := 0
	var seen [len(asked)]int
	for t := s.from; t <= s.to; t += step {
		now := s.when(t)
		samples++
		for place := range asked {
			if asked[place] && now.here() && (place == motion.Joints || now.state[place] != motion.Missing) {
				seen[place]++
			}
		}
	}
	return 2*slices.Max(seen[:]) >= samples
}

// deeds are what the teacher and the learner do in a gap. That one of them alone
// does something is only said if the other one cannot have done the same.
func (a alignment) deeds(teacher, learner scene) (mine, theirs deed) {
	mine, what := teacher.does()
	theirs, that := learner.does()
	if mine == something && !learner.shows(what) {
		mine = unclear
	}
	if theirs == something && !teacher.shows(that) {
		theirs = unclear
	}
	// Whoever moved for about as long, but too little or too briefly to tell what it
	// was, may have done it, and so may whoever did something alike.
	if mine == unclear && 2*teacher.lasts() >= learner.lasts() || theirs == unclear && 2*learner.lasts() >= teacher.lasts() ||
		(mine == something || theirs == something) && a.repeated(teacher, learner) {
		return unclear, unclear
	}
	return mine, theirs
}

const (
	similar = 0.4 // seconds that have to be alike to doubt that only one of them does something
	share   = 0.5 // and which part of what the one does who has less time for it
)

// repeated tells whether a good part of what one of them does in a gap is also
// found in what the other one does, though not long or alike enough to be matched.
func (a alignment) repeated(teacher, learner scene) bool {
	from := [2]int{int(math.Ceil(teacher.from / a.steps[0])), int(math.Ceil(learner.from / a.steps[1]))}
	to := [2]int{min(int(teacher.to/a.steps[0])+1, a.near.n), min(int(learner.to/a.steps[1])+1, a.near.m)}
	p := a.near.best(from, to)
	if len(p.pairs) < 2 || p.mean > sameKind {
		return false
	}
	first, last := p.first(), p.last()
	long := float64(min(last[0]-first[0], last[1]-first[1]))
	return long*step >= similar && long >= share*float64(min(to[0]-from[0], to[1]-from[1]))
}

// gaps fills Matches and Turns, and tells what happens where nothing was matched:
// one of the two waits, or does something that the other one does not. pace is about
// how many seconds the learner takes for one of the teacher. It returns false if
// there is a gap that it cannot explain.
func (r *Result) gaps(found []match, a, b *person, rough alignment, pace float64) bool {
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

	mine, theirs := rough.deeds(scene{a, 0, first.at, first.at}, scene{b, 0, first.time, first.time})
	everything = everything && explained(mine, theirs, first.at, first.time)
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
		mine, theirs = rough.deeds(scene{a, p.at, q.at, p.at}, scene{b, p.time, q.time, p.time})
		everything = everything && explained(mine, theirs, q.at-p.at, q.time-p.time)
		at, to = [2]int{p.frame, p.learner(b.rate)}, [2]int{q.frame, q.learner(b.rate)}
		if mine == nothing && theirs == nothing && !r.wait(found, i, a, b, pace) {
			everything = false
		}
		r.tell(mine, theirs, at, to, walk, p.turn)
		walk(to[0], to[1], q.turn)
	}

	mine, theirs = rough.deeds(scene{a, last.at, a.seconds(), last.at}, scene{b, last.time, b.seconds(), last.time})
	everything = everything && explained(mine, theirs, a.seconds()-last.at, b.seconds()-last.time)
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
	mine, _ := scene{a, p.at, q.at, p.at}.does()
	theirs, _ := scene{b, p.time, q.time, p.time}.does()
	if mine != nothing || theirs != nothing {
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
