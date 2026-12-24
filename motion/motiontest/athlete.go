// Package motiontest provides an artificial athlete with exactly known joint
// positions, and imaginary phones that film them badly: unsynchronised clocks,
// unknown focal lengths, tilted, biased and noisy detections. It replaces real
// recordings of people in tests and demonstrations.
package motiontest

import (
	"math"
	"math/rand/v2"

	"github.com/Hosi121/rangle/motion"
)

type vec = [3]float64
type mat = [9]float64

// Move is a kind of performance.
type Move string

const (
	Run       Move = "run"       // running on the spot with drifting travel
	Jump      Move = "jump"      // run-up, take-off, flight and landing
	Throw     Move = "throw"     // step and overarm throw
	Cartwheel Move = "cartwheel" // upside down half of the time
)

var Moves = []Move{Run, Jump, Throw, Cartwheel}

// Squats are not one of the Moves: every one is like the one before, so nothing
// tells two of them apart. They begin after two seconds.
const Squats Move = "squats"

// Stand is not one of them either: somebody who hardly moves shows the same
// errors of a detector all the time, and nothing averages them out.
const Stand Move = "stand"

// Athlete is deterministic: the same seed gives the same body and style.
type Athlete struct {
	Move    Move
	Stature float64
	// Signal adds one high jump during the second second.
	Signal bool
	phase  [12]float64
	style  [6]float64
	build  build
}

// build holds shares of the body height.
type build struct{ hips, shoulders, trunk, neck, upperArm, forearm, thigh, shank float64 }

// average is what detectors show of people (motion/skeleton.go). Every
// athlete differs from it by up to 7 percent per part, as people do. The sum from
// head to ankle does not differ, so these tests cannot show an error in size.
var average = build{hips: 0.117, shoulders: 0.191, trunk: 0.290, neck: 0.117, upperArm: 0.161, forearm: 0.141, thigh: 0.232, shank: 0.227}

func NewAthlete(move Move, stature float64, seed uint64) *Athlete {
	r := rand.New(rand.NewPCG(seed, 71))
	a := &Athlete{Move: move, Stature: stature}
	for i := range a.phase {
		a.phase[i] = r.Float64() * 2 * math.Pi
	}
	for i := range a.style {
		a.style[i] = 0.85 + 0.3*r.Float64()
	}
	b := average
	for _, part := range []*float64{&b.hips, &b.shoulders, &b.trunk, &b.neck, &b.upperArm, &b.forearm, &b.thigh, &b.shank} {
		*part *= 0.93 + 0.14*r.Float64()
	}
	// Legs, trunk and neck still have to add up to the height.
	tall := (average.trunk + average.neck + average.thigh + average.shank) / (b.trunk + b.neck + b.thigh + b.shank)
	for _, part := range []*float64{&b.trunk, &b.neck, &b.thigh, &b.shank} {
		*part *= tall
	}
	a.build = b
	return a
}

