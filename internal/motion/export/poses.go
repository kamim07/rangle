package export

import (
	"math"
	"slices"

	"github.com/Hosi121/rangle/internal/motion"
)

// Formats made of turns need one for every bone in every frame, also where the
// recording is silent:
//
//   - A bone points exactly where its ends are. While one of them is not shown it
//     keeps its last turn against its parent, so a body that moves on takes its
//     limbs along. Before the first sighting it has the turn of that sighting,
//     and without any it rests.
//   - How a bone is rolled about itself shows only in what hangs from it, and for
//     a straight limb not at all. So the roll is carried over from frame to frame
//     and corrected as far as each frame tells it.
const (
	// What tells the roll does so by its part across the bone. For a limb that is
	// the sine of the bend: 12 degrees tell nothing yet, 30 degrees everything.
	slightBend, clearBend = 0.2, 0.5
	// Elbows and knees bend one way only, which gives a clear bend its side. Up
	// to 17 degrees they may also be locked, that is bent backwards.
	lockedBend = 0.3
	// A straight limb tells little and most likely is not twisted against its
	// parent: it goes there by this share of the way per frame.
	untwist = 0.1
	// A limb that bends to another side than before is rolled there in steps,
	// except as far as the frames themselves show it rolling.
	rollStep = 15 * math.Pi / 180 // per frame
)

// turn is a rotation given by the images of the x, y and z axes.
type turn [3]vec

var still = turn{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}

func (t turn) apply(v vec) vec { return t[0].mul(v[0]).add(t[1].mul(v[1])).add(t[2].mul(v[2])) }

// undo expresses v in the axes of t.
func (t turn) undo(v vec) vec { return vec{t[0].dot(v), t[1].dot(v), t[2].dot(v)} }

// times is the turn that does inner first.
func (t turn) times(inner turn) turn {
	return turn{t.apply(inner[0]), t.apply(inner[1]), t.apply(inner[2])}
}

// about turns around a unit axis.
func about(axis vec, angle float64) turn {
	s, c := math.Sincos(angle / 2)
	return quaternion{axis[0] * s, axis[1] * s, axis[2] * s, c}.turn()
}

// ramp rises smoothly from 0 at one value to 1 at the other.
func ramp(v, from, to float64) float64 {
	x := min(max((v-from)/(to-from), 0), 1)
	return x * x * (3 - 2*x)
}

// poses finds the path of the hips, and for every bone its turns against its
// parent in all frames.
func poses(points [][motion.Joints]vec, shown [][motion.Joints]bool, bones []bone) (path []vec, turns [][]turn) {
	world := make([][]turn, len(bones))
	turns = make([][]turn, len(bones))
	for k, b := range bones {
		parent := slices.Repeat([]turn{still}, len(points))
		if b.parent >= 0 {
			parent = world[b.parent]
		}
		views := make([]view, len(points))
		for i := range views {
			views[i] = b.look(&points[i], &shown[i], parent[i])
		}
		turns[k], world[k] = b.follow(views), make([]turn, len(points))
		for i := range views {
			world[k][i] = parent[i].times(turns[k][i])
		}
	}
	path = make([]vec, len(points))
	for i := range path {
		path[i] = hips.at(&points[i])
		switch left, right := shown[i][hips[0]], shown[i][hips[1]]; {
		case left && !right:
			path[i] = points[i][hips[0]].sub(world[0][i].apply(bones[1].offset))
		case right && !left:
			path[i] = points[i][hips[1]].add(world[0][i].apply(bones[1].offset))
		case !left && i > 0:
			path[i] = path[i-1]
		}
	}
	return path, turns
}

// view is what one frame shows of a bone, in the axes of its parent.
type view struct {
	seen, told bool // whether it shows where the bone points, and how it is rolled
	aim, rest  vec  // where the bone points, and where the same line points at rest
	side       vec  // the part of the side across the aim: the shorter, the less it tells
}

func (l line) in(p *[motion.Joints]vec, s *[motion.Joints]bool) (direction vec, ok bool) {
	if !l.from.in(s) || !l.to.in(s) {
		return vec{}, false
	}
	direction = l.to.at(p).sub(l.from.at(p)).unit(vec{})
	return direction, direction != vec{}
}

