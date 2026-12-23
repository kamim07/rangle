package motion

import (
	"context"
	"errors"
	"math"
	"sort"
)

// A phone that sees a person and the person's reflection in a flat mirror has
// two views of one moment. The reflection is what a second phone would see that
// stands behind the mirror, with its picture flipped and left and right named
// the other way round. That phone has exactly the clock and the focal length of
// the real one, and its place has three unknowns instead of six: which way the
// mirror faces (two) and how far away it is.
//
// The principle is known: Fang et al., "Reconstructing 3D Human Pose by
// Watching Humans in the Mirror" (CVPR 2021, arXiv 2104.00340), MirrorCalib
// (arXiv 2311.02791), Mirror-Aware Neural Humans (arXiv 2309.04750).

const (
	mirrorSteps  = 180                 // steps of one degree for the way the mirror faces
	mirrorBasin  = 15                  // steps to both sides within which only the best counts
	mirrorWays   = 5                   // of these that are refined and compared
	mirrorSigma  = 3.0 * math.Pi / 180 // walls lean little, mirrors on wheels more
	mirrorParams = 7                   // turn of the phone 3, log focal, turn of the mirror 2, log distance
	cameraPair   = 2 * cameraParams    // the phone and its reflection
)

// unflip turns a reflection as a detector reports it into what the phone behind
// the mirror would have reported.
func unflip(t *Track) *Track {
	out := *t
	out.Up[0] = -out.Up[0]
	out.Frames = make([]TrackFrame, len(t.Frames))
	for i, f := range t.Frames {
		out.Frames[i].Time = f.Time
		for j, p := range f.Points {
			if p.Confidence > 0 {
				p.X = float64(t.Width) - p.X
			}
			out.Frames[i].Points[otherSide(j)] = p
		}
	}
	return &out
}

// otherSide is the joint that a mirror makes of a joint.
func otherSide(j int) int {
	if j < LeftShoulder {
		return j
	}
	return j ^ 1
}

// mirrored tells that the second view is the reflection seen by the first.
func mirrored(views []*view) bool { return len(views) == 2 && views[1].reflection }

func flip(v vec3) vec3 { return vec3{-v.x, v.y, v.z} }

// reflect mirrors a direction in a plane with this unit normal.
func reflect(v, normal vec3) vec3 { return v.sub(normal.mul(2 * v.dot(normal))) }

// behind is the reflection of a phone at the origin in the mirror
// normal · x = distance, both seen from the phone.
func behind(phone camera, normal vec3, distance float64) camera {
	out := phone
	for k := range 3 {
		// The columns of a rotation are the world's axes as the phone sees them.
		axis := flip(reflect(vec3{phone.r[k], phone.r[3+k], phone.r[6+k]}, normal))
		out.r[k], out.r[3+k], out.r[6+k] = axis.x, axis.y, axis.z
	}
	out.t = flip(normal.mul(2 * distance))
	return out
}

// mirrorOf is the inverse of behind.
func mirrorOf(cameras []camera) (normal vec3, distance float64) {
	to := flip(cameras[1].t)
	return to.unit(vec3{0, 0, 1}), to.norm() / 2
}

