package motion_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

var (
	trials = flag.Int("motion.trials", 0, "print an accuracy table with this many trials per row")
	phones = flag.Int("motion.phones", 0, "limit the table to this number of phones")
)

// alignment finds the turn about the vertical and the shift that best overlay a
// result on the truth. Scale and tilt are not adjusted: they must be right.
func compare(m *motion.Motion, a *motiontest.Athlete, start float64) (mean, p95 float64) {
	var ma, mb [3]float64
	n := 0.0
	each := func(visit func(got, want [3]float64)) {
		for i := range m.Frames {
			truth := a.At(start + float64(i)/m.FrameRate)
			for j, s := range m.Frames[i] {
				if s.State == motion.Measured {
					visit(s.Position, truth[j])
				}
			}
		}
	}
	each(func(g, w [3]float64) {
		for k := range 3 {
			ma[k], mb[k] = ma[k]+g[k], mb[k]+w[k]
		}
		n++
	})
	var sin, cos float64
	each(func(g, w [3]float64) {
		x, y, u, v := g[0]-ma[0]/n, g[1]-ma[1]/n, w[0]-mb[0]/n, w[1]-mb[1]/n
		cos += x*u + y*v
		sin += x*v - y*u
	})
	s, c := math.Sincos(math.Atan2(sin, cos))
	var errs []float64
	total := 0.0
	each(func(g, w [3]float64) {
		x, y, z := g[0]-ma[0]/n, g[1]-ma[1]/n, g[2]-ma[2]/n
		e := math.Sqrt(math.Pow(c*x-s*y-(w[0]-mb[0]/n), 2) + math.Pow(s*x+c*y-(w[1]-mb[1]/n), 2) + math.Pow(z-(w[2]-mb[2]/n), 2))
		errs = append(errs, e*1000)
		total += e * 1000
	})
	sort.Float64s(errs)
	return total / n, errs[len(errs)*95/100]
}

// startOf recovers the true time of the first output frame.
func startOf(m *motion.Motion, a *motiontest.Athlete, seconds float64) float64 {
	spare := seconds - m.Duration()
	best, at := math.Inf(1), 0.0
	for t := 0.0; t <= spare+0.04; t += 0.004 {
		if e, _ := compare(m, a, t); e < best {
			best, at = e, t
		}
	}
	return at
}

type outcome struct {
	mean, p95   float64 // millimetres
	knee, elbow float64 // mean absolute error of the bend, degrees
	report      *motion.Report
	motion      *motion.Motion
	err         error
}

// bend is the angle at the middle joint of a limb.
func bend(p func(int) [3]float64, a, b, c int) float64 {
	var u, v [3]float64
	for k := range 3 {
		u[k], v[k] = p(a)[k]-p(b)[k], p(c)[k]-p(b)[k]
	}
	dot := u[0]*v[0] + u[1]*v[1] + u[2]*v[2]
	n := math.Sqrt((u[0]*u[0] + u[1]*u[1] + u[2]*u[2]) * (v[0]*v[0] + v[1]*v[1] + v[2]*v[2]))
	return math.Acos(min(max(dot/n, -1), 1)) * 180 / math.Pi
}

func bendError(m *motion.Motion, a *motiontest.Athlete, start float64, limbs [2][3]int) float64 {
	sum, n := 0.0, 0.0
	for i := range m.Frames {
		truth := a.At(start + float64(i)/m.FrameRate)
		for _, l := range limbs {
			if m.Frames[i][l[0]].State == motion.Measured && m.Frames[i][l[1]].State == motion.Measured && m.Frames[i][l[2]].State == motion.Measured {
				got := bend(func(j int) [3]float64 { return m.Frames[i][j].Position }, l[0], l[1], l[2])
				want := bend(func(j int) [3]float64 { return truth[j] }, l[0], l[1], l[2])
				sum, n = sum+math.Abs(got-want), n+1
			}
		}
	}
	return sum / n
}

func attempt(move motiontest.Move, bearings []float64, c motiontest.Conditions, seed uint64) outcome {
	seconds := 3.2
	if *trials > 0 {
		seconds = 4.2
	}
	stature := 1.35 + 0.05*float64(seed%10)
	a := motiontest.NewAthlete(move, stature, seed)
	return judge(a, motiontest.Film(a, motiontest.Place(bearings, 4.6, seed), seconds, c, seed), stature, seconds)
}