func (b *bone) look(p *[motion.Joints]vec, s *[motion.Joints]bool, parent turn) (v view) {
	var used line
	for _, used = range b.aims {
		var aim vec
		if aim, v.seen = used.in(p, s); v.seen {
			v.aim, v.rest = parent.undo(aim), used.rest
			break
		}
	}
	if !v.seen {
		return v
	}
	up := parent.undo(vec{0, 1, 0})
	switch side, ok := b.side.in(p, s); {
	case b.foot:
		// In the air a foot is in line with its shank. On the floor it lies flat
		// whatever the shank does, as long as that stands.
		flat := ramp(used.to.at(p)[1], 0.12, 0.04) * ramp(up[1], 0.2, 0.6)
		v.side, v.told = vec{0, 1 - flat, 0}.add(up.mul(flat)), true
	case b.side.rest != vec{} && ok:
		v.side, v.told = parent.undo(side), true
	case b.parent < 0:
		v.side = up // for hips without any upper body
	}
	v.side = v.side.without(v.aim)
	return v
}

// follow finds the turns of a bone in all frames. It starts at the first one
// that tells the roll clearly, or at all, and goes on from there to both ends,
// so a limb is not rolled into place while it bends for the first time. If none
// ever tells the roll, every frame stands for itself.
func (b *bone) follow(views []view) []turn {
	last := slices.IndexFunc(views, func(v view) bool { return v.seen })
	if last < 0 {
		return slices.Repeat([]turn{still}, len(views))
	}
	start := slices.IndexFunc(views, func(v view) bool { return v.told && v.side.norm() >= clearBend })
	if start < 0 {
		start = slices.IndexFunc(views, func(v view) bool { return v.told })
	}
	turns := make([]turn, len(views))
	walk := func(from, step int) {
		near, before, limit := still, view{}, rollStep
		for i := from; i >= 0 && i < len(views); i += step {
			if !views[i].seen {
				limit += rollStep // a limb may turn while nobody sees it
				continue
			}
			turns[i] = b.next(near, before, views[i], limit, start < 0 || i == start)
			if start >= 0 {
				near, before, limit = turns[i], views[i], rollStep
			}
		}
	}
	walk(max(start, 0), 1)
	walk(start, -1)
	for i, v := range views {
		if v.seen {
			last = i
		}
		turns[i] = turns[last]
	}
	return turns
}

// next turns a bone from where it was in a neighbouring frame to where it
// points now, by the shortest way, and then about itself as far as the view
// tells how, but no further than limit beyond the roll that is seen since the
// view before. A start has no neighbour to weigh the view against.
func (b *bone) next(near turn, before, v view, limit float64, start bool) turn {
	swing := between(near.apply(v.rest), v.aim).turn()
	t := swing.times(near)
	now, side, share := t.apply(b.side.rest).without(v.aim), v.side, ramp(v.side.norm(), slightBend, clearBend)
	if b.hinge && v.told {
		if b.locks && side.norm() < lockedBend && now.dot(side) < 0 {
			side = side.mul(-1)
		}
		plain := between(v.rest, v.aim).turn().apply(b.side.rest)
		side, share = side.add(plain.mul(slightBend*(1-share))), untwist+(1-untwist)*share
	}
	angle := math.Atan2(v.aim.dot(now.cross(side)), now.dot(side))
	switch {
	case v.side.norm() < 1e-9: // nothing to turn towards; Atan2(0, -0) would be half a turn
		angle = 0
	case start:
	case !v.told:
		angle = 0
	case b.hinge, b.foot:
		// What two clear bends show is no jump but a movement.
		if b.hinge && before.told {
			was := swing.apply(before.side).without(v.aim)
			shown := math.Abs(math.Atan2(v.aim.dot(was.cross(v.side)), was.dot(v.side)))
			limit += shown * ramp(before.side.norm(), slightBend, clearBend) * ramp(v.side.norm(), slightBend, clearBend)
		}
		angle = min(max(angle*share, -limit), limit)
	default:
		angle *= share
	}
	return about(v.aim, angle).times(t)
}
