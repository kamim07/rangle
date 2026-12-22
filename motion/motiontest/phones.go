package motiontest

import (
	"math"
	"math/rand/v2"

	"github.com/Hosi121/rangle/motion"
)

// Phone is an imaginary camera on a tripod.
type Phone struct {
	Position [3]float64
	rotation mat // world to camera; x right, y down, z forward
	Focal    float64
	// ClockError is how far the phone's own clock is ahead, in seconds.
	ClockError float64
	Width      int
	Height     int
	phase      float64
}

// Conditions describe how badly the phones see. Pixel values refer to an image
// with a long side of 1280 pixels.
type Conditions struct {
	Bias      float64 // fixed error per phone and joint
	Jitter    float64 // error that changes slowly from frame to frame
	Outliers  float64 // share of detections that are plainly wrong
	Hidden    float64 // share of joints reported unseen, in runs
	Exchanged float64 // share of time in which left and right are mixed up, in runs
	ClockStep float64 // error left after the phones compared clocks (1 sigma)
	Tilt      float64 // error of the gravity sensor, radians (1 sigma)
	FrameRate float64
	NoGravity bool
}

// Typical is what a careful amateur can expect; Poor is a bad day.
var (
	Typical = Conditions{Bias: 3, Jitter: 4, Outliers: 0.02, Hidden: 0.06, ClockStep: 0.02, Tilt: 0.02, FrameRate: 30}
	Poor    = Conditions{Bias: 6, Jitter: 7, Outliers: 0.05, Hidden: 0.15, ClockStep: 0.03, Tilt: 0.035, FrameRate: 30}
)

// Place puts one phone at each bearing (degrees), about distance metres away.
func Place(bearings []float64, distance float64, seed uint64) []Phone {
	r := rand.New(rand.NewPCG(seed, 72))
	out := make([]Phone, len(bearings))
	for i, b := range bearings {
		d := distance * (0.88 + 0.24*r.Float64())
		s, c := math.Sincos(b * math.Pi / 180)
		p := vec{d * c, d * s, 0.9 + 0.7*r.Float64()}
		aim := vec{0.4*r.Float64() - 0.2, 0.4*r.Float64() - 0.2, 0.9 + 0.2*r.Float64()}
		m := mul(rz((r.Float64()-0.5)*0.12), towards(p, aim))
		out[i] = Phone{Position: p, rotation: m, Width: 1280, Height: 720,
			Focal: 1280 * (0.72 + 0.18*r.Float64()), ClockError: (r.Float64() - 0.5) * 0.2, phase: r.Float64()}
		if i%2 == 1 && i%3 != 0 {
			// Mixed orientation is normal when several people help.
			out[i].Width, out[i].Height = 720, 1280
		}
	}
	return out
}

// Raise puts phones at another height above the floor and points them at the
// middle of the body.
func Raise(phones []Phone, height float64) {
	for i := range phones {
		phones[i].Position[2] = height
		phones[i].rotation = towards(phones[i].Position, vec{0, 0, 0.95})
	}
}

// towards is the orientation of a level phone at p that looks at aim.
func towards(p, aim vec) mat {
	f := vec{aim[0] - p[0], aim[1] - p[1], aim[2] - p[2]}
	f = scale(f, 1/math.Sqrt(f[0]*f[0]+f[1]*f[1]+f[2]*f[2]))
	right := vec{f[1], -f[0], 0}
	right = scale(right, 1/math.Hypot(right[0], right[1]))
	down := vec{f[1]*right[2] - f[2]*right[1], f[2]*right[0] - f[0]*right[2], f[0]*right[1] - f[1]*right[0]}
	return mat{right[0], right[1], right[2], down[0], down[1], down[2], f[0], f[1], f[2]}
}

// Film returns what each phone would send for a take of the given length.
func Film(a *Athlete, phones []Phone, seconds float64, c Conditions, seed uint64) []*motion.Track {
	out := make([]*motion.Track, len(phones))
	everything := func(now float64) ([motion.Joints]vec, [motion.Joints]bool) { return a.At(now), [motion.Joints]bool{} }
	for i := range phones {
		r := rand.New(rand.NewPCG(seed, 73+uint64(i)))
		out[i] = phones[i].film(everything, seconds, c, r, r)
	}
	return out
}

