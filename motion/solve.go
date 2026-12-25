package motion

import (
	"context"
	"errors"
	"math"
	"slices"
	"sort"
)

// Options describe what the caller knows and wants.
type Options struct {
	// Stature is the subject's height in metres. Zero means unknown: the motion
	// is then only correct up to its overall size.
	Stature float64
	// Standard replaces the subject's proportions by the standard body.
	Standard bool
	// FrameRate of the result; zero means 30.
	FrameRate float64
	// Partial is for detectors that know fewer than the 20 joints, such as the
	// common ones with 17 points and no hands or feet. Joints that no phone ever
	// reported stay missing and are no reason to refuse the recording.
	Partial bool
	// Mirror is for one phone that sees a person and the person's reflection in
	// a flat mirror. It takes two tracks from the same pictures: the person, then
	// the reflection as it appears, not flipped and with the sides as the
	// detector named them. The result is the movement of the person. Pictures that
	// were flipped as a whole, as selfie views are, give the movement of the
	// reflection, and nothing in the tracks tells.
	Mirror bool
	// FreeClocks is for phones that never compared their clocks. The movement
	// tells which moments belong together. At least four seconds must have been
	// recorded by all phones; only these are solved. Where tracks say what the
	// phone's own clock showed (see Track.ClockSigma), these clocks have to allow
	// the answer. That matters: a movement that was done twice looks the same in
	// two recordings, and only clocks tell them apart.
	FreeClocks bool
	// IgnoreClocks, with FreeClocks, pays no attention to the phones' own clocks.
	// It is for recordings of one moment by a phone whose clock was far off.
	IgnoreClocks bool
}

// Report explains how far a result can be trusted.
type Report struct {
	// Cameras are the phones that were used, in the order of the tracks.
	Cameras []CameraReport `json:"cameras"`
	Seconds float64        `json:"seconds"`
	// ErrorMM is the typical joint position error, predicted from the agreement
	// between phones and what detectors get wrong for all phones alike.
	ErrorMM float64 `json:"error_mm"`
	// CrossCheckMM is the distance between a joint seen by one phone and the
	// same joint predicted by the others; zero with fewer than three phones.
	CrossCheckMM    float64  `json:"cross_check_mm"`
	MeasuredPercent int      `json:"measured_percent"`
	ParallaxDegrees float64  `json:"parallax_degrees"`
	SizeKnown       bool     `json:"size_known"`
	Warnings        []string `json:"warnings"`
	Notes           []string `json:"notes"` // the keys of Warnings in Reasons
	// Mirror is set when Options.Mirror was.
	Mirror *MirrorReport `json:"mirror,omitempty"`
}

type CameraReport struct {
	// Track is the place of the track among those given, from 0. One that was
	// left out has no entry.
	Track     int        `json:"track"`
	Position  [3]float64 `json:"position"`
	Forward   [3]float64 `json:"forward"`
	FitPixels float64    `json:"fit_pixels"` // median residual on a 1280 pixel image
	// ClockShiftMS is how far the clock of the phone was ahead: of the clock the
	// phones share, or, with Options.FreeClocks, of about that of the first phone
	// used. Only differences between phones have a meaning.
	ClockShiftMS    float64 `json:"clock_shift_ms"`
	FieldOfViewDeg  float64 `json:"field_of_view_degrees"`
	SeenPercent     int     `json:"seen_percent"`
	GravityMeasured bool    `json:"gravity_measured"`
}

const (
	calibrationFrames = 72
	searchFrames      = 40
	poseWindow        = 240
	minSeconds        = 1.0
	maxClockSigma     = 0.2 // seconds; clocks further apart cannot be found by the movement

	maxFit         = 20.0 // image units
	maxErrorMM     = 95.0
	minMeasured    = 50
	measuredSpread = 0.07 // metres, one axis
	filledSpread   = 0.12
	// nearest is how close the hips may come to a phone, in body heights, at the
	// instants from which the phones are found. Nearer the body does not fit into
	// the picture, and how wide the lens is matters most: 12 of 26 results for
	// people who walked past a wide one were far worse than claimed. They came to
	// 0.84 or nearer, people who dance or exercise to 1.08.
	nearest     = 0.9
	narrowAngle = 45 // degrees between two views, or from opposite ones

	// Detector errors repeat from frame to frame, so agreement between phones
	// understates them. The factors were set by comparing predictions with the
	// known truth of artificial athletes (go test -motion.trials), with calibrated
	// public footage and with 30 real dancers (docs/motion-accuracy.md).
	detectorInflation  = 2.2 // shared between the phones that could contradict each other
	placementInflation = 3.0
	depthInflation     = 1.4
	filledExcess       = 3.0 // a joint that was filled in is four times as far off as a measured one
)

// SharedErrorMM is the part of Report.ErrorMM that all phones have in common.
// Detectors place a joint a little beside the one of an anatomist, so agreement
// between phones says nothing about it: 25 to 30 mm with three detectors, against
// optical markers on six people (docs/motion-accuracy.md).
const SharedErrorMM = 30.0

