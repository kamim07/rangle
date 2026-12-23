package motion

// SegmentLength is the length in metres of a body segment at a height of
// StandardStature: on the published standard body, or as detectors usually see
// it on people. Each end is one joint named twice, or a left and a right joint
// for the middle between them, ordered as in the segment table of the file
// format. Ends that form no segment have length 0.
func SegmentLength(from, to [2]int, standard bool) float64 {
	for _, l := range links {
		if l.from != from || l.to != to {
			continue
		}
		if standard {
			return segments[l.segment].share * StandardStature
		}
		return segments[l.segment].usual * StandardStature
	}
	return 0
}

// OnStandardBody is the movement as Solve gives it with Options.Standard. It
// forgets the person's proportions but keeps the direction of every limb, so
// movements of two people can be laid on top of each other.
func (m *Motion) OnStandardBody() *Motion {
	if m.Standard {
		return m
	}
	out := *m
	out.Standard, out.Frames = true, make([]Pose, len(m.Frames))
	body := bodyOf(StandardStature)
	travel := body.legLength() / m.measureLengths().legLength()
	for i := range m.Frames {
		var p [Joints]vec3
		var states [Joints]State
		for j, s := range m.Frames[i] {
			p[j], states[j] = vecOf(s.Position), s.State
			p[j].z -= soleHeight
		}
		out.Frames[i] = rebuilt(&p, &states, body, travel)
	}
	return &out
}

// rebuilt puts a pose on a body of other lengths. The way over the floor and the
// height of the lower foot grow with the legs; the hips follow.
func rebuilt(p *[Joints]vec3, states *[Joints]State, body lengths, travel float64) Pose {
	q, known := figure(p, states, body)
	if known[LeftHip] == Missing {
		return Pose{}
	}
	shift := p[LeftHip].mid(p[RightHip]).mul(travel)
	if z, ok := lowest(p, &known); ok {
		low, _ := lowest(&q, &known)
		shift.z = z*travel - low
	}
	return placed(&q, &known, shift)
}

// placed puts a figure with its pelvis at the origin where it stood.
func placed(q *[Joints]vec3, known *[Joints]State, shift vec3) Pose {
	var out Pose
	shift.z += soleHeight
	for j := range Joints {
		if known[j] != Missing {
			out[j] = Sample{Position: q[j].add(shift).array(), State: known[j]}
		}
	}
	return out
}
