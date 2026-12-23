package motion

import (
	"math"
	"slices"
)

// The joint adjustment refines, at the same time, every phone (rotation,
// position, focal length, clock), every joint position and the subject's
// segment lengths. Joints of one instant are coupled by the body, so they form
// one dense block; phones are coupled to all blocks and are solved for first.

const (
	block        = 3 * Joints
	cameraParams = 8 // rotation 3, translation 3, log focal, clock

	// Detector error is correlated between frames and biased per joint, so the
	// weight of a sighting must be lower than its frame-to-frame jitter implies.
	sightingSigma = 9.0
	sightingKnee  = 12.0 // residual, image units, where a sighting starts to lose its vote
	focalSigma    = 0.10
	levelSigma    = 2.0 * math.Pi / 180
	unlevelSigma  = 9.0 * math.Pi / 180  // of a phone that could not measure how it stands
	looseSigma    = 25.0 * math.Pi / 180 // the same if another phone could
	clockFloor    = 0.004
	anchorSigma   = 1.0 // metres; keeps unseen joints finite
)

// linkSigma is how well a segment keeps its length in detector coordinates.
var linkSigma = lengths{upperArm: 0.020, forearm: 0.020, hand: 0.015, thigh: 0.025, shank: 0.022, heel: 0.012,
	foot: 0.015, shoulders: 0.025, hips: 0.018, trunk: 0.030, neck: 0.025, face: 0.015}

// sizeShare says how much each segment decides the overall size of the subject.
var sizeShare = lengths{upperArm: 1, forearm: 1, thigh: 2, shank: 2, trunk: 2}

// The body is a tree, so eliminating joints from the tips inwards creates
// almost no new couplings. slot is a joint's place in that order and profile
// the first coupled column of each row.
var (
	slot = func() [Joints]int {
		order := [Joints]int{Nose, Head, LeftHand, LeftWrist, LeftElbow, RightHand, RightWrist, RightElbow, LeftShoulder, RightShoulder,
			LeftToe, LeftHeel, LeftAnkle, LeftKnee, RightToe, RightHeel, RightAnkle, RightKnee, LeftHip, RightHip}
		var out [Joints]int
		for place, joint := range order {
			out[joint] = place
		}
		return out
	}()
	profile = func() []int {
		var start [Joints]int
		for i := range start {
			start[i] = i
		}
		for _, l := range links {
			joints := [4]int{slot[l.from[0]], slot[l.from[1]], slot[l.to[0]], slot[l.to[1]]}
			lowest := min(joints[0], joints[1], joints[2], joints[3])
			for _, j := range joints {
				start[j] = min(start[j], lowest)
			}
		}
		out := make([]int, block)
		for i := range out {
			out[i] = 3 * start[i/3]
		}
		return out
	}()
)

type adjustment struct {
	views   []*view
	times   []float64
	cameras []camera
	points  [][Joints]vec3
	body    lengths
	stature float64
	fixed   bool // cameras are known; solve poses only

	sights [][]sighting // camera, time
	blocks []poseBlock
}

type poseBlock struct {
	hessian  [block * block]float64
	gradient [block]float64
	coupling [][block * cameraParams]float64 // per camera, row = block index
	factor   []float64
	reduced  [block]float64
	step     [block]float64
}

func newAdjustment(views []*view, times []float64, cameras []camera, points [][Joints]vec3, body lengths, stature float64, fixed bool) *adjustment {
	a := &adjustment{views: views, times: times, cameras: cameras, points: points, body: body, stature: stature, fixed: fixed,
		sights: make([][]sighting, len(views)), blocks: make([]poseBlock, len(times))}
	for c := range views {
		a.sights[c] = make([]sighting, len(times))
	}
	for i := range a.blocks {
		a.blocks[i].factor = make([]float64, block*block)
		a.blocks[i].coupling = make([][block * cameraParams]float64, len(views))
	}
	a.look(a.cameras)
	return a
}

func (a *adjustment) look(cameras []camera) {
	for c, v := range a.views {
		for i, time := range a.times {
			v.at(time+cameras[c].offset, &a.sights[c][i])
		}
	}
}

// robust returns the Cauchy cost and weight of a squared, whitened residual.
func robust(squared, knee float64) (cost, weight float64) {
	k := knee * knee
	return k * math.Log1p(squared/k), 1 / (1 + squared/k)
}

