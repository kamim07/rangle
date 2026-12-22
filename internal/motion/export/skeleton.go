package export

import (
	"math"

	"github.com/Hosi121/rangle/internal/motion"
)

type vec [3]float64

func (a vec) add(b vec) vec        { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec) sub(b vec) vec        { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) mul(s float64) vec    { return vec{a[0] * s, a[1] * s, a[2] * s} }
func (a vec) dot(b vec) float64    { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) norm() float64        { return math.Sqrt(a.dot(a)) }
func (a vec) mid(b vec) vec        { return a.add(b).mul(0.5) }
func (a vec) without(axis vec) vec { return a.sub(axis.mul(a.dot(axis))) }
func (a vec) cross(b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec) unit(fallback vec) vec {
	if n := a.norm(); n > 1e-9 {
		return a.mul(1 / n)
	}
	return fallback
}

// turn is a rotation given by the images of the x, y and z axes.
type turn [3]vec

func (t turn) apply(v vec) vec { return t[0].mul(v[0]).add(t[1].mul(v[1])).add(t[2].mul(v[2])) }

// under expresses t in the axes of parent.
func (t turn) under(parent turn) turn {
	var out turn
	for i := range 3 {
		out[i] = vec{parent[0].dot(t[i]), parent[1].dot(t[i]), parent[2].dot(t[i])}
	}
	return out
}

// facing builds a turn whose axis number main points exactly along direction
// and whose axis number second is as close as possible to hint.
func facing(main int, direction vec, second int, hint vec) turn {
	a := direction.unit(vec{0, 1, 0})
	spare := vec{1, 0, 0}
	if math.Abs(a[0]) > 0.9 {
		spare = vec{0, 0, 1}
	}
	b := hint.without(a).unit(spare.without(a).unit(vec{}))
	third := 3 - main - second
	var out turn
	out[main], out[second] = a, b
	if (main+1)%3 == second {
		out[third] = a.cross(b)
	} else {
		out[third] = b.cross(a)
	}
	return out
}

// upright converts to the axes of animation formats: y up, facing z, the
// figure's left towards x.
func upright(p [3]float64) vec { return vec{p[1], p[2], p[0]} }

// filled returns every joint in upright axes. A missing joint keeps its last
// known place, or its first later one, so that a skeleton never falls apart;
// shown tells which joints are really there.
func filled(m *motion.Motion) (points [][motion.Joints]vec, shown [][motion.Joints]bool) {
	points, shown = make([][motion.Joints]vec, len(m.Frames)), make([][motion.Joints]bool, len(m.Frames))
	for j := range motion.Joints {
		last := -1
		for i := range m.Frames {
			if m.Frames[i][j].State == motion.Missing {
				if last >= 0 {
					points[i][j] = points[last][j]
				}
				continue
			}
			points[i][j], shown[i][j] = upright(m.Frames[i][j].Position), true
			if last < 0 {
				for k := range i {
					points[k][j] = points[i][j]
				}
			}
			last = i
		}
	}
	return points, shown
}