func mul(a, b mat) mat {
	var o mat
	for i := range 3 {
		for j := range 3 {
			o[3*i+j] = a[3*i]*b[j] + a[3*i+1]*b[3+j] + a[3*i+2]*b[6+j]
		}
	}
	return o
}
func apply(m mat, v vec) vec {
	return vec{m[0]*v[0] + m[1]*v[1] + m[2]*v[2], m[3]*v[0] + m[4]*v[1] + m[5]*v[2], m[6]*v[0] + m[7]*v[1] + m[8]*v[2]}
}
func add(a, b vec) vec           { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func scale(a vec, s float64) vec { return vec{a[0] * s, a[1] * s, a[2] * s} }
func rx(a float64) mat           { s, c := math.Sincos(a); return mat{1, 0, 0, 0, c, -s, 0, s, c} }
func ry(a float64) mat           { s, c := math.Sincos(a); return mat{c, 0, s, 0, 1, 0, -s, 0, c} }
func rz(a float64) mat           { s, c := math.Sincos(a); return mat{c, -s, 0, s, c, 0, 0, 0, 1} }
func ramp(t, from, to float64) float64 { // smooth 0→1
	x := min(max((t-from)/(to-from), 0), 1)
	return x * x * x * (x*(6*x-15) + 10)
}
func bump(t, centre, width float64) float64 { x := (t - centre) / width; return math.Exp(-x * x / 2) }

// limbs are joint angles in radians. Flexion bends elbows forward and knees back.
type limbs struct {
	root                          vec
	body, chest                   mat
	armSwing, armOut, elbow       [2]float64 // left, right
	hipSwing, hipOut, knee, ankle [2]float64
	head                          mat
}

func (a *Athlete) limbs(t float64) limbs {
	p, s := a.phase, a.style
	if a.Move == Stand {
		// The first moment of a throw, with a little sway.
		held := *a
		held.Move = Throw
		l := held.limbs(0.2 + 0.02*math.Sin(2*t))
		l.root = add(l.root, vec{0.01 * math.Sin(t), 0.01 * math.Cos(1.3*t), 0})
		return l
	}
	l := limbs{body: rz(0), chest: rz(0), head: rz(0)}
	stride := 2 * math.Pi * 1.35 * s[0]
	run := func(amount float64) {
		w := stride*t + p[0]
		l.body = mul(rz(0.12*math.Sin(w)*amount), ry(0.10*amount))
		l.chest = rz(-0.35 * math.Sin(w) * amount)
		for side, sign := range [2]float64{1, -1} {
			l.hipSwing[side] = 0.85 * s[1] * math.Sin(w) * sign * amount
			l.knee[side] = 0.25 + 0.95*s[2]*(0.5+0.5*math.Sin(w*1+math.Pi/2*sign+0.9))*amount
			l.armSwing[side] = -0.8 * s[3] * math.Sin(w) * sign * amount
			l.elbow[side] = 0.35 + 1.1*amount
			l.armOut[side], l.hipOut[side], l.ankle[side] = 0.12, 0.05, 0.15*math.Sin(w*sign)
		}
		l.root[2] = 0.035 * math.Cos(2*w) * amount
	}
	switch a.Move {
	case Jump:
		take, land := 1.75, 2.35
		run(1 - ramp(t, 1.35, 1.75))
		crouch := bump(t, 1.52, 0.11) + 0.8*bump(t, land+0.10, 0.12)
		flight := ramp(t, take-0.08, take+0.10) * (1 - ramp(t, land-0.08, land+0.05))
		air := min(max((t-take)/(land-take), 0), 1)
		l.root[0] = 1.5*t - 3.2 - 1.2*math.Max(0, t-2.6)*ramp(t, 2.5, 2.9)
		l.root[2] += 2.2 * air * (1 - air) * 0.9
		for side := range 2 {
			l.armSwing[side] += 2.5*flight*s[4] - 0.9*crouch
			l.hipSwing[side] += 0.9*flight*(0.6+0.4*air) + 0.7*crouch
			l.knee[side] += 0.6*flight + 1.2*crouch
			l.armOut[side] += 0.25 * flight
		}
		l.body = mul(l.body, ry(0.25*crouch-0.15*flight))
	case Throw:
		run(0.35 * (1 - ramp(t, 0.9, 1.3)))
		wind, release := ramp(t, 1.0, 1.6)*(1-ramp(t, 1.75, 1.95)), ramp(t, 1.75, 2.05)*(1-0.7*ramp(t, 2.3, 2.9))
		l.body = mul(l.body, rz(-0.9*wind+0.5*release))
		l.chest = mul(l.chest, mul(rz(-0.5*wind+0.6*release), ry(0.45*release)))
		l.armSwing[1] += -0.4*wind + 2.6*release
		l.armOut[1] += 1.45 * wind * s[4]
		l.elbow[1] += 1.2*wind - 0.3*release
		l.armSwing[0] += 1.2*wind - 0.5*release
		l.hipSwing[0] += 0.9*wind*(1-release) + 0.45*release
		l.knee[0] += 0.7 * wind
		l.hipSwing[1] += -0.45 * release
		l.root[0] = 0.5*ramp(t, 1.4, 2.1) - 0.2
	case Cartwheel:
		roll := 2 * math.Pi * (ramp(t, 1.0, 2.2) + ramp(t, 2.7, 3.9))
		run(0.15 * (1 - ramp(t, 0.6, 1.0)))
		active := ramp(t, 0.6, 1.0)
		l.body = mul(rx(-roll), l.body)
		l.root[1] = 1.0*(ramp(t, 1.0, 2.2)-ramp(t, 2.7, 3.9)) - 0.5
		// The hips are highest when upright or upside down.
		l.root[2] += 0.10*math.Cos(2*roll)*active - 0.06*active
		for side := range 2 {
			l.armSwing[side] += 0.15 * active
			l.armOut[side] += 2.35 * active
			l.elbow[side] = 0.35 - 0.25*active
			l.hipOut[side] += 0.75 * active * s[5]
			l.knee[side] = 0.25 - 0.17*active
		}
	case Squats:
		down := 0.5 - 0.5*math.Cos(2*math.Pi*math.Max(t-2, 0)/1.8)
		hip, knee := 1.5*s[1]*down, 2.0*s[2]*down
		for side := range 2 {
			l.hipSwing[side], l.knee[side], l.armSwing[side], l.elbow[side] = hip, knee, 1.4*down, 0.2
			l.hipOut[side], l.armOut[side] = 0.12, 0.1
		}
		l.body = ry(0.5 * down)
		// The feet stay where they are.
		b := a.build
		l.root[0] = -(b.thigh*math.Sin(hip-0.5*down) - b.shank*math.Sin(knee-hip+0.5*down)) * a.Stature
		l.root[2] = -(b.thigh*(1-math.Cos(hip-0.5*down)) + b.shank*(1-math.Cos(knee-hip+0.5*down))) * a.Stature
	default:
		run(1)
		l.root[0], l.root[1] = 0.7*math.Sin(1.3*t+p[1]), 0.5*math.Sin(1.1*t+p[2])
		l.body = mul(rz(0.8*math.Sin(0.9*t+p[3])), l.body)
	}
	if a.Signal {
		air := min(max((t-1.2)/0.55, 0), 1)
		up := ramp(t, 1.1, 1.3) * (1 - ramp(t, 1.65, 1.85))
		l.root[2] += 1.5 * air * (1 - air)
		for side := range 2 {
			l.armSwing[side] += 2.8 * up
		}
	}
	return l
}

// At returns the 20 joint positions at time t in metres, z up.
func (a *Athlete) At(t float64) [motion.Joints][3]float64 {
	h, b := a.Stature, a.build
	l := a.limbs(t)
	pelvis := add(vec{l.root[0], l.root[1], l.root[2]}, vec{0, 0, (b.thigh + b.shank + 0.035) * h})
	var q [motion.Joints][3]float64
	from := func(o vec, m mat, v vec) vec { return add(o, apply(m, scale(v, h))) }
	q[motion.LeftHip], q[motion.RightHip] = from(pelvis, l.body, vec{0, b.hips / 2, 0}), from(pelvis, l.body, vec{0, -b.hips / 2, 0})
	chest := mul(l.body, l.chest)
	neckAt := from(pelvis, l.body, vec{0, 0, b.trunk})
	q[motion.LeftShoulder], q[motion.RightShoulder] = from(neckAt, chest, vec{0, b.shoulders / 2, 0}), from(neckAt, chest, vec{0, -b.shoulders / 2, 0})
	head := mul(chest, l.head)
	q[motion.Head] = from(neckAt, chest, vec{0.012, 0, b.neck})
	q[motion.Nose] = from(q[motion.Head], head, vec{0.060, 0, 0.004})
	for side, sign := range [2]float64{1, -1} {
		j := func(left int) int { return left + side }
		arm := mul(chest, mul(ry(-l.armSwing[side]), rx(sign*l.armOut[side])))
		q[j(motion.LeftElbow)] = from(q[j(motion.LeftShoulder)], arm, vec{0, 0, -b.upperArm})
		fore := mul(arm, ry(-l.elbow[side]))
		q[j(motion.LeftWrist)] = from(q[j(motion.LeftElbow)], fore, vec{0, 0, -b.forearm})
		q[j(motion.LeftHand)] = from(q[j(motion.LeftWrist)], fore, vec{0.008, 0, -0.049})
		leg := mul(l.body, mul(ry(-l.hipSwing[side]), rx(sign*l.hipOut[side])))
		q[j(motion.LeftKnee)] = from(q[j(motion.LeftHip)], leg, vec{0, 0, -b.thigh})
		calf := mul(leg, ry(l.knee[side]))
		q[j(motion.LeftAnkle)] = from(q[j(motion.LeftKnee)], calf, vec{0, 0, -b.shank})
		sole := mul(calf, ry(l.ankle[side]))
		q[j(motion.LeftHeel)] = from(q[j(motion.LeftAnkle)], sole, vec{-0.026, 0, -0.030})
		q[j(motion.LeftToe)] = from(q[j(motion.LeftAnkle)], sole, vec{0.089, sign * 0.012, -0.030})
	}
	return q
}
