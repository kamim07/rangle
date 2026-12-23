package motiontest

import (
	"math"
	"math/rand/v2"

	"github.com/Hosi121/rangle/motion"
)

// Mirror is a flat mirror on a wall or on wheels. The athlete performs around
// the origin.
type Mirror struct {
	Bearing  float64 // degrees, from the athlete towards the mirror
	Distance float64 // metres, from the athlete at the height of one metre
	Tilt     float64 // degrees; positive looks down
	// The mirror reaches from Left to Right, seen from the athlete, and from
	// Bottom to Top, in metres. Without a height it has no edges.
	Left, Right, Bottom, Top float64
}

func (m Mirror) normal() vec {
	s, c := math.Sincos(m.Bearing * math.Pi / 180)
	up, level := math.Sincos(m.Tilt * math.Pi / 180)
	return vec{c * level, s * level, up}
}

func dot(a, b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// before is how far a point lies in front of the mirror.
func (m Mirror) before(p vec) float64 {
	n := m.normal()
	s, c := math.Sincos(m.Bearing * math.Pi / 180)
	return dot(n, vec{m.Distance * c, m.Distance * s, 1}) - dot(n, p)
}

func (m Mirror) reflect(p vec) vec { return add(p, scale(m.normal(), 2*m.before(p))) }

// shows tells whether somebody at eye sees the reflection of p within the edges.
func (m Mirror) shows(eye, p vec) bool {
	if m.Top <= m.Bottom {
		return true
	}
	share := m.before(eye) / (m.before(eye) + m.before(p))
	q := m.reflect(p)
	at := add(eye, scale(add(q, scale(eye, -1)), share))
	s, c := math.Sincos(m.Bearing * math.Pi / 180)
	side := at[0]*s - at[1]*c
	return at[2] >= m.Bottom && at[2] <= m.Top && side >= m.Left && side <= m.Right
}

// PlaceAtMirror puts a phone apart metres from the mirror and aside metres to
// the right of the athlete, who faces the mirror. It points halfway between the
// athlete and the reflection. An upright phone sees more height and less width.
func PlaceAtMirror(m Mirror, apart, aside float64, upright bool, seed uint64) Phone {
	r := rand.New(rand.NewPCG(seed, 74))
	s, c := math.Sincos(m.Bearing * math.Pi / 180)
	forward := m.Distance - apart
	eye := vec{forward*c + aside*s, forward*s - aside*c, 0.9 + 0.5*r.Float64()}
	middle := vec{0, 0, 0.95}
	unit := func(p vec) vec {
		d := add(p, scale(eye, -1))
		return scale(d, 1/math.Sqrt(dot(d, d)))
	}
	aim := add(eye, add(unit(middle), unit(m.reflect(middle))))
	p := Phone{Position: eye, rotation: mul(rz((r.Float64()-0.5)*0.12), towards(eye, aim)), Width: 1280, Height: 720,
		Focal: 1280 * (0.72 + 0.18*r.Float64()), phase: r.Float64()}
	if upright {
		p.Width, p.Height = 720, 1280
	}
	return p
}

// thickness of the body around its bones, in metres.
var thickness = []struct {
	from, to [2]int
	radius   float64
}{
	{[2]int{motion.LeftHip, motion.RightHip}, [2]int{motion.LeftShoulder, motion.RightShoulder}, 0.16},
	{[2]int{motion.Head, motion.Head}, [2]int{motion.Nose, motion.Nose}, 0.10},
	{[2]int{motion.LeftShoulder, motion.LeftShoulder}, [2]int{motion.LeftElbow, motion.LeftElbow}, 0.05},
	{[2]int{motion.RightShoulder, motion.RightShoulder}, [2]int{motion.RightElbow, motion.RightElbow}, 0.05},
	{[2]int{motion.LeftElbow, motion.LeftElbow}, [2]int{motion.LeftHand, motion.LeftHand}, 0.04},
	{[2]int{motion.RightElbow, motion.RightElbow}, [2]int{motion.RightHand, motion.RightHand}, 0.04},
	{[2]int{motion.LeftHip, motion.LeftHip}, [2]int{motion.LeftKnee, motion.LeftKnee}, 0.08},
	{[2]int{motion.RightHip, motion.RightHip}, [2]int{motion.RightKnee, motion.RightKnee}, 0.08},
	{[2]int{motion.LeftKnee, motion.LeftKnee}, [2]int{motion.LeftToe, motion.LeftToe}, 0.06},
	{[2]int{motion.RightKnee, motion.RightKnee}, [2]int{motion.RightToe, motion.RightToe}, 0.06},
}

// FilmMirror returns what one phone sends about the athlete and about the
// reflection, both in the same pictures. The detector names the sides of the
// reflection as if it were a person, so the left hand becomes a right one. The
// error in pixels is the same for both, which makes it larger for the
// reflection, whose body is smaller. The athlete hides parts of the reflection.
func FilmMirror(a *Athlete, m Mirror, p Phone, seconds float64, c Conditions, seed uint64) (direct, reflection *motion.Track) {
	return FilmMirrorOf(a, a.At, m, p, seconds, c, seed)
}

// FilmMirrorOf is FilmMirror where the mirror shows somebody else.
func FilmMirrorOf(a *Athlete, other func(now float64) [motion.Joints][3]float64, m Mirror, p Phone, seconds float64, c Conditions, seed uint64) (direct, reflection *motion.Track) {
	project := func(at vec) (x, y, depth float64) {
		q := apply(p.rotation, add(at, scale(p.Position, -1)))
		return p.Focal * q[0] / q[2], p.Focal * q[1] / q[2], q[2]
	}
	person := func(now float64) ([motion.Joints]vec, [motion.Joints]bool) { return a.At(now), [motion.Joints]bool{} }
	mirrored := func(now float64) (out [motion.Joints]vec, covered [motion.Joints]bool) {
		joints := a.At(now)
		for j, at := range other(now) {
			named := j
			if j >= motion.LeftShoulder {
				named = j ^ 1
			}
			out[named] = m.reflect(at)
			covered[named] = !m.shows(p.Position, at)
			x, y, _ := project(out[named])
			for _, part := range thickness {
				u, v, near := project(scale(add(joints[part.from[0]], joints[part.from[1]]), 0.5))
				s, t, far := project(scale(add(joints[part.to[0]], joints[part.to[1]]), 0.5))
				along := min(max(((x-u)*(s-u)+(y-v)*(t-v))/((s-u)*(s-u)+(t-v)*(t-v)+1e-9), 0), 1)
				if depth := near + along*(far-near); depth > 0 && math.Hypot(x-u-along*(s-u), y-v-along*(t-v)) < part.radius*p.Focal/depth {
					covered[named] = true
				}
			}
		}
		return out, covered
	}
	own := func() *rand.Rand { return rand.New(rand.NewPCG(seed, 75)) }
	direct = p.film(person, seconds, c, rand.New(rand.NewPCG(seed, 76)), own())
	reflection = p.film(mirrored, seconds, c, rand.New(rand.NewPCG(seed, 77)), own())
	return direct, reflection
}