func (a *adjustment) cameraPrior(c int, cam *camera) (level vec3, sigma, focal, clock, clockSigma float64) {
	v := a.views[c]
	switch {
	case v.level:
		sigma = levelSigma
	case slices.ContainsFunc(a.views, func(v *view) bool { return v.level }):
		sigma = looseSigma
	default:
		sigma = unlevelSigma
	}
	return v.up.sub(cam.r.apply(vec3{0, 0, 1})), sigma, math.Log(cam.focal / focalPrior), cam.offset, max(v.clockSigma, clockFloor)
}

func (a *adjustment) cost(cameras []camera, points [][Joints]vec3) float64 {
	total := 0.0
	if !a.fixed && mirrored(a.views) {
		value, _ := lean(cameras)
		total += value * value / (mirrorSigma * mirrorSigma)
	}
	for c := range cameras {
		cam := &cameras[c]
		if !a.fixed && !a.views[c].reflection {
			level, sigma, focal, clock, clockSigma := a.cameraPrior(c, cam)
			total += level.dot(level)/(sigma*sigma) + focal*focal/(focalSigma*focalSigma) + clock*clock/(clockSigma*clockSigma)
		}
		for i := range points {
			s := &a.sights[c][i]
			for j := range Joints {
				if s.conf[j] == 0 {
					continue
				}
				q := cam.r.apply(points[i][j]).add(cam.t)
				z := max(q.z, 0.05)
				dx, dy := s.xy[j][0]-cam.focal*q.x/z, s.xy[j][1]-cam.focal*q.y/z
				value, _ := robust((dx*dx+dy*dy)/(sightingSigma*sightingSigma), sightingKnee/sightingSigma)
				total += s.conf[j] * value
			}
		}
	}
	for i := range points {
		for _, l := range links {
			p, q := l.ends(func(j int) vec3 { return points[i][j] })
			e := (p.distance(q) - a.body[l.segment]) / linkSigma[l.segment]
			value, _ := robust(e*e, 3)
			total += value
		}
	}
	return total
}

// linearise fills the blocks and returns the camera normal equations.
func (a *adjustment) linearise(hc [][cameraParams * cameraParams]float64, gc [][cameraParams]float64) {
	for c := range hc {
		hc[c], gc[c] = [cameraParams * cameraParams]float64{}, [cameraParams]float64{}
	}
	const whiten = 1 / (sightingSigma * sightingSigma)
	for i := range a.points {
		b := &a.blocks[i]
		b.hessian, b.gradient = [block * block]float64{}, [block]float64{}
		for c := range a.cameras {
			b.coupling[c] = [block * cameraParams]float64{}
			cam := &a.cameras[c]
			s := &a.sights[c][i]
			for j := range Joints {
				if s.conf[j] == 0 {
					continue
				}
				spun := cam.r.apply(a.points[i][j])
				q := spun.add(cam.t)
				z := max(q.z, 0.05)
				x, y, f := q.x/z, q.y/z, cam.focal
				r := [2]float64{s.xy[j][0] - f*x, s.xy[j][1] - f*y}
				_, w := robust((r[0]*r[0]+r[1]*r[1])*whiten, sightingKnee/sightingSigma)
				w *= s.conf[j] * whiten
				// d(image)/d(camera point)
				jp := [2]vec3{{f / z, 0, -f * x / z}, {0, f / z, -f * y / z}}
				var jx [2][3]float64
				for k := range 2 {
					jx[k] = cam.r.transpose().apply(jp[k]).array()
				}
				at := 3 * slot[j]
				for p := range 3 {
					b.gradient[at+p] += w * (jx[0][p]*r[0] + jx[1][p]*r[1])
					for q := range 3 {
						b.hessian[(at+p)*block+at+q] += w * (jx[0][p]*jx[0][q] + jx[1][p]*jx[1][q])
					}
				}
				if a.fixed {
					continue
				}
				var jc [2][cameraParams]float64
				for k := range 2 {
					turn := spun.cross(jp[k]) // jp · (ω × spun) = ω · (spun × jp)
					jc[k] = [cameraParams]float64{turn.x, turn.y, turn.z, jp[k].x, jp[k].y, jp[k].z, 0, -s.velocity[j][k]}
				}
				jc[0][6], jc[1][6] = f*x, f*y
				for p := range cameraParams {
					gc[c][p] += w * (jc[0][p]*r[0] + jc[1][p]*r[1])
					for q := range cameraParams {
						hc[c][p*cameraParams+q] += w * (jc[0][p]*jc[0][q] + jc[1][p]*jc[1][q])
					}
					for q := range 3 {
						b.coupling[c][(at+q)*cameraParams+p] += w * (jc[0][p]*jx[0][q] + jc[1][p]*jx[1][q])
					}
				}
			}
		}
		a.linkTerms(i, b)
	}
	if a.fixed {
		return
	}
	for c := range a.cameras {
		if a.views[c].reflection {
			continue // it has no sensors and no lens of its own
		}
		cam := &a.cameras[c]
		level, sigma, focal, clock, clockSigma := a.cameraPrior(c, cam)
		up := cam.r.apply(vec3{0, 0, 1})
		w := 1 / (sigma * sigma)
		// d(r·up)/dω = -[up]×, so the gradient is up × residual.
		g, u := up.cross(level).array(), up.array()
		for p := range 3 {
			gc[c][p] += w * g[p]
			for q := range 3 {
				d := -u[p] * u[q]
				if p == q {
					d += 1
				}
				hc[c][p*cameraParams+q] += w * d
			}
		}
		gc[c][6] -= focal / (focalSigma * focalSigma)
		hc[c][6*cameraParams+6] += 1 / (focalSigma * focalSigma)
		gc[c][7] -= clock / (clockSigma * clockSigma)
		hc[c][7*cameraParams+7] += 1 / (clockSigma * clockSigma)
	}
}

