package motion_test

import (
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
		t.ClockSigma = 1
		tracks = append(tracks, t)
	}
	return tracks, zero
}

// clockError is how far the clocks found are from the true ones, in seconds. The
// report does not say which phone was left out, so the best answer counts.
func clockError(report *motion.Report, zero []float64) float64 {
	if len(zero) > len(report.Cameras) {
		least := math.Inf(1)
		for k := range zero {
			least = min(least, clockError(report, slices.Delete(slices.Clone(zero), k, k+1)))
		}
		return least
	}
	worst := 0.0
	for i, c := range report.Cameras {
		worst = max(worst, math.Abs((c.ClockShiftMS-report.Cameras[0].ClockShiftMS)/1000-(zero[i]-zero[0])))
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
		{"two phones, cartwheel", motiontest.Cartwheel, []float64{20, 105}, [][2]float64{{0, 4.5}, {0.8, 12}}},
		{"three phones, throw", motiontest.Throw, []float64{20, 95, 175}, [][2]float64{{0.9, 9}, {0, 5}, {0.4, 7}}},
		{"four phones, jump", motiontest.Jump, []float64{20, 110, 200, 290}, [][2]float64{{0, 8}, {0.3, 6}, {0.7, 9}, {0.1, 5}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := motiontest.NewAthlete(c.move, stature, 4)
			tracks, zero := alone(a, motiontest.Place(c.bearings, 4.6, 4), c.windows, motiontest.Typical, 4)
			if _, _, err := motion.Solve(tracks, motion.Options{Stature: stature}); err == nil {
				t.Fatal("clocks that are hours apart were believed")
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
			tracks, zero := alone(a, motiontest.Place([]float64{20, 105}, 4.6, seed), windows, motiontest.Typical, seed)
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

func TestPhonesThatMissedEachOther(t *testing.T) {
	const stature = 1.7
	a := motiontest.NewAthlete(motiontest.Cartwheel, stature, 5)
	phones := motiontest.Place([]float64{20, 105, 190}, 4.6, 5)
	tracks, zero := alone(a, phones, [][2]float64{{0, 2.6}, {0, 6}, {2.2, 6}}, motiontest.Typical, 5)
	// The first and the last have less than half a second in common.
	options := motion.Options{Stature: stature, FreeClocks: true}
	if _, _, err := motion.Solve([]*motion.Track{tracks[0], tracks[2]}, options); reason(err) != "not_together" && reason(err) != "same_again" {
		t.Error("different parts of a recording were combined:", err)
	}
	// One that filmed somebody else is left out, if two others are enough.
	stranger, _ := alone(motiontest.NewAthlete(motiontest.Throw, 1.6, 9), phones, [][2]float64{{0, 5}, {0, 6}, {0, 6}}, motiontest.Typical, 9)
	_, report, err := motion.Solve([]*motion.Track{stranger[0], tracks[1], tracks[2]}, options)
	if err != nil {
		t.Fatal(err)
	}
	if off := clockError(report, zero); len(report.Cameras) != 2 || !slices.Contains(report.Notes, "one_left_out") || off > 0.03 {
		t.Errorf("%d phones, notes %q, %.0f ms off", len(report.Cameras), report.Notes, off*1000)
	} else if report.Cameras[0].Track != 1 || report.Cameras[1].Track != 2 {
		t.Errorf("the report names the wrong phones: %+v", report.Cameras)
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
					tracks, zero := alone(a, motiontest.Place(bearings, 4.6, seed), windows, motiontest.Typical, seed)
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