// judge solves tracks and compares the result with the athlete's true movement.
func judge(a *motiontest.Athlete, tracks []*motion.Track, stature, seconds float64) outcome {
	m, report, err := motion.Solve(tracks, motion.Options{Stature: stature})
	if err != nil {
		return outcome{report: report, err: err}
	}
	start := startOf(m, a, seconds)
	mean, p95 := compare(m, a, start)
	return outcome{mean: mean, p95: p95, report: report, motion: m,
		knee:  bendError(m, a, start, [2][3]int{{motion.LeftHip, motion.LeftKnee, motion.LeftAnkle}, {motion.RightHip, motion.RightKnee, motion.RightAnkle}}),
		elbow: bendError(m, a, start, [2][3]int{{motion.LeftShoulder, motion.LeftElbow, motion.LeftWrist}, {motion.RightShoulder, motion.RightElbow, motion.RightWrist}})}
}

// mixedUp is a typical take in which every detector exchanges left and right
// about a fifth of the time, as real ones did on public footage.
func mixedUp() motiontest.Conditions {
	c := motiontest.Typical
	c.Exchanged = 0.2
	return c
}

// Many detectors know 17 points and neither hands nor feet.
func TestDetectorWithoutHandsAndFeet(t *testing.T) {
	const stature, seconds = 1.7, 3.2
	a := motiontest.NewAthlete(motiontest.Throw, stature, 4)
	tracks := motiontest.Film(a, motiontest.Place([]float64{0, 95, 200}, 4.6, 4), seconds, motiontest.Typical, 4)
	unknown := []int{motion.LeftHand, motion.RightHand, motion.LeftHeel, motion.RightHeel, motion.LeftToe, motion.RightToe}
	for _, track := range tracks {
		for i := range track.Frames {
			for _, j := range unknown {
				track.Frames[i].Points[j] = motion.Point{}
			}
		}
	}
	if _, report, _ := motion.Solve(tracks, motion.Options{Stature: stature}); report == nil || report.MeasuredPercent > 70 {
		t.Fatalf("6 of 20 joints are missing, but the report says %+v", report)
	}
	m, report, err := motion.Solve(tracks, motion.Options{Stature: stature, Partial: true})
	if err != nil {
		t.Fatal(err)
	}
	if mean, _ := compare(m, a, startOf(m, a, seconds)); mean > 60 || report.MeasuredPercent > 70 || m.MeasuredPercent != report.MeasuredPercent {
		t.Errorf("mean error %.0f mm, %d%% of all joints measured", mean, report.MeasuredPercent)
	}
	// The floor lies below the ankles, not at them.
	if truth := a.At(startOf(m, a, seconds)); math.Abs(m.Frames[0][motion.LeftHip].Position[2]-truth[motion.LeftHip][2]) > 0.06 {
		t.Errorf("hip at %.2f m, truth %.2f m", m.Frames[0][motion.LeftHip].Position[2], truth[motion.LeftHip][2])
	}
	for i := range m.Frames {
		for _, j := range unknown {
			if m.Frames[i][j].State != motion.Missing {
				t.Fatalf("frame %d shows a %s that nobody saw", i, motion.JointNames[j])
			}
		}
	}
}

func TestWithoutFeetThereIsNoFloor(t *testing.T) {
	const stature, seconds = 1.6, 3.5
	a := motiontest.NewAthlete(motiontest.Throw, stature, 21)
	tracks := motiontest.Film(a, motiontest.Place([]float64{20, 95, 175}, 4.6, 21), seconds, motiontest.Typical, 21)
	for _, track := range tracks {
		for i := range track.Frames {
			for j := motion.LeftAnkle; j <= motion.RightToe; j++ {
				track.Frames[i].Points[j] = motion.Point{}
			}
		}
	}
	for _, partial := range []bool{false, true} {
		var refusal *motion.Problem
		if _, _, err := motion.Solve(tracks, motion.Options{Stature: stature, Partial: partial}); !errors.As(err, &refusal) || refusal.Code != motion.CodeCoverage {
			t.Errorf("partial %v: a person without feet was placed on a floor: %v", partial, err)
		}
	}
}

