package compare

import (
	"math"
	"slices"

	"github.com/Hosi121/rangle/motion"
)

const (
	moving   = 0.3 // metres by which a joint leaves its place, as seen from the hips, in somebody who does something
	movingIn = 0.2 // seconds that it stays away at least; a detector errs for shorter
	partly   = 0.6 // seconds that something of one's own has to last to be told
	unsaid   = 0.3 // seconds of a gap that need no word
)

// deed is what somebody does while the other one was not matched.
type deed int

const (
	nothing   deed = iota // waits, or the time is too short to matter
	something             // of their own
	unclear               // hardly seen, or too short to tell
)

// does tells what a person does in a part of the movement. Whoever waits stays
// as in the matched moment beside it.
func (p *person) does(from, to, beside float64) deed {
	if to-from <= unsaid {
		return nothing
	}
	start := p.when(beside)
	samples, seen := 0, 0
	var away [motion.Joints]int
	for t := from; t <= to; t += step {
		now := p.when(t)
		if samples++; !now.here() {
			continue
		}
		seen++
		for _, j := range outline {
			if start.state[j] != motion.Missing && now.state[j] != motion.Missing && now.at[j].sub(start.at[j]).norm() > moving {
				away[j]++
			}
		}
	}
	switch {
	case !start.here() || 2*seen < samples:
		return unclear
	case float64(slices.Max(away[:]))*step < movingIn:
		return nothing
	case to-from < partly:
		return unclear
	}
	return something
}

// gaps fills Matches and Turns, and tells what happens where nothing was matched:
// one of the two waits, or does something that the other one does not. It returns
// false if there is a gap that it cannot explain.
func (r *Result) gaps(found []match, a, b *person, tempo float64) bool {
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

	mine, theirs := a.does(0, first.at, first.at), b.does(0, first.time, first.time)
	everything = everything && explained(mine, theirs, first.at, first.time, true)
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
		mine, theirs = a.does(p.at, q.at, p.at), b.does(p.time, q.time, p.time)
		everything = everything && explained(mine, theirs, q.at-p.at, q.time-p.time, false)
		at, to = [2]int{p.frame, p.learner(b.rate)}, [2]int{q.frame, q.learner(b.rate)}
		if longer := q.time - p.time - tempo*(q.at-p.at); mine == nothing && theirs == nothing && math.Abs(longer) >= waiting*step*max(tempo, 1) {
			r.Tempo = append(r.Tempo, Tempo{Teacher: [2]int{at[0], to[0]}, Learner: [2]int{at[1], to[1]}, Wait: int(math.Round(longer * 1000))})
		}
		r.tell(mine, theirs, at, to, walk, p.turn)
		walk(to[0], to[1], q.turn)
	}

	mine, theirs = a.does(last.at, a.seconds(), last.at), b.does(last.time, b.seconds(), last.time)
	everything = everything && explained(mine, theirs, a.seconds()-last.at, b.seconds()-last.time, true)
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

// explained tells whether the deeds in a gap of some seconds of the teacher and
// of the learner leave nothing open.
func explained(mine, theirs deed, teacher, learner float64, end bool) bool {
	if min(teacher, learner) > unsaid && mine != something && theirs != something {
		return false // both go on, but not alike: perhaps they stand still in different ways
	}
	if end && min(teacher, learner) <= unsaid {
		// A bit more that only one of them has at an end is no difference: they were
		// recorded for a different time.
		return !(mine == unclear && teacher >= partly || theirs == unclear && learner >= partly)
	}
	return mine != unclear && theirs != unclear
}
