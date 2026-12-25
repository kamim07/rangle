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
// almost no new couplings. slot is a joint's place in that order.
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
	poseShape = func() *triangle {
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
		first := make([]int, block)
		for i := range first {
			first[i] = 3 * start[i/3]
		}
		return newTriangle(first)
	}()
)

type adjustment struct {
	views       []*view
	times       []float64
	cameras     []camera
	points      [][Joints]vec3
	body        lengths
	stature     float64
	cameraShape *triangle // of the equations for the cameras; empty if these are known

	sights [][]sighting // camera, time
	blocks []poseBlock
}

type poseBlock struct {
	hessian, factor []float64 // in poseShape
	gradient        coordinates
	coupling        []float64 // a row for every coordinate, a column for every unknown of the cameras
}

// coordinates are three numbers per joint, in the order of slot.
type coordinates [block]float64

func (c *coordinates) of(joint int) vec3 {
	at := 3 * slot[joint]
	return vec3{c[at], c[at+1], c[at+2]}
}

func newAdjustment(views []*view, times []float64, cameras []camera, points [][Joints]vec3, body lengths, stature float64, fixed bool) *adjustment {
	unknowns := len(views) * cameraParams
	if fixed {
		unknowns = 0
	}
	a := &adjustment{views: views, times: times, cameras: cameras, points: points, body: body, stature: stature, cameraShape: full(unknowns),
		sights: make([][]sighting, len(views)), blocks: make([]poseBlock, len(times))}
	for c := range views {
		a.sights[c] = make([]sighting, len(times))
	}
	for i := range a.blocks {
		a.blocks[i] = poseBlock{hessian: make([]float64, poseShape.size), factor: make([]float64, poseShape.size), coupling: make([]float64, block*unknowns)}
	}
	a.look(a.cameras)
	return a
}

// fixed tells that the cameras are known and only poses are solved.
func (a *adjustment) fixed() bool { return a.cameraShape.size == 0 }

func (a *adjustment) look(cameras []camera) {
	for c, v := range a.views {
		for i, time := range a.times {
			v.at(time+cameras[c].offset, &a.sights[c][i])
		}
	}
}

// robustCost is the Cauchy cost of a squared, whitened residual, and robustWeight
// how much such a residual counts.
func robustCost(squared, knee float64) float64   { return knee * knee * math.Log1p(squared/(knee*knee)) }
func robustWeight(squared, knee float64) float64 { return 1 / (1 + squared/(knee*knee)) }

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
	if !a.fixed() && mirrored(a.views) {
		value, _ := lean(cameras)
		total += value * value / (mirrorSigma * mirrorSigma)
	}
	for c := range cameras {
		cam := &cameras[c]
		if !a.fixed() && !a.views[c].reflection {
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
				total += s.conf[j] * robustCost((dx*dx+dy*dy)/(sightingSigma*sightingSigma), sightingKnee/sightingSigma)
			}
		}
	}
	for i := range points {
		for _, l := range links {
			p, q := l.ends(func(j int) vec3 { return points[i][j] })
			e := (p.distance(q) - a.body[l.segment]) / linkSigma[l.segment]
			total += robustCost(e*e, 3)
		}
	}
	return total
}

