package compare

import (
	"math"
	"slices"

	"github.com/Hosi121/rangle/motion"
)

type vec [3]float64

func (a vec) add(b vec) vec     { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec) sub(b vec) vec     { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) mul(s float64) vec { return vec{a[0] * s, a[1] * s, a[2] * s} }
func (a vec) dot(b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) norm() float64     { return math.Sqrt(a.dot(a)) }

// turned is a after a turn about the vertical.
func (a vec) turned(sin, cos float64) vec {
	return vec{cos*a[0] - sin*a[1], sin*a[0] + cos*a[1], a[2]}
}

// pose is a figure at one instant, its joints given from the middle of its hips.
// Without hips it has no joints.
type pose struct {
	at    [motion.Joints]vec
	state [motion.Joints]motion.State
	hips  vec
}

func (p *pose) here() bool { return p.state[motion.LeftHip] != motion.Missing }

// both tells whether two cameras saw the joint in each of two poses.
func both(p, q *pose, joint int) bool {
	return p.state[joint] == motion.Measured && q.state[joint] == motion.Measured
}

// person is a movement on the standard body that can be asked for any instant.
type person struct {
	rate  float64
	poses []pose
	error float64 // claimed, without motion.SharedErrorMM, metres
	shown float64 // seconds in which the body was seen
	away  float64 // longest time in seconds in which it was not
	rests []bool  // whether they stand still, for every step
}

func newPerson(m *motion.Motion) *person {
	m = m.OnStandardBody()
	// What detectors get wrong for everybody alike is no difference between two people.
	own := math.Sqrt(max(float64(m.ErrorMM*m.ErrorMM)-motion.SharedErrorMM*motion.SharedErrorMM, 0))
	p := &person{rate: m.FrameRate, poses: make([]pose, len(m.Frames)), error: own / 1000}
	away := 0.0
	for i := range m.Frames {
		f, q := &m.Frames[i], &p.poses[i]
		left, right := f[motion.LeftHip], f[motion.RightHip]
		here := left.State != motion.Missing && right.State != motion.Missing
		// The solver fills in the first and the last moments of a gap.
		if here && slices.ContainsFunc(f[:], func(s motion.Sample) bool { return s.State == motion.Measured }) {
			p.shown, away = p.shown+1/p.rate, 0
		} else {
			away += 1 / p.rate
			p.away = max(p.away, away)
		}
		if !here {
			continue
		}
		q.hips = vec(left.Position).add(right.Position).mul(0.5)
		for j, s := range f {
			if s.State != motion.Missing {
				q.at[j], q.state[j] = vec(s.Position).sub(q.hips), s.State
			}
		}
	}
	p.rests = stillness(p.sampled(step))
	return p
}

func (p *person) seconds() float64 { return float64(len(p.poses)-1) / p.rate }

// when is the pose at a time in seconds, between two frames if need be. A joint
// is only as well known as in the worse of the two.
func (p *person) when(t float64) pose {
	x := min(max(t*p.rate, 0), float64(len(p.poses)-1))
	i := min(int(x), len(p.poses)-2)
	a, b, u := &p.poses[i], &p.poses[i+1], x-float64(i)
	if u < 1e-6 {
		return *a
	}
	if u > 1-1e-6 {
		return *b
	}
	var out pose
	if !a.here() || !b.here() {
		return out
	}
	out.hips = a.hips.mul(1 - u).add(b.hips.mul(u))
	for j := range motion.Joints {
		if out.state[j] = min(a.state[j], b.state[j]); out.state[j] != motion.Missing {
			out.at[j] = a.at[j].mul(1 - u).add(b.at[j].mul(u))
		}
	}
	return out
}

// opposite is the same movement in a mirror: the other side does everything.
func (p *person) opposite() *person {
	out := *p
	out.poses = make([]pose, len(p.poses))
	for i := range p.poses {
		a, b := &p.poses[i], &out.poses[i]
		b.hips = vec{a.hips[0], -a.hips[1], a.hips[2]}
		for j := range motion.Joints {
			k := j
			if j >= motion.LeftShoulder {
				k = j ^ 1
			}
			b.at[k], b.state[k] = vec{a.at[j][0], -a.at[j][1], a.at[j][2]}, a.state[j]
		}
	}
	return &out
}