// Solve turns joint tracks of one person into a motion. It fails with a
// *Problem that the operator can act on rather than return a doubtful motion.
func Solve(tracks []*Track, options Options) (*Motion, *Report, error) {
	return SolveContext(context.Background(), tracks, options)
}

// SolveContext is Solve for callers that may lose interest. Recordings that do
// not fit together take much longer than good ones; it stops within a fraction
// of a second after ctx has ended and returns the error of ctx.
func SolveContext(ctx context.Context, tracks []*Track, options Options) (*Motion, *Report, error) {
	if options.Mirror {
		return solveMirror(ctx, tracks, options)
	}
	if err := onePhone(ctx, tracks, options); err != nil {
		return nil, nil, err
	}
	return solve(ctx, tracks, options)
}

func solve(ctx context.Context, tracks []*Track, options Options) (*Motion, *Report, error) {
	if len(tracks) < 2 {
		return nil, nil, problem("few_cameras")
	}
	if len(tracks) > 6 {
		return nil, nil, problem("many_cameras")
	}
	rate := options.FrameRate
	if rate == 0 {
		rate = 30
	}
	stature := options.Stature
	if stature == 0 {
		stature = StandardStature
	}
	if !(stature >= 0.7 && stature <= 2.5) || !(rate >= 10 && rate <= 120) {
		return nil, nil, trackError("height or frame rate is out of range")
	}
	origin := math.Inf(1)
	for _, t := range tracks {
		if err := t.validate(); err != nil {
			return nil, nil, err
		}
		origin = min(origin, t.Frames[0].Time)
	}
	views := make([]*view, len(tracks))
	for i, t := range tracks {
		switch {
		case options.FreeClocks:
			views[i] = newView(t, t.Frames[0].Time)
			views[i].shift, views[i].own = t.Frames[0].Time, t.ownClock()
		case t.ownClock():
			return nil, nil, problem("clocks_own")
		case t.ClockSigma > maxClockSigma:
			return nil, nil, problem("clocks_apart")
		default:
			views[i] = newView(t, origin)
		}
		views[i].track, views[i].reflection = i, options.Mirror && i == 1
	}
	missing := ""
	if options.FreeClocks {
		// The search has to begin somewhere. The same files give the same answer in
		// any order.
		slices.SortStableFunc(views, inOrder)
		shared, why, err := shareClock(ctx, views, options.IgnoreClocks)
		if err != nil {
			return nil, nil, explain(err, views)
		}
		views, missing = shared, why
	}
	// What is wrong with the rest matters less than that one phone is missing.
	fail := func(err error) error {
		if len(views) < len(tracks) && err != nil && ctx.Err() == nil {
			if missing == "one_clock_off" {
				return problem("clock_off")
			}
			return problem("one_other_rest_short")
		}
		return err
	}
	from, to := math.Inf(-1), math.Inf(1)
	for _, v := range views {
		from, to = max(from, v.times[0]), min(to, v.times[len(v.times)-1])
	}
	if to-from < minSeconds {
		return nil, nil, problem("short_overlap")
	}
	// Keep a margin for the clock corrections still to be found.
	margin := 0.0
	for _, v := range views {
		margin = max(margin, clockSpan(v.clockSigma))
	}
	margin = min(margin, (to-from-minSeconds*0.8)/2)
	from, to = from+margin, to-margin
	times := make([]float64, 0, int((to-from)*rate)+1)
	for i := 0; ; i++ {
		t := from + float64(i)/rate
		if t > to {
			break
		}
		times = append(times, t)
	}
	if len(times) > MaxMotionFrames {
		return nil, nil, trackError("more than %d frames at this rate", MaxMotionFrames)
	}

	telling := times
	if options.FreeClocks {
		telling = inMotion(views, times)
	}
	a, used, err := placement(ctx, views, telling, stature)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		if options.Mirror && flipped(ctx, nil, tracks, origin, times, stature) {
			return nil, nil, errFlipped
		}
		return nil, nil, fail(explain(err, views))
	}
	for round := range 4 {
		a.run(6 + 2*round)
		a.measureBody()
	}
	a.run(12)
	solved := &rig{cameras: a.cameras, points: a.points, seen: a.sharedJoints()}
	if handedness(solved) < sureHanded {
		return nil, nil, fail(problem("no_sides"))
	}
	if options.Mirror {
		if a.strange(times) {
			return nil, nil, a.whyStrange()
		}
		if flipped(ctx, a, tracks, origin, times, stature) {
			return nil, nil, errFlipped
		}
		if err := a.inFront(tracks, origin); err != nil {
			return nil, nil, err
		}
	} else if a.tooAlike() {
		return nil, nil, fail(errSameView)
	}
	doubt, err := a.standUp()
	if err != nil {
		return nil, nil, fail(err)
	}
	m, report, err := finish(ctx, used, times, a, options, rate, stature, doubt)
	if doubt != (leaning{}) && err == nil {
		report.note("leveled_by_body")
	}
	if options.FreeClocks && report != nil {
		report.byTrack()
	}
	if err != nil && len(used) < len(views) && ctx.Err() == nil {
		return nil, report, problem("one_odd_rest_short")
	}
	if err != nil || ctx.Err() != nil {
		return m, report, fail(explain(err, views))
	}
	if len(used) < len(views) {
		report.note("one_left_out")
	}
	if len(views) < len(tracks) {
		report.note(missing)
	}
	if options.FreeClocks && (options.IgnoreClocks || !clocked(used, func(v *view) float64 { return tracks[v.track].ClockSigma }) || report.clocksDiffer() > clockTrust*1000) {
		report.note("movement_alone")
	}
	return m, report, nil
}

