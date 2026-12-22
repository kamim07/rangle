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

// upright converts to the axes of animation formats: y up, facing z, the
// figure's left towards x.
func upright(p [3]float64) vec { return vec{p[1], p[2], p[0]} }

// filled returns every joint in upright axes. A missing joint keeps its last
// known place, or its first later one; one that was never seen stays with the
// joint it hangs from, two places earlier in the list. shown tells which joints
// are really there.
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
		if last < 0 {
			for i := range points {
				points[i][j] = points[i][max(j-2, 0)]
			}
		}
	}
	return points, shown
}

// place is one joint named twice, or the middle of a left and a right one.
type place [2]int

func one(j int) place { return place{j, j} }

func (a place) at(p *[motion.Joints]vec) vec   { return p[a[0]].mid(p[a[1]]) }
func (a place) in(s *[motion.Joints]bool) bool { return s[a[0]] && s[a[1]] }

var (
	hips      = place{motion.LeftHip, motion.RightHip}
	shoulders = place{motion.LeftShoulder, motion.RightShoulder}
)

// span is the typical distance between two places of the figure while both are
// really there, or 0.
func span(points [][motion.Joints]vec, shown [][motion.Joints]bool, a, b place) float64 {
	sum, n := 0.0, 0.0
	for i := range points {
		if a.in(&shown[i]) && b.in(&shown[i]) {
			sum, n = sum+a.at(&points[i]).sub(b.at(&points[i])).norm(), n+1
		}
	}
	return sum / max(n, 1)
}

const (
	upperArm = iota
	forearm
	hand
	thigh
	shank
	foot
	hipWidth
	shoulderWidth
	trunk
	neck
	face
)

// segments are the lengths of a skeleton. Of the limbs, which come first, only
// the left ones are listed: a joint of the right side follows its left one.
var segments = [...][2]place{
	upperArm:      {one(motion.LeftShoulder), one(motion.LeftElbow)},
	forearm:       {one(motion.LeftElbow), one(motion.LeftWrist)},
	hand:          {one(motion.LeftWrist), one(motion.LeftHand)},
	thigh:         {one(motion.LeftHip), one(motion.LeftKnee)},
	shank:         {one(motion.LeftKnee), one(motion.LeftAnkle)},
	foot:          {one(motion.LeftAnkle), one(motion.LeftToe)},
	hipWidth:      {one(motion.LeftHip), one(motion.RightHip)},
	shoulderWidth: {one(motion.LeftShoulder), one(motion.RightShoulder)},
	trunk:         {hips, shoulders},
	neck:          {shoulders, one(motion.Head)},
	face:          {one(motion.Head), one(motion.Nose)},
}

// lengths measures the segments, both sides alike. One that was never seen has
// its length on the standard body, or else the one that people usually have,
// enlarged or reduced like the segments that were seen.
func lengths(m *motion.Motion, points [][motion.Joints]vec, shown [][motion.Joints]bool) (long [len(segments)]float64) {
	var usual [len(segments)]float64
	seen, expected := 0.0, 0.0
	for k, s := range segments {
		usual[k] = motion.SegmentLength(s[0], s[1], m.Standard)
		long[k] = span(points, shown, s[0], s[1])
		if k <= foot {
			right := span(points, shown, one(s[0][0]+1), one(s[1][0]+1))
			if long[k] == 0 || right == 0 {
				long[k] += right
			} else {
				long[k] = (long[k] + right) / 2
			}
		}
		if long[k] > 0 {
			seen, expected = seen+long[k], expected+usual[k]
		}
	}
	scale := 1.0
	if expected > 0 && !m.Standard {
		scale = seen / expected
	}
	for k := range long {
		if long[k] == 0 {
			long[k] = usual[k] * scale
		}
	}
	return long
}

// usualSlope is the slope of a foot whose heel was never seen, in radians: an
// ankle lies about 3 % of the height above the sole, and 9.5 % from the toes.
const usualSlope = 0.32

// slope is the angle by which the line from ankle to toe runs down while the
// sole is level. The recording shows it as the angle between that line and the
// one from heel to toe.
func slope(points [][motion.Joints]vec, shown [][motion.Joints]bool) float64 {
	sum, n := 0.0, 0.0
	for i := range points {
		for side := range 2 {
			ankle, heel, toe := motion.LeftAnkle+side, motion.LeftHeel+side, motion.LeftToe+side
			if s, p := &shown[i], &points[i]; s[ankle] && s[heel] && s[toe] {
				a, b := p[toe].sub(p[ankle]), p[toe].sub(p[heel])
				sum, n = sum+math.Atan2(a.cross(b).norm(), a.dot(b)), n+1
			}
		}
	}
	if n == 0 {
		return usualSlope
	}
	return sum / n
}