// A bystander who is closer to one phone, or a phone that somebody moved, must
// not cost the whole recording, and must not go unnoticed.
func TestOnePhoneFilmsSomebodyElse(t *testing.T) {
	const stature, seconds = 1.7, 4.2
	for seed := uint64(1); seed <= 2; seed++ {
		phones := motiontest.Place([]float64{0, 80, 170, 260}, 4.6, seed)
		a := motiontest.NewAthlete(motiontest.Run, stature, seed)
		tracks := motiontest.Film(a, phones, seconds, motiontest.Typical, seed)
		tracks[1] = motiontest.Film(motiontest.NewAthlete(motiontest.Throw, 1.6, seed+50), phones, seconds, motiontest.Typical, seed)[1]
		m, report, err := motion.Solve(tracks, motion.Options{Stature: stature})
		if err != nil {
			t.Fatal(seed, err)
		}
		if mean, _ := compare(m, a, startOf(m, a, seconds)); mean > 45 || m.Cameras != 3 || len(report.Cameras) != 3 || len(report.Warnings) != 1 {
			t.Errorf("seed %d: error %.0f mm with %d phones, warnings %q", seed, mean, m.Cameras, report.Warnings)
		}
		// Of three phones the two that remain here face each other, which is not
		// enough. The reason named must be the phone, not the arrangement.
		var refusal *motion.Problem
		if _, _, err := motion.Solve(tracks[:3], motion.Options{Stature: stature}); !errors.As(err, &refusal) || refusal.Code != motion.CodeFit {
			t.Errorf("seed %d, three phones: %v", seed, err)
		}
	}
}

// Two people who do the same give one figure that fits every phone a little.
// Only what a phone sees and what the others predict tells: it was 150 mm wrong.
func TestSomebodyElseDoesTheSame(t *testing.T) {
	const stature, seconds, seed = 1.7, 4.2, 20
	film := func(who uint64, phone int) *motion.Track {
		phones := motiontest.Place([]float64{0, 95, 190}, 4.6, seed)
		return motiontest.Film(motiontest.NewAthlete(motiontest.Run, stature, who), phones, seconds, motiontest.Typical, seed)[phone]
	}
	var refusal *motion.Problem
	if _, _, err := motion.Solve([]*motion.Track{film(20, 0), film(70, 1), film(20, 2)}, motion.Options{Stature: stature}); !errors.As(err, &refusal) || refusal.Code != motion.CodeFit {
		t.Error("a phone that followed somebody else went unnoticed:", err)
	}
}

