package motion_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

var clockTrials = flag.Int("motion.clocks", 0, "print how often clocks are found, with this many trials per row")
var clockNone = flag.Bool("motion.noclock", false, "with motion.clocks: phones that say nothing about their clocks")

// ownClock is what a phone says about its own clock, and hour what it counts to.
const ownClock, hour = 2.0, 3600.0

// restart gives a track another time for its first frame.
func restart(t *motion.Track, first float64) {
	shift := first - t.Frames[0].Time
	for k := range t.Frames {
		t.Frames[k].Time += shift
	}
}

// clocked is alone with phones that say what their own clocks show: up to 2.5 s
// off, and the hour may end before the athlete begins.
func clocked(a *motiontest.Athlete, phones []motiontest.Phone, windows [][2]float64, c motiontest.Conditions, seed uint64) (tracks []*motion.Track, zero []float64) {
	tracks, zero = alone(a, phones, windows, c, seed)
	r := rand.New(rand.NewPCG(seed, 76))
	noon := hour - 2 + 4*r.Float64()
	for i, t := range tracks {
		began := t.Frames[0].Time - zero[i]
		zero[i] = noon + 5*(r.Float64()-0.5)
		restart(t, math.Mod(zero[i]+began+hour, hour))
		t.ClockSigma = ownClock
	}
	return tracks, zero
}

// alone turns a take into what phones without a network deliver: people press
// record and stop at their own times, every phone has its own picture rate, and
// the clocks are hours apart. zero is what each clock shows when the athlete
// begins.
func alone(a *motiontest.Athlete, phones []motiontest.Phone, windows [][2]float64, c motiontest.Conditions, seed uint64) (tracks []*motion.Track, zero []float64) {
	r := rand.New(rand.NewPCG(seed, 74))
	c.ClockStep = 0
	for i := range phones {
		c.FrameRate = []float64{30, 60, 15, 24}[i%4]
		t := motiontest.Film(a, phones, windows[i][1], c, seed)[i]
		t.Frames = slices.DeleteFunc(t.Frames, func(f motion.TrackFrame) bool { return f.Time < windows[i][0] })
		zero = append(zero, (r.Float64()-0.5)*10*3600)
		for k := range t.Frames {
			t.Frames[k].Time += zero[i]
		}
		t.ClockSigma = motion.NoClock
		tracks = append(tracks, t)
	}
	return tracks, zero
}

// clockError is how far the clocks found are from the true ones, in seconds.
func clockError(report *motion.Report, zero []float64) float64 {
	worst, first := 0.0, report.Cameras[0]
	for _, c := range report.Cameras {
		found, truth := (c.ClockShiftMS-first.ClockShiftMS)/1000, zero[c.Track]-zero[first.Track]
		worst = max(worst, math.Abs(math.Remainder(found-truth, hour)))
	}
	return worst
}

func reason(err error) string {
	var p *motion.Problem
	if errors.As(err, &p) {
		return p.Reason
	}
	return fmt.Sprint(err)
}

