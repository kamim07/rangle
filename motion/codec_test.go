package motion_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

// exact returns a perfectly measured motion of the artificial athlete.
func exact(move motiontest.Move, frames int, seed uint64) *motion.Motion {
	a := motiontest.NewAthlete(move, 1.5, seed)
	m := &motion.Motion{FrameRate: 30, Cameras: 3, ErrorMM: 31, MeasuredPercent: 97}
	for i := range frames {
		var p motion.Pose
		for j, at := range a.At(float64(i) / 30) {
			p[j] = motion.Sample{Position: at, State: motion.Measured}
		}
		m.Frames = append(m.Frames, p)
	}
	return m
}

func worst(a, b *motion.Motion) float64 {
	d := 0.0
	for i := range a.Frames {
		for j := range motion.Joints {
			p, q := a.Frames[i][j], b.Frames[i][j]
			if p.State != q.State {
				return math.Inf(1)
			}
			if p.State != motion.Missing {
				d = max(d, math.Sqrt(math.Pow(p.Position[0]-q.Position[0], 2)+math.Pow(p.Position[1]-q.Position[1], 2)+math.Pow(p.Position[2]-q.Position[2], 2)))
			}
		}
	}
	return d
}

func TestCompactKeepsEveryJointWithinTolerance(t *testing.T) {
	for _, move := range motiontest.Moves {
		m := exact(move, 131, 4)
		// Holes and guesses must survive as well: a hidden arm, a hidden body.
		for i := 40; i < 60; i++ {
			for _, j := range []int{motion.LeftElbow, motion.LeftWrist, motion.LeftHand} {
				m.Frames[i][j] = motion.Sample{}
			}
			m.Frames[i][motion.Head].State = motion.Estimated
		}
		for i := 90; i < 95; i++ {
			m.Frames[i] = motion.Pose{}
		}
		for _, tolerance := range []float64{0.001, 0.002, 0.005} {
			data, err := m.Compact(tolerance)
			if err != nil {
				t.Fatal(move, err)
			}
			back, err := motion.ParseCompact(data)
			if err != nil {
				t.Fatal(move, err)
			}
			if d := worst(m, back); d > tolerance {
				t.Errorf("%s: %.2f mm exceeds %.0f mm", move, d*1000, tolerance*1000)
			}
			if back.ErrorMM != 31 || back.Cameras != 3 || back.MeasuredPercent != 97 || back.FrameRate != 30 {
				t.Errorf("%s: summary changed: %+v", move, back)
			}
			again, err := m.Compact(tolerance)
			if err != nil || !bytes.Equal(data, again) {
				t.Errorf("%s: encoding is not deterministic", move)
			}
		}
	}
}

func TestCompactIsSmall(t *testing.T) {
	// The budget is one kilobyte per second at two millimetres.
	for _, move := range motiontest.Moves {
		m := exact(move, 301, 9)
		data, err := m.Compact(motion.DefaultTolerance)
		if err != nil {
			t.Fatal(err)
		}
		if rate := float64(len(data)) / m.Duration(); rate > 1000 {
			t.Errorf("%s needs %.0f bytes per second", move, rate)
		}
	}
}

func TestCompactRefusesWhatItCannotKeep(t *testing.T) {
	m := exact(motiontest.Run, 60, 1)
	if _, err := m.Compact(0.0001); !errors.Is(err, motion.ErrMotion) {
		t.Errorf("a tolerance below the format's resolution was accepted: %v", err)
	}
	// An arm that changes length cannot be expressed by directions alone.
	for i := range m.Frames {
		if i%2 == 0 {
			m.Frames[i][motion.LeftWrist].Position[2] += 0.02
		}
	}
	if _, err := m.Compact(0.002); !errors.Is(err, motion.ErrMotion) {
		t.Errorf("an inexpressible motion was silently altered: %v", err)
	}
}