// explain names the likely reason when the phones or their clocks could not be
// placed well and none of them knew how it stands: one that does is easier to
// get than another place for a phone.
func explain(err error, views []*view) error {
	var p *Problem
	if !errors.As(err, &p) || p.Code != CodeGeometry && p.Code != CodeParallax && p.Code != CodeError && p.Reason != "not_together" || slices.ContainsFunc(views, func(v *view) bool { return v.level }) {
		return err
	}
	unlevel := problem("no_level")
	unlevel.Code = p.Code
	return unlevel
}

// placement finds the phones and repairs the views in which the detector had
// exchanged left and right. It returns the views it used: a phone that followed
// somebody else or was moved is left out when the others agree without it.
func placement(ctx context.Context, views []*view, times []float64, stature float64) (*adjustment, []*view, error) {
	p := &placer{ctx: ctx, views: views, busy: busiest(views, times), stature: stature, pairs: map[[3]int]pair{}}
	named := remember(views)
	best, cost, err := p.place()
	odd := -1
	if err == nil {
		odd = best.oddOne()
	}
	if len(views) >= 3 && (err != nil || odd >= 0 || p.poor(cost) || crossCheck(views, best.cameras, best.times) > contradicted*best.pixelSize() && best.step() <= movedStep) {
		// Perhaps something is wrong with one phone, and the others fit without
		// it. If not, every picture may simply be of poor quality, and the final
		// judgement is about the error that remains.
		settled := remember(views)
		named.restore()
		if a, rest := p.withoutOne(odd); a != nil {
			if len(rest) >= 3 && len(rest) < len(views) && p.fitsWithout(rest, a.cost(a.cameras, a.points)/p.seen(rest)) {
				return nil, nil, a.moved()
			}
			p.views, err = rest, nil
			best, _ = p.settle(a, a.cost(a.cameras, a.points), false)
		} else if settled.restore(); err == nil {
			best, _ = p.settle(best, cost, false)
		}
	}
	if err == nil && len(p.views) >= 3 && best.step() > movedStep {
		a, rest := p.withoutMoved()
		if a == nil {
			return nil, nil, best.moved()
		}
		p.views = rest
		best, _ = p.settle(a, a.cost(a.cameras, a.points), false)
	}
	return best, p.views, err
}

// placer compares placements that differ in which sides are exchanged.
type placer struct {
	ctx      context.Context
	views    []*view
	suspects []*view // views whose detector changed its mind too often
	busy     []float64
	stature  float64
	focal    float64 // of a phone at a mirror, once it is known

	pairs           map[[3]int]pair // by two views and whether their sides differ
	best, other     *adjustment
	cost, otherCost float64
	answer          int
	err             error
}

// place solves all views together and tries other sides where that may help.
func (p *placer) place() (*adjustment, float64, error) {
	for _, v := range p.views {
		if v.uncertain {
			p.suspects = append(p.suspects, v)
		}
	}
	p.best, p.cost, p.err = p.turned(0)
	p.otherCost = math.Inf(1)
	if p.err == errSameView || p.err == errAlong || p.err == errStraight {
		return nil, 0, p.err
	}
	// Exchanging the sides of one view turns a person into a reflection. Without
	// a first answer to compare with, whatever then comes out would be believed.
	// So the detector itself must have changed its mind often.
	if p.err != nil && mirrored(p.views) && len(p.suspects) == 0 {
		return nil, 0, p.err
	}
	if len(p.suspects) > 0 || len(p.views) == 2 {
		p.chooseSides()
	}
	if p.err != nil || len(p.suspects) == 0 && p.poor(p.cost) {
		return p.best, p.cost, p.err
	}
	if mirrored(p.views) && p.other == nil && p.answer != 0 && p.poor(p.cost) {
		return nil, 0, problem("no_sides")
	}
	if p.otherCost < ambiguousSides*p.cost && (p.other == nil || figureGap(p.best.points, p.other.points) > ambiguousGap) {
		return nil, 0, problem("no_sides")
	}
	p.turn(p.answer)
	best, cost := p.settle(p.best, p.cost, len(p.suspects) > 0)
	return best, cost, nil
}

// settle lets the phones vote on every stretch and solves again while that
// changes anything, or once in any case if again is set.
func (p *placer) settle(best *adjustment, cost float64, again bool) (*adjustment, float64) {
	best.look(best.cameras)
	for range 3 {
		if settleSides(p.ctx, p.views, best.cameras, best.body) == 0 && !again {
			break
		}
		again, p.focal = false, 0
		if a, c, err := p.try(p.views); err == nil {
			best, cost = a, c
		} else {
			best.look(best.cameras)
		}
	}
	return best, cost
}

