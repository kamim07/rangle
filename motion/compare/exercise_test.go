package compare

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Hosi121/rangle/motion"
)

// figure is somebody who exercises, on the standard body. Angles in degrees, the
// left side first.
type figure struct {
	aside, ahead, elbow [2]float64 // arms, away from hanging down
	hip, knee           [2]float64
	lean                float64
}

func (f figure) pose() motion.Pose {
	at := func(degrees, long float64) (sin, cos float64) {
		sin, cos = math.Sincos(degrees * math.Pi / 180)
		return sin * long, cos * long
	}
	length := func(from, to int) float64 {
		return motion.SegmentLength([2]int{from, from}, [2]int{to, to}, true)
	}
	var p [motion.Joints]vec
	x, z := at(f.lean, 0.288*motion.StandardStature)
	chest := vec{x, 0, z}
	p[motion.Head] = chest.mul(1 + 0.130/0.288)
	p[motion.Nose] = p[motion.Head].add(vec{0.060 * motion.StandardStature})
	for side, out := range [2]float64{1, -1} {
		p[motion.LeftHip+side] = vec{0, out * 0.115 / 2 * motion.StandardStature}
		p[motion.LeftShoulder+side] = chest.add(vec{0, out * 0.1 * motion.StandardStature})
		arm := func(from int, forward float64) {
			long := length(from+side, from+side+2)
			wide, down := at(f.aside[side], long)
			x, z := at(forward, down)
			p[from+side+2] = p[from+side].add(vec{x, out * wide, -z})
		}
		arm(motion.LeftShoulder, f.ahead[side])
		arm(motion.LeftElbow, f.ahead[side]+f.elbow[side])
		arm(motion.LeftWrist, f.ahead[side]+f.elbow[side])
		x, z := at(f.hip[side], length(motion.LeftHip+side, motion.LeftKnee+side))
		p[motion.LeftKnee+side] = p[motion.LeftHip+side].add(vec{x, 0, -z})
		x, z = at(f.hip[side]-f.knee[side], length(motion.LeftKnee+side, motion.LeftAnkle+side))
		ankle := p[motion.LeftKnee+side].add(vec{x, 0, -z})
		p[motion.LeftAnkle+side] = ankle
		const sole = 0.045
		heel, toe := length(motion.LeftAnkle, motion.LeftHeel), length(motion.LeftAnkle, motion.LeftToe)
		p[motion.LeftHeel+side] = ankle.add(vec{-math.Sqrt(heel*heel - sole*sole), 0, -sole})
		p[motion.LeftToe+side] = ankle.add(vec{math.Sqrt(toe*toe - sole*sole), 0, -sole})
	}
	floor := min(p[motion.LeftHeel][2], p[motion.RightHeel][2])
	var out motion.Pose
	for j := range p {
		out[j] = motion.Sample{Position: p[j].add(vec{0, 0, -floor}), State: motion.Measured}
	}
	return out
}

// taken is a movement as phones would give it. Slow swings of a degree or two,
// other ones for every seed, stand for the error of measurement.
func taken(rate, seconds float64, seed uint64, at func(t float64) figure) *motion.Motion {
	random := rand.New(rand.NewPCG(seed, 9))
	var swing, start [10]float64
	for i := range swing {
		swing[i], start[i] = 1+4*random.Float64(), 7*random.Float64()
	}
	m := &motion.Motion{FrameRate: rate, Standard: true, Cameras: 3, ErrorMM: 40, MeasuredPercent: 100}
	for i := 0; float64(i) <= seconds*rate+1e-9; i++ {
		t := float64(i) / rate
		f := at(t)
		for k, angle := range []*[2]float64{&f.aside, &f.ahead, &f.elbow, &f.hip, &f.knee} {
			for side := range angle {
				angle[side] += 1.5 * math.Sin(swing[2*k+side]*t+start[2*k+side])
			}
		}
		m.Frames = append(m.Frames, f.pose())
	}
	return m
}