// linearise fills the blocks and the normal equations of the cameras.
func (a *adjustment) linearise(system, right []float64) {
	clear(system)
	clear(right)
	const whiten = 1 / (sightingSigma * sightingSigma)
	for i := range a.points {
		b := &a.blocks[i]
		clear(b.hessian)
		clear(b.gradient[:])
		clear(b.coupling)
		for c := range a.cameras {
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
				w := robustWeight((r[0]*r[0]+r[1]*r[1])*whiten, sightingKnee/sightingSigma)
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
					row := b.hessian[poseShape.start[at+p]+at:]
					for q := range p + 1 {
						row[q] += w * (jx[0][p]*jx[0][q] + jx[1][p]*jx[1][q])
					}
				}
				if a.fixed() {
					continue
				}
				var jc [2][cameraParams]float64
				for k := range 2 {
					turn := spun.cross(jp[k]) // jp · (ω × spun) = ω · (spun × jp)
					jc[k] = [cameraParams]float64{turn.x, turn.y, turn.z, jp[k].x, jp[k].y, jp[k].z, 0, -s.velocity[j][k]}
				}
				jc[0][6], jc[1][6] = f*x, f*y
				first := c * cameraParams
				for p := range cameraParams {
					right[first+p] += w * (jc[0][p]*r[0] + jc[1][p]*r[1])
					row := system[a.cameraShape.start[first+p]+first:]
					for q := range p + 1 {
						row[q] += w * (jc[0][p]*jc[0][q] + jc[1][p]*jc[1][q])
					}
				}
				for q := range 3 {
					row := b.coupling[(at+q)*len(right)+first:][:cameraParams]
					for p := range row {
						row[p] += w * (jc[0][p]*jx[0][q] + jc[1][p]*jx[1][q])
					}
				}
			}
		}
		a.linkTerms(i, b)
	}
	for c := range a.cameras {
		if a.fixed() || a.views[c].reflection {
			continue // a reflection has no sensors and no lens of its own
		}
		first := c * cameraParams
		cam := &a.cameras[c]
		level, sigma, focal, clock, clockSigma := a.cameraPrior(c, cam)
		up := cam.r.apply(vec3{0, 0, 1})
		w := 1 / (sigma * sigma)
		// d(r·up)/dω = -[up]×, so the gradient is up × residual.
		g, u := up.cross(level).array(), up.array()
		for p := range 3 {
			right[first+p] += w * g[p]
			for q := range p + 1 {
				d := -u[p] * u[q]
				if p == q {
					d += 1
				}
				system[a.cameraShape.at(first+p, first+q)] += w * d
			}
		}
		right[first+6] -= focal / (focalSigma * focalSigma)
		system[a.cameraShape.at(first+6, first+6)] += 1 / (focalSigma * focalSigma)
		right[first+7] -= clock / (clockSigma * clockSigma)
		system[a.cameraShape.at(first+7, first+7)] += 1 / (clockSigma * clockSigma)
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
		w := robustWeight(e*e, 3) / (s * s)
		joints := [4]int{l.from[0], l.from[1], l.to[0], l.to[1]}
		signs := [4]float64{0.5, 0.5, -0.5, -0.5}
		for m, j := range joints {
			at := 3 * slot[j]
			for k := range 3 {
				b.gradient[at+k] -= w * signs[m] * d[k] * (n - a.body[l.segment])
			}
			for o, k := range joints {
				to, f := 3*slot[k], w*signs[m]*signs[o]
				if to > at {
					continue // the other half is the same
				}
				for x := range 3 {
					row := b.hessian[poseShape.start[at+x]+to:][:min(at+x-to+1, 3)]
					for y := range row {
						row[y] += f * d[x] * d[y]
					}
				}
			}
		}
	}
}

// eliminate factors every pose block with damping and takes what the joints
// explain from the equations of the cameras.
func (a *adjustment) eliminate(damping float64, system, right []float64) bool {
	n := len(right)
	columns := make([]float64, block*n)
	for i := range a.blocks {
		b := &a.blocks[i]
		copy(b.factor, b.hessian)
		for k := range block {
			b.factor[poseShape.at(k, k)] += damping*b.hessian[poseShape.at(k, k)] + 1/(anchorSigma*anchorSigma)
		}
		if !poseShape.cholesky(b.factor) {
			return false
		}
		if a.fixed() {
			continue
		}
		reduced := b.gradient
		poseShape.forward(b.factor, reduced[:])
		// columns = L⁻¹ W, one row per block index, and three rows per joint. Most
		// pairs of joints have nothing to do with each other.
		copy(columns, b.coupling)
		for r := range block {
			row, factor, own := columns[r*n:r*n+n], b.factor[poseShape.start[r]:][:r+1], r/3*3
			for k := poseShape.first[r]; k < own; k += 3 {
				subtract3(row, columns[k*n:], n, factor[k], factor[k+1], factor[k+2])
			}
			for k := own; k < r; k++ {
				for x, v := range columns[k*n : k*n+n] {
					row[x] -= factor[k] * v
				}
			}
			inverse := 1 / factor[r]
			for x := range row {
				row[x] *= inverse
			}
		}
		for r := 0; r < block; r += 3 {
			rows, g := columns[r*n:], reduced[r:r+3]
			for x := range right {
				u, v, w := rows[x], rows[n+x], rows[2*n+x]
				right[x] = right[x] - u*g[0] - v*g[1] - w*g[2]
				subtract3(system[a.cameraShape.start[x]:][:x+1], rows, n, u, v, w)
			}
		}
	}
	return true
}

