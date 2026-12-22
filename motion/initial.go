package motion

import (
	"context"
	"math"
	"sort"
)

// The first geometry is found by exhaustive search, not by descent: gravity
// fixes two of the three rotation angles of every phone, so only the heading
// and the clock remain, and for a fixed heading the position is linear.

const (
	headings      = 45 // coarse steps of 8 degrees
	coarseClock   = 0.020
	fineClock     = 0.010
	coarseSamples = 220
	pairSamples   = 420
	growSamples   = 240
	minParallax   = 8.0 // degrees; below this depth is not observable
	basinsPerRow  = 4
	// sameView is how much two pictures of one movement must differ. Side by side
	// it is 0.07 to 0.12 and at 30 degrees 0.15 to 0.25. Of 460 pairs of real
	// pictures taken at a right angle, one was below 0.135.
	sameView, otherView = 0.125, 0.135
)

type guess struct {
	a, b    int
	spread  float64 // robust epipolar error, sine of the angle
	heading float64
	clock   float64
	move    vec3
}

// clockSpan is how far a phone's clock may be from the session clock.
func clockSpan(sigma float64) float64 { return min(3*sigma+0.02, 0.5) }

// thin keeps at most limit rows, evenly spread and independent of input order.
func thin[T any](rows []T, limit int) []T {
	if len(rows) <= limit {
		return rows
	}
	out := make([]T, limit)
	for i := range out {
		out[i] = rows[i*len(rows)/limit]
	}
	return out
}

// pairSearch evaluates headings and clocks for two phones. Matches for one
// clock value are gathered once and reused for every heading.
type pairSearch struct {
	views   []*view
	level   []mat3
	a, b    int
	times   []float64
	normals []vec3
	errs    []float64
	sorted  []float64
	rows    [][2]vec3
}

func (s *pairSearch) gather(clock float64, limit int) bool {
	var first, second sighting
	var rows [][2]vec3
	for _, time := range s.times {
		s.views[s.a].at(time, &first)
		s.views[s.b].at(time+clock, &second)
		for j := range Joints {
			if first.conf[j]*second.conf[j] > 0.16 {
				x := vec3{first.xy[j][0] / focalPrior, first.xy[j][1] / focalPrior, 1}
				y := vec3{second.xy[j][0] / focalPrior, second.xy[j][1] / focalPrior, 1}
				rows = append(rows, [2]vec3{s.level[s.a].apply(x), s.level[s.b].apply(y)})
			}
		}
	}
	s.rows = thin(rows, limit)
	return len(rows) >= 80
}

// score solves the baseline direction for one heading and returns its robust
// epipolar error.
func (s *pairSearch) score(heading float64, passes int) (spread float64, move vec3) {
	turn := yaw(heading)
	s.normals = s.normals[:0]
	for _, row := range s.rows {
		s.normals = append(s.normals, row[0].cross(turn.apply(row[1])).unit(vec3{}))
	}
	if cap(s.errs) < len(s.normals) {
		s.errs = make([]float64, len(s.normals))
	}
	s.errs = s.errs[:len(s.normals)]
	for pass := range passes {
		var m mat3
		for i, n := range s.normals {
			w := 1.0
			if pass > 0 {
				r := s.errs[i] / (2 * spread)
				w = 1 / (1 + r*r)
			}
			m[0] += w * n[0] * n[0]
			m[1] += w * n[0] * n[1]
			m[2] += w * n[0] * n[2]
			m[4] += w * n[1] * n[1]
			m[5] += w * n[1] * n[2]
			m[8] += w * n[2] * n[2]
		}
		m[3], m[6], m[7] = m[1], m[2], m[5]
		move = smallestAxis(m)
		s.sorted = s.sorted[:0]
		for i, n := range s.normals {
			s.errs[i] = math.Abs(n.dot(move))
			s.sorted = append(s.sorted, s.errs[i])
		}
		spread = 1.48*median(s.sorted) + 1e-6
	}
	return spread, move
}

