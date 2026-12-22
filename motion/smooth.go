package motion

import "math"

// track3 is one joint over time with its measurement uncertainty.
type track3 struct {
	at       []vec3
	variance []float64 // per axis, square metres; +Inf when unseen
}

// Limbs rest, swing and strike within one take. A single smoothing strength
// would either round off the strike or leave tremor in the rest, and tremor
// costs both quality and bytes. The allowed change of acceleration therefore
// follows the acceleration found in the previous pass.
const (
	restJerk   = 30.0   // (m/s³)²·s for a joint that hardly moves
	strikeJerk = 4.0e5  // the most a limb is allowed
	jerkGain   = 6.0    // growth with squared acceleration
	firstJerk  = 4.0e3  // before any acceleration is known
	activity   = 0.05   // seconds over which acceleration is averaged
	outlier    = 9.0    // squared deviations beyond which a sighting is dropped
	leeway     = 0.0004 // square metres of model error always tolerated
)

// settle smooths repeatedly, adapting to the movement and dropping sightings
// that no human limb could have reached given their neighbours. A wrong
// detection seen by only two phones often agrees with both of them, so time is
// the only witness left.
func (in *track3) settle(dt float64) track3 {
	n := len(in.at)
	jerk := make([]float64, n)
	for i := range jerk {
		jerk[i] = firstJerk
	}
	out, acceleration := smoothTrack(*in, jerk, dt)
	reach := max(int(math.Round(activity/dt)), 1)
	for range 4 {
		for i := range in.at {
			if math.IsInf(in.variance[i], 1) {
				continue
			}
			gap := in.at[i].sub(out.at[i])
			if gap.dot(gap)/3 > outlier*(in.variance[i]+out.variance[i]+leeway) {
				in.variance[i] = math.Inf(1)
			}
		}
		for i := range jerk {
			sum, weight := 0.0, 0.0
			for k := max(i-2*reach, 0); k <= min(i+2*reach, n-1); k++ {
				w := portableExp(-0.5 * float64((k-i)*(k-i)) / float64(reach*reach))
				sum, weight = sum+w*acceleration[k].dot(acceleration[k]), weight+w
			}
			jerk[i] = min(restJerk+jerkGain*sum/weight, strikeJerk)
		}
		out, acceleration = smoothTrack(*in, jerk, dt)
	}
	return out
}

// smoothTrack is a forward Kalman filter and backward Rauch-Tung-Striebel pass
// with a constant-acceleration model. It returns the most likely path, its
// remaining variance and its acceleration; short gaps are bridged with honestly
// growing variance.
func smoothTrack(in track3, jerk []float64, dt float64) (track3, []vec3) {
	n := len(in.at)
	type state struct {
		m [3][3]float64 // [axis][position, velocity, acceleration]
		p mat3
	}
	d2, d3, d4, d5 := dt*dt, dt*dt*dt, dt*dt*dt*dt, dt*dt*dt*dt*dt
	noise := mat3{d5 / 20, d4 / 8, d3 / 6, d4 / 8, d3 / 3, d2 / 2, d3 / 6, d2 / 2, dt}
	step := mat3{1, dt, d2 / 2, 0, 1, dt, 0, 0, 1}
	predicted, filtered := make([]state, n), make([]state, n)
	var start vec3
	for i := range n {
		if !math.IsInf(in.variance[i], 1) {
			start = in.at[i]
			break
		}
	}
	now := state{p: mat3{25, 0, 0, 0, 400, 0, 0, 0, 1e4}}
	for axis := range 3 {
		now.m[axis][0] = start[axis]
	}
	for i := range n {
		if i > 0 {
			for axis := range 3 {
				m := now.m[axis]
				now.m[axis] = [3]float64{m[0] + dt*m[1] + d2/2*m[2], m[1] + dt*m[2], m[2]}
			}
			now.p = step.times(now.p).times(step.transpose())
			for k := range now.p {
				now.p[k] += noise[k] * 0.5 * (jerk[i-1] + jerk[i])
			}
		}
		predicted[i] = now
		if v := in.variance[i]; !math.IsInf(v, 1) {
			s := now.p[0] + v
			gain := vec3{now.p[0] / s, now.p[3] / s, now.p[6] / s}
			for axis := range 3 {
				e := in.at[i][axis] - now.m[axis][0]
				for k := range 3 {
					now.m[axis][k] += gain[k] * e
				}
			}
			p := now.p
			for r := range 3 {
				for c := range 3 {
					now.p[3*r+c] = p[3*r+c] - gain[r]*p[c]
				}
			}
		}
		filtered[i] = now
	}
	out := track3{at: make([]vec3, n), variance: make([]float64, n)}
	acceleration := make([]vec3, n)
	next := filtered[n-1]
	for i := n - 1; i >= 0; i-- {
		if i < n-1 {
			f, ahead := filtered[i], predicted[i+1]
			gain, ok := rightDivide(f.p.times(step.transpose()), ahead.p)
			if ok {
				smoothed := f
				for axis := range 3 {
					var e vec3
					for k := range 3 {
						e[k] = next.m[axis][k] - ahead.m[axis][k]
					}
					g := gain.apply(e)
					for k := range 3 {
						smoothed.m[axis][k] += g[k]
					}
				}
				var diff mat3
				for k := range diff {
					diff[k] = next.p[k] - ahead.p[k]
				}
				change := gain.times(diff).times(gain.transpose())
				for k := range change {
					smoothed.p[k] += change[k]
				}
				next = smoothed
			} else {
				next = f
			}
		}
		for axis := range 3 {
			out.at[i][axis], acceleration[i][axis] = next.m[axis][0], next.m[axis][2]
		}
		out.variance[i] = max(next.p[0], 0)
	}
	return out, acceleration
}

// rightDivide returns a·b⁻¹ for symmetric positive b.
func rightDivide(a, b mat3) (mat3, bool) {
	var out mat3
	for r := range 3 {
		x, ok := solve3(b, vec3{a[3*r], a[3*r+1], a[3*r+2]})
		if !ok {
			return out, false
		}
		out[3*r], out[3*r+1], out[3*r+2] = x[0], x[1], x[2]
	}
	return out, true
}
