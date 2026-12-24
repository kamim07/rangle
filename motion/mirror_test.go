package motion_test

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

var mirrorTrials = flag.Int("motion.mirror", 0, "print which places of phone, person and mirror work, with this many trials per movement")

const mirrorSeconds = 3.6

// besides films an athlete 1.5 m in front of a mirror with a phone 3 m from the
// mirror and 3 m to the side, or as change says.
type besides struct {
	motiontest.Mirror
	apart, aside float64
	focal        float64 // share of the long side of the picture, or 0 for a usual one
	seconds      float64
	upright      bool
	move         motiontest.Move
	conditions   motiontest.Conditions
	seed         uint64
}

func usualMirror(move motiontest.Move, seed uint64) besides {
	return besides{Mirror: motiontest.Mirror{Bearing: 90, Distance: 1.5, Tilt: 1.5}, apart: 3, aside: 3, seconds: mirrorSeconds, move: move, conditions: motiontest.Typical, seed: seed}
}

func (b besides) film() (*motiontest.Athlete, []*motion.Track) { return b.filmWith(nil) }

// filmWith lets the mirror show somebody else, if there is anybody.
func (b besides) filmWith(other func(now float64) [motion.Joints][3]float64) (*motiontest.Athlete, []*motion.Track) {
	a := motiontest.NewAthlete(b.move, 1.35+0.05*float64(b.seed%10), b.seed)
	if other == nil {
		other = a.At
	}
	phone := motiontest.PlaceAtMirror(b.Mirror, b.apart, b.aside, b.upright, b.seed)
	if b.focal != 0 {
		phone.Focal = b.focal * 1280
	}
	person, reflection := motiontest.FilmMirrorOf(a, other, b.Mirror, phone, b.seconds, b.conditions, b.seed)
	return a, []*motion.Track{person, reflection}
}

func solveMirror(a *motiontest.Athlete, tracks []*motion.Track) outcome {
	m, report, err := motion.Solve(tracks, motion.Options{Stature: a.Stature, Mirror: true})
	if err != nil {
		return outcome{report: report, err: err}
	}
	mean, p95 := compare(m, a, startOf(m, a, tracks[0].Frames[len(tracks[0].Frames)-1].Time))
	return outcome{mean: mean, p95: p95, report: report, motion: m}
}

// inMirror is the movement as the reflection shows it.
func inMirror(m *motion.Motion) *motion.Motion {
	out := *m
	out.Frames = make([]motion.Pose, len(m.Frames))
	for i := range m.Frames {
		for j, s := range m.Frames[i] {
			s.Position[1] = -s.Position[1]
			if j >= motion.LeftShoulder {
				j ^= 1
			}
			out.Frames[i][j] = s
		}
	}
	return &out
}

// farthest is the longest way a joint goes, compared with the hips.
func farthest(m *motion.Motion, joint int) float64 {
	far := 0.0
	var first *[3]float64
	for i := range m.Frames {
		p, hip := m.Frames[i][joint], m.Frames[i][motion.LeftHip]
		if p.State != motion.Measured || hip.State != motion.Measured {
			continue
		}
		at := [3]float64{}
		for k := range 3 {
			at[k] = p.Position[k] - hip.Position[k]
		}
		if first == nil {
			first = &at
		}
		far = max(far, math.Hypot(math.Hypot(at[0]-first[0], at[1]-first[1]), at[2]-first[2]))
	}
	return far
}

