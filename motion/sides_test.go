package motion_test

import (
	"sync"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

// exchange mixes up left and right in one frame, joints first..Joints.
func exchange(f *motion.TrackFrame, first int) {
	for j := first; j < motion.Joints; j += 2 {
		f.Points[j], f.Points[j+1] = f.Points[j+1], f.Points[j]
	}
}

func TestExchangedSidesAreRepaired(t *testing.T) {
	const stature, seconds = 1.6, 2.8
	a := motiontest.NewAthlete(motiontest.Run, stature, 4)
	film := func(bearings []float64) []*motion.Track {
		return motiontest.Film(a, motiontest.Place(bearings, 4.6, 4), seconds, motiontest.Typical, 4)
	}
	three, two := []float64{20, 95, 175}, []float64{20, 105}
	clean := map[int]func() outcome{
		3: sync.OnceValue(func() outcome { return judge(a, film(three), stature, seconds) }),
		2: sync.OnceValue(func() outcome { return judge(a, film(two), stature, seconds) }),
	}
	for _, c := range []struct {
		name     string
		bearings []float64
		spoil    func(phone, frame int, f *motion.TrackFrame)
	}{
		{"short runs in every phone", three, func(phone, frame int, f *motion.TrackFrame) {
			if (frame+17*phone)%40 < 9 {
				exchange(f, motion.LeftShoulder)
			}
		}},
		{"legs only", three, func(phone, frame int, f *motion.TrackFrame) {
			if phone == 1 && frame > 30 && frame < 62 {
				exchange(f, motion.LeftHip)
			}
		}},
		{"most of one phone", three, func(phone, frame int, f *motion.TrackFrame) {
			if phone == 1 && frame%50 < 33 {
				exchange(f, motion.LeftShoulder)
			}
		}},
		{"all of one phone", three, func(phone, _ int, f *motion.TrackFrame) {
			if phone == 2 {
				exchange(f, motion.LeftShoulder)
			}
		}},
		{"half of one phone of two", two, func(phone, frame int, f *motion.TrackFrame) {
			if phone == 1 && frame > 25 && frame < 70 {
				exchange(f, motion.LeftShoulder)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			spoilt := film(c.bearings)
			for phone, track := range spoilt {
				for i := range track.Frames {
					c.spoil(phone, i, &track.Frames[i])
				}
			}
			want, got := clean[len(c.bearings)](), judge(a, spoilt, stature, seconds)
			if want.err != nil || got.err != nil {
				t.Fatal(want.err, got.err)
			}
			if got.mean > want.mean+10 {
				t.Errorf("mean error %.0f mm with exchanged sides, %.0f mm without", got.mean, want.mean)
			}
		})
	}
}

// Then neither the whole body as it is nor the whole body exchanged fits.
func TestArmsAloneAreExchanged(t *testing.T) {
	const stature, seconds = 1.6, 2.8
	a := motiontest.NewAthlete(motiontest.Throw, stature, 1)
	tracks := motiontest.Film(a, motiontest.Place([]float64{20, 100}, 4.6, 1), seconds, motiontest.Typical, 1)
	for i := range tracks[1].Frames {
		exchange(&tracks[1].Frames[i], motion.LeftShoulder)
		exchange(&tracks[1].Frames[i], motion.LeftHip) // the legs back
	}
	if o := judge(a, tracks, stature, seconds); o.err != nil || o.mean > 50 {
		t.Errorf("mean error %.0f mm: %v", o.mean, o.err)
	}
}

// A fifth of the time every detector is wrong about the sides of the arms, the
// legs or both, sometimes with a frame halfway between both answers.
func TestConfusedDetectorsDoNotRuinATake(t *testing.T) {
	c := motiontest.Typical
	c.Exchanged = 0.2
	for _, r := range []struct {
		move     motiontest.Move
		bearings []float64
		seed     uint64
	}{{motiontest.Run, []float64{20, 95, 175}, 5}, {motiontest.Throw, []float64{20, 105}, 5}, {motiontest.Cartwheel, []float64{20, 95, 175}, 3}} {
		t.Run(string(r.move), func(t *testing.T) {
			t.Parallel()
			o := attempt(r.move, r.bearings, c, r.seed)
			if o.err != nil {
				t.Fatal(o.err)
			}
			if o.mean > 50 || o.p95 > 100 {
				t.Errorf("mean error %.0f mm, p95 %.0f mm, claimed %.0f", o.mean, o.p95, o.report.ErrorMM)
			}
		})
	}
}

func TestAnotherPersonInViewIsIgnored(t *testing.T) {
	const stature, seconds = 1.6, 2.8
	a := motiontest.NewAthlete(motiontest.Throw, stature, 4)
	film := func() []*motion.Track {
		return motiontest.Film(a, motiontest.Place([]float64{20, 95, 175}, 4.6, 4), seconds, motiontest.Typical, 4)
	}
	clean, spoilt := film(), film()
	for i := 20; i < 64; i++ {
		// The detector follows somebody at the edge of the picture for a while.
		for j := range spoilt[0].Frames[i].Points {
			p := &spoilt[0].Frames[i].Points[j]
			if p.Confidence > 0 {
				p.X, p.Y = 40+p.X/6, 60+p.Y/3
			}
		}
	}
	want, got := judge(a, clean, stature, seconds), judge(a, spoilt, stature, seconds)
	if want.err != nil || got.err != nil {
		t.Fatal(want.err, got.err)
	}
	// Half of the time only two phones are left, so some loss is normal.
	if got.mean > want.mean+30 {
		t.Errorf("mean error %.0f mm with a second person, %.0f mm without", got.mean, want.mean)
	}
}