// Recordings that do not fit together take longest, so they must end when
// nobody waits any more.
func TestSolveStopsWhenAsked(t *testing.T) {
	// Four people instead of one, and later six phones whose detector exchanges
	// left and right every third frame.
	phones := motiontest.Place([]float64{0, 80, 170, 260}, 4.6, 1)
	strangers := make([]*motion.Track, len(phones))
	for i := range strangers {
		strangers[i] = motiontest.Film(motiontest.NewAthlete(motiontest.Moves[i], 1.7, uint64(i)), phones, 4.2, motiontest.Typical, 1)[i]
	}
	flickering := motiontest.Film(motiontest.NewAthlete(motiontest.Run, 1.7, 1), motiontest.Place([]float64{0, 60, 120, 180, 240, 300}, 4.6, 1), 20, motiontest.Typical, 1)
	for n, track := range flickering {
		for i := range track.Frames {
			for j := motion.LeftShoulder; j < motion.Joints && (i+n)/3%2 == 1; j += 2 {
				p := &track.Frames[i].Points
				p[j], p[j+1] = p[j+1], p[j]
			}
		}
	}
	for name, c := range map[string]struct {
		tracks []*motion.Track
		limit  time.Duration
	}{"strangers": {strangers, 50 * time.Millisecond}, "flickering": {flickering, 50 * time.Millisecond}, "flickering, later": {flickering, 4 * time.Second}} {
		ctx, cancel := context.WithTimeout(context.Background(), c.limit)
		started := time.Now()
		_, _, err := motion.SolveContext(ctx, c.tracks, motion.Options{Stature: 1.7})
		cancel()
		if spent := time.Since(started); spent > c.limit+3*time.Second {
			t.Errorf("%s: stopped only after %v", name, spent)
		} else if spent > c.limit && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAccuracyTable(t *testing.T) {
	if *trials == 0 {
		t.Skip("pass -motion.trials=N to print the table")
	}
	for _, row := range []struct {
		name     string
		bearings []float64
	}{{"2 phones", []float64{20, 105}}, {"3 phones", []float64{20, 95, 175}}, {"4 phones", []float64{20, 110, 200, 290}}} {
		if *phones != 0 && *phones != len(row.bearings) {
			continue
		}
		for _, c := range []struct {
			name string
			motiontest.Conditions
		}{{"typical", motiontest.Typical}, {"poor", motiontest.Poor}, {"mixed up", mixedUp()}} {
			for _, move := range motiontest.Moves {
				results := make([]outcome, *trials)
				var wait sync.WaitGroup
				slots := make(chan struct{}, 4)
				for i := range results {
					wait.Go(func() {
						slots <- struct{}{}
						results[i] = attempt(move, row.bearings, c.Conditions, uint64(i))
						<-slots
					})
				}
				wait.Wait()
				var means, tails, predicted, cross, knees, elbows []float64
				refused := map[string]int{}
				for _, r := range results {
					var p *motion.Problem
					if errors.As(r.err, &p) {
						refused[p.Code]++
						continue
					}
					if r.err != nil {
						t.Fatal(r.err)
					}
					means, tails = append(means, r.mean), append(tails, r.p95)
					predicted, cross = append(predicted, r.report.ErrorMM), append(cross, r.report.CrossCheckMM)
					knees, elbows = append(knees, r.knee), append(elbows, r.elbow)
				}
				for _, s := range [][]float64{means, tails, predicted, cross, knees, elbows} {
					sort.Float64s(s)
				}
				if len(means) == 0 {
					fmt.Printf("%-9s %-8s %-10s all refused %v\n", row.name, c.name, move, refused)
					continue
				}
				mid := len(means) / 2
				fmt.Printf("%-9s %-8s %-10s mean error median %3.0f worst %3.0f mm  p95 %3.0f  predicted %3.0f  cross %3.0f  knee %4.1f elbow %4.1f deg  refused %v\n",
					row.name, c.name, move, means[mid], means[len(means)-1], tails[mid], predicted[mid], cross[mid], knees[mid], elbows[mid], refused)
			}
		}
	}
}

func TestSolveRecoversKnownMovement(t *testing.T) {
	for _, c := range []struct {
		name     string
		move     motiontest.Move
		bearings []float64
		seed     uint64
		limit    float64 // millimetres, about twice the typical result
	}{
		{"three phones, running", motiontest.Run, []float64{20, 95, 175}, 1, 60},
		{"three phones, jumping", motiontest.Jump, []float64{20, 95, 175}, 3, 80},
		{"three phones, throwing", motiontest.Throw, []float64{20, 95, 175}, 2, 60},
		{"two phones, running", motiontest.Run, []float64{20, 105}, 2, 90},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o := attempt(c.move, c.bearings, motiontest.Typical, c.seed)
			if o.err != nil {
				t.Fatal(o.err)
			}
			if o.mean > c.limit {
				t.Errorf("mean error %.0f mm, want at most %.0f", o.mean, c.limit)
			}
			// The figure shown to users must neither flatter nor alarm.
			if r := o.report.ErrorMM / o.mean; r < 0.5 || r > 2.5 {
				t.Errorf("claims %.0f mm but is off by %.0f mm", o.report.ErrorMM, o.mean)
			}
			if o.motion.Standard || o.motion.Cameras != len(c.bearings) || o.report.MeasuredPercent < 70 {
				t.Errorf("unexpected summary %+v", *o.report)
			}
			// Feet stay on the floor and left stays left.
			low := math.Inf(1)
			for i := range o.motion.Frames {
				for _, j := range []int{motion.LeftToe, motion.RightToe, motion.LeftHeel, motion.RightHeel} {
					if s := o.motion.Frames[i][j]; s.State == motion.Measured {
						low = min(low, s.Position[2])
					}
				}
			}
			if low < -0.10 || low > 0.10 {
				t.Errorf("lowest foot point is %.2f m from the floor", low)
			}
		})
	}
}