// between rises smoothly from 0 to 1.
func between(t, from, to float64) float64 {
	x := min(max((t-from)/(to-from), 0), 1)
	return x * x * (3 - 2*x)
}

// squat goes down and up once while phase goes from 0 to 1.
func squat(phase float64) figure {
	s := (1 - math.Cos(2*math.Pi*phase)) / 2
	return figure{aside: [2]float64{8, 8}, ahead: [2]float64{90 * s, 90 * s}, elbow: [2]float64{10, 10}, hip: [2]float64{4 + 80*s, 4 + 80*s}, knee: [2]float64{8 + 90*s, 8 + 90*s}, lean: 25 * s}
}

// squats begins after half a second and takes two seconds for each.
func squats(n int) func(t float64) figure {
	return func(t float64) figure { return squat(min(max(t-0.5, 0)/2, float64(n))) }
}

// salute raises both arms and a leg from one time to another.
func salute(f figure, t, from, to float64) figure {
	s := between(t, from, from+0.4) - between(t, to-0.4, to)
	for side := range 2 {
		f.aside[side] += 110 * s
	}
	f.hip[0], f.knee[0] = f.hip[0]+70*s, f.knee[0]+80*s
	return f
}

// inserted plays a movement that stops at one moment for another one.
func inserted(whole func(float64) figure, at, long float64, other func(t float64) figure) func(float64) figure {
	return func(t float64) figure {
		if t < at {
			return whole(t)
		}
		if t < at+long {
			return other(t - at)
		}
		return whole(t - long)
	}
}

func near(got [2]int, from, to, off int) bool {
	return max(got[0]-from, from-got[0], got[1]-to, to-got[1]) <= off
}

func TestTheSearchEnds(t *testing.T) {
	// Seven instants with a difference, and a hole just where the window that sees
	// them all has its middle.
	s := series{joint: "left_wrist", measure: "height", limb: "left_arm", limit: 0.1, settling: quickly, value: make([]vec, 100), known: make([]bool, 100), speed: make([]float64, 100)}
	for _, i := range []int{42, 43, 44, 47, 48, 49, 50} {
		s.value[i], s.known[i] = vec{0.5}, true
	}
	ended := make(chan []event, 1)
	go func() { ended <- s.events(1.0/30, 1) }()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("the search for differences does not end")
	}
	// Whatever is known and however it differs, no moment is found twice.
	random := rand.New(rand.NewPCG(1, 1))
	for range 200 {
		for i := range s.value {
			s.value[i], s.known[i] = vec{random.Float64() - 0.5}, random.IntN(5) > 0
		}
		for _, e := range s.events(1.0/30, 0.3) {
			if !s.known[e.peak] {
				t.Fatalf("a difference is clearest at %d, where nothing is known", e.peak)
			}
		}
	}
}