func searchPair(views []*view, level []mat3, a, b int, times []float64) []guess {
	s := &pairSearch{views: views, level: level, a: a, b: b, times: times}
	var best []guess
	span := clockSpan(math.Hypot(views[a].clockSigma, views[b].clockSigma))
	for _, clock := range spaced(span, coarseClock) {
		if !s.gather(clock, coarseSamples) {
			continue
		}
		for h := range headings {
			heading := float64(h) * 2 * math.Pi / headings
			spread, move := s.score(heading, 3)
			best = append(best, guess{a: a, b: b, spread: spread, heading: heading, clock: clock, move: move})
		}
	}
	kept := basins(best, basinsPerRow+2)
	fine := make([]guess, len(kept))
	for i := range fine {
		fine[i].spread = math.Inf(1)
	}
	for i, g := range kept {
		for _, dc := range spaced(coarseClock, fineClock) {
			clock := min(max(g.clock+dc, -span), span)
			if !s.gather(clock, pairSamples) {
				continue
			}
			for _, dh := range spaced(math.Pi/headings, math.Pi/headings/2) {
				if spread, move := s.score(g.heading+dh, 4); spread < fine[i].spread {
					fine[i] = guess{a: a, b: b, spread: spread, heading: g.heading + dh, clock: clock, move: move}
				}
			}
		}
	}
	return basins(fine, basinsPerRow)
}

// alike tells how much the pictures of two phones differ after moving one onto
// the other in every frame and scaling it: the typical distance between joints as
// a share of the body's height in the picture. Phones side by side see the same,
// so the noise of the detector would decide about their place, and it often
// decides for a quarter of a circle between them.
func alike(a, b *view, levelA, levelB mat3, times []float64) float64 {
	angles := func(level mat3, xy [2]float64) [2]float64 {
		d := level.apply(vec3{xy[0] / focalPrior, xy[1] / focalPrior, 1}).unit(vec3{})
		return [2]float64{math.Atan2(d[1], d[0]), math.Asin(d[2])}
	}
	best := math.Inf(1)
	var first, second sighting
	for _, clock := range spaced(clockSpan(math.Hypot(a.clockSigma, b.clockSigma)), coarseClock) {
		var pairs [][2][2]float64
		var ratios, heights []float64
		for _, time := range times {
			a.at(time, &first)
			b.at(time+clock, &second)
			from := len(pairs)
			var middle [2][2]float64
			for j := range Joints {
				if first.conf[j] == 0 || second.conf[j] == 0 {
					continue
				}
				p := [2][2]float64{angles(levelA, first.xy[j]), angles(levelB, second.xy[j])}
				pairs = append(pairs, p)
				for side := range p {
					middle[side][0] += p[side][0]
					middle[side][1] += p[side][1]
				}
			}
			n := float64(len(pairs) - from)
			if n < 8 {
				pairs = pairs[:from]
				continue
			}
			var height [2]float64
			for i := from; i < len(pairs); i++ {
				for side := range pairs[i] {
					pairs[i][side][0] -= middle[side][0] / n
					pairs[i][side][1] -= middle[side][1] / n
					height[side] += pairs[i][side][1] * pairs[i][side][1] / n
				}
			}
			heights = append(heights, math.Sqrt(height[0]))
			ratios = append(ratios, math.Sqrt(height[0]/max(height[1], 1e-12)))
		}
		if len(heights) < 5 {
			continue
		}
		scale := median(ratios)
		gaps := make([]float64, len(pairs))
		for i, p := range pairs {
			gaps[i] = math.Hypot(p[0][0]-scale*p[1][0], p[0][1]-scale*p[1][1])
		}
		best = min(best, median(gaps)/median(heights))
	}
	return best
}

// tooAlike tells that a result has two phones far apart whose pictures say that
// they were not.
func (a *adjustment) tooAlike() bool {
	var middle vec3
	for i := range a.points {
		middle = middle.add(a.points[i][LeftHip].mid(a.points[i][RightHip]).mul(1 / float64(len(a.points))))
	}
	level := make([]mat3, len(a.views))
	for c, v := range a.views {
		level[c] = levelled(v.up)
	}
	for c := range a.cameras {
		for d := range c {
			p, q := a.cameras[c].centre().sub(middle).unit(vec3{}), a.cameras[d].centre().sub(middle).unit(vec3{})
			if angle := math.Acos(min(max(p.dot(q), -1), 1)) * 180 / math.Pi; angle < 40 || angle > 120 {
				continue
			}
			if alike(a.views[c], a.views[d], level[c], level[d], thin(a.times, searchFrames)) < otherView {
				return true
			}
		}
	}
	return false
}

// spaced returns symmetric offsets covering ±span.
func spaced(span, step float64) []float64 {
	n := int(math.Ceil(span/step - 1e-9))
	out := make([]float64, 0, 2*n+1)
	for i := -n; i <= n; i++ {
		out = append(out, float64(i)*step)
	}
	return out
}