func TestClocksAreFoundByTheMovement(t *testing.T) {
	const stature = 1.7
	for _, c := range []struct {
		name     string
		move     motiontest.Move
		bearings []float64
		windows  [][2]float64
	}{
		{"two phones, cartwheel", motiontest.Cartwheel, []float64{20, 105}, [][2]float64{{0, 5.5}, {0.8, 12}}},
		{"three phones, throw", motiontest.Throw, []float64{20, 95, 175}, [][2]float64{{0.9, 9}, {0, 5}, {0.4, 7}}},
		{"four phones, jump", motiontest.Jump, []float64{20, 110, 200, 290}, [][2]float64{{0, 8}, {0.3, 6}, {0.7, 9}, {0.1, 5}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := motiontest.NewAthlete(c.move, stature, 4)
			tracks, zero := clocked(a, motiontest.Place(c.bearings, 4.6, 4), c.windows, motiontest.Typical, 4)
			// Whoever forgets to say that the clocks were never compared must not get a movement.
			if _, _, err := motion.Solve(tracks, motion.Options{Stature: stature}); reason(err) != "clocks_own" {
				t.Fatal("clocks that nobody compared were believed:", err)
			}
			m, report, err := motion.Solve(tracks, motion.Options{Stature: stature, FreeClocks: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Cameras) != len(tracks) {
				t.Fatalf("%d phones were used", len(report.Cameras))
			}
			if off := clockError(report, zero); off > 0.03 {
				t.Errorf("the clocks are %.0f ms off", off*1000)
			}
			if len(report.Notes) != 0 {
				t.Errorf("remarks %q on a take in which all is well", report.Notes)
			}
			// Only the time that all recorded, but nearly all of it.
			from, to := 0.0, math.Inf(1)
			for _, w := range c.windows {
				from, to = max(from, w[0]), min(to, w[1])
			}
			if d := m.Duration(); d > to-from || d < to-from-0.4 {
				t.Errorf("%.1f s of %.1f s in common", d, to-from)
			}
			start, least := 0.0, math.Inf(1)
			for at := from; at < from+0.4; at += 0.01 {
				if mean, _ := compare(m, a, at); mean < least {
					start, least = at, mean
				}
			}
			if least > 60 {
				t.Errorf("mean error %.0f mm, starting at %.2f s", least, start)
			}
		})
	}
}

// Equal repetitions fit at every shift by one of them. That has to be refused,
// and what the refusal advises has to help.
func TestRepetitionsNeedASignal(t *testing.T) {
	const stature = 1.7
	for seed := uint64(1); seed <= 3; seed++ {
		for _, signal := range []bool{false, true} {
			windows := [][2]float64{{0.2, 9}, {0.9, 12}}
			if !signal { // the first squat, after standing, would be one as well
				windows = [][2]float64{{2.6, 9}, {3.3, 12}}
			}
			a := motiontest.NewAthlete(motiontest.Squats, stature, seed)
			a.Signal = signal
			tracks, zero := clocked(a, motiontest.Place([]float64{20, 105}, 4.6, seed), windows, motiontest.Typical, seed)
			_, report, err := motion.Solve(tracks, motion.Options{Stature: stature, FreeClocks: true})
			switch {
			case !signal && reason(err) != "same_again":
				t.Errorf("seed %d: one of many equal shifts was chosen: %v", seed, err)
			case signal && err != nil:
				t.Errorf("seed %d: refused in spite of the jump: %v", seed, err)
			case signal && clockError(report, zero) > 0.03:
				t.Errorf("seed %d: the clocks are %.0f ms off", seed, clockError(report, zero)*1000)
			}
		}
	}
}

// One phone recorded the first time and the other one the second. The movement
// alone cannot tell, so the clocks have to.
func TestTheSameMovementTwice(t *testing.T) {
	const stature = 1.7
	phones, windows := motiontest.Place([]float64{20, 105}, 4.6, 5), [][2]float64{{0, 6}, {0, 6}}
	a := motiontest.NewAthlete(motiontest.Cartwheel, stature, 5)
	one, _ := clocked(a, phones, windows, motiontest.Typical, 5)
	two, _ := clocked(a, phones, windows, motiontest.Typical, 6)
	for k := range two[1].Frames { // nobody keeps time exactly
		two[1].Frames[k].Time += 0.02 * math.Sin(float64(k)/20)
	}
	tracks, first := []*motion.Track{one[0], two[1]}, one[0].Frames[0].Time
	options := motion.Options{Stature: stature, FreeClocks: true}
	for _, later := range []float64{20, 60, 900, -1500} {
		restart(tracks[1], math.Mod(first+later+hour, hour))
		if _, _, err := motion.Solve(tracks, options); reason(err) != "other_time" {
			t.Errorf("recorded %g s later: %v", later, err)
		}
	}
	// Somebody who insists gets an answer and is told what it rests on.
	options.IgnoreClocks = true
	if _, report, err := motion.Solve(tracks, options); err != nil || !slices.Contains(report.Notes, "movement_alone") {
		t.Error("the clocks were not ignored, or nobody was told:", err)
	}
	// So does whoever has no clocks at all.
	options.IgnoreClocks = false
	for i, k := range tracks {
		restart(k, float64(i)*1e6)
		k.ClockSigma = motion.NoClock
	}
	if _, report, err := motion.Solve(tracks, options); err != nil || !slices.Contains(report.Notes, "movement_alone") {
		t.Error("without clocks:", err)
	}
	if _, _, err := motion.Solve(tracks, motion.Options{Stature: stature}); reason(err) != "clocks_apart" {
		t.Error("phones without clocks were believed:", err)
	}
}

func TestPhonesThatMissedEachOther(t *testing.T) {
	const stature = 1.7
	a := motiontest.NewAthlete(motiontest.Cartwheel, stature, 5)
	phones := motiontest.Place([]float64{20, 105, 190}, 4.6, 5)
	tracks, zero := clocked(a, phones, [][2]float64{{0, 2.6}, {0, 7}, {2.2, 7}}, motiontest.Typical, 5)
	options := motion.Options{Stature: stature, FreeClocks: true}
	// The first and the last have less than half a second in common.
	if _, _, err := motion.Solve([]*motion.Track{tracks[0], tracks[2]}, options); reason(err) != "not_together" && reason(err) != "same_again" {
		t.Error("different parts of a recording were combined:", err)
	}
	// One that filmed somebody else, or recorded at another time, is left out if two
	// others are enough. That is another cause than a phone that was moved.
	stranger, _ := clocked(motiontest.NewAthlete(motiontest.Throw, 1.6, 9), phones, [][2]float64{{0, 5}, {0, 6}, {0, 6}}, motiontest.Typical, 9)
	restart(stranger[0], tracks[1].Frames[0].Time)
	late, _ := clocked(a, phones, [][2]float64{{0, 7}, {0, 7}, {0, 7}}, motiontest.Typical, 5)
	restart(late[0], math.Mod(late[0].Frames[0].Time+180, hour))
	for name, odd := range map[string]*motion.Track{"somebody else": stranger[0], "another time": late[0]} {
		note := map[string]string{"somebody else": "one_other_time", "another time": "one_clock_off"}[name]
		_, report, err := motion.Solve([]*motion.Track{odd, tracks[1], tracks[2]}, options)
		if err != nil {
			t.Fatal(name, err)
		}
		if off := clockError(report, zero); len(report.Cameras) != 2 || !slices.Equal(report.Notes, []string{note}) || off > 0.03 {
			t.Errorf("%s: %d phones, notes %q, %.0f ms off", name, len(report.Cameras), report.Notes, off*1000)
		} else if report.Cameras[0].Track != 1 || report.Cameras[1].Track != 2 {
			t.Errorf("%s: the report names the wrong phones: %+v", name, report.Cameras)
		}
	}
	// What is wrong with the rest matters less than that one is missing.
	for _, k := range tracks[1:] {
		for i := range k.Frames {
			clear(k.Frames[i].Points[motion.LeftAnkle:])
		}
	}
	if _, _, err := motion.Solve([]*motion.Track{late[0], tracks[1], tracks[2]}, options); reason(err) != "clock_off" {
		t.Error("the rest is not enough:", err)
	}
}

// A clock that somebody has set by hand: further off than any that a network sets.
func TestOneClockFarOff(t *testing.T) {
	const stature = 1.7
	a := motiontest.NewAthlete(motiontest.Cartwheel, stature, 5)
	windows := [][2]float64{{0, 20}, {0, 20}, {0, 20}}
	tracks, zero := clocked(a, motiontest.Place([]float64{20, 190, 105}, 4.6, 5), windows, motiontest.Typical, 5)
	const off = 14.0
	restart(tracks[1], math.Mod(tracks[1].Frames[0].Time+off, hour))
	zero[1] += off
	options := motion.Options{Stature: stature, FreeClocks: true}
	if _, _, err := motion.Solve(tracks[1:], options); reason(err) != "clock_off" {
		t.Error("nobody was told to look at the clocks:", err)
	}
	_, report, err := motion.Solve(tracks, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Cameras) != 2 || report.Cameras[1].Track != 2 || !slices.Contains(report.Notes, "one_clock_off") {
		t.Errorf("a phone with another time was used: %+v, notes %q", report.Cameras, report.Notes)
	}
	options.IgnoreClocks = true
	if _, report, err = motion.Solve(tracks, options); err != nil {
		t.Fatal(err)
	}
	if found := clockError(report, zero); len(report.Cameras) != 3 || found > 0.03 || !slices.Contains(report.Notes, "movement_alone") {
		t.Errorf("%d phones, %.0f ms off, notes %q", len(report.Cameras), found*1000, report.Notes)
	}
}

// Clocks that would have to be this wrong prove nothing, so the movement has to be
// as clear as without any: a run is, squats are not.
func TestClocksSecondsApartProveNothing(t *testing.T) {
	const stature = 1.7
	for _, c := range []struct {
		move motiontest.Move
		seed uint64
		off  float64
		want string
	}{
		{motiontest.Squats, 6, 0, "<nil>"}, {motiontest.Squats, 6, 5, "same_again"}, {motiontest.Run, 16, 5, "<nil>"},
	} {
		tracks := motiontest.Film(motiontest.NewAthlete(c.move, stature, c.seed), motiontest.Place([]float64{20, 105}, 4.6, c.seed), 6, motiontest.Typical, c.seed)
		for i, k := range tracks {
			restart(k, k.Frames[0].Time+100+float64(i)*c.off)
			k.ClockSigma = ownClock
		}
		if _, _, err := motion.Solve(tracks, motion.Options{Stature: stature, FreeClocks: true}); reason(err) != c.want {
			t.Errorf("%s, clocks %g s apart: %v, want %s", c.move, c.off, err, c.want)
		}
	}
}

func TestTheOrderOfTheFilesDoesNotMatter(t *testing.T) {
	const stature = 1.7
	a := motiontest.NewAthlete(motiontest.Jump, stature, 4)
	tracks, zero := clocked(a, motiontest.Place([]float64{20, 95, 175}, 4.6, 4), [][2]float64{{0.9, 9}, {0, 5}, {0.4, 7}}, motiontest.Typical, 4)
	var want []byte
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 0, 2}, {1, 2, 0}} {
		var files []*motion.Track
		var clocks []float64
		for _, i := range order {
			files, clocks = append(files, tracks[i]), append(clocks, zero[i])
		}
		m, report, err := motion.Solve(files, motion.Options{Stature: stature, FreeClocks: true})
		if err != nil {
			t.Fatal(order, err)
		}
		data, err := m.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		if want == nil {
			want = data
		}
		if !bytes.Equal(data, want) {
			t.Errorf("another movement in the order %v", order)
		}
		for i, c := range report.Cameras {
			if c.Track != i {
				t.Errorf("order %v: phone %d comes as number %d", order, c.Track, i)
			}
		}
		if off := clockError(report, clocks); off > 0.03 || report.Cameras[0].ClockShiftMS != 0 {
			t.Errorf("order %v: the clocks are %.0f ms off, the first one %g ms", order, off*1000, report.Cameras[0].ClockShiftMS)
		}
	}
}