func (p *placer) try(views []*view) (*adjustment, float64, error) {
	return p.start(views, func(a, b int, find func() pair) pair { return find() })
}

func (p *placer) start(views []*view, search func(a, b int, find func() pair) pair) (*adjustment, float64, error) {
	if mirrored(views) {
		return p.atMirror(views)
	}
	starts, err := firstRigs(p.ctx, views, thin(p.busy, searchFrames), search)
	if err != nil {
		return nil, math.Inf(1), err
	}
	times := thin(p.busy, calibrationFrames)
	a, cost, err := bestPlacement(p.ctx, views, starts, times, p.stature)
	if err == nil && len(p.views) == 2 {
		a, cost = lens(p.ctx, views, a, cost, times, p.stature)
	}
	return a, cost, err
}

func (p *placer) atMirror(views []*view) (*adjustment, float64, error) {
	times, focal := thin(p.busy, calibrationFrames), p.focal
	if focal == 0 {
		focal = focalPrior
	}
	starts, err := mirrorRigs(views, times, focal)
	if err != nil {
		return nil, math.Inf(1), err
	}
	a, cost, err := bestPlacement(p.ctx, views, starts, times, p.stature)
	if err == nil && p.focal == 0 {
		a, cost = lens(p.ctx, views, a, cost, times, p.stature)
		p.focal = a.cameras[0].focal
	}
	return a, cost, err
}

// poor tells that the pictures do not fit together, whatever the reason.
func (p *placer) poor(cost float64) bool { return cost > poorFit*p.seen(p.views) }

func (p *placer) seen(views []*view) float64 {
	return sightings(views, thin(p.busy, calibrationFrames))
}

// turn exchanges sides. A choice has two bits per suspect: exchange its arms,
// exchange its legs.
func (p *placer) turn(choice int) {
	for i, v := range p.suspects {
		for half := range halves {
			if choice>>(2*i+half)&1 == 1 {
				v.exchange(half, 0, len(v.times))
			}
		}
	}
}

// turned solves one choice. Views whose sides are doubtful contribute only
// their longest consistent stretch.
func (p *placer) turned(choice int) (*adjustment, float64, error) {
	p.turn(choice)
	defer p.turn(choice)
	sides := make(map[*view]int)
	for i, v := range p.suspects {
		if v.uncertain {
			defer v.certain()()
		}
		sides[v] = choice >> (2 * i) & 3
	}
	// How two phones stand to each other follows from which joints of theirs
	// belong together. That stays the same when both or none are exchanged, and
	// whatever is tried for the others.
	return p.start(p.views, func(a, b int, find func() pair) pair {
		key := [3]int{a, b, sides[p.views[a]] ^ sides[p.views[b]]}
		found, ok := p.pairs[key]
		if !ok {
			found = find()
			p.pairs[key] = found
		}
		return found
	})
}

func (p *placer) consider(choice int) {
	a, c, e := p.turned(choice)
	if c < clearlyBetter*p.cost {
		p.best, p.cost, p.err, p.answer, p.other, p.otherCost = a, c, e, choice, p.best, p.cost
	} else if c < p.otherCost {
		p.other, p.otherCost = a, c
	}
}

func (p *placer) chooseSides() {
	// Where a detector changed its mind often, its majority may be the wrong
	// side. When the pictures do not fit together, any single view may be.
	const whole = 3
	switch n := len(p.suspects); {
	case n == 1:
		p.consider(whole)
	case n > 1:
		p.consider(whole)
		p.consider(whole << 2)
		p.consider(whole | whole<<2)
	case p.poor(p.cost):
		p.suspects = p.views
		for i := range p.views {
			p.consider(whole << (2 * i))
		}
	}
	if len(p.suspects) > 0 && p.poor(p.cost) {
		// Arms and legs may each be consistent and still contradict each other.
		for bit, start := 0, p.answer; bit < 2*len(p.suspects); bit++ {
			p.consider(start ^ 1<<bit)
		}
	}
}

// oddOne names the phone whose pictures do not fit while those of all others do,
// or -1. A sighting that is far off counts little in the cost, so the cost alone
// would miss it.
func (a *adjustment) oddOne() int {
	fits, _ := a.agreement()
	odd := -1
	for c := range fits {
		if median(fits[c]) < oddFit {
			continue
		}
		if odd >= 0 || len(fits) < 3 {
			return -1
		}
		odd = c
	}
	return odd
}