func TestAFootInTheAirIsNoFloor(t *testing.T) {
	// The teacher stands on both feet, the learner lifts one for five seconds. The
	// other leg and the hips are where they were.
	swing := func(t float64) figure {
		s := 45 - 45*math.Cos(1.5*t)
		return figure{aside: [2]float64{10, 10}, ahead: [2]float64{s, s}, hip: [2]float64{3, 3}, knee: [2]float64{6, 6}}
	}
	teacher := taken(30, 10, 1, swing)
	for side, name := range []string{"left", "right"} {
		r := compared(t, teacher, taken(30, 10, 2, func(t float64) figure {
			f, lift := swing(t), between(t, 2.5, 3)-between(t, 7, 7.5)
			f.hip[side], f.knee[side] = f.hip[side]+70*lift, f.knee[side]+80*lift
			return f
		}))
		higher := false
		for _, f := range r.Findings {
			if f.Limb != name+"_leg" {
				t.Errorf("with the %s foot lifted: %+v", name, f)
			}
			for _, d := range f.Differences {
				higher = higher || d.Measure == "height" && d.Size > 100
			}
		}
		if !higher {
			t.Errorf("the lifted %s foot was not found: %+v", name, r.Findings)
		}
	}
	// Both stand on their hands, one with bent legs. Feet in the air tell nothing
	// about the floor, so the hips are not said to be higher or lower.
	upside := func(bent float64) *motion.Motion {
		m := taken(30, 6, 3, func(t float64) figure {
			s := 20 * math.Sin(2*t)
			return figure{aside: [2]float64{170, 170}, hip: [2]float64{s, -s}, knee: [2]float64{bent, bent}}
		})
		for i := range m.Frames {
			low := math.Inf(1)
			for j := range m.Frames[i] {
				p := &m.Frames[i][j].Position
				p[0], p[2] = -p[0], -p[2]
				low = min(low, p[2])
			}
			for j := range m.Frames[i] {
				m.Frames[i][j].Position[2] -= low
			}
		}
		return m
	}
	for _, f := range compared(t, upside(5), upside(50)).Findings {
		for _, d := range f.Differences {
			if d.Joint == "hips" && d.Measure == "height" {
				t.Errorf("standing on their hands: %+v", f)
			}
		}
	}
}

func TestBendsOfNearlyStraightLimbs(t *testing.T) {
	// 30 degrees less at the bottom of a squat are found with a small limit. The
	// same between straight and slightly bent may be a leg measured a bit too short.
	knees := func(down, up float64) func(t float64) figure {
		return func(t float64) figure {
			s := between(t, 2, 2.5) - between(t, 4, 4.5)
			f := squat(t / 2)
			f.knee = [2]float64{up + (down-up)*s, up + (down-up)*s}
			f.hip = [2]float64{f.knee[0] / 2, f.knee[1] / 2}
			return f
		}
	}
	bends := func(teacher, learner func(float64) figure) *Difference {
		for _, f := range compared(t, taken(30, 6, 1, teacher), taken(30, 6, 2, learner)).Findings {
			for _, d := range f.Differences {
				if d.Measure == "bend" {
					return &d
				}
			}
		}
		return nil
	}
	if d := bends(knees(100, 10), knees(70, 10)); d == nil || d.Size > -25 || d.Size < -35 || d.Limit > 20 {
		t.Errorf("a shallower squat gave %+v", d)
	}
	if d := bends(knees(32, 5), knees(10, 5)); d != nil {
		t.Errorf("a leg that is hardly bent gave %+v", d)
	}
}