// mirrorRigs finds the ways the mirror may face. The lines from every joint to
// its reflection all run along the normal of the mirror, and that is level, so
// a single angle has to be searched.
func mirrorRigs(views []*view, times []float64, focal float64) ([]*rig, error) {
	level := levelled(views[0].up)
	var rows [][2]vec3
	var first, second sighting
	for _, time := range times {
		views[0].at(time, &first)
		views[1].at(time, &second)
		for j := range Joints {
			if first.conf[j]*second.conf[j] > 0.16 {
				x := vec3{first.xy[j][0] / focal, first.xy[j][1] / focal, 1}
				y := vec3{-second.xy[j][0] / focal, second.xy[j][1] / focal, 1}
				rows = append(rows, [2]vec3{level.apply(x).unit(vec3{}), level.apply(y).unit(vec3{})})
			}
		}
	}
	if len(rows) < 80 {
		return nil, problem("rarely_whole")
	}
	rows = thin(rows, 4*pairSamples)
	errs := make([]float64, len(rows))
	// score is how far, as an angle, the two directions miss a common plane
	// with the normal.
	score := func(angle float64) float64 {
		normal := vec3{math.Cos(angle), math.Sin(angle), 0}
		for i, r := range rows {
			a, b := normal.cross(r[0]), normal.cross(r[1])
			errs[i] = math.Abs(a.dot(r[1])) / math.Sqrt(a.dot(a)+b.dot(b)+1e-12)
		}
		return median(errs)
	}
	scores := make([]float64, mirrorSteps)
	for i := range scores {
		scores[i] = score(float64(i) * math.Pi / mirrorSteps)
	}
	var ways []int
	for i := range scores {
		lowest := true
		for d := -mirrorBasin; d <= mirrorBasin; d++ {
			lowest = lowest && scores[i] <= scores[(i+d+mirrorSteps)%mirrorSteps]
		}
		if lowest {
			ways = append(ways, i)
		}
	}
	sort.SliceStable(ways, func(i, j int) bool { return scores[ways[i]] < scores[ways[j]] })
	var out []*rig
	var flat error
	exchanged := false
	for _, way := range ways[:min(len(ways), mirrorWays)] {
		sin, cos := math.Sincos(float64(way) * math.Pi / mirrorSteps)
		normal := level.transpose().apply(vec3{cos, sin, 0})
		for _, side := range [2]vec3{normal, normal.mul(-1)} {
			cameras := make([]camera, 2)
			place(&cameras[0], level, vec3{}, 0)
			cameras[0].focal = focal
			cameras[1] = behind(cameras[0], side, 1)
			r, front := assemble(views, cameras, everyone(2), times)
			if r == nil || front < 0.85 {
				continue
			}
			if r.parallax < minParallax {
				if flat = errAlong; opposite(r) {
					flat = errStraight
				}
				continue
			}
			if handedness(r) < 0 {
				exchanged = true
				continue
			}
			out = append(out, r)
		}
	}
	switch {
	case len(out) > 0:
		return out, nil
	case flat != nil:
		return nil, flat
	case exchanged:
		return nil, problem("no_sides")
	}
	return nil, problem("no_places")
}

// opposite tells that two cameras see somebody from opposite sides.
func opposite(r *rig) bool {
	var angles []float64
	for i := range r.points {
		for j, seen := range r.seen[i] {
			if seen {
				angles = append(angles, between(r.cameras[0].centre().sub(r.points[i][j]), r.cameras[1].centre().sub(r.points[i][j])))
			}
		}
	}
	return median(angles) > 90
}

// moves tells how much each parameter of the phone and of its reflection
// changes with each unknown of a mirror. A turn w of the phone and a turn u of
// the normal n turn the reflection by F(M(w-u) - u), where M reflects in the
// mirror and F flips the picture.
func moves(cameras []camera) (rows [cameraPair][mirrorParams]float64) {
	normal, distance := mirrorOf(cameras)
	set := func(at, unknown int, v vec3) {
		for k, value := range v.array() {
			rows[at+k][unknown] = value
		}
	}
	const reflection, translation = cameraParams, 3
	for k, axis := range [3]vec3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}} {
		set(0, k, axis)
		set(reflection, k, flip(reflect(axis, normal)))
	}
	rows[6][3], rows[reflection+6][3] = 1, 1
	across := normal.cross(vec3{1, 0, 0})
	if math.Abs(normal.x) > 0.7 {
		across = normal.cross(vec3{0, 1, 0})
	}
	across = across.unit(vec3{})
	for k, axis := range [2]vec3{across, normal.cross(across)} {
		set(reflection, 4+k, flip(axis).mul(-2)) // the axis lies in the mirror, so M leaves it
		set(reflection+translation, 4+k, flip(axis.cross(normal)).mul(2*distance))
	}
	set(reflection+translation, 6, flip(normal).mul(2*distance))
	return rows
}

