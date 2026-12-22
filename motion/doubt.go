package motion

import (
	"math"
	"math/rand/v2"
)

// placementDoubt estimates how much of the figure's shape could still change
// because the phones are not located exactly. Plausible camera errors are drawn
// from the solution's own covariance and pushed through to the joints; a common
// shift or turn of the whole scene is ignored because nobody can see it.
// The result is a root mean square distance in metres for unit noise.
func (a *adjustment) placementDoubt() float64 {
	n := len(a.cameras) * cameraParams
	hc := make([][cameraParams * cameraParams]float64, len(a.cameras))
	gc := make([][cameraParams]float64, len(a.cameras))
	a.linearise(hc, gc)
	system, right := make([]float64, n*n), make([]float64, n)
	for c := range hc {
		for p := range cameraParams {
			for q := range cameraParams {
				system[(c*cameraParams+p)*n+c*cameraParams+q] = hc[c][p*cameraParams+q]
			}
			system[(c*cameraParams+p)*(n+1)] += 1e-9
		}
	}
	if !a.eliminate(1e-6, system, right) {
		return math.Inf(1)
	}
	unknowns := n
	var rows [cameraPair][mirrorParams]float64
	if mirrored(a.views) {
		rows, system, _ = a.inMirror(system, right)
		unknowns = mirrorParams
	} else {
		for p := 3; p < 6; p++ {
			for k := range n {
				system[p*n+k], system[k*n+p] = 0, 0
			}
			system[p*n+p] = 1e12
		}
	}
	if !cholesky(system, unknowns, nil) {
		return math.Inf(1)
	}
	random := rand.New(rand.NewPCG(20, 26))
	const draws = 10
	total := 0.0
	moves := make([][Joints]vec3, len(a.points))
	for range draws {
		draw := make([]float64, unknowns)
		for k := range draw {
			draw[k] = random.NormFloat64()
		}
		backward(system, unknowns, nil, draw)
		if mirrored(a.views) {
			draw = fromMirror(&rows, draw)
		}
		for i := range a.points {
			b := &a.blocks[i]
			var step [block]float64
			for c := range a.cameras {
				for r := range block {
					for p := range cameraParams {
						step[r] -= b.coupling[c][r*cameraParams+p] * draw[c*cameraParams+p]
					}
				}
			}
			forward(b.factor, block, profile, step[:])
			backward(b.factor, block, profile, step[:])
			for j := range Joints {
				at := 3 * slot[j]
				moves[i][j] = vec3{step[at], step[at+1], step[at+2]}
			}
		}
		total += a.shapeChange(moves)
	}
	return math.Sqrt(total / draws)
}

// shapeChange is the mean squared movement left after removing the best common
// shift and turn about the vertical.
func (a *adjustment) shapeChange(moves [][Joints]vec3) float64 {
	var middle, shift vec3
	n := 0.0
	for i := range moves {
		for j := range Joints {
			middle, shift = middle.add(a.points[i][j]), shift.add(moves[i][j])
			n++
		}
	}
	middle, shift = middle.mul(1/n), shift.mul(1/n)
	turn, size := 0.0, 0.0
	for i := range moves {
		for j := range Joints {
			p, d := a.points[i][j].sub(middle), moves[i][j].sub(shift)
			turn += p[0]*d[1] - p[1]*d[0]
			size += p[0]*p[0] + p[1]*p[1]
		}
	}
	turn /= max(size, 1e-9)
	sum := 0.0
	for i := range moves {
		for j := range Joints {
			p, d := a.points[i][j].sub(middle), moves[i][j].sub(shift)
			d = d.sub(vec3{-p[1] * turn, p[0] * turn, 0})
			sum += d.dot(d)
		}
	}
	return sum / n
}