func TestOnlyOneOfThemDoesIt(t *testing.T) {
	wave := func(t float64) figure { return salute(squat(0), t, 0, 2.2) }
	other := func(t float64) figure { // something else that takes long
		f := squat(0)
		f.aside, f.lean = [2]float64{90 + 60*math.Sin(3*t), 90 - 60*math.Sin(2*t)}, 30*between(t, 0, 1)
		return f
	}
	plain := squats(4)
	for _, c := range []struct {
		name             string
		long, longer     float64
		teacher, learner func(float64) figure
		only             []Only // one frame of the side that lacks it may be 0
	}{
		{"left out", 11.2, 9, inserted(plain, 4.5, 2.2, wave), plain, []Only{{Teacher: [2]int{135, 201}, Learner: [2]int{135, 135}}}},
		{"added", 9, 11.2, plain, inserted(plain, 4.5, 2.2, wave), []Only{{Teacher: [2]int{135, 135}, Learner: [2]int{135, 201}}}},
		{"added for long", 9, 14.5, plain, inserted(plain, 4.5, 5.5, other), []Only{{Teacher: [2]int{135, 135}, Learner: [2]int{135, 300}}}},
		{"at the end", 11.2, 11.2, inserted(plain, 9, 2.2, wave), plain, []Only{{Teacher: [2]int{270, 336}, Learner: [2]int{270, 270}}}},
		{"at the beginning", 9, 11.2, plain, inserted(plain, 0, 2.2, wave), []Only{{Teacher: [2]int{0, 0}, Learner: [2]int{0, 66}}}},
		{"another end", 11.2, 11.2, inserted(plain, 9, 2.2, wave), inserted(plain, 9, 2.2, other), []Only{{Teacher: [2]int{270, 336}, Learner: [2]int{270, 270}}, {Teacher: [2]int{336, 336}, Learner: [2]int{270, 336}}}},
	} {
		teacher, learner := taken(30, c.long, 1, c.teacher), taken(30, c.longer, 2, c.learner)
		r := compared(t, teacher, learner)
		if len(r.Only) != len(c.only) || len(r.Findings)+len(r.Tempo) != 0 || slices.Contains(r.Notes, "nothing_larger") {
			t.Errorf("%s: only %v, findings %+v, tempo %v, notes %v", c.name, r.Only, r.Findings, r.Tempo, r.Notes)
			continue
		}
		for i, want := range c.only {
			got := r.Only[i]
			if !near(got.Teacher, want.Teacher[0], want.Teacher[1], 12) || !near(got.Learner, want.Learner[0], want.Learner[1], 12) {
				t.Errorf("%s: %v, want about %v", c.name, got, want)
			}
		}
	}
	// To stand still for longer is a wait, and to be recorded for longer nothing.
	r := compared(t, taken(30, 9, 1, plain), taken(30, 11, 2, inserted(plain, 4.5, 2, func(float64) figure { return squat(0) })))
	if len(r.Only) != 0 || len(r.Tempo) != 1 || r.Tempo[0].Wait < 1800 || r.Tempo[0].Wait > 2200 {
		t.Errorf("a pause gave %v and %v", r.Tempo, r.Only)
	}
	r = compared(t, taken(30, 9, 1, plain), taken(30, 13, 2, func(t float64) figure { return plain(t - 2) }))
	if len(r.Only) != 0 || len(r.Tempo) != 0 {
		t.Errorf("standing before and after gave %v and %v", r.Tempo, r.Only)
	}
}

func TestEvenlySlowerIsOnePace(t *testing.T) {
	plain := squats(4)
	for _, factor := range []float64{1.3, 1.5, 2, 2.5, 3, 4, 0.5, 0.4, 0.3} {
		seconds, want := 9.0, 100*(1/factor-1)
		at := plain
		if factor < 1 { // somebody who shows it slowly, and a learner at the usual speed
			seconds /= factor
			at = func(t float64) figure { return plain(t * factor) }
		}
		r := compared(t, taken(30, seconds, 1, at), taken(30, seconds*factor, 2, func(t float64) figure { return at(t / factor) }))
		if r.Pace == nil || math.Abs(float64(r.Pace.Percent)-want) > 0.05*(100+want)+1 || r.Pace.Limit < 1 || float64(r.Pace.Limit) > 10*max(1, 1/factor) {
			t.Errorf("%.1f times as long gave the pace %+v, want %.0f %%", factor, r.Pace, want)
		}
		if len(r.Findings)+len(r.Tempo)+len(r.Only) != 0 || slices.Contains(r.Notes, "nothing_larger") {
			t.Errorf("%.1f times as long gave %+v, %v, %v, %v", factor, r.Findings, r.Tempo, r.Only, r.Notes)
		}
		first, last := r.Matches[0], r.Matches[len(r.Matches)-1]
		if got := float64(last[1]-first[1]) / float64(last[0]-first[0]); math.Abs(got/factor-1) > 0.04 {
			t.Errorf("%.1f times as long was matched %.2f times as long", factor, got)
		}
	}
	// Twice as slow, and one squat slower still: that part is told against the pace.
	plain = squats(6)
	r := compared(t, taken(30, 13, 1, plain), taken(30, 27.6, 2, func(t float64) figure {
		if t < 9 {
			return plain(t / 2)
		}
		if t < 9+4*1.4 {
			return plain(4.5 + (t-9)/2.8)
		}
		return plain((t - 1.6) / 2)
	}))
	if r.Pace == nil || r.Pace.Percent > -45 || r.Pace.Percent < -55 || len(r.Tempo) != 1 || r.Tempo[0].Percent > -15 || r.Tempo[0].Percent < -40 || !near(r.Tempo[0].Teacher, 135, 195, 20) {
		t.Errorf("pace %+v and tempo %+v", r.Pace, r.Tempo)
	}
}