func TestCompactRejectsDamage(t *testing.T) {
	data, err := exact(motiontest.Throw, 60, 2).Compact(0.002)
	if err != nil {
		t.Fatal(err)
	}
	for i := range data {
		bad := bytes.Clone(data)
		bad[i] ^= 0x10
		if _, err := motion.ParseCompact(bad); !errors.Is(err, motion.ErrMotion) {
			t.Fatalf("flipping byte %d went unnoticed: %v", i, err)
		}
	}
	for n := range len(data) {
		if _, err := motion.ParseCompact(data[:n]); !errors.Is(err, motion.ErrMotion) {
			t.Fatalf("a file cut to %d bytes went unnoticed", n)
		}
	}
}

// reseal gives hostile bytes a valid checksum, so that only the later checks
// stand between them and a viewer.
func reseal(data []byte) []byte {
	end := len(data) - 4
	binary.LittleEndian.PutUint32(data[end:], crc32.ChecksumIEEE(data[:end]))
	return data
}

func TestCompactSurvivesHostileBytes(t *testing.T) {
	data, err := exact(motiontest.Jump, 90, 3).Compact(0.002)
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	accepted := 0
	for range 400 {
		bad := bytes.Clone(data)
		for range 1 + random.IntN(6) {
			bad[1+random.IntN(len(bad)-5)] = byte(random.Uint32())
		}
		if m, err := motion.ParseCompact(reseal(bad)); err == nil {
			// Whatever is accepted must still be a drawable human figure.
			if _, err := m.AppendBinary(nil); err != nil {
				t.Fatal(err)
			}
			accepted++
		}
	}
	if accepted == 400 {
		t.Error("random damage is never rejected")
	}
}