// Between pictures that far apart nobody knows where a joint was. Recording
// together once more, as other refusals ask for, would not help.
func TestAPhoneThatIsTooSlow(t *testing.T) {
	a, phones := motiontest.NewAthlete(motiontest.Cartwheel, 1.7, 3), motiontest.Place([]float64{20, 105}, 4.6, 3)
	tracks, _ := clocked(a, phones, [][2]float64{{0, 7}, {0, 7}}, motiontest.Typical, 3)
	var few []motion.TrackFrame
	for i := 0; i < len(tracks[0].Frames); i += 5 { // of 30 a second
		few = append(few, tracks[0].Frames[i])
	}
	tracks[0].Frames = few
	if _, _, err := motion.Solve(tracks, motion.Options{Stature: 1.7, FreeClocks: true}); reason(err) != "few_pictures" {
		t.Error(err)
	}
}

func TestLookingForClocksStopsWhenAsked(t *testing.T) {
	phones := motiontest.Place([]float64{0, 60, 120, 180, 240, 300}, 4.6, 1)
	windows := make([][2]float64, len(phones))
	for i := range windows {
		windows[i] = [2]float64{0, 29}
	}
	tracks, _ := alone(motiontest.NewAthlete(motiontest.Run, 1.7, 1), phones, windows, motiontest.Typical, 1)
	const limit = 100 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	started := time.Now()
	if _, _, err := motion.SolveContext(ctx, tracks, motion.Options{FreeClocks: true}); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	if spent := time.Since(started); spent > limit+3*time.Second {
		t.Errorf("stopped only after %v", spent)
	}
}