// span is the typical distance between two places of the figure while both are
// really there.
func span(points [][motion.Joints]vec, shown [][motion.Joints]bool, a, b [2]int) float64 {
	sum, n := 0.0, 0.0
	for i := range points {
		s, p := &shown[i], &points[i]
		if s[a[0]] && s[a[1]] && s[b[0]] && s[b[1]] {
			sum, n = sum+p[a[0]].mid(p[a[1]]).sub(p[b[0]].mid(p[b[1]])).norm(), n+1
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

func one(j int) [2]int { return [2]int{j, j} }

var (
	hips      = [2]int{motion.LeftHip, motion.RightHip}
	shoulders = [2]int{motion.LeftShoulder, motion.RightShoulder}
)

// bone is one joint of the animation skeleton. Its offset, in metres, leads from
// the parent bone to its own origin in the resting pose: a figure with level
// arms that looks along z. Extra bones without length at the pelvis and the
// chest let hips, spine and shoulders turn separately, so every joint except the
// heels ends up exactly where it was.
type bone struct {
	name   string // as in most BVH files
	human  string // as in VRM
	parent int
	offset vec
	tip    vec // end of a chain, or zero
}

// skeleton measures the bones. The order must match turnsOf.
func skeleton(points [][motion.Joints]vec, shown [][motion.Joints]bool) []bone {
	long := func(a, b [2]int) float64 { return span(points, shown, a, b) }
	pair := func(a, b int) float64 {
		left, right := long(one(a), one(b)), long(one(a+1), one(b+1))
		if left == 0 || right == 0 {
			return left + right
		}
		return (left + right) / 2
	}
	upperArm, forearm, hand := pair(motion.LeftShoulder, motion.LeftElbow), pair(motion.LeftElbow, motion.LeftWrist), pair(motion.LeftWrist, motion.LeftHand)
	thigh, shank, foot := pair(motion.LeftHip, motion.LeftKnee), pair(motion.LeftKnee, motion.LeftAnkle), pair(motion.LeftAnkle, motion.LeftToe)
	hip, shoulder := long(one(hips[0]), one(hips[1]))/2, long(one(shoulders[0]), one(shoulders[1]))/2
	return []bone{
		{name: "Hips", human: "hips", parent: -1},
		{name: "LeftUpLeg", human: "leftUpperLeg", parent: 0, offset: vec{hip, 0, 0}},
		{name: "LeftLeg", human: "leftLowerLeg", parent: 1, offset: vec{0, -thigh, 0}},
		{name: "LeftFoot", human: "leftFoot", parent: 2, offset: vec{0, -shank, 0}, tip: vec{0, 0, foot}},
		{name: "RightUpLeg", human: "rightUpperLeg", parent: 0, offset: vec{-hip, 0, 0}},
		{name: "RightLeg", human: "rightLowerLeg", parent: 4, offset: vec{0, -thigh, 0}},
		{name: "RightFoot", human: "rightFoot", parent: 5, offset: vec{0, -shank, 0}, tip: vec{0, 0, foot}},
		{name: "Spine", human: "spine", parent: 0},
		{name: "Chest", human: "chest", parent: 7, offset: vec{0, long(hips, shoulders), 0}},
		{name: "Neck", human: "neck", parent: 8},
		{name: "Head", human: "head", parent: 9, offset: vec{0, long(shoulders, one(motion.Head)), 0}, tip: vec{0, 0, long(one(motion.Head), one(motion.Nose))}},
		{name: "LeftArm", human: "leftUpperArm", parent: 8, offset: vec{shoulder, 0, 0}},
		{name: "LeftForeArm", human: "leftLowerArm", parent: 11, offset: vec{upperArm, 0, 0}},
		{name: "LeftHand", human: "leftHand", parent: 12, offset: vec{forearm, 0, 0}, tip: vec{hand, 0, 0}},
		{name: "RightArm", human: "rightUpperArm", parent: 8, offset: vec{-shoulder, 0, 0}},
		{name: "RightForeArm", human: "rightLowerArm", parent: 14, offset: vec{-upperArm, 0, 0}},
		{name: "RightHand", human: "rightHand", parent: 15, offset: vec{-forearm, 0, 0}, tip: vec{-hand, 0, 0}},
	}
}

// turnsOf finds the world turn of every bone in the order used above.
func turnsOf(p *[motion.Joints]vec) [17]turn {
	pelvis, chest := p[hips[0]].mid(p[hips[1]]), p[shoulders[0]].mid(p[shoulders[1]])
	spine := chest.sub(pelvis)
	var out [17]turn
	out[0] = facing(0, p[hips[0]].sub(p[hips[1]]), 1, spine)
	across := p[shoulders[0]].sub(p[shoulders[1]])
	out[7] = facing(1, spine, 0, across)
	out[8] = facing(0, across, 1, spine)
	face := p[motion.Nose].sub(p[motion.Head])
	out[9] = facing(1, p[motion.Head].sub(chest), 2, face)
	out[10] = facing(2, face, 1, out[9][1])
	for side := range 2 {
		sign := 1 - 2*float64(side)
		hip, knee, ankle, toe := p[motion.LeftHip+side], p[motion.LeftKnee+side], p[motion.LeftAnkle+side], p[motion.LeftToe+side]
		// Knees bend about x, which points to the left.
		axis := hinge(knee.sub(hip), ankle.sub(knee), 1, out[0][0])
		out[1+3*side] = facing(1, hip.sub(knee), 0, axis)
		out[2+3*side] = facing(1, knee.sub(ankle), 0, axis)
		out[3+3*side] = facing(2, toe.sub(ankle), 1, out[2+3*side][1])
		shoulder, elbow, wrist, hand := p[motion.LeftShoulder+side], p[motion.LeftElbow+side], p[motion.LeftWrist+side], p[motion.LeftHand+side]
		// Elbows of level arms bend forwards about the vertical.
		bend := hinge(elbow.sub(shoulder), wrist.sub(elbow), -sign, out[8][1])
		out[11+3*side] = facing(0, elbow.sub(shoulder).mul(sign), 1, bend)
		out[12+3*side] = facing(0, wrist.sub(elbow).mul(sign), 1, bend)
		out[13+3*side] = facing(0, hand.sub(wrist).mul(sign), 1, bend)
	}
	return out
}

// hinge is the axis of a bent joint. A straight limb shows none and borrows the
// direction of the part it hangs from.
func hinge(upper, lower vec, sign float64, borrowed vec) vec {
	axis := upper.unit(vec{}).cross(lower.unit(vec{})).mul(sign)
	t := min(max((axis.norm()-0.12)/0.33, 0), 1)
	t = t * t * (3 - 2*t)
	return axis.unit(borrowed).mul(t).add(borrowed.mul(1 - t))
}