// withoutOne looks for a phone without which all others agree. That phone either
// showed left and right exchanged throughout, and is then put right and used, or
// it filmed somebody else or was moved, and is left out. suspect is its number
// if it is known already, or -1.
func (p *placer) withoutOne(suspect int) (*adjustment, []*view) {
	var best *adjustment
	odd, first, second := -1, math.Inf(1), math.Inf(1) // cost per sighting
	for k := range p.views {
		if suspect >= 0 && k != suspect {
			continue
		}
		rest := without(p.views, k)
		a, cost, err := p.try(rest)
		if err != nil {
			continue
		}
		if cost /= p.seen(rest); cost < first {
			best, odd, first, second = a, k, cost, first
		} else {
			second = min(second, cost)
		}
	}
	if best == nil || first > poorFit || first > clearlyBetter*second {
		return nil, nil
	}
	v, rest := p.views[odd], without(p.views, odd)
	base, _ := assemble(rest, best.cameras, everyone(len(rest)), best.times)
	if base == nil {
		return nil, nil
	}
	turn := func(choice int) {
		for half := range halves {
			if choice>>half&1 == 1 {
				v.exchange(half, 0, len(v.times))
			}
		}
	}
	choice, closest := 0, math.Inf(1)
	var place camera
	for c := range 4 {
		turn(c)
		if placed, spread := attach(v, levelled(v.up), base, best.times); spread < closest {
			choice, closest, place = c, spread, placed
		}
		turn(c)
	}
	if !math.IsInf(closest, 1) {
		turn(choice)
		cameras := append([]camera(nil), best.cameras[:odd]...)
		cameras = append(append(cameras, place), best.cameras[odd:]...)
		if a, cost, err := bestPlacement(p.ctx, p.views, []*rig{{cameras: cameras}}, best.times, p.stature); err == nil && cost < poorFit*p.seen(p.views) && a.oddOne() < 0 {
			return a, p.views
		}
		turn(choice)
	}
	return best, rest
}

func without(views []*view, k int) []*view {
	return append(append([]*view(nil), views[:k]...), views[k+1:]...)
}

// sightings is the total confidence of everything the phones saw.
func sightings(views []*view, times []float64) float64 {
	total := 0.0
	var s sighting
	for _, v := range views {
		for _, time := range times {
			v.at(time, &s)
			for _, c := range s.conf {
				total += c
			}
		}
	}
	return total
}

// bestPlacement refines every candidate and keeps the one that explains the
// sightings best. When a clearly different figure explains them almost as well,
// the phones simply have not seen enough, and guessing would be dishonest.
func bestPlacement(ctx context.Context, views []*view, starts []*rig, times []float64, stature float64) (*adjustment, float64, error) {
	var best, second *adjustment
	bestCost, secondCost := math.Inf(1), math.Inf(1)
	for _, start := range starts {
		if ctx.Err() != nil {
			return nil, math.Inf(1), ctx.Err()
		}
		sameClock(start.cameras)
		r, _ := assemble(views, start.cameras, everyone(len(views)), times)
		if r == nil {
			continue
		}
		setScale(r, stature)
		a := newAdjustment(views, times, r.cameras, dense(r.points, r.seen), usualBody(stature), stature, false)
		a.run(6)
		a.measureBody()
		cost := a.run(6)
		// The athlete hides parts of the reflection, and joints that only one
		// camera saw take longer to arrive.
		for before := math.Inf(1); mirrored(views) && cost < 0.97*before; {
			before = cost
			a.measureBody()
			cost = a.run(6)
		}
		switch {
		case cost < bestCost:
			best, bestCost, second, secondCost = a, cost, best, bestCost
		case cost < secondCost:
			second, secondCost = a, cost
		}
	}
	if best == nil {
		return nil, bestCost, problem("no_places")
	}
	rivals := func() bool {
		return second != nil && secondCost < bestCost*ambiguousCost && figureGap(best.points, second.points) > ambiguousGap
	}
	// Most rivals are the same answer, not yet fully refined.
	for range 3 {
		if !rivals() {
			return best, bestCost, nil
		}
		best.measureBody()
		second.measureBody()
		bestCost, secondCost = best.run(8), second.run(8)
		if secondCost < bestCost {
			best, bestCost, second, secondCost = second, secondCost, best, bestCost
		}
	}
	if rivals() {
		return nil, bestCost, problem("two_shapes")
	}
	return best, bestCost, nil
}

// sameClock removes the shift that all clocks have in common. It changes no
// picture, only the instant at which the figure is looked at, and without this
// one answer would be mistaken for two.
func sameClock(cameras []camera) {
	mean := 0.0
	for _, c := range cameras {
		mean += c.offset / float64(len(cameras))
	}
	for i := range cameras {
		cameras[i].offset -= mean
	}
}

const (
	ambiguousCost = 1.06
	ambiguousGap  = 0.05 // metres
	// The right sides usually fit three to eight times better than the wrong
	// ones, in artificial and in real takes.
	clearlyBetter  = 0.7
	ambiguousSides = 1.2
	// poorFit is the cost per sighting from which on something must be wrong.
	poorFit = 0.9
	// contradicted is how far phones may be from what the others predict, in
	// image units, before one of them is doubted. Right answers for real dancers
	// stay below 8, for artificial athletes below 10. One dancer with the body back
	// to front had 13.
	contradicted = 12.0
	// oddFit is the median residual, in image units, that no phone shows which
	// looks at the same person as the others. Those show two to six.
	oddFit = 10.0
	// sureHanded is the least evidence that a figure is not its own mirror image.
	// Real recordings of dancers show 0.11 and more.
	sureHanded = 0.05
)