func (a *adjustment) linkTerms(i int, b *poseBlock) {
	for _, l := range links {
		p, q := l.ends(func(j int) vec3 { return a.points[i][j] })
		along := p.sub(q)
		n := along.norm()
		if n < 1e-6 {
			continue
		}
		d := along.mul(1 / n).array()
		s := linkSigma[l.segment]
		e := (n - a.body[l.segment]) / s
		_, w := robust(e*e, 3)
		w /= s * s
		joints := [4]int{l.from[0], l.from[1], l.to[0], l.to[1]}
		signs := [4]float64{0.5, 0.5, -0.5, -0.5}
		for m, j := range joints {
			for k := range 3 {
				b.gradient[3*slot[j]+k] -= w * signs[m] * d[k] * (n - a.body[l.segment])
			}
			for o, k := range joints {
				f := w * signs[m] * signs[o]
				for x := range 3 {
					for y := range 3 {
						b.hessian[(3*slot[j]+x)*block+3*slot[k]+y] += f * d[x] * d[y]
					}
				}
			}
		}
	}
}

// eliminate factors every pose block with damping and forms the camera system.
func (a *adjustment) eliminate(damping float64, system, right []float64) bool {
	n := len(a.cameras) * cameraParams
	columns := make([]float64, block*n)
	for i := range a.blocks {
		b := &a.blocks[i]
		copy(b.factor, b.hessian[:])
		for k := range block {
			b.factor[k*block+k] += damping*b.hessian[k*block+k] + 1/(anchorSigma*anchorSigma)
		}
		if !cholesky(b.factor, block, profile) {
			return false
		}
		b.reduced = b.gradient
		forward(b.factor, block, profile, b.reduced[:])
		if a.fixed {
			continue
		}
		// columns = L⁻¹ W, one row per block index
		for c := range a.cameras {
			for r := range block {
				copy(columns[r*n+c*cameraParams:], b.coupling[c][r*cameraParams:(r+1)*cameraParams])
			}
		}
		for r := range block {
			row := columns[r*n : r*n+n]
			for k := profile[r]; k < r; k++ {
				f := b.factor[r*block+k]
				for x, v := range columns[k*n : k*n+n] {
					row[x] -= f * v
				}
			}
			inverse := 1 / b.factor[r*block+r]
			for x := range row {
				row[x] *= inverse
			}
			g := b.reduced[r]
			for x, v := range row {
				if v == 0 {
					continue
				}
				right[x] -= v * g
				for y, u := range row[:x+1] {
					system[x*n+y] -= v * u
				}
			}
		}
	}
	return true
}