func TestMirrorGivesThePersonAndNotTheReflection(t *testing.T) {
	for _, c := range []struct {
		move motiontest.Move
		seed uint64
	}{{motiontest.Throw, 1}, {motiontest.Throw, 2}, {motiontest.Run, 2}, {motiontest.Cartwheel, 1}} {
		t.Run(fmt.Sprint(c.move, c.seed), func(t *testing.T) {
			t.Parallel()
			b := usualMirror(c.move, c.seed)
			a, tracks := b.film()
			o := solveMirror(a, tracks)
			if o.err != nil {
				t.Fatal(o.err)
			}
			if o.mean > 60 || o.mean > 1.5*o.report.ErrorMM || o.report.ErrorMM > 3*o.mean {
				t.Errorf("mean error %.0f mm, claimed %.0f mm", o.mean, o.report.ErrorMM)
			}
			other := inMirror(o.motion)
			if wrong, _ := compare(other, a, startOf(other, a, mirrorSeconds)); wrong < 2*o.mean {
				t.Errorf("the result fits the athlete by %.0f mm and the reflection by %.0f mm", o.mean, wrong)
			}
			// The athlete throws with the right arm.
			if left, right := farthest(o.motion, motion.LeftWrist), farthest(o.motion, motion.RightWrist); c.move == motiontest.Throw && right < 1.2*left {
				t.Errorf("the right hand moves %.2f m, the left one %.2f m", right, left)
			}
			if m := o.report.Mirror; m == nil || math.Abs(m.PersonM-b.Distance) > 0.3 || math.Abs(m.PhoneM-b.apart) > 0.7 || math.Abs(m.LeanDegrees-b.Tilt) > 3 || m.AngleDegrees < 70 || m.AngleDegrees > 110 {
				t.Errorf("the mirror was found at %+v", m)
			}

			// It must not matter which of the two came first.
			m, report, err := motion.Solve([]*motion.Track{tracks[1], tracks[0]}, motion.Options{Stature: a.Stature, Mirror: true})
			if err != nil || !reflect.DeepEqual(m, o.motion) || !slices.Contains(report.Notes, "mirror_exchanged") || slices.Contains(o.report.Notes, "mirror_exchanged") {
				t.Errorf("the reflection first gives another movement: %v, %v", report, err)
			}
		})
	}
}

// replace puts what somebody else did into the pictures of a track.
func replace(track, theirs *motion.Track) {
	for i := range track.Frames {
		track.Frames[i].Points = theirs.Frames[min(i, len(theirs.Frames)-1)].Points
	}
}

func TestMirrorSaysWhatToChange(t *testing.T) {
	without := func(track *motion.Track, from int) {
		for i := range track.Frames {
			for j := from; j < motion.Joints; j++ {
				track.Frames[i].Points[j] = motion.Point{}
			}
		}
	}
	for name, c := range map[string]struct {
		change func(b *besides)
		spoil  func(tracks []*motion.Track)
		reason []string
	}{
		"looks straight at it":      {func(b *besides) { b.apart, b.aside, b.Distance = 5, 0.9, 1 }, nil, []string{"mirror_straight"}},
		"looks along it":            {func(b *besides) { b.apart, b.aside, b.Distance = 1.2, 6, 1 }, nil, []string{"mirror_along"}},
		"touches the mirror":        {func(b *besides) { b.Distance = 0.05 }, nil, []string{"mirror_order", "mirror_sides"}},
		"far away":                  {func(b *besides) { b.apart, b.aside, b.Distance = 9, 9, 4 }, nil, []string{"reflection_small"}},
		"a mirror on a chest":       {func(b *besides) { b.Left, b.Right, b.Bottom, b.Top = -3, 3, 0.9, 1.8 }, nil, []string{"reflection_cut"}},
		"nine tenths of a second":   {func(b *besides) { b.seconds = 0.9 }, nil, []string{"mirror_short"}},
		"feet of the person hidden": {nil, func(tracks []*motion.Track) { without(tracks[0], motion.LeftKnee) }, []string{"person_cut"}},
		"somebody else in it": {nil, func(tracks []*motion.Track) {
			b := usualMirror(motiontest.Cartwheel, 7)
			_, theirs := b.film()
			replace(tracks[1], theirs[1])
		}, []string{"mirror_unfit", "mirror_sides"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := usualMirror(motiontest.Throw, 1)
			if c.change != nil {
				c.change(&b)
			}
			a, tracks := b.film()
			if c.spoil != nil {
				c.spoil(tracks)
			}
			o := solveMirror(a, tracks)
			var p *motion.Problem
			if !errors.As(o.err, &p) {
				t.Fatalf("got a movement or no reason: %v, off by %.0f mm", o.err, o.mean)
			}
			if !slices.Contains(c.reason, p.Reason) {
				t.Errorf("refused with %q", p.Reason)
			}
		})
	}
}

// change gives the frames in question to the other track, as a tracker does that
// mixes up two bodies in one picture.
func change(tracks []*motion.Track, wrong func(i int) bool) {
	for i := range tracks[0].Frames {
		if p, q := &tracks[0].Frames[i], &tracks[1].Frames[i]; wrong(i) {
			p.Points, q.Points = q.Points, p.Points
		}
	}
}

