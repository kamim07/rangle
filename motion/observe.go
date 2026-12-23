package motion

import (
	"math"
	"sort"
)

// Every image is rescaled so that its long side is imageUnit wide and its
// centre is the origin. Pixel noise, focal lengths and thresholds then mean the
// same thing for every phone and orientation.
const (
	imageUnit = 1280.0
	// Typical phone video covers 60 to 70 degrees along the long side.
	focalPrior   = 0.80 * imageUnit
	seenAbove    = 0.30 // below this confidence a detection is ignored
	maxFrameHole = 0.15 // seconds; do not interpolate across longer holes
)

// view is a track prepared for repeated sampling at arbitrary times.
type view struct {
	track int // its place among the tracks given
	times []float64
	xy    [][Joints][2]float64
	conf  [][Joints]float64
	up    vec3
	// level is false when the up direction is only the assumption that the
	// phone stands upright and level.
	level      bool
	clockSigma float64
	own        bool       // the stated times are those of the phone's own clock
	shift      float64    // taken off the stated times by shareClock, seconds
	still      []bool     // known to shareClock, per shiftStep since the first frame
	size       [2]float64 // half width and half height in image units
	reflection bool       // seen by the phone of the view before this one, in a mirror

	stretches [2][]stretch // per body half, see sides.go
	exchanged [2][]bool    // per body half and frame: sides are not as they came
	smooth    [2][]bool    // exchanged as the pictures of this phone alone suggest
	uncertain bool         // left and right were exchanged for much of the take
}

func newView(t *Track, origin float64) *view {
	v := raw(t, origin)
	v.oneSubject()
	v.dropBlends()
	v.followSides()
	return v
}

// raw converts units and forgets joints that were hardly seen. Times count from
// a common origin in whole microseconds, as in the file, so that the result does
// not depend on when a session began.
func raw(t *Track, origin float64) *view {
	scale := imageUnit / float64(max(t.Width, t.Height))
	v := &view{clockSigma: t.ClockSigma, up: vec3{0, -1, 0},
		size: [2]float64{float64(t.Width) * scale / 2, float64(t.Height) * scale / 2}}
	for half := range v.exchanged {
		v.exchanged[half], v.smooth[half] = make([]bool, len(t.Frames)), make([]bool, len(t.Frames))
	}
	if t.Up != [3]float64{} {
		v.up, v.level = vecOf(t.Up).unit(v.up), true
	}
	for i := range t.Frames {
		f := &t.Frames[i]
		var xy [Joints][2]float64
		var conf [Joints]float64
		for j, p := range f.Points {
			if p.Confidence >= seenAbove {
				xy[j] = [2]float64{p.X*scale - v.size[0], p.Y*scale - v.size[1]}
				conf[j] = p.Confidence
			}
		}
		v.times, v.xy, v.conf = append(v.times, math.Round((f.Time-origin)*1e6)/1e6), append(v.xy, xy), append(v.conf, conf)
	}
	return v
}

// sighting is one phone's view of all joints at one instant.
type sighting struct {
	xy, velocity [Joints][2]float64
	conf         [Joints]float64
}

func (v *view) at(time float64, out *sighting) {
	*out = sighting{}
	last := len(v.times) - 1
	if time < v.times[0] || time > v.times[last] {
		return
	}
	k := sort.SearchFloat64s(v.times, time) - 1
	k = min(max(k, 0), last-1)
	step := v.times[k+1] - v.times[k]
	if step > maxFrameHole {
		return
	}
	a := (time - v.times[k]) / step
	for j := range Joints {
		p, q := v.conf[k][j], v.conf[k+1][j]
		if p == 0 || q == 0 {
			continue
		}
		out.conf[j] = min(p, q)
		for axis := range 2 {
			from, to := v.xy[k][j][axis], v.xy[k+1][j][axis]
			out.xy[j][axis] = from + a*(to-from)
			out.velocity[j][axis] = (to - from) / step
		}
	}
}

// camera is a solved phone: world to camera rotation, translation in metres,
// focal length in image units, and the correction to its reported clock.
type camera struct {
	r      mat3
	t      vec3
	focal  float64
	offset float64
}

func (c *camera) centre() vec3 { return c.r.transpose().apply(c.t).mul(-1) }

// project returns image coordinates and depth.
func (c *camera) project(p vec3) (x, y, depth float64) {
	q := c.r.apply(p).add(c.t)
	return c.focal * q.x / q.z, c.focal * q.y / q.z, q.z
}

// ray is the world direction through an image point.
func (c *camera) ray(xy [2]float64) vec3 {
	d := vec3{xy[0] / c.focal, xy[1] / c.focal, 1}
	return c.r.transpose().apply(d).unit(vec3{0, 0, 1})
}

// levelled turns camera axes into a frame whose z axis is up. The remaining
// rotation about the vertical is what has to be searched for.
func levelled(up vec3) mat3 {
	forward := vec3{0, 0, 1}
	forward = forward.sub(up.mul(forward.dot(up))).unit(vec3{1, 0, 0}.sub(up.mul(up.x)).unit(vec3{0, 0, 1}))
	left := up.cross(forward)
	return rows3(forward, left, up)
}

// nearestPoint intersects weighted rays in the least squares sense.
func nearestPoint(origins, directions []vec3, weights []float64) (vec3, bool) {
	var m mat3
	var b vec3
	for i, d := range directions {
		w := weights[i]
		if w == 0 {
			continue
		}
		p := mat3{1 - d.x*d.x, -d.x * d.y, -d.x * d.z, -d.y * d.x, 1 - d.y*d.y, -d.y * d.z, -d.z * d.x, -d.z * d.y, 1 - d.z*d.z}
		for k := range m {
			m[k] += w * p[k]
		}
		b = b.add(p.apply(origins[i]).mul(w))
	}
	return solve3(m, b)
}

// median reorders its argument. Selection instead of sorting matters: the
// exhaustive searches take a median for every candidate.
func median(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	k := len(values) / 2 // place of the answer among those that are left
	for {
		pivot := values[len(values)/2]
		below := partition(values, pivot)
		if below == 0 { // leave out those that equal the least one
			below = partition(values, math.Nextafter(pivot, math.Inf(1)))
			if k < below || below == 0 {
				return pivot
			}
		}
		if k < below {
			values = values[:below]
		} else {
			values, k = values[below:], k-below
		}
	}
}

// partition moves the values below a limit to the front and counts them. It
// adds 0 or 1 where a processor would guess a branch wrong half of the time.
func partition(values []float64, limit float64) int {
	below := 0
	for i, v := range values {
		values[i], values[below] = values[below], v
		small := 0
		if v < limit {
			small = 1
		}
		below += small
	}
	return below
}

// quantile expects sorted values.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return math.NaN()
	}
	return sorted[min(int(q*float64(len(sorted))), len(sorted)-1)]
}