func TestClockTable(t *testing.T) {
	if *clockTrials == 0 {
		t.Skip("pass -motion.clocks=N to print the table")
	}
	for _, bearings := range [][]float64{{20, 105}, {20, 95, 175}, {20, 110, 200, 290}} {
		for _, move := range motiontest.Moves {
			var wait sync.WaitGroup
			var lock sync.Mutex
			slots := make(chan struct{}, 2)
			reasons := map[string]int{}
			worst := 0.0
			for seed := range uint64(*clockTrials) {
				wait.Go(func() {
					slots <- struct{}{}
					defer func() { <-slots }()
					r := rand.New(rand.NewPCG(seed, 75))
					windows := make([][2]float64, len(bearings))
					for i := range windows {
						windows[i] = [2]float64{1.2 * r.Float64(), 5 + 5*r.Float64()}
					}
					a := motiontest.NewAthlete(move, 1.7, seed)
					film := clocked
					if *clockNone {
						film = alone
					}
					tracks, zero := film(a, motiontest.Place(bearings, 4.6, seed), windows, motiontest.Typical, seed)
					_, report, err := motion.Solve(tracks, motion.Options{Stature: 1.7, FreeClocks: true})
					lock.Lock()
					defer lock.Unlock()
					switch {
					case err != nil:
						reasons[reason(err)]++
					case clockError(report, zero) > 0.03:
						reasons[fmt.Sprintf("WRONG by %.0f ms", clockError(report, zero)*1000)]++
					case len(report.Cameras) < len(zero):
						reasons["right without one"]++
					default:
						worst = max(worst, clockError(report, zero))
						reasons["right"]++
					}
				})
			}
			wait.Wait()
			fmt.Printf("%d phones, %-10s largest error %2.0f ms, %v\n", len(bearings), move, worst*1000, reasons)
		}
	}
}
