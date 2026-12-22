package motion

import "math"

// If no phone could measure gravity, the athlete tells which way is up, better
// than hoping that the phones stand level. People who dance, run or throw stand
// almost upright on average: half of 60 recordings of dancers within 4 degrees,
// nine of ten within 9. And the places where the feet come down lie on a level
// floor, which tells the more the further somebody travels. The stance also
// shows when phones report gravity upside down.
const (
	stanceSigma = 5.0 * math.Pi / 180
	stanceLimit = 25.0 * math.Pi / 180 // no upright person: the phones know better
	stepSigma   = 0.05                 // metres, how far the lowest foot of half a second is from the floor
	stepTime    = 0.5
)

// leaning is what is not known about the vertical: the covariance of the small
// turn about the x and the y axis by which the scene may still lean.
type leaning struct{ xx, yy, xy float64 }

// moves returns how far that puts joints beside their place, typically, in
// metres. They are compared after shifting them on top of each other.
func (l leaning) moves(poses [][Joints]vec3, states [][Joints]State) float64 {
	if l == (leaning{}) {
		return 0
	}
	var middle vec3
	n, sum := 0.0, 0.0
	each := func(visit func(p vec3)) {
		for i := range poses {
			for j, s := range states[i] {
				if s != Missing {
					visit(poses[i][j])
				}
			}
		}
	}
	each(func(p vec3) { middle, n = middle.add(p), n+1 })
	middle = middle.mul(1 / n)
	each(func(p vec3) {
		q := p.sub(middle)
		sum += (l.xx+l.yy)*q[2]*q[2] + l.xx*q[1]*q[1] + l.yy*q[0]*q[0] - 2*l.xy*q[0]*q[1]
	})
	return math.Sqrt(sum / n)
}

// stance is the direction from the ankles over the hips to the neck in the
// middle of a recording's frames, or false when too little of it was seen.
func (a *adjustment) stance(seen [][Joints]bool) (vec3, bool) {
	var axes [3][]float64
	levels := [3][2]int{{LeftAnkle, RightAnkle}, {LeftHip, RightHip}, {LeftShoulder, RightShoulder}}
	for i := range a.points {
		p, s := &a.points[i], &seen[i]
		for k, lower := range levels[:2] {
			upper := levels[k+1]
			if s[lower[0]] && s[lower[1]] && s[upper[0]] && s[upper[1]] {
				d := p[upper[0]].mid(p[upper[1]]).sub(p[lower[0]].mid(p[lower[1]])).unit(vec3{})
				for n := range axes {
					axes[n] = append(axes[n], d[n])
				}
			}
		}
	}
	if len(axes[0]) < 10 {
		return vec3{}, false
	}
	return vec3{median(axes[0]), median(axes[1]), median(axes[2])}.unit(vec3{0, 0, 1}), true
}

// tip turns the whole scene so that up points to the z axis.
func (a *adjustment) tip(up vec3) {
	turn := rotation(up.cross(vec3{0, 0, 1}).unit(vec3{1, 0, 0}).mul(math.Acos(min(up[2], 1))))
	for i := range a.points {
		for j := range a.points[i] {
			a.points[i][j] = turn.apply(a.points[i][j])
		}
	}
	for c := range a.cameras {
		a.cameras[c].r = a.cameras[c].r.times(turn.transpose())
	}
}

// standUp turns the scene upright if no phone measured gravity, and says what
// remains unknown.
func (a *adjustment) standUp() (leaning, error) {
	seen := a.sharedJoints()
	up, ok := a.stance(seen)
	if ok && up[2] < -0.5 { // more than somebody who lies on the floor
		return leaning{}, problem(CodeGeometry, "上下が逆に見えます。逆さの姿勢だけの記録は扱えません。体を起こした動きを入れて撮ってください")
	}
	for _, v := range a.views {
		if v.level {
			return leaning{}, nil
		}
	}
	doubt := unlevelSigma
	if ok && math.Acos(min(up[2], 1)) < stanceLimit {
		trust := unlevelSigma * unlevelSigma / (unlevelSigma*unlevelSigma + stanceSigma*stanceSigma)
		a.tip(vec3{0, 0, 1}.mul(1 - trust).add(up.mul(trust)).unit(vec3{0, 0, 1}))
		doubt = stanceSigma
	}
	return a.level(seen, doubt), nil
}

// level tips the scene until the lowest places of the feet lie on a level floor,
// as far as they tell more than what is known already within doubt.
func (a *adjustment) level(seen [][Joints]bool, doubt float64) leaning {
	var steps []vec3
	for i := 0; i < len(a.times); {
		low, found, until := vec3{}, false, a.times[i]+stepTime
		for ; i < len(a.times) && a.times[i] < until; i++ {
			for j := LeftAnkle; j <= RightToe; j++ {
				p := a.points[i][j]
				if j <= RightAnkle {
					p[2] -= ankleHeight
				}
				if seen[i][j] && (!found || p[2] < low[2]) {
					low, found = p, true
				}
			}
		}
		if found {
			steps = append(steps, low)
		}
	}
	// Height = base + slope x + slope y, with a slope that is probably small. A
	// step far above the others was none: both feet were in the air.
	var fit vec3
	known := mat3{}
	for range 8 {
		m, b := mat3{1e-6, 0, 0, 0, 1 / (doubt * doubt), 0, 0, 0, 1 / (doubt * doubt)}, vec3{}
		for _, p := range steps {
			row, off := vec3{1, p[0], p[1]}, p[2]-fit[0]-fit[1]*p[0]-fit[2]*p[1]
			weight := 1 / (1 + off*off/(4*stepSigma*stepSigma)) / (stepSigma * stepSigma)
			for r := range 3 {
				b[r] += weight * row[r] * p[2]
				for c := range 3 {
					m[3*r+c] += weight * row[r] * row[c]
				}
			}
		}
		x, ok := solve3(m, b)
		if !ok {
			break
		}
		fit, known = x, m
	}
	left := leaning{xx: doubt * doubt, yy: doubt * doubt}
	if x, okx := solve3(known, vec3{0, 1, 0}); okx {
		if y, oky := solve3(known, vec3{0, 0, 1}); oky {
			// A slope along x is a turn about y.
			left = leaning{xx: y[2], yy: x[1], xy: -x[2]}
		}
	}
	a.tip(vec3{-fit[1], -fit[2], 1}.unit(vec3{0, 0, 1}))
	return left
}