// lean is how far the mirror is from standing upright, as the sine of the angle,
// and its change with every unknown.
func lean(cameras []camera) (value float64, change [mirrorParams]float64) {
	normal, _ := mirrorOf(cameras)
	up := cameras[0].r.apply(vec3{0, 0, 1})
	turn := up.cross(normal)
	rows := moves(cameras)
	change[0], change[1], change[2] = turn.x, turn.y, turn.z
	for k := 4; k < 6; k++ {
		// Rows of the reflection's turn hold -2F times the axis.
		axis := flip(vec3{rows[cameraParams][k], rows[cameraParams+1][k], rows[cameraParams+2][k]}).mul(-0.5)
		change[k] = -axis.dot(turn)
	}
	return normal.dot(up), change
}

// inMirror expresses the equations of two phones, of which system holds the
// lower half, in the unknowns of a phone and a mirror.
func (a *adjustment) inMirror(system, right []float64) (rows [cameraPair][mirrorParams]float64, small, smallRight []float64) {
	rows = moves(a.cameras)
	small, smallRight = make([]float64, mirrorParams*mirrorParams), make([]float64, mirrorParams)
	for p := range cameraPair {
		for x := range mirrorParams {
			smallRight[x] += rows[p][x] * right[p]
			for q := range cameraPair {
				for y := range mirrorParams {
					small[x*mirrorParams+y] += rows[p][x] * system[max(p, q)*cameraPair+min(p, q)] * rows[q][y]
				}
			}
		}
	}
	value, change := lean(a.cameras)
	const weight = 1 / (mirrorSigma * mirrorSigma)
	for x := range mirrorParams {
		smallRight[x] -= weight * change[x] * value
		for y := range mirrorParams {
			small[x*mirrorParams+y] += weight * change[x] * change[y]
		}
		small[x*(mirrorParams+1)] += 1e-9
	}
	return rows, small, smallRight
}

// fromMirror returns the step of both cameras that belongs to a step of the
// unknowns.
func fromMirror(rows *[cameraPair][mirrorParams]float64, step []float64) []float64 {
	out := make([]float64, cameraPair)
	for p := range out {
		for x, v := range step {
			out[p] += rows[p][x] * v
		}
	}
	return out
}

// follow puts the reflection where it belongs after the phone took a step.
func follow(before, after []camera, step []float64) {
	normal, distance := mirrorOf(before)
	s := step[cameraParams:]
	turn := reflect(vec3{step[0], step[1], step[2]}, normal).sub(flip(vec3{s[0], s[1], s[2]})).mul(0.5)
	if size := turn.norm(); size > 0.3 {
		turn = turn.mul(0.3 / size)
	}
	grown := normal.dot(flip(vec3{s[3], s[4], s[5]})) / (2 * distance)
	after[1] = behind(after[0], rotation(turn).apply(normal), distance*portableExp(min(max(grown, -0.3), 0.3)))
}

// MirrorReport says how phone, person and mirror stood, so that people can
// compare it with what they know.
type MirrorReport struct {
	PersonM     float64 `json:"person_m"`     // hips to mirror, most of the time
	PhoneM      float64 `json:"phone_m"`      // phone to mirror
	LeanDegrees float64 `json:"lean_degrees"` // 0 for an upright mirror, positive if it looks down
	// AngleDegrees lies between the two views of the person: 0 if the reflection
	// shows the same side, 180 if it shows the opposite one, and 90 at best.
	AngleDegrees float64 `json:"angle_degrees"`
}

func (a *adjustment) mirror() *MirrorReport {
	normal, distance := mirrorOf(a.cameras)
	value, _ := lean(a.cameras)
	near, angles := make([]float64, len(a.points)), make([]float64, len(a.points))
	for i := range a.points {
		hips := a.points[i][LeftHip].mid(a.points[i][RightHip])
		near[i] = distance - normal.dot(a.cameras[0].r.apply(hips))
		angles[i] = between(a.cameras[0].centre().sub(hips), a.cameras[1].centre().sub(hips))
	}
	return &MirrorReport{PersonM: round2(median(near)), PhoneM: round2(distance),
		LeanDegrees: round1(math.Asin(value) * 180 / math.Pi), AngleDegrees: math.Round(median(angles))}
}

