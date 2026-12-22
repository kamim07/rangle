package motion

import "math"

// Somebody who dances, runs or throws stands almost upright on average: half of
// 60 recordings of dancers within 4 degrees, nine of ten within 9. If no phone
// could measure gravity, that tells which way is up better than hoping that the
// phones stand level. It also shows when they report it upside down.
const (
	stanceSigma = 5.0 * math.Pi / 180
	stanceLimit = 25.0 * math.Pi / 180 // no upright person: the phones know better
)

// stance is the direction from the ankles over the hips to the neck in the
// middle of a recording's frames, or false when too little of it was seen.
func (a *adjustment) stance() (vec3, bool) {
	seen := a.sharedJoints()
	var axes [3][]float64
	for i := range a.points {
		p, s := &a.points[i], &seen[i]
		levels := [3][2]int{{LeftAnkle, RightAnkle}, {LeftHip, RightHip}, {LeftShoulder, RightShoulder}}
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

// standUp turns the scene upright if no phone measured gravity. It returns how
// far up may still be off, in radians: zero when a phone knows.
func (a *adjustment) standUp() (doubt float64, err error) {
	up, ok := a.stance()
	if ok && up[2] < -0.5 { // more than somebody who lies on the floor
		return 0, problem(CodeGeometry, "上下が逆に見えます。逆さの姿勢だけの記録は扱えません。体を起こした動きを入れて撮ってください")
	}
	for _, v := range a.views {
		if v.level {
			return 0, nil
		}
	}
	lean := math.Acos(min(up[2], 1))
	if !ok || lean > stanceLimit {
		return unlevelSigma, nil
	}
	axis := up.cross(vec3{0, 0, 1}).unit(vec3{1, 0, 0})
	share := unlevelSigma * unlevelSigma / (unlevelSigma*unlevelSigma + stanceSigma*stanceSigma)
	turn := rotation(axis.mul(lean * share))
	for i := range a.points {
		for j := range a.points[i] {
			a.points[i][j] = turn.apply(a.points[i][j])
		}
	}
	for c := range a.cameras {
		a.cameras[c].r = a.cameras[c].r.times(turn.transpose())
	}
	return stanceSigma, nil
}