// Phones on high stands or on the floor look at the athlete at up to 18 degrees.
// Without a gravity sensor they cannot know, and the athlete has to tell.
func TestSolveWithoutGravitySensor(t *testing.T) {
	const stature, seconds = 1.7, 3.2
	for _, c := range []struct {
		name     string
		bearings []float64
		height   float64
		knowing  int // phones with the sensor
		warnings int
	}{
		{"two high phones", []float64{20, 105}, 2.2, 0, 1},
		{"two phones on the floor", []float64{20, 105}, 0.2, 0, 1},
		{"three high phones", []float64{20, 95, 175}, 2.2, 0, 1},
		{"one of two high phones knows", []float64{20, 105}, 2.2, 1, 0},
		{"one of three high phones knows", []float64{20, 95, 175}, 2.2, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := motiontest.NewAthlete(motiontest.Throw, stature, 1)
			phones := motiontest.Place(c.bearings, 4.4, 1)
			motiontest.Raise(phones, c.height)
			tracks := motiontest.Film(a, phones, seconds, motiontest.Typical, 1)
			for i := c.knowing; i < len(tracks); i++ {
				tracks[i].Up = [3]float64{}
			}
			o := judge(a, tracks, stature, seconds)
			if o.err != nil && c.knowing == 0 && strings.Contains(o.err.Error(), "傾き") {
				return // says what helps
			}
			if o.err != nil {
				t.Fatal(o.err)
			}
			if o.mean > 80 || o.mean > 1.5*o.report.ErrorMM {
				t.Errorf("mean error %.0f mm, claimed %.0f mm", o.mean, o.report.ErrorMM)
			}
			if len(o.report.Warnings) != c.warnings {
				t.Errorf("warnings %q", o.report.Warnings)
			}
		})
	}
}

func TestUpsideDownIsRefused(t *testing.T) {
	a := motiontest.NewAthlete(motiontest.Throw, 1.7, 2)
	tracks := motiontest.Film(a, motiontest.Place([]float64{20, 95, 175}, 4.6, 2), 3.2, motiontest.Typical, 2)
	for _, track := range tracks {
		for k := range track.Up {
			track.Up[k] = -track.Up[k] // some systems report the pull, others the push
		}
	}
	_, _, err := motion.Solve(tracks, motion.Options{Stature: 1.7})
	var p *motion.Problem
	if !errors.As(err, &p) || p.Code != motion.CodeGeometry {
		t.Errorf("an athlete who hangs from the ceiling: %v", err)
	}
}

func TestSolveRefusesRatherThanGuesses(t *testing.T) {
	a := motiontest.NewAthlete(motiontest.Run, 1.6, 1)
	good := motiontest.Film(a, motiontest.Place([]float64{20, 100}, 4.5, 1), 3, motiontest.Typical, 1)
	later := *good[1]
	later.Frames = append([]motion.TrackFrame(nil), later.Frames...)
	for i := range later.Frames {
		later.Frames[i].Time += 2.5
	}
	stranger := motiontest.Film(motiontest.NewAthlete(motiontest.Cartwheel, 1.8, 9), motiontest.Place([]float64{0, 100}, 4.5, 2), 3, motiontest.Typical, 2)[1]
	for name, c := range map[string]struct {
		tracks []*motion.Track
		codes  []string
	}{
		"one phone":        {good[:1], []string{motion.CodeCameras}},
		"no common time":   {[]*motion.Track{good[0], &later}, []string{motion.CodeOverlap}},
		"side by side":     {motiontest.Film(a, motiontest.Place([]float64{20, 22}, 4.5, 1), 3, motiontest.Typical, 1), []string{motion.CodeParallax, motion.CodeGeometry, motion.CodeError}},
		"runs past one":    {motiontest.Film(motiontest.NewAthlete(motiontest.Jump, 1.6, 1), append(motiontest.Place([]float64{20, 95}, 4.6, 1), motiontest.Place([]float64{0}, 2, 1)...), 4, motiontest.Typical, 1), []string{motion.CodeCoverage}},
		"different people": {[]*motion.Track{good[0], stranger}, []string{motion.CodeFit, motion.CodeGeometry, motion.CodeParallax, motion.CodeCoverage, motion.CodeError}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, _, err := motion.Solve(c.tracks, motion.Options{Stature: 1.6})
			var p *motion.Problem
			if m != nil || !errors.As(err, &p) {
				t.Fatalf("got a motion or an unexplained error: %v", err)
			}
			for _, code := range c.codes {
				if p.Code == code {
					return
				}
			}
			t.Errorf("refused with %q", p.Code)
		})
	}
}