// hide makes joints missing or estimated from one frame to another.
func hide(m *motion.Motion, state motion.State, from, to int, joints ...int) *motion.Motion {
	out := *m
	out.Frames = slices.Clone(m.Frames)
	for i := from; i < min(to, len(out.Frames)); i++ {
		for _, j := range joints {
			if out.Frames[i][j].State = state; state == motion.Missing {
				out.Frames[i][j].Position = [3]float64{}
			}
		}
	}
	return &out
}

func TestSilenceIsExplained(t *testing.T) {
	const always = 1 << 20
	every := make([]int, motion.Joints)
	for j := range every {
		every[j] = j
	}
	arms := []int{motion.LeftElbow, motion.RightElbow, motion.LeftWrist, motion.RightWrist, motion.LeftHand, motion.RightHand}
	ends := []int{motion.Nose, motion.LeftHand, motion.RightHand, motion.LeftHeel, motion.RightHeel, motion.LeftToe, motion.RightToe}
	a, b := taken(30, 9, 1, squats(4)), taken(30, 9, 2, squats(4))
	for _, c := range []struct {
		name             string
		teacher, learner *motion.Motion
		want             string
	}{
		{"all of it was measured", a, b, "nothing_larger"},
		{"a detector without hands and feet", hide(a, motion.Missing, 0, always, ends...), hide(b, motion.Missing, 0, always, ends...), "nothing_larger ends_unseen"},
		{"no arms in one of them", hide(a, motion.Missing, 0, always, arms...), b, "nothing_larger joints_unseen ends_unseen"},
		{"one of them guessed throughout", hide(a, motion.Estimated, 0, always, every...), b, "little_compared body_unseen joints_unseen ends_unseen"},
		{"nobody there for a while", a, hide(b, motion.Missing, 70, 190, every...), "body_unseen"},
	} {
		r := compared(t, c.teacher, c.learner)
		if got := strings.Join(r.Notes, " "); got != c.want || len(r.Findings) != 0 {
			t.Errorf("%s: notes %q, want %q; findings %v", c.name, got, c.want, r.Findings)
		}
		if len(r.Limits) != 19 {
			t.Errorf("%s: %d joints in the list", c.name, len(r.Limits))
		}
	}
}

func TestLongerRecordingsHaveLargerLimits(t *testing.T) {
	limit := func(seconds float64) int {
		r := compared(t, taken(30, seconds, 1, squats(14)), taken(30, seconds, 2, squats(14)))
		return r.Limits[slices.IndexFunc(r.Limits, func(l Limit) bool { return l.Joint == "left_elbow" })].Height
	}
	if short, long := limit(7), limit(29); long < short*11/10 {
		t.Errorf("0.3 s in 29 s have to differ by %d mm, in 7 s by %d mm", long, short)
	}
}

func TestClaimsAndLengthsNobodyRecords(t *testing.T) {
	plain := taken(30, 5, 1, squats(2))
	for _, claim := range []int{hopeless + 1, 5000, 65535} {
		wild := *plain
		wild.ErrorMM = claim
		refused(t, "too_uncertain", plain, &wild)
		refused(t, "too_uncertain", &wild, plain)
	}
	refused(t, "over_a_minute", plain, taken(10, 179.9, 1, squats(80)))
}