func TestMirrorGivesExchangedFramesBack(t *testing.T) {
	for name, c := range map[string]struct {
		move     motiontest.Move
		seed     uint64
		distance float64
		wrong    func(i int) bool
	}{
		"a tenth":       {motiontest.Throw, 1, 0.6, func(i int) bool { return i >= 40 && i < 51 }},
		"a third":       {motiontest.Run, 2, 1, func(i int) bool { return i >= 30 && i < 66 }},
		"most of it":    {motiontest.Throw, 2, 0.8, func(i int) bool { return i < 30 || i >= 50 }},
		"many moments":  {motiontest.Run, 1, 1, func(i int) bool { return i%16 > 11 }},
		"until the end": {motiontest.Jump, 3, 1.2, func(i int) bool { return i >= 70 }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := usualMirror(c.move, c.seed)
			b.Distance = c.distance
			a, tracks := b.film()
			whole := solveMirror(a, tracks)
			change(tracks, c.wrong)
			o := solveMirror(a, tracks)
			if whole.err != nil || o.err != nil {
				t.Fatal(whole.err, o.err)
			}
			if o.mean > 1.1*whole.mean+3 || !slices.Contains(o.report.Notes, "mirror_mixed") || slices.Contains(whole.report.Notes, "mirror_mixed") {
				t.Errorf("%.0f mm instead of %.0f mm, notes %v and %v", o.mean, whole.mean, o.report.Notes, whole.report.Notes)
			}
			if most := name == "most of it"; slices.Contains(o.report.Notes, "mirror_exchanged") != most {
				t.Errorf("notes %v", o.report.Notes)
			}
		})
	}
}

// Exchanging all sides of one view turns a person into a reflection. As a last
// resort, where the sides as they came gave no answer at all, that once gave
// 222 mm at a claim of 86 for a real dancer.
func TestMirrorDoesNotExchangeAllSidesAsALastResort(t *testing.T) {
	a, tracks := usualMirror(motiontest.Throw, 1).film()
	for i := range tracks[0].Frames {
		points := &tracks[0].Frames[i].Points
		for j := motion.LeftShoulder; j < motion.Joints; j += 2 {
			points[j], points[j+1] = points[j+1], points[j]
		}
	}
	o := solveMirror(a, tracks)
	var p *motion.Problem
	if !errors.As(o.err, &p) || p.Reason != "mirror_sides" {
		t.Errorf("%v, off by %.0f mm", o.err, o.mean)
	}
}

// Another dancer who throws the same way a moment later. Without a look at the
// time these gave movements that were 116 and 125 mm off at claims of 59 and 74.
func TestMirrorRefusesSomebodyInStep(t *testing.T) {
	for name, c := range map[string]struct{ late, aside float64 }{"two pictures late": {0.06, 0}, "beside": {0.12, -0.5}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := usualMirror(motiontest.Throw, 2)
			dancer := motiontest.NewAthlete(b.move, 1.5, b.seed+50)
			a, tracks := b.filmWith(func(now float64) [motion.Joints][3]float64 {
				joints := dancer.At(now - c.late)
				for j := range joints {
					joints[j][0] += c.aside
				}
				return joints
			})
			o := solveMirror(a, tracks)
			var p *motion.Problem
			if !errors.As(o.err, &p) {
				t.Fatalf("got a movement off by %.0f mm at a claim of %.0f mm, %v", o.mean, o.report.ErrorMM, o.err)
			}
			if p.Reason != "mirror_unfit" {
				t.Errorf("refused with %q", p.Reason)
			}
		})
	}
}

// A detector with more noise still sees the same person at the same time.
func TestMirrorBelievesAPoorDetector(t *testing.T) {
	b := usualMirror(motiontest.Run, 1)
	b.conditions = motiontest.Poor
	b.conditions.FrameRate = 15
	o := solveMirror(b.film())
	var p *motion.Problem
	if errors.As(o.err, &p) && p.Reason == "mirror_unfit" {
		t.Error(o.err)
	}
}

// The adjustment used to leave the focal length where it began, at that of a
// usual phone. With a wide camera the way of somebody who runs 4 m was then
// stretched far beyond the error that was claimed.
func TestMirrorFindsTheLens(t *testing.T) {
	for _, c := range []struct {
		focal float64
		seed  uint64
	}{{0.58, 4}, {0.58, 8}, {0.65, 8}, {0.78, 3}} {
		t.Run(fmt.Sprint(c.focal, c.seed), func(t *testing.T) {
			t.Parallel()
			b := usualMirror(motiontest.Jump, c.seed)
			b.focal, b.seconds = c.focal, 4
			o := solveMirror(b.film())
			if o.err != nil {
				t.Fatal(o.err)
			}
			if o.mean > 1.5*o.report.ErrorMM {
				t.Errorf("mean error %.0f mm, claimed %.0f mm", o.mean, o.report.ErrorMM)
			}
			if view, want := o.report.Cameras[0].FieldOfViewDeg, 2*math.Atan(0.5/c.focal)*180/math.Pi; math.Abs(view-want) > 8 {
				t.Errorf("sees %.0f degrees, not %.0f", view, want)
			}
		})
	}
}

