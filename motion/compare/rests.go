package compare

import "math"

// Whoever stands still looks the same at every moment of it, so likeness cannot
// tell which moments of a rest belong together, nor how long it lasts. A rest is
// therefore found in each of the two by itself. To pass one costs a path next to
// nothing, and how long it lasts is told as a wait and never as a tempo.
const (
	quiet   = 0.05 // metres around its middle in which every joint of somebody at rest stays as seen from the hips, and the hips in the room
	resting = 8    // steps for which they have to stay there: half a second, however slow the rest of the movement is
)

// stillness finds the steps of a movement that belong to a rest.
func stillness(p []pose) []bool {
	out := make([]bool, len(p))
	for from := 0; from+resting <= len(p); from++ {
		if quietly(p[from : from+resting]) {
			for i := range resting {
				out[from+i] = true
			}
		}
	}
	return out
}

// still tells whether somebody rests at a time in seconds.
func (p *person) still(t float64) bool {
	return p.rests[min(int(math.Round(t/step)), len(p.rests)-1)]
}

func quietly(part []pose) bool {
	middle := &part[len(part)/2]
	for i := range part {
		p := &part[i]
		if !p.here() || p.hips.sub(middle.hips).norm() > quiet {
			return false
		}
		for _, j := range outline {
			if both(p, middle, j) && p.at[j].sub(middle.at[j]).norm() > quiet {
				return false
			}
		}
	}
	return true
}

// idle tells whether the way of a path to pair i says nothing about the tempo:
// both stand still, or the one who goes on alone does.
func (p path) idle(i int, still [2][]bool) bool {
	before, pair := p.pairs[i-1], p.pairs[i]
	mine, theirs := still[0][pair[0]], still[1][pair[1]]
	return mine && theirs || mine && pair[1] == before[1] || theirs && pair[0] == before[0]
}

// gathered brings together what one of the two rests longer than the other, as
// one wait in the middle of the rest: the shorter rest belongs to the beginning
// and to the end of the longer one. The path itself has no reason to choose.
func (p path) gathered(still [2][]bool) path {
	pairs := p.pairs
	p.pairs = nil
	for from := 0; from < len(pairs); {
		to := from
		for to < len(pairs) && still[0][pairs[to][0]] && still[1][pairs[to][1]] {
			to++
		}
		to = max(to, from+1)
		first, last := pairs[from], pairs[to-1]
		mine, theirs := last[0]-first[0], last[1]-first[1]
		long, half := max(mine, theirs), min(mine, theirs)/2
		if 2*long < waiting+mine+theirs {
			p.pairs = append(p.pairs, pairs[from:to]...)
		} else {
			for i := range long + 1 {
				p.pairs = append(p.pairs, [2]int{first[0] + max(min(i, half), mine-long+i), first[1] + max(min(i, half), theirs-long+i)})
			}
		}
		from = to
	}
	return p
}

// elapsed counts the seconds of the teacher and of the learner up to a matched
// instant, and by how much they can be off against each other (variance).
type elapsed struct{ mine, theirs, loose float64 }

// wind sets two clocks for every instant. Neither counts a gap, and the second
// one counts only while somebody moves: not while both rest.
func wind(found []match) {
	paused := false
	for i := 1; i < len(found); i++ {
		p, q := &found[i-1], &found[i]
		q.all, q.moving = p.all, p.moving
		rest := p.rest && q.rest
		if !q.fresh || rest {
			q.all.mine, q.all.theirs = q.all.mine+q.at-p.at, q.all.theirs+q.time-p.time
		} else {
			q.all.loose += p.doubt + q.doubt
		}
		// How well the borders of a pause are known counts, too.
		pause := q.fresh || rest
		if pause != paused {
			q.moving.loose += p.doubt
		}
		if paused = pause; !pause {
			q.moving.mine, q.moving.theirs = q.moving.mine+q.at-p.at, q.moving.theirs+q.time-p.time
		}
	}
}

func (m *match) allTime() elapsed    { return m.all }
func (m *match) movingTime() elapsed { return m.moving }

// passed is what a clock counts from one instant to another. loose becomes the
// error (1 sigma) of the difference between the two.
func passed(clockOf func(*match) elapsed, p, q *match) elapsed {
	from, to := clockOf(p), clockOf(q)
	return elapsed{to.mine - from.mine, to.theirs - from.theirs, math.Sqrt(p.doubt + q.doubt + to.loose - from.loose)}
}