// run performs damped Gauss-Newton steps and returns the final cost.
func (a *adjustment) run(iterations int) float64 {
	n := len(a.cameras) * cameraParams
	hc := make([][cameraParams * cameraParams]float64, len(a.cameras))
	gc := make([][cameraParams]float64, len(a.cameras))
	system, right := make([]float64, n*n), make([]float64, n)
	trialCameras := make([]camera, len(a.cameras))
	trialPoints := make([][Joints]vec3, len(a.points))
	current := a.cost(a.cameras, a.points)
	damping := 1e-3
	for range iterations {
		a.linearise(hc, gc)
		accepted := false
		for range 12 {
			clear(system)
			clear(right)
			if !a.fixed {
				for c := range hc {
					for p := range cameraParams {
						right[c*cameraParams+p] = gc[c][p]
						for q := range cameraParams {
							system[(c*cameraParams+p)*n+c*cameraParams+q] = hc[c][p*cameraParams+q]
						}
						system[(c*cameraParams+p)*(n+1)] += damping*hc[c][p*cameraParams+p] + 1e-9
					}
				}
			}
			if !a.eliminate(damping, system, right) {
				damping *= 10
				continue
			}
			if !a.fixed && mirrored(a.views) {
				rows, small, step := a.inMirror(system, right)
				if !cholesky(small, mirrorParams, nil) {
					damping *= 10
					continue
				}
				forward(small, mirrorParams, nil, step)
				backward(small, mirrorParams, nil, step)
				copy(right, fromMirror(&rows, step))
			} else if !a.fixed {
				// The first phone defines the origin.
				for p := 3; p < 6; p++ {
					for k := range n {
						system[p*n+k], system[k*n+p] = 0, 0
					}
					system[p*n+p], right[p] = 1, 0
				}
				if !cholesky(system, n, nil) {
					damping *= 10
					continue
				}
				forward(system, n, nil, right)
				backward(system, n, nil, right)
			}
			a.apply(right, trialCameras, trialPoints)
			if !a.fixed {
				a.look(trialCameras)
			}
			next := a.cost(trialCameras, trialPoints)
			if next < current {
				gain := current - next
				copy(a.cameras, trialCameras)
				copy(a.points, trialPoints)
				damping = max(damping/5, 1e-9)
				accepted = gain > 1e-5*current
				current = next
				break
			}
			if !a.fixed {
				a.look(a.cameras)
			}
			damping *= 4
		}
		if !accepted {
			break
		}
	}
	return current
}

func (a *adjustment) apply(step []float64, cameras []camera, points [][Joints]vec3) {
	copy(cameras, a.cameras)
	if !a.fixed {
		for c := range cameras {
			s := step[c*cameraParams : (c+1)*cameraParams]
			turn := vec3{s[0], s[1], s[2]}
			if size := turn.norm(); size > 0.3 {
				turn = turn.mul(0.3 / size)
			}
			cam := &cameras[c]
			cam.r = rotation(turn).times(cam.r)
			cam.t = cam.t.add(vec3{s[3], s[4], s[5]})
			cam.focal *= portableExp(min(max(s[6], -0.2), 0.2))
			cam.offset += min(max(s[7], -0.05), 0.05)
		}
		if mirrored(a.views) {
			follow(a.cameras, cameras, step)
		}
	}
	for i := range points {
		b := &a.blocks[i]
		b.step = b.reduced
		if !a.fixed {
			// L y = g - W step, and L⁻¹ W is not kept, so redo the solve.
			b.step = b.gradient
			for c := range cameras {
				s := step[c*cameraParams : (c+1)*cameraParams]
				for r := range block {
					for p, v := range s {
						b.step[r] -= b.coupling[c][r*cameraParams+p] * v
					}
				}
			}
			forward(b.factor, block, profile, b.step[:])
		}
		backward(b.factor, block, profile, b.step[:])
		for j := range Joints {
			at := 3 * slot[j]
			move := vec3{b.step[at], b.step[at+1], b.step[at+2]}
			if size := move.norm(); size > 0.5 {
				move = move.mul(0.5 / size)
			}
			points[i][j] = a.points[i][j].add(move)
		}
	}
}

// measureBody re-estimates segment lengths. Only proportions are learnt: the
// overall size is pinned to the stated height, otherwise size and distance to
// the phones would drift together without changing any image.
func (a *adjustment) measureBody() {
	var logs [len(segments)][]float64
	for i := range a.points {
		for _, l := range links {
			if !a.seenTwice(i, l) {
				continue
			}
			p, q := l.ends(func(j int) vec3 { return a.points[i][j] })
			logs[l.segment] = append(logs[l.segment], math.Log(max(p.distance(q), 1e-3)/(segments[l.segment].usual*a.stature)))
		}
	}
	var ratio lengths
	mean, share := 0.0, 0.0
	for s := range segments {
		if len(logs[s]) >= 8 {
			// The adult table is only a guide, so trust the measurement but not fully.
			ratio[s] = 0.85 * min(max(median(logs[s]), -0.35), 0.35)
			mean += sizeShare[s] * ratio[s]
			share += sizeShare[s]
		}
	}
	if share > 0 {
		mean /= share
	}
	for s := range segments {
		a.body[s] = segments[s].usual * a.stature * portableExp(ratio[s]-mean)
	}
}

func (a *adjustment) seenTwice(i int, l link) bool {
	for _, j := range [4]int{l.from[0], l.from[1], l.to[0], l.to[1]} {
		n := 0
		for c := range a.sights {
			if a.sights[c][i].conf[j] > 0 {
				n++
			}
		}
		if n < 2 {
			return false
		}
	}
	return true
}