// basins keeps the best rows whose headings are clearly different.
func basins(rows []guess, limit int) []guess {
	sort.Slice(rows, func(i, j int) bool { return rows[i].spread < rows[j].spread })
	var kept []guess
	for _, g := range rows {
		if math.IsInf(g.spread, 1) {
			break
		}
		distinct := true
		for _, k := range kept {
			d := math.Mod(math.Abs(g.heading-k.heading), 2*math.Pi)
			if min(d, 2*math.Pi-d) < 20*math.Pi/180 {
				distinct = false
				break
			}
		}
		if distinct {
			kept = append(kept, g)
			if len(kept) == limit {
				break
			}
		}
	}
	return kept
}

type rig struct {
	cameras  []camera
	points   [][Joints]vec3 // per time
	seen     [][Joints]bool
	parallax float64
	fit      float64 // median reprojection error, image units
}

// pair is what the pictures of two phones say about how they stand to each other.
type pair struct {
	same   bool // too close together to tell
	places []guess
}

// errSameView is final: with left and right exchanged in one of two equal
// pictures, a wrong place for its phone would fit.
var errSameView = problem(CodeParallax, "カメラ同士の角度が小さすぎます。1台を真横の位置へ動かしてください")

// maxRigs is how many different placements are refined and compared.
const maxRigs = 3