// TestWhateverParsesIsAnswered throws figures about, takes them away and turns
// them around from one frame to the next, and compares what the parser accepts.
func TestWhateverParsesIsAnswered(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 14))
	wild := func(m *motion.Motion, often int) *motion.Motion {
		var at vec
		turn := 0.0
		for i := range m.Frames {
			if random.IntN(often) == 0 {
				at, turn = vec{60*random.Float64() - 30, 60*random.Float64() - 30, 20 * random.Float64()}, 7*random.Float64()
			}
			sin, cos := math.Sincos(turn)
			gone := random.IntN(3*often) == 0
			for j := range m.Frames[i] {
				s := &m.Frames[i][j]
				s.Position = vec(s.Position).turned(sin, cos).add(at)
				if gone || random.IntN(2*often) == 0 {
					*s = motion.Sample{}
				} else if random.IntN(often) == 0 {
					s.State = motion.Estimated
				}
			}
		}
		m.ErrorMM = random.IntN(hopeless + 1)
		data, err := m.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		if m, err = motion.ParseMotion(data); err != nil {
			t.Fatal(err)
		}
		return m
	}
	answered := 0
	for round := range 40 {
		often := 1 + round%10*random.IntN(30)
		rates := [2]float64{[]float64{10, 11.3, 30, 60, 239.9}[random.IntN(5)], []float64{10, 24, 30, 120, 240}[random.IntN(5)]}
		a, b := wild(taken(rates[0], 1.2+5*random.Float64(), uint64(round), squats(2)), often), wild(taken(rates[1], 1.2+5*random.Float64(), uint64(round+1), squats(2)), often)
		r, err := Movements(a, b)
		if err != nil {
			continue
		}
		answered++
		compared(t, a, b)
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
	if answered < 5 {
		t.Errorf("only %d were compared", answered)
	}
}

// TestCraftedFilesAreBounded measures the largest movements that are accepted:
// differences everywhere, holes everywhere, and every rate.
func TestCraftedFilesAreBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("takes some seconds")
	}
	busy := func(shift float64) func(t float64) figure {
		return func(t float64) figure {
			f := squat(t / 2)
			f.aside = [2]float64{60 + 50*math.Sin(1.1*t) + shift*45*math.Sin(4*t), 60 + 50*math.Sin(1.7*t+1) + shift*45*math.Sin(5*t)}
			f.knee[0] += shift * 35 * max(math.Sin(3*t), 0)
			return f
		}
	}
	random := rand.New(rand.NewPCG(4, 4))
	holes := func(m *motion.Motion) *motion.Motion {
		for i := range m.Frames {
			for j := range m.Frames[i] {
				if random.IntN(6) == 0 && j != motion.LeftHip && j != motion.RightHip {
					m.Frames[i][j] = motion.Sample{}
				}
			}
		}
		return m
	}
	for _, c := range []struct {
		name             string
		teacher, learner *motion.Motion
	}{
		{"many differences", taken(30, 59.9, 1, busy(0)), moved(taken(30, 59.9, 2, busy(1)), -3, vec{2, 2, 0})},
		{"many holes", holes(taken(30, 59.9, 1, busy(0))), holes(taken(30, 59.9, 2, busy(1)))},
		{"240 poses a second", taken(240, 7.4, 1, busy(0)), taken(10, 59.9, 2, busy(1))},
		{"twice something else", taken(30, 59.9, 1, busy(0)), taken(30, 59.9, 2, func(t float64) figure { return busy(0)(4 * t) })},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		r, err := Movements(c.teacher, c.learner)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Logf("%s: %v", c.name, err)
			r = &Result{}
		}
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.2f s, %d MB in all, %d bytes, %d findings", c.name, took.Seconds(), (after.TotalAlloc-before.TotalAlloc)>>20, len(data), len(r.Findings))
		if len(data) > 200<<10 || took > 60*time.Second || (after.TotalAlloc-before.TotalAlloc)>>20 > 400 {
			t.Errorf("%s: too much for a small device", c.name)
		}
	}
}