func TestMotionFileIsExactAndHasNoSpareRoom(t *testing.T) {
	m := exact(motiontest.Run, 50, 5)
	m.Frames[7][motion.Nose] = motion.Sample{}
	m.Frames[8][motion.Nose].State = motion.Estimated
	data, err := m.AppendBinary(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 20+50*123 {
		t.Fatalf("size is %d", len(data))
	}
	back, err := motion.ParseMotion(data)
	if err != nil {
		t.Fatal(err)
	}
	if d := worst(m, back); d > 0.0009 {
		t.Errorf("positions moved by %.2f mm", d*1000)
	}
	again, err := back.AppendBinary(nil)
	if err != nil || !bytes.Equal(data, again) {
		t.Error("decoding and encoding again changes the file")
	}
	for name, change := range map[string]func([]byte) []byte{
		"trailing byte":       func(b []byte) []byte { return append(b, 0) },
		"missing byte":        func(b []byte) []byte { return b[:len(b)-1] },
		"reserved flag":       func(b []byte) []byte { b[11] |= 2; return b },
		"reserved bits":       func(b []byte) []byte { b[len(b)-1] |= 0x80; return b },
		"half missing joint":  func(b []byte) []byte { binary.LittleEndian.PutUint16(b[20:], 0x8000); return b },
		"arm of three metres": func(b []byte) []byte { binary.LittleEndian.PutUint16(b[20+6*motion.LeftWrist:], 3000); return b },
		"false standard body": func(b []byte) []byte { b[11] = 1; return b },
	} {
		if _, err := motion.ParseMotion(change(bytes.Clone(data))); !errors.Is(err, motion.ErrMotion) {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestStandardBodyHidesProportions(t *testing.T) {
	// Two people with different bodies performing the same movement.
	files := map[float64][]byte{}
	for _, stature := range []float64{1.25, 1.85} {
		a := motiontest.NewAthlete(motiontest.Throw, stature, 6)
		tracks := motiontest.Film(a, motiontest.Place([]float64{20, 95, 175}, 4.6, 6), 3.5, motiontest.Typical, 6)
		m, _, err := motion.Solve(tracks, motion.Options{Stature: stature, Standard: true})
		if err != nil {
			t.Fatal(err)
		}
		data, err := m.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		// Parse proves the claim: every segment equals the published body.
		back, err := motion.ParseMotion(data)
		if err != nil || !back.Standard {
			t.Fatal("standard body was not proven", err)
		}
		files[stature] = data
		compact, err := m.Compact(motion.DefaultTolerance)
		if err != nil {
			t.Fatal(err)
		}
		if back, err = motion.ParseCompact(compact); err != nil || !back.Standard {
			t.Fatal("compact standard body was not proven", err)
		}
	}
	if bytes.Equal(files[1.25], files[1.85]) {
		t.Fatal("the test compares identical files")
	}
}

func TestTrackIsFixedSize(t *testing.T) {
	a := motiontest.NewAthlete(motiontest.Run, 1.6, 1)
	track := motiontest.Film(a, motiontest.Place([]float64{0}, 4, 1), 2, motiontest.Typical, 1)[0]
	data, err := track.AppendBinary(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 40+104*len(track.Frames) {
		t.Fatalf("%d bytes for %d frames", len(data), len(track.Frames))
	}
	back, err := motion.ParseTrack(data)
	if err != nil {
		t.Fatal(err)
	}
	again, err := back.AppendBinary(nil)
	if err != nil || !bytes.Equal(data, again) {
		t.Error("decoding and encoding again changes the track")
	}
	for name, change := range map[string]func([]byte) []byte{
		"trailing byte":   func(b []byte) []byte { return append(b, 0) },
		"missing byte":    func(b []byte) []byte { return b[:len(b)-1] },
		"unknown flag":    func(b []byte) []byte { b[15] |= 0x40; return b },
		"other joints":    func(b []byte) []byte { b[14] = 33; return b },
		"hidden payload":  func(b []byte) []byte { b[44+4] = 0; return b }, // unseen joint keeps coordinates
		"time runs back":  func(b []byte) []byte { binary.LittleEndian.PutUint32(b[40+104:], 0); return b },
		"not a direction": func(b []byte) []byte { binary.LittleEndian.PutUint32(b[16:], math.Float32bits(5)); return b },
		"not a number":    func(b []byte) []byte { binary.LittleEndian.PutUint64(b[32:], math.Float64bits(math.NaN())); return b },
	} {
		if _, err := motion.ParseTrack(change(bytes.Clone(data))); !errors.Is(err, motion.ErrTrack) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
}

// Limits hold for the whole microseconds in the file, whatever the start time,
// and a calendar time is refused so that no track says when it was made.
func TestTrackLimitsAreExact(t *testing.T) {
	at := func(first float64, steps ...uint32) []byte {
		b := make([]byte, 40+104*motion.MinTrackFrames)
		copy(b, "RANGLEK1")
		binary.LittleEndian.PutUint16(b[8:], 640)
		binary.LittleEndian.PutUint16(b[10:], 480)
		binary.LittleEndian.PutUint16(b[12:], motion.MinTrackFrames)
		b[14] = motion.Joints
		binary.LittleEndian.PutUint64(b[32:], math.Float64bits(first))
		time := uint32(0)
		for i := range motion.MinTrackFrames {
			binary.LittleEndian.PutUint32(b[40+104*i:], time)
			time += steps[min(i, len(steps)-1)]
		}
		return b
	}
	const rest = motion.MinTrackFrames - 2
	for i := range 200 {
		first := float64(i)*7.3137 + 0.1
		if _, err := motion.ParseTrack(at(first, 1000)); err != nil {
			t.Fatalf("start %v, steps of 1000 µs: %v", first, err)
		}
		if _, err := motion.ParseTrack(at(first, 30_000_000-rest*1000, 1000)); err != nil {
			t.Fatalf("start %v, 30 s in all: %v", first, err)
		}
		if _, err := motion.ParseTrack(at(first, 1000, 999)); err == nil {
			t.Fatalf("start %v: a step of 999 µs was accepted", first)
		}
		if _, err := motion.ParseTrack(at(first, 30_000_001-rest*1000, 1000)); err == nil {
			t.Fatalf("start %v: more than 30 s were accepted", first)
		}
	}
	if _, err := motion.ParseTrack(at(1797926400.25, 33333)); err == nil {
		t.Error("a track with a calendar time was accepted")
	}
}

// The clock of a phone says which recordings belong together. More than minute
// and second would say when somebody was recorded.
func TestTrackTellsNoMoreThanMinuteAndSecond(t *testing.T) {
	track := motiontest.Film(motiontest.NewAthlete(motiontest.Run, 1.7, 1), motiontest.Place([]float64{0}, 4, 1), 1, motiontest.Typical, 1)[0]
	for _, c := range []struct {
		sigma, first float64
		good         bool
	}{
		{0, -5, true}, {0.03, 5000, true}, {motion.NoClock, -5, true}, {motion.NoClock, 0, true},
		{2, 0, true}, {2, 3599.9, true}, {60, 12, true},
		{2, -0.1, false}, {2, 3600, false}, {2, 86400, false}, {60.5, 12, false}, {-1, 0, false}, {math.NaN(), 0, false},
	} {
		restart(track, c.first)
		track.ClockSigma = c.sigma
		data, err := track.AppendBinary(nil)
		if (err == nil) != c.good {
			t.Errorf("error %g s, first picture at %g s: %v", c.sigma, c.first, err)
		} else if err != nil {
			continue
		}
		if back, err := motion.ParseTrack(data); err != nil || back.ClockSigma != c.sigma && math.Abs(back.ClockSigma-c.sigma) > 1e-6 || back.Frames[0].Time != track.Frames[0].Time {
			t.Errorf("error %g s, first picture at %g s: read as %+v, %v", c.sigma, c.first, back, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	m := exact(motiontest.Run, 20, 1)
	compact, err := m.Compact(0.002)
	if err != nil {
		f.Fatal(err)
	}
	raw, err := m.AppendBinary(nil)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(compact)
	f.Add(raw)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) >= 14 {
			_, _ = motion.ParseCompact(reseal(bytes.Clone(data)))
		}
		_, _ = motion.ParseTrack(data)
		if m, err := motion.ParseMotion(data); err == nil {
			again, err := m.AppendBinary(nil)
			if err != nil || !bytes.Equal(again, data) {
				t.Fatal("accepted file is not canonical")
			}
		}
	})
}

func TestCompactRejectsLongSpellingsOfNumbers(t *testing.T) {
	data, err := exact(motiontest.Throw, 60, 4).Compact(motion.DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	longer := append(append(bytes.Clone(data[:4]), 0x80|60, 0), data[5:]...)
	if _, err := motion.ParseCompact(reseal(longer)); !errors.Is(err, motion.ErrMotion) {
		t.Errorf("accepted: %v", err)
	}
}

func TestCompactRejectsBytesNobodyReads(t *testing.T) {
	data, err := exact(motiontest.Throw, 60, 4).Compact(motion.DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]byte{{0, 0, 0, 0, 0, 0, 0, 0}, []byte("hidden message")} {
		longer := append(append(bytes.Clone(data[:len(data)-4]), extra...), 0, 0, 0, 0)
		if _, err := motion.ParseCompact(reseal(longer)); !errors.Is(err, motion.ErrMotion) {
			t.Errorf("accepted %d extra bytes: %v", len(extra), err)
		}
	}
}

func TestCompactStoresSomebodyStandingStill(t *testing.T) {
	still := exact(motiontest.Run, 1, 4)
	for len(still.Frames) < 300 {
		still.Frames = append(still.Frames, still.Frames[0])
	}
	data, err := still.Compact(motion.DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	back, err := motion.ParseCompact(data)
	if err != nil {
		t.Fatal(err)
	}
	if e := worst(still, back); e > motion.DefaultTolerance+1e-9 || len(data) > 400 {
		t.Errorf("%d bytes, off by %.4f m", len(data), e)
	}
}
