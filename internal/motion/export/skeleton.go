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