// figureGap is the median distance between two versions of the same figure
// after removing a common shift and turn about the vertical.
func figureGap(p, q [][Joints]vec3) float64 {
	var pm, qm vec3
	n := float64(len(p) * Joints)
	for i := range p {
		for j := range Joints {
			pm, qm = pm.add(p[i][j].mul(1/n)), qm.add(q[i][j].mul(1/n))
		}
	}
	var sin, cos float64
	for i := range p {
		for j := range Joints {
			a, b := p[i][j].sub(pm), q[i][j].sub(qm)
			cos += a.x*b.x + a.y*b.y
			sin += a.x*b.y - a.y*b.x
		}
	}
	turn := yaw(math.Atan2(sin, cos))
	gaps := make([]float64, 0, len(p)*Joints)
	for i := range p {
		for j := range Joints {
			gaps = append(gaps, turn.apply(p[i][j].sub(pm)).distance(q[i][j].sub(qm)))
		}
	}
	return median(gaps)
}

// sharedJoints marks joints that at least two phones see.
func (a *adjustment) sharedJoints() [][Joints]bool {
	out := make([][Joints]bool, len(a.times))
	for i := range out {
		for j := range Joints {
			out[i][j] = a.support(i, j) >= 2
		}
	}
	return out
}

func everyone(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// busiest returns the instants at which most joints are visible to two phones.
func busiest(views []*view, times []float64) []float64 {
	var out []float64
	var s sighting
	for _, time := range times {
		var count [Joints]int
		for _, v := range views {
			v.at(time, &s)
			for j, c := range s.conf {
				if c > 0 {
					count[j]++
				}
			}
		}
		shared := 0
		for _, n := range count {
			if n >= 2 {
				shared++
			}
		}
		if shared >= 8 {
			out = append(out, time)
		}
	}
	return out
}

// setScale resizes a rig so that the subject has the stated height.
func setScale(r *rig, stature float64) {
	var logs []float64
	for i := range r.points {
		for _, l := range links {
			if sizeShare[l.segment] == 0 || !l.all(func(j int) bool { return r.seen[i][j] }) {
				continue
			}
			p, q := l.ends(func(j int) vec3 { return r.points[i][j] })
			if d := p.distance(q); d > 1e-6 {
				logs = append(logs, math.Log(segments[l.segment].usual*stature/d))
			}
		}
	}
	if len(logs) == 0 {
		return
	}
	s := portableExp(median(logs))
	for i := range r.points {
		for j := range r.points[i] {
			r.points[i][j] = r.points[i][j].mul(s)
		}
	}
	for c := range r.cameras {
		r.cameras[c].t = r.cameras[c].t.mul(s)
	}
}

// dense gives every joint a finite starting position, borrowing from the
// nearest instant at which it was seen.
func dense(points [][Joints]vec3, seen [][Joints]bool) [][Joints]vec3 {
	out := make([][Joints]vec3, len(points))
	for j := range Joints {
		for i := range points {
			best := -1
			for d := range len(points) {
				if i-d >= 0 && seen[i-d][j] {
					best = i - d
					break
				}
				if i+d < len(points) && seen[i+d][j] {
					best = i + d
					break
				}
			}
			if best >= 0 {
				out[i][j] = points[best][j]
				continue
			}
			var sum vec3
			n := 0.0
			for k := range Joints {
				if seen[i][k] {
					sum, n = sum.add(points[i][k]), n+1
				}
			}
			if n > 0 {
				out[i][j] = sum.mul(1 / n)
			}
		}
	}
	return out
}

// finish solves the poses at all times between the phones, whose places are now
// known, and judges the result.
func finish(ctx context.Context, views []*view, times []float64, calibrated *adjustment, options Options, rate, stature float64, doubt leaning) (*Motion, *Report, error) {
	cameras := calibrated.cameras
	r, _ := assemble(views, cameras, everyone(len(views)), times)
	if r == nil {
		return nil, nil, problem("rarely_whole")
	}
	points := dense(r.points, r.seen)
	fits, support := make([][]float64, len(cameras)), make([][Joints]int, 0, len(times))
	spread := make([][Joints]float64, len(times))
	// Poses do not depend on each other here, so a long recording is solved in
	// pieces and needs no more memory than a short one.
	for from := 0; from < len(times); from += poseWindow {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		to := min(from+poseWindow, len(times))
		a := newAdjustment(views, times[from:to], cameras, points[from:to], calibrated.body, stature, true)
		a.run(15)
		// How far a joint may be off is read from the equations without the
		// damping of the last step, which depends on how the search went.
		a.linearise(nil, nil)
		a.eliminate(1e-9, nil, nil)
		f, s := a.agreement()
		for c := range fits {
			fits[c] = append(fits[c], f[c]...)
		}
		for i := range s {
			for j, n := range s[i] {
				if n >= 2 {
					spread[from+i][j] = a.spread(i, j)
				}
			}
		}
		support = append(support, s...)
	}

	report := &Report{Seconds: float64(len(times)-1) / rate, SizeKnown: options.Stature != 0, ParallaxDegrees: math.Round(r.parallax), Warnings: []string{}, Notes: []string{}}
	if mirrored(views) {
		report.Mirror = calibrated.mirror()
	}
	noise := 0.0
	for c := range cameras {
		noise = max(noise, median(append([]float64(nil), fits[c]...)))
	}
	// Detector noise differs between scenes, so scale the predicted spread by
	// the disagreement actually observed (median of a 2D normal is 1.18 sigma).
	inflate := max(noise/1.18/sightingSigma, 0.35)

	smooth := make([]track3, Joints)
	for j := range Joints {
		in := track3{at: make([]vec3, len(times)), variance: make([]float64, len(times))}
		for i := range times {
			in.at[i], in.variance[i] = points[i][j], math.Inf(1)
			if support[i][j] >= 2 {
				in.variance[i] = max(spread[i][j]*inflate*inflate, 1e-6)
			}
		}
		smooth[j] = in.settle(1 / rate)
		for i := range times {
			if support[i][j] >= 2 && math.IsInf(in.variance[i], 1) {
				support[i][j] = 1 // rejected as impossible movement
			}
		}
	}
	poses := make([][Joints]vec3, len(times))
	states := make([][Joints]State, len(times))
	measured, filled, wanted := 0, 0, 0
	known := reported(views)
	var errors []float64
	for i := range times {
		for j := range Joints {
			poses[i][j] = smooth[j].at[i]
			if known[j] || !options.Partial {
				wanted++
			}
			switch sigma := math.Sqrt(smooth[j].variance[i]); {
			case support[i][j] >= 2 && sigma < measuredSpread:
				states[i][j] = Measured
				measured++
				errors = append(errors, sigma*math.Sqrt(3)*1000)
			case sigma < filledSpread:
				states[i][j] = Estimated
				filled++
			default:
				states[i][j] = Missing
			}
		}
	}
	total := len(times) * Joints
	report.MeasuredPercent = measured * 100 / total
	report.ErrorMM = 9999
	if len(errors) > 0 {
		sigma := noise / 1.18
		placement := calibrated.placementDoubt() * sigma / sightingSigma * placementInflation * 1000
		// Depth comes from the angle between phones. Biased detections bend the
		// whole figure when that angle is small, which no residual reveals.
		sin := math.Sin(r.parallax * math.Pi / 180)
		depth := sigma * calibrated.pixelSize() * depthInflation / (sin * sin)
		overall := 1 + filledExcess*float64(filled)/float64(measured+filled)
		if len(cameras) == 2 && views[0].level != views[1].level {
			overall *= 1.5 // how one phone is tilted rests on the pictures alone
		}
		joints := math.Hypot(math.Hypot(median(errors)*detectorInflation/math.Sqrt(float64(len(cameras)-1)), placement), depth)
		report.ErrorMM = math.Round(math.Hypot(math.Hypot(overall*joints, SharedErrorMM), doubt.moves(poses, states)*1000))
	}
	report.CrossCheckMM = math.Round(crossCheck(views, cameras, times))
	for c := range cameras {
		cam := &cameras[c]
		sort.Float64s(fits[c])
		wide := max(views[c].size[0], views[c].size[1])
		report.Cameras = append(report.Cameras, CameraReport{
			Track: views[c].track, FitPixels: round1(quantile(fits[c], 0.5)), ClockShiftMS: round1((views[c].shift - views[0].shift + cam.offset) * 1000), GravityMeasured: views[c].level,
			FieldOfViewDeg: round1(2 * math.Atan(wide/cam.focal) * 180 / math.Pi), SeenPercent: len(fits[c]) * 100 / total,
		})
	}
	m := build(poses, states, calibrated.body, options, rate, cameras, report)
	if calibrated.tooNear() {
		return nil, report, problem("person_cut")
	}
	if err := accept(report, fits, measured*100/wanted); err != nil {
		return nil, report, err
	}
	if m == nil {
		return nil, report, problem("no_feet")
	}
	return m, report, nil
}

// reported tells which joints at least one phone saw at least once.
func reported(views []*view) [Joints]bool {
	var out [Joints]bool
	for _, v := range views {
		for i := range v.conf {
			for j, confidence := range v.conf[i] {
				out[j] = out[j] || confidence > 0
			}
		}
	}
	return out
}

// pixelSize is the typical size, in millimetres, of one image unit at the
// subject.
func (a *adjustment) pixelSize() float64 {
	var sizes []float64
	for c := range a.cameras {
		for _, depth := range a.depths(c) {
			sizes = append(sizes, depth/a.cameras[c].focal*1000)
		}
	}
	return median(sizes)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// agreement lists residuals per phone and how many phones support each joint.
func (a *adjustment) agreement() ([][]float64, [][Joints]int) {
	fits := make([][]float64, len(a.cameras))
	support := make([][Joints]int, len(a.points))
	for c := range a.cameras {
		for i := range a.points {
			s := &a.sights[c][i]
			for j := range Joints {
				if s.conf[j] == 0 {
					continue
				}
				x, y, depth := a.cameras[c].project(a.points[i][j])
				d := math.Hypot(x-s.xy[j][0], y-s.xy[j][1])
				fits[c] = append(fits[c], d)
				if depth > 0 && d < 2.5*sightingKnee {
					support[i][j]++
				}
			}
		}
	}
	return fits, support
}

// spread is the mean per-axis variance of a joint from its pose block.
func (a *adjustment) spread(i, j int) float64 {
	b := &a.blocks[i]
	sum := 0.0
	for k := range 3 {
		var e coordinates
		e[3*slot[j]+k] = 1
		poseShape.forward(b.factor, e[:])
		for _, v := range e {
			sum += v * v
		}
	}
	return sum / 3
}

// crossCheck predicts what each phone should see from the other phones only.
func crossCheck(views []*view, cameras []camera, times []float64) float64 {
	if len(views) < 3 {
		return 0
	}
	var gaps []float64
	var s sighting
	for c := range views {
		var others []int
		for k := range views {
			if k != c {
				others = append(others, k)
			}
		}
		r, _ := assemble(views, cameras, others, times)
		if r == nil {
			continue
		}
		for i, time := range times {
			views[c].at(time+cameras[c].offset, &s)
			for j := range Joints {
				if s.conf[j] == 0 || !r.seen[i][j] {
					continue
				}
				x, y, depth := cameras[c].project(r.points[i][j])
				if depth > 0 {
					gaps = append(gaps, math.Hypot(x-s.xy[j][0], y-s.xy[j][1])*depth/cameras[c].focal*1000)
				}
			}
		}
	}
	if len(gaps) == 0 {
		return 0
	}
	return median(gaps)
}

// build puts the result on a floor at zero, facing +x at the start, and applies
// the chosen body. Without a single foot there is no floor and the result is nil.
func build(poses [][Joints]vec3, states [][Joints]State, own lengths, options Options, rate float64, cameras []camera, report *Report) *Motion {
	body, travel := own, 1.0
	if options.Standard {
		body = bodyOf(StandardStature)
		travel = body.legLength() / own.legLength()
	}
	var ground, middleX, middleY []float64
	heading := vec3{}
	for i := range poses {
		p, s := &poses[i], &states[i]
		if z, ok := lowest(p, s); ok {
			ground = append(ground, z)
		}
		if s[LeftHip] == Missing || s[RightHip] == Missing {
			continue
		}
		middle := hipsOf(p)
		middleX, middleY = append(middleX, middle.x), append(middleY, middle.y)
		if heading == (vec3{}) {
			heading = p[LeftHip].sub(p[RightHip]).cross(vec3{0, 0, 1}).unit(vec3{})
		}
	}
	if len(ground) == 0 || len(middleX) == 0 {
		return nil
	}
	sort.Float64s(ground)
	origin := vec3{median(middleX), median(middleY), quantile(ground, 0.03)}
	turn := yaw(-math.Atan2(heading.y, heading.x))
	place := func(p vec3) vec3 { return turn.apply(p.sub(origin)) }

	m := &Motion{FrameRate: rate, Standard: options.Standard, Cameras: len(cameras),
		ErrorMM: int(min(report.ErrorMM, 65535)), MeasuredPercent: report.MeasuredPercent, Frames: make([]Pose, len(poses))}
	for i := range poses {
		var p [Joints]vec3
		for j := range Joints {
			p[j] = place(poses[i][j])
		}
		if options.Standard {
			m.Frames[i] = rebuilt(&p, &states[i], body, travel)
			continue
		}
		q, known := figure(&p, &states[i], body)
		if known[LeftHip] == Missing {
			continue
		}
		// Spread the length corrections over all joints instead of the feet.
		var sum vec3
		n := 0.0
		for j := range Joints {
			if known[j] != Missing {
				sum, n = sum.add(p[j].sub(q[j])), n+1
			}
		}
		m.Frames[i] = placed(&q, &known, sum.mul(1/n))
	}
	for c := range cameras {
		back := cameras[c].r.transpose()
		report.Cameras[c].Position = place(cameras[c].centre()).array()
		report.Cameras[c].Forward = turn.apply(back.apply(vec3{0, 0, 1})).array()
	}
	return m
}

// soleHeight is how far detected heels and toes lie above the ground.
const soleHeight = 0.02

// accept refuses results nobody should rely on. covered is the share of the
// joints the detector knows that were measured.
func accept(r *Report, fits [][]float64, covered int) error {
	for c := range r.Cameras {
		if len(fits[c]) == 0 || !(r.Cameras[c].FitPixels <= maxFit) {
			return problem("views_differ")
		}
	}
	if covered < minMeasured {
		return problem("little_measured")
	}
	if r.ErrorMM > maxErrorMM {
		return problem("large_error")
	}
	if r.ParallaxDegrees < narrowAngle {
		if r.Mirror != nil {
			r.note("mirror_angle")
		} else {
			r.note("narrow_angle")
		}
	}
	if !r.SizeKnown {
		r.note("size_unknown")
	}
	return nil
}