// between is the angle between two directions in degrees.
func between(p, q vec3) float64 {
	return math.Acos(min(max(p.unit(vec3{}).dot(q.unit(vec3{})), -1), 1)) * 180 / math.Pi
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

var (
	errAlong    = problem("mirror_along")
	errStraight = problem("mirror_straight")
)

// nearMirror is the least distance in metres between the hips and a mirror. The
// geometry is the same when person and reflection are exchanged, but then the
// person is behind the mirror, and the movement is that of the reflection: a
// right-handed throw becomes a left-handed one. So the side has to be certain.
// In 164 takes of real dancers the distance was right within 0.08 metres in 95
// of 100 and within 0.15 in all.
const nearMirror = 0.15

// solveMirror solves the tracks of a person and of a reflection, and exchanges
// them if they came in the wrong order.
func solveMirror(ctx context.Context, tracks []*Track, options Options) (*Motion, *Report, error) {
	if len(tracks) != 2 {
		return nil, nil, trackError("a mirror takes two tracks, of the person and of the reflection")
	}
	for _, t := range tracks {
		if err := t.validate(); err != nil {
			return nil, nil, err
		}
	}
	person, reflection := *tracks[0], *tracks[1]
	if !samePictures(&person, &reflection) {
		return nil, nil, trackError("person and reflection are not from the same pictures")
	}
	// One clock is never apart from itself.
	person.ClockSigma, reflection.ClockSigma, options.FreeClocks = 0, 0, false
	exchanged, mixed := false, false
	m, report, err := solve(ctx, []*Track{&person, unflip(&reflection)}, options)
	for range crossedRounds {
		wrong, ok := err.(*mixedUp)
		if !ok {
			break
		}
		// If most is exchanged, the files came in the wrong order.
		share := wrong.share()
		exchanged = exchanged != (share > 0.5)
		mixed = mixed || share != 1
		person, reflection = wrong.giveBack(&person, &reflection)
		m, report, err = solve(ctx, []*Track{&person, unflip(&reflection)}, options)
	}
	if _, ok := err.(*mixedUp); ok {
		err = problem("mirror_unfit")
	}
	var p *Problem
	if errors.As(err, &p) {
		return nil, report, atMirror(p, report, &person, &reflection)
	}
	if err == nil && exchanged {
		report.note("mirror_exchanged")
	}
	if err == nil && mixed {
		report.note("mirror_mixed")
	}
	return m, report, err
}

// badAngle names the direction in which a phone has to be moved, if it has to be.
func badAngle(m *MirrorReport) *Problem {
	switch {
	case m.AngleDegrees < narrowAngle:
		return errAlong
	case m.AngleDegrees > 180-narrowAngle:
		return errStraight
	}
	return nil
}

// atMirror says the same to somebody who has one phone and a mirror.
func atMirror(p *Problem, report *Report, person, reflection *Track) *Problem {
	if (p.Reason == "large_error" || p.Reason == "little_measured") && report != nil {
		// Where the phone looks straight at the mirror, the person also hides the
		// reflection.
		if bad := badAngle(report.Mirror); bad != nil {
			return bad
		}
	}
	switch p.Reason {
	case "no_sides":
		return problem("mirror_sides")
	case "no_places", "views_differ", "two_shapes":
		return problem("mirror_unfit")
	case "short_overlap", "rarely_whole", "little_measured", "no_feet":
		if p.Reason == "short_overlap" && max(person.last(), reflection.last())-min(person.Frames[0].Time, reflection.Frames[0].Time) < shortTake {
			return problem("mirror_short")
		}
		if sightingsOf(person) < sightingsOf(reflection) {
			return problem("person_cut")
		}
		return problem("reflection_cut")
	case "large_error":
		return problem("reflection_small")
	}
	return p
}

// shortTake is a length in seconds that leaves too little to measure even if
// both bodies are seen all the time.
const shortTake = 1.5

func (t *Track) last() float64 { return t.Frames[len(t.Frames)-1].Time }

func sightingsOf(t *Track) int {
	n := 0
	for i := range t.Frames {
		for _, p := range t.Frames[i].Points {
			if p.Confidence >= seenAbove {
				n++
			}
		}
	}
	return n
}