// subtract3 takes three rows of width n, times a factor each, from the beginning
// of another one. That is most of the work of the whole adjustment.
func subtract3(from, rows []float64, n int, a, b, c float64) {
	if a == 0 && b == 0 && c == 0 {
		return
	}
	first, second, third := rows[:len(from)], rows[n:n+len(from)], rows[2*n:2*n+len(from)]
	for i := range from {
		from[i] = from[i] - a*first[i] - b*second[i] - c*third[i]
	}
}

// pinOrigin leaves the first phone where it is, because it defines the origin.
func (a *adjustment) pinOrigin(system, right []float64) {
	for p := 3; p < 6; p++ {
		for k := range right {
			system[a.cameraShape.at(p, k)] = 0
		}
		system[a.cameraShape.at(p, p)], right[p] = 1e12, 0
	}
}

// run performs damped Gauss-Newton steps and returns the final cost.
func (a *adjustment) run(iterations int) float64 {
	n := len(a.cameraShape.first)
	normal, gradient := make([]float64, a.cameraShape.size), make([]float64, n)
	system, right := make([]float64, a.cameraShape.size), make([]float64, n)
	trialCameras := make([]camera, len(a.cameras))
	trialPoints := make([][Joints]vec3, len(a.points))
	current := a.cost(a.cameras, a.points)
	damping := 1e-3
	for range iterations {
		a.linearise(normal, gradient)
		accepted := false
		for range 12 {
			copy(system, normal)
			copy(right, gradient)
			for k := range n {
				system[a.cameraShape.at(k, k)] += damping*normal[a.cameraShape.at(k, k)] + 1e-9
			}
			step, ok := []float64(nil), a.eliminate(damping, system, right)
			if ok && !a.fixed() {
				step, ok = a.solveCameras(system, right)
			}
			if !ok {
				damping *= 10
				continue
			}
			a.apply(step, trialCameras, trialPoints)
			if !a.fixed() {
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
			if !a.fixed() {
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

// solveCameras returns the step of all cameras.
func (a *adjustment) solveCameras(system, right []float64) ([]float64, bool) {
	if mirrored(a.views) {
		rows, small, step := a.inMirror(system, right)
		if !mirrorShape.cholesky(small) {
			return nil, false
		}
		mirrorShape.forward(small, step)
		mirrorShape.backward(small, step)
		return fromMirror(&rows, step), true
	}
	a.pinOrigin(system, right)
	if !a.cameraShape.cholesky(system) {
		return nil, false
	}
	a.cameraShape.forward(system, right)
	a.cameraShape.backward(system, right)
	return right, true
}

func (a *adjustment) apply(step []float64, cameras []camera, points [][Joints]vec3) {
	copy(cameras, a.cameras)
	if !a.fixed() {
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
		moves := a.blocks[i].follow(a.blocks[i].gradient, step)
		for j := range Joints {
			move := moves.of(j)
			if size := move.norm(); size > 0.5 {
				move = move.mul(0.5 / size)
			}
			points[i][j] = a.points[i][j].add(move)
		}
	}
}

// follow solves for the joints of one instant after the cameras took a step.
func (b *poseBlock) follow(right coordinates, step []float64) coordinates {
	for r := range right {
		for x, v := range b.coupling[r*len(step):][:len(step)] {
			right[r] -= v * step[x]
		}
	}
	poseShape.forward(b.factor, right[:])
	poseShape.backward(b.factor, right[:])
	return right
}

// measureBody re-estimates segment lengths. Only proportions are learnt: the
// overall size is pinned to the stated height, otherwise size and distance to
// the phones would drift together without changing any image.
func (a *adjustment) measureBody() {
	var logs [len(segments)][]float64
	for i := range a.points {
		for _, l := range links {
			if !l.all(func(j int) bool { return a.support(i, j) >= 2 }) {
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

// support counts the phones that see a joint at one instant.
func (a *adjustment) support(i, j int) int {
	n := 0
	for c := range a.sights {
		if a.sights[c][i].conf[j] > 0 {
			n++
		}
	}
	return n
}
