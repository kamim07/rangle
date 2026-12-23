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
	shape := a.cameraShape
	system, right := make([]float64, shape.size), make([]float64, len(shape.first))
	a.linearise(system, right)
	for k := range right {
		system[shape.at(k, k)] += 1e-9
	}
	if !a.eliminate(1e-6, system, right) {
		return math.Inf(1)
	}
	var rows [cameraPair][mirrorParams]float64
	if mirrored(a.views) {
		rows, system, _ = a.inMirror(system, right)
		shape = mirrorShape
	} else {
		a.pinOrigin(system, right)
	}
	if !shape.cholesky(system) {
		return math.Inf(1)
	}
	random := rand.New(rand.NewPCG(20, 26))
	const draws = 10
	total := 0.0
	moves := make([][Joints]vec3, len(a.points))
	for range draws {
		draw := make([]float64, len(shape.first))
		for k := range draw {
			draw[k] = random.NormFloat64()
		}
		shape.backward(system, draw)
		if mirrored(a.views) {
			draw = fromMirror(&rows, draw)
		}
		for i := range a.points {
			step := a.blocks[i].follow(coordinates{}, draw)
			for j := range Joints {
				moves[i][j] = step.of(j)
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
			turn += p.x*d.y - p.y*d.x
			size += p.x*p.x + p.y*p.y
		}
	}
	turn /= max(size, 1e-9)
	sum := 0.0
	for i := range moves {
		for j := range Joints {
			p, d := a.points[i][j].sub(middle), moves[i][j].sub(shift)
			d = d.sub(vec3{-p.y * turn, p.x * turn, 0})
			sum += d.dot(d)
		}
	}
	return sum / n
}
