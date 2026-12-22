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

func (b besides) film() (*motiontest.Athlete, []*motion.Track) {
	a := motiontest.NewAthlete(b.move, 1.35+0.05*float64(b.seed%10), b.seed)
	phone := motiontest.PlaceAtMirror(b.Mirror, b.apart, b.aside, b.upright, b.seed)
	if b.focal != 0 {
		phone.Focal = b.focal * 1280
	}
	person, reflection := motiontest.FilmMirror(a, b.Mirror, phone, b.seconds, b.conditions, b.seed)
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
		"feet of the person hidden": {nil, func(tracks []*motion.Track) { without(tracks[0], motion.LeftKnee) }, []string{"person_cut"}},
		"somebody else in it": {nil, func(tracks []*motion.Track) {
			b := usualMirror(motiontest.Cartwheel, 7)
			_, theirs := b.film()
			tracks[1].Frames = theirs[1].Frames
		}, []string{"mirror_unfit", "mirror_sides", "reflection_cut"}},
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
	other := *tracks[1]
	other.Up = [3]float64{0, -1, 0}
	for name, tracks := range map[string][]*motion.Track{"one": tracks[:1], "three": {tracks[0], tracks[1], tracks[1]}, "two phones": {tracks[0], &other}} {
		if _, _, err := motion.Solve(tracks, motion.Options{Mirror: true}); !errors.Is(err, motion.ErrTrack) {
			t.Errorf("%s: %v", name, err)
		}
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
	rows := make([]string, len(places))
	var wait sync.WaitGroup
	slots := make(chan struct{}, 2)
	for i, p := range places {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var errs, claims []float64
			refused, over := map[string]int{}, 0
			for _, move := range []motiontest.Move{motiontest.Run, motiontest.Throw, motiontest.Cartwheel} {
				for seed := range uint64(*mirrorTrials) {
					b := usualMirror(move, seed)
					b.Distance, b.apart, b.aside, b.upright = p.person, p.apart, p.aside, p.upright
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
				rows[i] += fmt.Sprintf("%d of %d | %.0f | %.0f | %.0f | %d | %v |", n, 3**mirrorTrials, errs[n/2], errs[n-1], claims[n/2], over, refused)
			} else {
				rows[i] += fmt.Sprintf("0 of %d | - | - | - | - | %v |", 3**mirrorTrials, refused)
			}
		})
	}
	wait.Wait()
	fmt.Println("| mirror | person to mirror | phone to mirror | phone to the side | angle of the views | person and reflection apart in the picture | solved | median mm | worst | claimed | above 1.5 x claim | refused |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, r := range rows {
		fmt.Println(r)
	}
}
