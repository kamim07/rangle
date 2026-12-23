package motion

import "math"

// vec3 is a struct because the compiler keeps one in registers, but an array in
// memory: the searches take three times as long with [3]float64.
//
// The float64 conversions stop Go from fusing a product into a sum on machines
// that could: the compact form needs the same bits everywhere.
type vec3 struct{ x, y, z float64 }
type mat3 [9]float64 // row major

func vecOf(a [3]float64) vec3          { return vec3{a[0], a[1], a[2]} }
func (a vec3) array() [3]float64       { return [3]float64{a.x, a.y, a.z} }
func (a vec3) add(b vec3) vec3         { return vec3{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec3) sub(b vec3) vec3         { return vec3{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a vec3) mul(s float64) vec3      { return vec3{float64(a.x * s), float64(a.y * s), float64(a.z * s)} }
func (a vec3) dot(b vec3) float64      { return float64(a.x*b.x) + float64(a.y*b.y) + float64(a.z*b.z) }
func (a vec3) norm() float64           { return math.Sqrt(a.dot(a)) }
func (a vec3) mid(b vec3) vec3         { return a.add(b).mul(0.5) }
func (a vec3) distance(b vec3) float64 { return a.sub(b).norm() }
func (a vec3) cross(b vec3) vec3 {
	return vec3{float64(a.y*b.z) - float64(a.z*b.y), float64(a.z*b.x) - float64(a.x*b.z), float64(a.x*b.y) - float64(a.y*b.x)}
}
func (a vec3) finite() bool {
	for _, v := range a.array() {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// unit returns a normalised copy, or fallback when the vector has no direction.
func (a vec3) unit(fallback vec3) vec3 {
	n := a.norm()
	if n < 1e-12 || math.IsNaN(n) {
		return fallback
	}
	return a.mul(1 / n)
}

func identity3() mat3 { return mat3{1, 0, 0, 0, 1, 0, 0, 0, 1} }
func rows3(a, b, c vec3) mat3 {
	return mat3{a.x, a.y, a.z, b.x, b.y, b.z, c.x, c.y, c.z}
}
func (m mat3) apply(v vec3) vec3 {
	return vec3{m[0]*v.x + m[1]*v.y + m[2]*v.z, m[3]*v.x + m[4]*v.y + m[5]*v.z, m[6]*v.x + m[7]*v.y + m[8]*v.z}
}
func (m mat3) transpose() mat3 {
	return mat3{m[0], m[3], m[6], m[1], m[4], m[7], m[2], m[5], m[8]}
}
func (m mat3) times(n mat3) mat3 {
	var out mat3
	for i := range 3 {
		for j := range 3 {
			out[3*i+j] = m[3*i]*n[j] + m[3*i+1]*n[3+j] + m[3*i+2]*n[6+j]
		}
	}
	return out
}

// rotation is the exponential map of a rotation vector.
func rotation(w vec3) mat3 {
	a := w.norm()
	if a < 1e-12 {
		return mat3{1, -w.z, w.y, w.z, 1, -w.x, -w.y, w.x, 1}
	}
	k, s, c := w.mul(1/a), math.Sin(a), 1-math.Cos(a)
	return mat3{
		1 - c*(k.y*k.y+k.z*k.z), -s*k.z + c*k.x*k.y, s*k.y + c*k.x*k.z,
		s*k.z + c*k.x*k.y, 1 - c*(k.x*k.x+k.z*k.z), -s*k.x + c*k.y*k.z,
		-s*k.y + c*k.x*k.z, s*k.x + c*k.y*k.z, 1 - c*(k.x*k.x+k.y*k.y),
	}
}

// yaw rotates about the vertical (z) axis.
func yaw(a float64) mat3 {
	s, c := math.Sincos(a)
	return mat3{c, -s, 0, s, c, 0, 0, 0, 1}
}

// smallestValue is the smallest eigenvalue of a symmetric matrix.
func smallestValue(m mat3) float64 {
	mean := (m[0] + m[4] + m[8]) / 3
	a, b, c := m[0]-mean, m[4]-mean, m[8]-mean
	p := math.Sqrt((a*a + b*b + c*c + 2*(m[1]*m[1]+m[2]*m[2]+m[5]*m[5])) / 6)
	if p == 0 {
		return mean
	}
	det := a*(b*c-m[5]*m[5]) - m[1]*(m[1]*c-m[5]*m[2]) + m[2]*(m[1]*m[5]-b*m[2])
	return mean + 2*p*math.Cos(math.Acos(min(max(det/(2*p*p*p), -1), 1))/3+2*math.Pi/3)
}

// smallestAxis returns the unit eigenvector for the smallest eigenvalue of a
// symmetric matrix by cyclic Jacobi rotations.
func smallestAxis(m mat3) vec3 {
	v := identity3()
	for range 12 {
		off := m[1]*m[1] + m[2]*m[2] + m[5]*m[5]
		if off < 1e-24*(m[0]*m[0]+m[4]*m[4]+m[8]*m[8]+1e-300) {
			break
		}
		for _, pq := range [3][2]int{{0, 1}, {0, 2}, {1, 2}} {
			p, q := pq[0], pq[1]
			apq := m[3*p+q]
			if apq == 0 {
				continue
			}
			theta := (m[3*q+q] - m[3*p+p]) / (2 * apq)
			t := 1 / (math.Abs(theta) + math.Sqrt(theta*theta+1))
			if theta < 0 {
				t = -t
			}
			c := 1 / math.Sqrt(t*t+1)
			s := t * c
			for k := range 3 {
				a, b := m[3*k+p], m[3*k+q]
				m[3*k+p], m[3*k+q] = c*a-s*b, s*a+c*b
			}
			for k := range 3 {
				a, b := m[3*p+k], m[3*q+k]
				m[3*p+k], m[3*q+k] = c*a-s*b, s*a+c*b
			}
			for k := range 3 {
				a, b := v[3*k+p], v[3*k+q]
				v[3*k+p], v[3*k+q] = c*a-s*b, s*a+c*b
			}
		}
	}
	best := 0
	for i := 1; i < 3; i++ {
		if m[4*i] < m[4*best] {
			best = i
		}
	}
	return vec3{v[best], v[3+best], v[6+best]}
}

// solve3 solves a symmetric positive 3x3 system by the adjugate.
func solve3(m mat3, b vec3) (vec3, bool) {
	c0, c1, c2 := m[4]*m[8]-m[5]*m[7], m[5]*m[6]-m[3]*m[8], m[3]*m[7]-m[4]*m[6]
	det := m[0]*c0 + m[1]*c1 + m[2]*c2
	scale := (m[0] + m[4] + m[8]) / 3
	if !(math.Abs(det) > 1e-14*scale*scale*scale) {
		return vec3{}, false
	}
	inv := mat3{c0, m[2]*m[7] - m[1]*m[8], m[1]*m[5] - m[2]*m[4],
		c1, m[0]*m[8] - m[2]*m[6], m[2]*m[3] - m[0]*m[5],
		c2, m[1]*m[6] - m[0]*m[7], m[0]*m[4] - m[1]*m[3]}
	return inv.apply(b).mul(1 / det), true
}

// triangle is how the lower half of a symmetric matrix is stored: of every row
// the columns from first on, where something can be, up to the diagonal. Column k
// of row i is number start[i]+k. A factor has zeros where its matrix has them.
type triangle struct {
	first, start []int
	size         int
}

func newTriangle(first []int) *triangle {
	t := &triangle{first: first, start: make([]int, len(first))}
	for i, k := range first {
		t.start[i] = t.size - k
		t.size += i + 1 - k
	}
	return t
}

// full is a triangle without zeros.
func full(n int) *triangle { return newTriangle(make([]int, n)) }

// at is the place of an entry or of its mirror image.
func (t *triangle) at(i, k int) int { return t.start[max(i, k)] + min(i, k) }

// cholesky factors a matrix in place.
func (t *triangle) cholesky(a []float64) bool {
	for i, from := range t.first {
		row := a[t.start[i]+from:][:i+1-from]
		d := row[i-from]
		for j := from; j < i; j++ {
			both := max(from, t.first[j])
			mine, other, s := row[both-from:j-from], a[t.start[j]+both:], row[j-from]
			for k, v := range other[:len(mine)] {
				s -= mine[k] * v
			}
			s /= other[len(mine)]
			row[j-from] = s
			d -= s * s
		}
		if !(d > 0) {
			return false
		}
		row[i-from] = math.Sqrt(d)
	}
	return true
}

// forward solves L y = b in place; backward solves L' x = y in place.
func (t *triangle) forward(l, b []float64) {
	for i, from := range t.first {
		row, known, s := l[t.start[i]+from:], b[from:i], b[i]
		for k, v := range row[:len(known)] {
			s -= v * known[k]
		}
		b[i] = s / row[len(known)]
	}
}

func (t *triangle) backward(l, b []float64) {
	for i := len(t.first) - 1; i >= 0; i-- {
		from := t.first[i]
		row, rest := l[t.start[i]+from:], b[from:i]
		x := b[i] / row[len(rest)]
		for k, v := range row[:len(rest)] {
			rest[k] -= v * x
		}
		b[i] = x
	}
}