// scene is what there is to see at one instant, and what is hidden of it.
type scene func(now float64) (joints [motion.Joints]vec, hidden [motion.Joints]bool)

// film draws from own what belongs to the phone, its sensor and its clock, and
// from r what the detector does.
func (p *Phone) film(look scene, seconds float64, c Conditions, r, own *rand.Rand) *motion.Track {
	t := &motion.Track{Width: p.Width, Height: p.Height, ClockSigma: c.ClockStep}
	if !c.NoGravity {
		up := apply(p.rotation, vec{own.NormFloat64() * c.Tilt, own.NormFloat64() * c.Tilt, 1})
		n := math.Sqrt(up[0]*up[0] + up[1]*up[1] + up[2]*up[2])
		t.Up = scale(up, 1/n)
	}
	residual := own.NormFloat64() * c.ClockStep
	var bias, drift [motion.Joints][2]float64
	var hidden [motion.Joints]int
	for j := range motion.Joints {
		for k := range 2 {
			bias[j][k], drift[j][k] = r.NormFloat64()*c.Bias, r.NormFloat64()*c.Jitter
		}
	}
	step := 1 / c.FrameRate
	var mixed [2]int // frames left with exchanged arms and legs
	for now := p.phase * step; now < seconds; now += step * (1 + 0.04*(own.Float64()-0.5)) {
		joints, covered := look(now)
		f := motion.TrackFrame{Time: now + residual}
		for j, at := range joints {
			q := apply(p.rotation, vec{at[0] - p.Position[0], at[1] - p.Position[1], at[2] - p.Position[2]})
			x := p.Focal*q[0]/q[2] + float64(p.Width)/2 + bias[j][0] + drift[j][0]
			y := p.Focal*q[1]/q[2] + float64(p.Height)/2 + bias[j][1] + drift[j][1]
			for k := range 2 {
				drift[j][k] = 0.75*drift[j][k] + 0.66*c.Jitter*r.NormFloat64()
			}
			if hidden[j] > 0 {
				hidden[j]--
				continue
			}
			if r.Float64() < c.Hidden/6 {
				hidden[j] = 2 + r.IntN(8)
				continue
			}
			if r.Float64() < c.Outliers {
				x, y = x+r.NormFloat64()*70, y+r.NormFloat64()*70
			}
			if x <= 0 || y <= 0 || x >= float64(p.Width) || y >= float64(p.Height) || q[2] < 0.3 || covered[j] {
				continue
			}
			f.Points[j] = motion.Point{X: x, Y: y, Confidence: min(max(0.82+0.1*r.NormFloat64(), 0.35), 1)}
		}
		if c.Exchanged > 0 {
			// Runs of 3 to 27 frames: the whole body, only the arms or only the legs.
			// Some start with a frame halfway between both answers.
			halfway := false
			if mixed == [2]int{} && r.Float64() < c.Exchanged/(1-min(c.Exchanged, 0.95))/12 {
				halfway = r.IntN(3) == 0
				length, kind := 3+r.IntN(25), r.IntN(4)
				if kind != 1 {
					mixed[0] = length
				}
				if kind != 2 {
					mixed[1] = length
				}
			}
			for half, joints := range [2][2]int{{motion.LeftShoulder, motion.LeftHip}, {motion.LeftHip, motion.Joints}} {
				if mixed[half] > 0 {
					mixed[half]--
					for j := joints[0]; j < joints[1]; j += 2 {
						p, q := &f.Points[j], &f.Points[j+1]
						if halfway && p.Confidence*q.Confidence > 0 {
							p.X, p.Y, q.X, q.Y = 0.6*p.X+0.4*q.X, 0.6*p.Y+0.4*q.Y, 0.6*q.X+0.4*p.X, 0.6*q.Y+0.4*p.Y
						} else if !halfway {
							*p, *q = *q, *p
						}
					}
				}
			}
		}
		t.Frames = append(t.Frames, f)
	}
	return t
}
