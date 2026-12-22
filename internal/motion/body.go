package motion

import "math"

// parents is the order in which a figure is rebuilt outwards from the pelvis.
// Hips and shoulders hang from the midpoints, so their parent is the pelvis or
// the chest rather than a joint.
var parents = [...]struct{ joint, parent, segment int }{
	{LeftElbow, LeftShoulder, upperArm}, {RightElbow, RightShoulder, upperArm},
	{LeftWrist, LeftElbow, forearm}, {RightWrist, RightElbow, forearm},
	{LeftHand, LeftWrist, hand}, {RightHand, RightWrist, hand},
	{LeftKnee, LeftHip, thigh}, {RightKnee, RightHip, thigh},
	{LeftAnkle, LeftKnee, shank}, {RightAnkle, RightKnee, shank},
	{LeftHeel, LeftAnkle, heel}, {RightHeel, RightAnkle, heel},
	{LeftToe, LeftAnkle, foot}, {RightToe, RightAnkle, foot},
	{Nose, Head, face},
}

// figure rebuilds one pose with exact segment lengths, keeping the direction of
// every segment. With the subject's own lengths this removes limb length
// jitter; with the standard body it also removes the subject's proportions. The
// pelvis stays at the origin. A joint whose chain to the pelvis is broken is
// reported Missing, because its place on the new body is unknown.
func figure(p *[Joints]vec3, states *[Joints]State, body lengths) ([Joints]vec3, [Joints]State) {
	var q [Joints]vec3
	var known [Joints]State
	if states[LeftHip] == Missing || states[RightHip] == Missing {
		return q, known
	}
	hipsAt := p[LeftHip].mid(p[RightHip])
	across := p[LeftHip].sub(p[RightHip]).unit(vec3{0, 1, 0})
	q[LeftHip], q[RightHip] = across.mul(body[hips]/2), across.mul(-body[hips]/2)
	known[LeftHip], known[RightHip] = states[LeftHip], states[RightHip]
	if states[LeftShoulder] != Missing && states[RightShoulder] != Missing {
		chestAt := p[LeftShoulder].mid(p[RightShoulder])
		chest := chestAt.sub(hipsAt).unit(vec3{0, 0, 1}).mul(body[trunk])
		wide := p[LeftShoulder].sub(p[RightShoulder]).unit(across)
		q[LeftShoulder], q[RightShoulder] = chest.add(wide.mul(body[shoulders]/2)), chest.sub(wide.mul(body[shoulders]/2))
		known[LeftShoulder], known[RightShoulder] = states[LeftShoulder], states[RightShoulder]
		if states[Head] != Missing {
			q[Head] = chest.add(p[Head].sub(chestAt).unit(chest.unit(vec3{0, 0, 1})).mul(body[neck]))
			known[Head] = states[Head]
		}
	}
	for _, s := range parents {
		if states[s.joint] == Missing || known[s.parent] == Missing {
			continue
		}
		q[s.joint] = q[s.parent].add(p[s.joint].sub(p[s.parent]).unit(vec3{0, 0, -1}).mul(body[s.segment]))
		known[s.joint] = states[s.joint]
	}
	return q, known
}

// legLength is the hip-to-ankle length used to rescale travel for the standard
// body, so that steps still land where shorter or longer legs reach.
func (l lengths) legLength() float64 { return l[thigh] + l[shank] }

var feet = [2][3]int{{LeftAnkle, LeftHeel, LeftToe}, {RightAnkle, RightHeel, RightToe}}

// ankleHeight is how far an ankle lies above heel and toe when a foot is flat.
const ankleHeight = 0.045

// lowest is the height of the lowest visible point of a foot, or where heel and
// toe would be when only an ankle was seen.
func lowest(p *[Joints]vec3, states *[Joints]State) (float64, bool) {
	z := math.Inf(1)
	for _, foot := range feet {
		ankle, heel, toe := foot[0], foot[1], foot[2]
		if states[ankle] != Missing {
			drop := 0.0
			if states[heel] == Missing && states[toe] == Missing {
				drop = ankleHeight
			}
			z = min(z, p[ankle][2]-drop)
		}
		for _, j := range foot[1:] {
			if states[j] != Missing {
				z = min(z, p[j][2])
			}
		}
	}
	return z, !math.IsInf(z, 1)
}