// line is a direction that two places show.
type line struct {
	from, to place
	rest     vec // where it points in the resting pose
}

// bone is one joint of the animation skeleton. Its offset, in metres, leads from
// the parent bone to its own origin in the resting pose: a figure with level
// arms and flat feet that looks along z. Extra bones without length at the
// pelvis and the chest let hips, spine and shoulders turn separately, so every
// joint except the heels ends up exactly where it was.
type bone struct {
	name   string // as in most BVH files
	human  string // as in VRM
	parent int
	offset vec
	tip    vec    // end of a chain, or zero
	aims   []line // the first one that is shown tells exactly where the bone points
	side   line   // tells how it is rolled about itself, if anything does
	hinge  bool   // the side is the next part of a limb and tells something only while the joint is bent
	locks  bool   // that joint may also be bent the wrong way a little
	foot   bool   // the side is what is up for a foot
}

// skeleton measures the bones and lists them depth first. Feet are aimed by
// their toes, which puts those exactly where they were, or by their soles.
func skeleton(m *motion.Motion, points [][motion.Joints]vec, shown [][motion.Joints]bool, soles bool) []bone {
	long, tilt := lengths(m, points, shown), slope(points, shown)
	x, y, z := vec{1, 0, 0}, vec{0, 1, 0}, vec{0, 0, 1}
	down, behind, toes := vec{0, -1, 0}, vec{0, 0, -1}, vec{0, -math.Sin(tilt), math.Cos(tilt)}
	spine, across, front := line{hips, shoulders, y}, line{one(shoulders[1]), one(shoulders[0]), x}, line{one(motion.Head), one(motion.Nose), z}

	bones := []bone{{name: "Hips", human: "hips", parent: -1, aims: []line{{one(hips[1]), one(hips[0]), x}}, side: spine}}
	for side, sign := range [2]float64{1, -1} {
		name, human, first := [2]string{"Left", "Right"}[side], [2]string{"left", "right"}[side], len(bones)
		hip, knee, ankle := one(motion.LeftHip+side), one(motion.LeftKnee+side), one(motion.LeftAnkle+side)
		heel, toe := one(motion.LeftHeel+side), one(motion.LeftToe+side)
		aims := []line{{ankle, toe, toes}}
		if soles {
			aims = []line{{heel, toe, z}, aims[0]}
		}
		bones = append(bones,
			// Knees bend backwards.
			bone{name: name + "UpLeg", human: human + "UpperLeg", parent: 0, offset: x.mul(sign * long[hipWidth] / 2), aims: []line{{hip, knee, down}}, side: line{knee, ankle, behind}, hinge: true, locks: true},
			bone{name: name + "Leg", human: human + "LowerLeg", parent: first, offset: down.mul(long[thigh]), aims: []line{{knee, ankle, down}}},
			bone{name: name + "Foot", human: human + "Foot", parent: first + 1, offset: down.mul(long[shank]), tip: toes.mul(long[foot]), aims: aims, side: line{rest: y}, foot: true})
	}
	torso := len(bones)
	bones = append(bones,
		bone{name: "Spine", human: "spine", parent: 0, aims: []line{spine}, side: across},
		bone{name: "Chest", human: "chest", parent: torso, offset: y.mul(long[trunk]), aims: []line{across}, side: spine},
		bone{name: "Neck", human: "neck", parent: torso + 1, aims: []line{{shoulders, one(motion.Head), y}}, side: front},
		bone{name: "Head", human: "head", parent: torso + 2, offset: y.mul(long[neck]), tip: z.mul(long[face]), aims: []line{front}})
	for side, sign := range [2]float64{1, -1} {
		name, human, first, out := [2]string{"Left", "Right"}[side], [2]string{"left", "right"}[side], len(bones), x.mul(sign)
		shoulder, elbow, wrist, tip := one(motion.LeftShoulder+side), one(motion.LeftElbow+side), one(motion.LeftWrist+side), one(motion.LeftHand+side)
		bones = append(bones,
			// Elbows of level arms bend forwards.
			bone{name: name + "Arm", human: human + "UpperArm", parent: torso + 1, offset: out.mul(long[shoulderWidth] / 2), aims: []line{{shoulder, elbow, out}}, side: line{elbow, wrist, z}, hinge: true, locks: true},
			bone{name: name + "ForeArm", human: human + "LowerArm", parent: first, offset: out.mul(long[upperArm]), aims: []line{{elbow, wrist, out}}},
			bone{name: name + "Hand", human: human + "Hand", parent: first + 1, offset: out.mul(long[forearm]), tip: out.mul(long[hand]), aims: []line{{wrist, tip, out}}})
	}
	return bones
}
