package compare

import (
	"math"

	"github.com/Hosi121/rangle/motion"
)

// match is one instant of the teacher and what belongs to it.
type match struct {
	frame int     // of the teacher
	at    float64 // its time, seconds
	time  float64 // of the learner
	pace  float64 // seconds of the learner per second of the teacher
	doubt float64 // variance of time
	a, b  pose    // b is turned as a
	turn  float64 // that was needed for it, radians
	fresh bool    // what is common begins here, or begins again after a gap
	rest  bool    // both stand still
	vague bool    // the learner may as well be at another moment of the teacher

	all, moving elapsed // see wind
}

const (
	rounds     = 6
	paceChange = 0.3  // how much of the pace may change within a second of the faster one (1 sigma)
	anew       = 100  // times as much (variance) while both rest: rests of the same length say nothing of the pace after them
	lasting    = 1.0  // seconds for which the errors of detectors stay the same
	together   = 0.13 // seconds before and after that share one turn
)

// refine follows the matched instants between the steps, for every frame of the
// teacher. Where a body moves fast, its places tell the instant sharply, where it
// rests not at all; a smooth pace bridges that. It starts anew after a wait.
func refine(a, b *person, rough alignment) []match {
	rough.vague = rough.doubted()
	var out []match
	for _, pairs := range rough.stretches() {
		part := follow(a, b, pairs, rough)
		if len(part) < 2 {
			continue
		}
		part[0].fresh = true
		if len(out) > 0 {
			part[0].time = max(part[0].time, out[len(out)-1].time)
		}
		for i := 1; i < len(part); i++ {
			part[i].time = max(part[i].time, part[i-1].time)
		}
		out = append(out, part...)
	}
	wind(out)
	return out
}

func follow(a, b *person, pairs [][2]int, rough alignment) []match {
	first, last := pairs[0], pairs[len(pairs)-1]
	dt, step := 1/a.rate, rough.steps
	from, to := int(math.Ceil(float64(first[0])*step[0]*a.rate-1e-9)), int(math.Floor(float64(last[0])*step[0]*a.rate+1e-9))
	if to-from < 1 {
		return nil
	}
	out := make([]match, 0, to-from+1)
	k := 0
	for i := from; i <= to; i++ {
		t := float64(i) * dt / step[0]
		for k+2 < len(pairs) && float64(pairs[k+1][0]) <= t {
			k++
		}
		p, q := pairs[k], pairs[min(k+1, len(pairs)-1)]
		u := 0.0
		if q[0] > p[0] {
			u = (t - float64(p[0])) / float64(q[0]-p[0])
		}
		out = append(out, match{frame: i, at: float64(i) * dt, time: (float64(p[1]) + u*float64(q[1]-p[1])) * step[1], vague: rough.vague[p[1]]})
	}
	noise := math.Hypot(a.error, b.error)/math.Sqrt(3) + 0.01
	// A teacher who shows it slowly takes more frames for the same movement, but they
	// tell no more: most errors depend on the pose.
	repeats := lasting * a.rate / min(rough.tempo, 1)
	seen, sure := make([]float64, len(out)), make([]float64, len(out))
	for range rounds {
		pairUp(a, b, out)
		for i := range out {
			seen[i], sure[i] = out[i].timing(b, noise, max(rough.tempo, 1))
			sure[i] /= repeats
		}
		steady(out, seen, sure, dt, b.seconds(), rough.tempo)
	}
	pairUp(a, b, out)
	return out
}

// timing reads the instant from the places: how much later or earlier the
// learner has to be looked at for the two to agree. sure is the inverse variance.
// Whoever is slow has to be watched for longer to see the speed.
func (m *match) timing(b *person, noise, slow float64) (time, sure float64) {
	h := slow / 30
	before, after := b.when(m.time-h), b.when(m.time+h)
	sin, cos := math.Sincos(m.turn)
	push := 0.0
	for _, j := range outline {
		if m.a.state[j] == motion.Missing || before.state[j] == motion.Missing || after.state[j] == motion.Missing || m.b.state[j] == motion.Missing {
			continue
		}
		speed := after.at[j].sub(before.at[j]).turned(sin, cos).mul(1 / (2 * h))
		gap := m.a.at[j].sub(m.b.at[j])
		// Joints that really differ say next to nothing about the instant.
		off := 1 + gap.dot(gap)/(3*noise*noise)
		w := 1 / (noise * noise * off * off)
		push += w * gap.dot(speed)
		sure += w * speed.dot(speed)
	}
	if sure == 0 {
		return m.time, 0
	}
	return m.time + min(max(push/sure, -0.1*slow), 0.1*slow), sure
}