// firstRigs returns the most plausible, clearly different placements of all
// phones, best first.
// search is called for every two phones. It may know their answer from before.
func firstRigs(ctx context.Context, views []*view, times []float64, search func(a, b int, find func() pair) pair) ([]*rig, error) {
	level := make([]mat3, len(views))
	for i, v := range views {
		level[i] = levelled(v.up)
	}
	type candidate struct {
		guess
		score float64
	}
	var queue []candidate
	flat, mirrored := false, false
	for a := range views {
		for b := a + 1; b < len(views); b++ {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			found := search(a, b, func() pair {
				if alike(views[a], views[b], level[a], level[b], times) < sameView {
					return pair{same: true}
				}
				return pair{places: searchPair(views, level, a, b, times)}
			})
			flat = flat || found.same
			for _, g := range found.places {
				for _, sign := range [2]float64{1, -1} {
					s := g
					s.move = g.move.mul(sign)
					cameras := make([]camera, len(views))
					place(&cameras[a], level[a], vec3{}, 0)
					place(&cameras[b], yaw(g.heading).times(level[b]), s.move, g.clock)
					r, front := assemble(views, cameras, []int{a, b}, times)
					if r == nil || front < 0.9 {
						continue
					}
					if r.parallax < minParallax {
						flat = true
						continue
					}
					if handedness(r) < 0 {
						mirrored = true
						continue
					}
					queue = append(queue, candidate{s, r.fit / math.Sqrt(min(r.parallax, 90)/90)})
				}
			}
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].score < queue[j].score })
	type graded struct {
		*rig
		score float64
	}
	var found []graded
	for i, c := range queue {
		if i == 5 || ctx.Err() != nil {
			break
		}
		if r := grow(views, level, c.guess, times); r != nil && handedness(r) >= 0 {
			found = append(found, graded{r, r.fit / math.Sqrt(min(r.parallax, 90)/90)})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score < found[j].score })
	var out []*rig
	for _, f := range found {
		distinct := true
		for _, o := range out {
			distinct = distinct && differentHeadings(f.cameras, o.cameras)
		}
		if distinct && len(out) < maxRigs {
			out = append(out, f.rig)
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	switch {
	case flat:
		return nil, errSameView
	case mirrored:
		return nil, problem(CodeGeometry, noSides)
	}
	return nil, problem(CodeGeometry, "カメラの位置関係を求められません。全身が2台以上に映っているか確認してください")
}

// differentHeadings compares the turns between phones, which do not depend on
// which phone defines the origin.
func differentHeadings(a, b []camera) bool {
	for c := 1; c < len(a); c++ {
		p, q := a[0].r.times(a[c].r.transpose()), b[0].r.times(b[c].r.transpose())
		d := p.times(q.transpose())
		if angle := math.Acos(min(max((d[0]+d[4]+d[8]-1)/2, -1), 1)); angle > 6*math.Pi/180 {
			return true
		}
	}
	return false
}

// place sets a camera from its camera-to-world rotation and centre.
func place(c *camera, toWorld mat3, centre vec3, clock float64) {
	c.r = toWorld.transpose()
	c.t = c.r.apply(centre).mul(-1)
	c.focal, c.offset = focalPrior, clock
}

// assemble triangulates with the listed cameras and measures the fit. It
// returns nil when too little was seen for a judgement.
func assemble(views []*view, cameras []camera, use []int, times []float64) (*rig, float64) {
	r, front, total := triangulate(views, cameras, use, times)
	if total < 60 || front == 0 {
		return nil, 0
	}
	return r, float64(front) / float64(total)
}

// triangulate also counts the points and those that lie in front of all phones
// that saw them.
func triangulate(views []*view, cameras []camera, use []int, times []float64) (r *rig, front, total int) {
	r = &rig{cameras: cameras, points: make([][Joints]vec3, len(times)), seen: make([][Joints]bool, len(times))}
	sights := make([]sighting, len(use))
	centres := make([]vec3, len(use))
	for k, c := range use {
		centres[k] = cameras[c].centre()
	}
	var fits, angles []float64
	origins, rays, weights := make([]vec3, len(use)), make([]vec3, len(use)), make([]float64, len(use))
	for i, time := range times {
		for k, c := range use {
			views[c].at(time+cameras[c].offset, &sights[k])
		}
		for j := range Joints {
			n := 0
			for k, c := range use {
				weights[k] = 0
				if sights[k].conf[j] > 0.4 {
					origins[k], rays[k], weights[k] = centres[k], cameras[c].ray(sights[k].xy[j]), 1
					n++
				}
			}
			if n < 2 {
				continue
			}
			p, ok := nearestPoint(origins, rays, weights)
			if !ok {
				continue
			}
			total++
			good := true
			widest := 0.0
			for k, c := range use {
				if weights[k] == 0 {
					continue
				}
				x, y, depth := cameras[c].project(p)
				if depth <= 0 {
					good = false
					break
				}
				fits = append(fits, math.Hypot(x-sights[k].xy[j][0], y-sights[k].xy[j][1]))
				for l := range k {
					if weights[l] > 0 {
						d := math.Acos(min(1, math.Abs(rays[k].dot(rays[l])))) * 180 / math.Pi
						widest = max(widest, d)
					}
				}
			}
			if good {
				front++
				angles = append(angles, widest)
				r.points[i][j], r.seen[i][j] = p, true
			}
		}
	}
	r.fit, r.parallax = median(fits), median(angles)
	return r, front, total
}

// grow adds the remaining phones to a solved pair, one exhaustive search each.
func grow(views []*view, level []mat3, g guess, times []float64) *rig {
	cameras := make([]camera, len(views))
	place(&cameras[g.a], level[g.a], vec3{}, 0)
	place(&cameras[g.b], yaw(g.heading).times(level[g.b]), g.move, g.clock)
	use := []int{g.a, g.b}
	for len(use) < len(views) {
		base, _ := assemble(views, cameras, use, times)
		if base == nil {
			return nil
		}
		bestCamera, bestSpread := -1, math.Inf(1)
		var bestPlace camera
		for c := range views {
			if contains(use, c) {
				continue
			}
			placed, spread, ok := attach(views[c], level[c], base, times)
			if ok && spread < bestSpread {
				bestCamera, bestSpread, bestPlace = c, spread, placed
			}
		}
		if bestCamera < 0 {
			return nil
		}
		cameras[bestCamera] = bestPlace
		use = append(use, bestCamera)
	}
	r, front := assemble(views, cameras, use, times)
	if r == nil || front < 0.85 {
		return nil
	}
	return r
}

func contains(rows []int, v int) bool {
	for _, x := range rows {
		if x == v {
			return true
		}
	}
	return false
}

func attach(v *view, level mat3, base *rig, times []float64) (camera, float64, bool) {
	best := camera{}
	bestSpread, bestHeading, bestClock := math.Inf(1), 0.0, 0.0
	var s sighting
	errs := make([]float64, growSamples)
	sorted := make([]float64, 0, growSamples)
	rays := make([]vec3, growSamples)
	var rows [][2]vec3 // solved point, levelled ray
	gather := func(clock float64) bool {
		rows = rows[:0]
		for i, time := range times {
			v.at(time+clock, &s)
			for j := range Joints {
				if base.seen[i][j] && s.conf[j] > 0.4 {
					rows = append(rows, [2]vec3{base.points[i][j], level.apply(vec3{s.xy[j][0] / focalPrior, s.xy[j][1] / focalPrior, 1}).unit(vec3{})})
				}
			}
		}
		enough := len(rows) >= 40
		rows = thin(rows, growSamples)
		return enough
	}
	try := func(heading, clock float64) {
		turn := yaw(heading)
		spread := math.Inf(1)
		var centre vec3
		front := 0
		for i, row := range rows {
			rays[i] = turn.apply(row[1])
		}
		for pass := range 3 {
			var m mat3
			var b vec3
			for i, row := range rows {
				w := 1.0
				if pass > 0 {
					r := errs[i] / (2 * spread)
					w = 1 / (1 + r*r)
				}
				d, point := rays[i], row[0]
				along := d.dot(point)
				for p := range 3 {
					for q := range 3 {
						m[3*p+q] -= w * d[p] * d[q]
					}
					m[4*p] += w
					b[p] += w * (point[p] - d[p]*along)
				}
			}
			var ok bool
			if centre, ok = solve3(m, b); !ok {
				return
			}
			sorted, front = sorted[:0], 0
			for i, row := range rows {
				to := row[0].sub(centre)
				errs[i] = rays[i].cross(to).norm() / (to.norm() + 1e-9)
				if rays[i].dot(to) > 0 {
					front++
				}
				sorted = append(sorted, errs[i])
			}
			spread = 1.48*median(sorted) + 1e-6
		}
		if float64(front) > 0.9*float64(len(rows)) && spread < bestSpread {
			bestSpread, bestHeading, bestClock = spread, heading, clock
			place(&best, turn.times(level), centre, clock)
		}
	}
	span := clockSpan(v.clockSigma)
	for _, clock := range spaced(span, coarseClock) {
		if gather(clock) {
			for h := range headings {
				try(float64(h)*2*math.Pi/headings, clock)
			}
		}
	}
	if math.IsInf(bestSpread, 1) {
		return best, bestSpread, false
	}
	heading, clock := bestHeading, bestClock
	for _, dc := range spaced(coarseClock, fineClock) {
		if gather(min(max(clock+dc, -span), span)) {
			for _, dh := range spaced(math.Pi/headings, math.Pi/headings/2) {
				try(heading+dh, min(max(clock+dc, -span), span))
			}
		}
	}
	return best, bestSpread, true
}

// handedness is positive for a real body and negative for its mirror image.
// A depth-reversed solution reprojects almost as well as the true one, but it
// puts the nose behind the head, bends the knees backwards and turns the toes
// to the heels. The less a person moves, the more depends on this.
func handedness(r *rig) float64 {
	var nose, knees, toes []float64
	for i := range r.points {
		p, s := &r.points[i], &r.seen[i]
		if !s[LeftShoulder] || !s[RightShoulder] || !s[LeftHip] || !s[RightHip] {
			continue
		}
		chest, pelvis := p[LeftShoulder].mid(p[RightShoulder]), p[LeftHip].mid(p[RightHip])
		up := chest.sub(pelvis)
		size := up.norm()
		left := p[LeftShoulder].add(p[LeftHip]).sub(p[RightShoulder]).sub(p[RightHip])
		facing := left.cross(up).unit(vec3{})
		if size < 1e-9 || facing == (vec3{}) {
			continue
		}
		switch {
		case s[Head] && s[Nose]:
			nose = append(nose, p[Nose].sub(p[Head]).dot(facing)/size)
		case s[Nose]:
			// Two phones rarely see both ears, but the nose is also in front of
			// the chest.
			nose = append(nose, p[Nose].sub(chest).dot(facing)/size)
		}
		for _, leg := range [2][5]int{{LeftHip, LeftKnee, LeftAnkle, LeftHeel, LeftToe}, {RightHip, RightKnee, RightAnkle, RightHeel, RightToe}} {
			if s[leg[0]] && s[leg[1]] && s[leg[2]] {
				knees = append(knees, p[leg[1]].sub(p[leg[0]].mid(p[leg[2]])).dot(facing)/size)
			}
			if s[leg[3]] && s[leg[4]] {
				toes = append(toes, p[leg[4]].sub(p[leg[3]]).dot(facing)/size)
			}
		}
	}
	score := 0.0
	for _, rows := range [][]float64{nose, knees, toes} {
		if len(rows) >= 5 {
			score += median(rows)
		}
	}
	return score
}
