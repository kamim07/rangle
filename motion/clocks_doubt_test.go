package motion

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"
)

// The numbers are those of recordings of dancers, right ones and pairs that had
// nothing in common.
func TestDoubt(t *testing.T) {
	for _, c := range []struct {
		name                        string
		cost, rival, common, shared float64
		alone, clocks               string
	}{
		{"most right ones", 0.073, 5.2, 4.4, 3.4, "", ""},
		{"a detector that sees less well", 0.17, 3.2, 6, 3, "", ""},
		{"right, and the person repeats something", 0.09, 1.6, 6, 4, "same_again", ""},
		{"done twice: fits less well and hardly stands out", 0.16, 1.55, 4, 3, "same_again", "same_again"},
		{"a wrong shift that would have passed for standing out", 0.24, 2.1, 5, 3, "not_together", "not_together"},
		{"three seconds are often alike", 0.09, 4, 3.2, 2.5, "not_together", "not_together"},
		{"the right shift, but hardly anything was seen", 0.08, 5, 6, 1.2, "little_seen", "little_seen"},
		{"strictly the same again", 0.05, 1.02, 8, 6, "same_again", "same_again"},
	} {
		a := &alignment{cost: c.cost, rival: c.rival, common: c.common, shared: c.shared}
		if got := a.doubt(demandAlone); got != c.alone {
			t.Errorf("%s, without clocks: %q, want %q", c.name, got, c.alone)
		}
		if got := a.doubt(demandClocks); got != c.clocks {
			t.Errorf("%s, with clocks: %q, want %q", c.name, got, c.clocks)
		}
	}
	if (*alignment)(nil).doubt(demandClocks) != "not_together" {
		t.Error("no alignment at all")
	}
}

// Recordings can be made so that every shift has to be looked at closely.
func TestLookingCloselyHasAnEnd(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 5))
	var phase [Joints][4]float64
	for j := range phase {
		for k := range phase[j] {
			phase[j][k] = 2 * math.Pi * r.Float64()
		}
	}
	var views []*view
	for c := range 6 {
		track := &Track{Width: 1280, Height: 1280, Up: [3]float64{0, -1, 0}, ClockSigma: NoClock}
		for i := range 300 {
			f := TrackFrame{Time: float64(i) / 20}
			for j := range Joints {
				a := func(k int, speed float64) float64 { return math.Sin(speed*(f.Time+0.1*float64(c)) + phase[j][k]) }
				f.Points[j] = Point{X: 640 + 60*math.Cos(float64(j)) + 150*a(0, 0.9) + 90*a(1, 2.3), Y: 640 + 30*float64(j-10) + 60*a(2, 1.1) + 40*a(3, 3.7), Confidence: 0.9}
			}
			track.Frames = append(track.Frames, f)
		}
		views = append(views, newView(track, 0))
	}
	m := newMatcher(context.Background(), views)
	m.left = 50
	if _, reason := m.judge(everyone(6)); reason != "not_together" || m.left != 0 || len(m.fits) > 50 {
		t.Errorf("%q after %d close looks, %d left", reason, len(m.fits), m.left)
	}
	// Judging once more by the movement alone takes from the same number of looks.
	m.left = 50
	if m.withoutClocks(everyone(6)); m.left != 0 {
		t.Errorf("%d looks left, as if nobody had looked", m.left)
	}
}