// With somebody who hardly moves, the same error of the detector in every
// picture can make both views agree a little better with exchanged legs. The
// first of these was then 95 mm off at a claim of 52.
func TestMirrorKeepsTheSidesOfSomebodyWhoStands(t *testing.T) {
	for _, seed := range []uint64{38, 0, 3} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			b := usualMirror(motiontest.Stand, seed)
			b.Bearing = 270
			o := solveMirror(b.film())
			if o.err != nil {
				t.Fatal(o.err)
			}
			if o.mean > o.report.ErrorMM {
				t.Errorf("mean error %.0f mm, claimed %.0f mm", o.mean, o.report.ErrorMM)
			}
		})
	}
}

func TestMirrorNeedsTwoTracksOfOnePhone(t *testing.T) {
	_, tracks := usualMirror(motiontest.Run, 1).film()
	other, late := *tracks[1], *tracks[1]
	other.Up = [3]float64{0, -1, 0}
	late.Frames = slices.Clone(late.Frames)
	for i := range late.Frames {
		late.Frames[i].Time += 0.003 // the clock of another phone
	}
	for name, tracks := range map[string][]*motion.Track{"one": tracks[:1], "three": {tracks[0], tracks[1], tracks[1]}, "two phones": {tracks[0], &other},
		"two clocks": {tracks[0], &late}} {
		if _, _, err := motion.Solve(tracks, motion.Options{Mirror: true}); !errors.Is(err, motion.ErrTrack) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A reflection that somebody flipped already, with left and right named anew or
// not, often fits somehow when little moves: these were 94 to 250 mm off at
// claims of 43 to 64.
func TestMirrorWantsTheReflectionAsItAppears(t *testing.T) {
	for _, renamed := range []bool{false, true} {
		for _, seed := range []uint64{1, 3, 5} {
			b := usualMirror(motiontest.Stand, seed)
			b.Distance, b.apart, b.aside = 0.4, 3.5, 3.5
			b.conditions.Bias, b.conditions.Jitter = 1.5, 1.5
			a, tracks := b.film()
			for i := range tracks[1].Frames {
				seen := tracks[1].Frames[i].Points
				for j := range seen {
					from := j
					if renamed && j >= motion.LeftShoulder {
						from ^= 1
					}
					p := seen[from]
					if p.Confidence > 0 {
						p.X = float64(tracks[1].Width) - p.X
					}
					tracks[1].Frames[i].Points[j] = p
				}
			}
			o := solveMirror(a, tracks)
			var p *motion.Problem
			if !errors.As(o.err, &p) {
				t.Errorf("seed %d, sides named anew %v: got a movement off by %.0f mm at a claim of %.0f mm, %v", seed, renamed, o.mean, o.report.ErrorMM, o.err)
			} else if !slices.Contains([]string{"mirror_flipped", "mirror_unfit", "mirror_sides"}, p.Reason) {
				t.Errorf("seed %d, sides named anew %v: refused with %q", seed, renamed, p.Reason)
			}
		}
	}
}

// Whoever forgets the option gets a wrong movement, and nothing in the report
// would tell.
func TestTwoTracksOfOnePhoneAreNotTwoPhones(t *testing.T) {
	a, tracks := usualMirror(motiontest.Throw, 1).film()
	level := []*motion.Track{{}, {}}
	for i := range level {
		*level[i] = *tracks[i]
		level[i].Up = [3]float64{}
	}
	for name, tracks := range map[string][]*motion.Track{"with gravity": tracks, "without": level, "and a third": append(slices.Clone(tracks), motiontest.Film(a, motiontest.Place([]float64{200}, 3, 1), mirrorSeconds, motiontest.Typical, 1)...)} {
		if _, _, err := motion.Solve(tracks, motion.Options{Stature: a.Stature}); !errors.Is(err, motion.ErrTrack) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Cameras of a laboratory take their pictures together and may not know up.
	c := motiontest.Typical
	c.NoGravity = true
	cameras := motiontest.Film(a, motiontest.Place([]float64{0, 100}, 3, 1), mirrorSeconds, c, 1)
	n := min(len(cameras[0].Frames), len(cameras[1].Frames))
	for _, t := range cameras {
		t.Width, t.Height, t.Frames = 1280, 1280, t.Frames[:n]
	}
	for i := range n {
		cameras[1].Frames[i].Time = cameras[0].Frames[i].Time
	}
	if _, _, err := motion.Solve(cameras, motion.Options{Stature: a.Stature}); errors.Is(err, motion.ErrTrack) {
		t.Errorf("two cameras with one shutter: %v", err)
	}
}

// TestMirrorArrangements prints where phone and person may stand. The athlete
// stays within a metre of the place given.
func TestMirrorArrangements(t *testing.T) {
	if *mirrorTrials == 0 {
		t.Skip("pass -motion.mirror=N to print the table")
	}
	type place struct {
		label                  string
		person, apart, aside   float64
		left, right, low, high float64
		upright                bool
		focal                  float64
	}
	var places []place
	for _, person := range []float64{0.8, 1.5, 2.5} {
		for _, apart := range []float64{2, 3, 4.5} {
			for _, aside := range []float64{1, 2, 3, 4.5} {
				places = append(places, place{label: "wide mirror", person: person, apart: apart, aside: aside})
			}
		}
	}
	places = append(places, place{label: "wide mirror, upright phone", person: 0.8, apart: 3, aside: 3, upright: true},
		place{label: "wide mirror, upright phone", person: 1.5, apart: 3, aside: 3, upright: true})
	// Mirrors on wheels: 2 m wide. The numbers are where the edges are, to the
	// right of the person, where the phone is.
	for _, left := range []float64{-1, -0.5, 0, 0.5} {
		for _, person := range []float64{0.8, 1.5} {
			places = append(places, place{label: fmt.Sprintf("2 m, from %.1f to %.1f", left, left+2), person: person, apart: 3, aside: 3, left: left, right: left + 2, low: 0.1, high: 1.9})
		}
	}
	for _, low := range []float64{0.3, 0.5, 0.7} {
		places = append(places, place{label: fmt.Sprintf("wide, from %.1f m above the floor", low), person: 1.5, apart: 3, aside: 3, left: -4, right: 8, low: low, high: 2.2})
	}
	// The jump is a run of 4 m, which shows a wrong focal length best.
	for _, focal := range []float64{0.42, 0.5, 0.58, 0.65, 0.72} {
		for _, p := range []place{{person: 1.5, apart: 3, aside: 3}, {person: 1, apart: 2, aside: 2}} {
			p.label, p.focal = fmt.Sprintf("wide mirror, lens of %.2f, with jumps", focal), focal
			places = append(places, p)
		}
	}
	rows := make([]string, len(places))
	var wait sync.WaitGroup
	slots := make(chan struct{}, 2)
	for i, p := range places {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var errs, claims []float64
			refused, over := map[string]int{}, 0
			moves := []motiontest.Move{motiontest.Run, motiontest.Throw, motiontest.Cartwheel}
			if p.focal != 0 {
				moves = append(moves, motiontest.Jump)
			}
			for _, move := range moves {
				for seed := range uint64(*mirrorTrials) {
					b := usualMirror(move, seed)
					b.Distance, b.apart, b.aside, b.upright, b.focal = p.person, p.apart, p.aside, p.upright, p.focal
					b.Left, b.Right, b.Bottom, b.Top = p.left, p.right, p.low, p.high
					o := solveMirror(b.film())
					var problem *motion.Problem
					if errors.As(o.err, &problem) {
						refused[problem.Reason]++
						continue
					}
					errs, claims = append(errs, o.mean), append(claims, o.report.ErrorMM)
					if o.mean > 1.5*o.report.ErrorMM {
						over++
					}
				}
			}
			near, far := math.Atan2(p.apart-p.person, p.aside), math.Atan2(p.apart+p.person, p.aside)
			rows[i] = fmt.Sprintf("| %s | %.1f | %.1f | %.1f | %.0f | %.0f | ", p.label, p.person, p.apart, p.aside, (near+far)*180/math.Pi, (far-near)*180/math.Pi)
			slices.Sort(errs)
			slices.Sort(claims)
			if n := len(errs); n > 0 {
				rows[i] += fmt.Sprintf("%d of %d | %.0f | %.0f | %.0f | %d | %v |", n, len(moves)**mirrorTrials, errs[n/2], errs[n-1], claims[n/2], over, refused)
			} else {
				rows[i] += fmt.Sprintf("0 of %d | - | - | - | - | %v |", len(moves)**mirrorTrials, refused)
			}
		})
	}
	wait.Wait()
	fmt.Println("| mirror | person to mirror | phone to mirror | phone to the side | angle of the views | person and reflection apart in the picture | solved | median mm | worst | claimed | above 1.5 x claim | refused |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, r := range rows {
		fmt.Println(r)
	}
}
