package export

import (
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/Hosi121/rangle/internal/motion"
)

// bone is one joint of the animation skeleton. Its offset leads from the parent
// bone to its own origin in the resting pose: a figure with level arms that
// looks along z.
type bone struct {
	name   string
	parent int
	offset vec
	tip    vec // end of a chain, or zero
}

// writeBVH describes the movement as turns of a fixed skeleton. Extra bones
// without length at the pelvis and the chest let hips, spine and shoulders turn
// separately, so every joint except the heels ends up exactly where it was.
func writeBVH(w io.Writer, m *motion.Motion) error {
	points, shown := filled(m)
	long := func(a, b [2]int) float64 { return span(points, shown, a, b) * 100 }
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

	bones := []bone{
		{name: "Hips", parent: -1},
		{name: "LeftUpLeg", parent: 0, offset: vec{hip, 0, 0}}, {name: "LeftLeg", parent: 1, offset: vec{0, -thigh, 0}}, {name: "LeftFoot", parent: 2, offset: vec{0, -shank, 0}, tip: vec{0, 0, foot}},
		{name: "RightUpLeg", parent: 0, offset: vec{-hip, 0, 0}}, {name: "RightLeg", parent: 4, offset: vec{0, -thigh, 0}}, {name: "RightFoot", parent: 5, offset: vec{0, -shank, 0}, tip: vec{0, 0, foot}},
		{name: "Spine", parent: 0}, {name: "Chest", parent: 7, offset: vec{0, long(hips, shoulders), 0}},
		{name: "Neck", parent: 8}, {name: "Head", parent: 9, offset: vec{0, long(shoulders, one(motion.Head)), 0}, tip: vec{0, 0, long(one(motion.Head), one(motion.Nose))}},
		{name: "LeftArm", parent: 8, offset: vec{shoulder, 0, 0}}, {name: "LeftForeArm", parent: 11, offset: vec{upperArm, 0, 0}}, {name: "LeftHand", parent: 12, offset: vec{forearm, 0, 0}, tip: vec{hand, 0, 0}},
		{name: "RightArm", parent: 8, offset: vec{-shoulder, 0, 0}}, {name: "RightForeArm", parent: 14, offset: vec{-upperArm, 0, 0}}, {name: "RightHand", parent: 15, offset: vec{-forearm, 0, 0}, tip: vec{-hand, 0, 0}},
	}

	var b strings.Builder
	b.WriteString("HIERARCHY\n")
	var tree func(i, depth int)
	tree = func(i, depth int) {
		pad, o := strings.Repeat("\t", depth), bones[i].offset
		kind, channels := "JOINT", "3"
		if i == 0 {
			kind, channels = "ROOT", "6 Xposition Yposition Zposition"
		}
		fmt.Fprintf(&b, "%s%s %s\n%s{\n%s\tOFFSET %s %s %s\n%s\tCHANNELS %s Zrotation Xrotation Yrotation\n", pad, kind, bones[i].name, pad,
			pad, decimal(o[0], 3), decimal(o[1], 3), decimal(o[2], 3), pad, channels)
		for k := i + 1; k < len(bones); k++ {
			if bones[k].parent == i {
				tree(k, depth+1)
			}
		}
		if t := bones[i].tip; t != (vec{}) {
			fmt.Fprintf(&b, "%s\tEnd Site\n%s\t{\n%s\t\tOFFSET %s %s %s\n%s\t}\n", pad, pad, pad, decimal(t[0], 3), decimal(t[1], 3), decimal(t[2], 3), pad)
		}
		fmt.Fprintf(&b, "%s}\n", pad)
	}
	tree(0, 0)

	fmt.Fprintf(&b, "MOTION\nFrames: %d\nFrame Time: %s\n", len(points), decimal(1/m.FrameRate, 7))
	before := make([][3]float64, len(bones))
	for i := range points {
		world := turnsOf(&points[i])
		root := points[i][hips[0]].mid(points[i][hips[1]]).mul(100)
		fmt.Fprintf(&b, "%s %s %s", decimal(root[0], 3), decimal(root[1], 3), decimal(root[2], 3))
		// The hierarchy is written depth first; bones are listed in that order.
		for k := range bones {
			local := world[k]
			if p := bones[k].parent; p >= 0 {
				local = local.under(world[p])
			}
			before[k] = angles(local, before[k])
			fmt.Fprintf(&b, " %s %s %s", decimal(before[k][0], 4), decimal(before[k][1], 4), decimal(before[k][2], 4))
		}
		b.WriteByte('\n')
	}
	_, err := io.WriteString(w, b.String())
	return err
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

// angles splits a turn into rotations about z, x and y, in degrees, applied in
// that order from the parent inwards, and picks the variant closest to the
// previous frame so that no channel jumps by a full circle.
func angles(t turn, before [3]float64) [3]float64 {
	// R = Rz Rx Ry; element [row][column] is t[column][row].
	x := math.Asin(min(max(t[1][2], -1), 1))
	var z, y float64
	if math.Abs(t[1][2]) < 0.999999 {
		z, y = math.Atan2(-t[1][0], t[1][1]), math.Atan2(-t[0][2], t[2][2])
	} else {
		z = math.Atan2(t[0][1], t[0][0])
	}
	const degrees = 180 / math.Pi
	variants := [2][3]float64{{z * degrees, x * degrees, y * degrees}, {z*degrees + 180, 180 - x*degrees, y*degrees + 180}}
	best, least := variants[0], math.Inf(1)
	for _, v := range variants {
		far := 0.0
		for k := range v {
			v[k] -= 360 * math.Round((v[k]-before[k])/360)
			far += math.Abs(v[k] - before[k])
		}
		if far < least-1e-9 {
			best, least = v, far
		}
	}
	return best
}
