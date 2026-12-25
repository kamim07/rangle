package motion_test

import (
	"errors"
	"fmt"
	"log"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

// Three phones around an athlete, none of them calibrated, with clocks that
// disagree. A real application fills motion.Track with what its pose detector
// saw, or reads .rgk files with motion.ParseTrack.
func ExampleSolve() {
	athlete := motiontest.NewAthlete(motiontest.Throw, 1.75, 1)
	phones := motiontest.Place([]float64{0, 90, 200}, 4.5, 1) // degrees around the athlete, metres
	tracks := motiontest.Film(athlete, phones, 3, motiontest.Typical, 1)

	m, report, err := motion.Solve(tracks, motion.Options{Stature: 1.75})
	var refusal *motion.Problem
	if errors.As(err, &refusal) {
		// The message tells the person with the phones what to change.
		fmt.Println(refusal.Code, refusal.Message)
		return
	}
	if err != nil {
		log.Fatal(err)
	}

	elbow := m.Frames[20][motion.RightElbow]
	fmt.Println("phones used:", len(report.Cameras))
	fmt.Println("elbow seen by two or more phones:", elbow.State == motion.Measured)
	fmt.Println("expected error below 6 cm:", report.ErrorMM < 60)

	file, err := m.Compact(motion.DefaultTolerance)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("less than 1 KB per second:", float64(len(file))/m.Duration() < 1000)
	// Output:
	// phones used: 3
	// elbow seen by two or more phones: true
	// expected error below 6 cm: true
	// less than 1 KB per second: true
}