// steady passes a movement of nearly constant pace through the readings: a
// Kalman filter forwards and the matching smoother backwards.
func steady(out []match, seen, sure []float64, dt, end, tempo float64) {
	type state struct{ x, v, xx, xv, vv float64 }
	n := len(out)
	ahead, now := make([]state, n), make([]state, n)
	s := state{x: out[0].time, v: (out[n-1].time - out[0].time) / max(float64(n-1)*dt, dt), xx: tempo * tempo, vv: 0.25 * tempo * tempo}
	usual := paceChange * paceChange * tempo * tempo * min(tempo, 1)
	for i := range out {
		q := usual
		if out[i].rest {
			q *= anew
		}
		if i > 0 {
			s = state{s.x + dt*s.v, s.v, s.xx + 2*dt*s.xv + dt*dt*s.vv + q*dt*dt*dt/3, s.xv + dt*s.vv + q*dt*dt/2, s.vv + q*dt}
		}
		ahead[i] = s
		if sure[i] > 0 {
			total := s.xx + 1/sure[i]
			gx, gv, e := s.xx/total, s.xv/total, seen[i]-s.x
			s = state{s.x + gx*e, s.v + gv*e, s.xx - gx*s.xx, s.xv - gx*s.xv, s.vv - gv*s.xv}
		}
		now[i] = s
	}
	next := now[n-1]
	for i := n - 1; ; i-- {
		out[i].time, out[i].pace, out[i].doubt = min(max(next.x, 0), end), next.v, next.xx
		if i == 0 {
			break
		}
		f, p := now[i-1], ahead[i]
		// gain = filtered covariance x transition' x inverse predicted covariance
		det := p.xx*p.vv - p.xv*p.xv
		c00, c01, c10, c11 := f.xx+dt*f.xv, f.xv, f.xv+dt*f.vv, f.vv
		g00, g01 := (c00*p.vv-c01*p.xv)/det, (c01*p.xx-c00*p.xv)/det
		g10, g11 := (c10*p.vv-c11*p.xv)/det, (c11*p.xx-c10*p.xv)/det
		ex, ev := next.x-p.x, next.v-p.v
		dxx, dxv, dvv := next.xx-p.xx, next.xv-p.xv, next.vv-p.vv
		next = state{
			f.x + g00*ex + g01*ev, f.v + g10*ex + g11*ev,
			f.xx + g00*g00*dxx + 2*g00*g01*dxv + g01*g01*dvv,
			f.xv + g00*g10*dxx + (g00*g11+g01*g10)*dxv + g01*g11*dvv,
			f.vv + g10*g10*dxx + 2*g10*g11*dxv + g11*g11*dvv,
		}
	}
}

// pairUp looks both bodies up, sees whether both rest, and turns the learner to lie
// on the teacher.
func pairUp(a, b *person, out []match) {
	for i := range out {
		m := &out[i]
		m.a, m.b, m.rest = a.poses[m.frame], b.when(m.time), a.still(m.at) && b.still(m.time)
	}
	face(out, 1/a.rate)
}

// face turns the learner about the vertical until it lies on the teacher as well
// as possible. Limbs that differ must not turn the rest, so the joints are
// weighed by how well they fit, and the turn is shared with the next moments.
func face(out []match, dt float64) {
	reach := int(math.Round(together / dt))
	sums := make([][2]float64, len(out))
	for round := range 3 {
		for i := range out {
			m := &out[i]
			sin, cos := math.Sincos(m.turn)
			sums[i] = [2]float64{}
			for _, j := range outline {
				if m.a.state[j] == motion.Missing || m.b.state[j] == motion.Missing {
					continue
				}
				p, q, w := m.a.at[j], m.b.at[j], 1.0
				if round > 0 {
					gap := p.sub(q.turned(sin, cos))
					w = 1 / (1 + gap.dot(gap)/(0.05*0.05))
				}
				sums[i][0] += w * (q[0]*p[1] - q[1]*p[0])
				sums[i][1] += w * (q[0]*p[0] + q[1]*p[1])
			}
		}
		for i := range out {
			sin, cos := 0.0, 0.0
			for k := max(i-reach, 0); k <= min(i+reach, len(out)-1); k++ {
				sin, cos = sin+sums[k][0], cos+sums[k][1]
			}
			out[i].turn = math.Atan2(sin, cos)
		}
	}
	for i := range out {
		m := &out[i]
		sin, cos := math.Sincos(m.turn)
		for j := range motion.Joints {
			m.b.at[j] = m.b.at[j].turned(sin, cos)
		}
	}
}
