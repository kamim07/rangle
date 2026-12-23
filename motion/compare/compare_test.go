package compare

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

var update = flag.Bool("compare.update", false, "renew testdata/motion/compare-reasons.json")

// performed is an artificial athlete as it would be measured without any error.
func performed(move motiontest.Move, stature float64, seconds float64, when func(t float64) float64) *motion.Motion {
	a := motiontest.NewAthlete(move, stature, 3)
	m := &motion.Motion{FrameRate: 30, Cameras: 3, ErrorMM: 30, MeasuredPercent: 100}
	for i := 0; float64(i) <= seconds*m.FrameRate; i++ {
		var p motion.Pose
		for j, at := range a.At(when(float64(i) / m.FrameRate)) {
			p[j] = motion.Sample{Position: at, State: motion.Measured}
		}
		m.Frames = append(m.Frames, p)
	}
	return m
}

func plain(t float64) float64 { return t }

func compared(t *testing.T, teacher, learner *motion.Motion) *Result {
	t.Helper()
	r, err := Movements(teacher, learner)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range r.Matches {
		if m[0] >= len(teacher.Frames) || m[1] >= len(learner.Frames) || i > 0 && (m[0] < r.Matches[i-1][0] || m[1] < r.Matches[i-1][1]) {
			t.Fatalf("matches do not rise at %d: %v", i, r.Matches[max(i-1, 0):i+1])
		}
	}
	if len(r.Turns) != len(r.Matches) {
		t.Fatalf("%d turns for %d matches", len(r.Turns), len(r.Matches))
	}
	for _, o := range r.Only {
		// One of them does it, the other one stays unless nobody knows where it is, and a
		// page can go there.
		if o.About == 0 && (o.Teacher[0] < o.Teacher[1]) == (o.Learner[0] < o.Learner[1]) || !slices.Contains(r.Matches, [2]int{o.Teacher[0], o.Learner[0]}) || !slices.Contains(r.Matches, [2]int{o.Teacher[1], o.Learner[1]}) {
			t.Fatalf("nobody can show %+v", o)
		}
	}
	return r
}

// silent expects that nothing is claimed and that this is said.
func silent(t *testing.T, r *Result) {
	t.Helper()
	if len(r.Findings) != 0 || len(r.Tempo) != 0 || !slices.Contains(r.Notes, "nothing_larger") {
		t.Errorf("findings %v, tempo %v, notes %v", r.Findings, r.Tempo, r.Notes)
	}
}

// moved puts a movement elsewhere in the room, facing elsewhere.
func moved(m *motion.Motion, turn float64, shift vec) *motion.Motion {
	sin, cos := math.Sincos(turn)
	out := *m
	out.Frames = slices.Clone(m.Frames)
	for i := range out.Frames {
		for j := range out.Frames[i] {
			p := &out.Frames[i][j]
			p.Position = vec(p.Position).turned(sin, cos).add(shift)
		}
	}
	return &out
}

func TestSameMovementShowsNothing(t *testing.T) {
	for _, move := range motiontest.Moves {
		m := performed(move, 1.6, 4, plain)
		silent(t, compared(t, m, m))
		// Neither the place, nor the heading, nor the height of the floor matter.
		silent(t, compared(t, m, moved(m, 2, vec{1.5, -0.7, 0.04})))
	}
}

func TestSizeIsNoDifference(t *testing.T) {
	// The same athlete, once as tall as a child. Steps grow with the legs.
	tall := performed(motiontest.Throw, 1.9, 4, plain)
	small := *tall
	small.Frames = slices.Clone(tall.Frames)
	for i := range small.Frames {
		for j := range small.Frames[i] {
			p := &small.Frames[i][j].Position
			*p = vec(*p).mul(1.2 / 1.9)
		}
	}
	silent(t, compared(t, &small, tall))
	silent(t, compared(t, small.OnStandardBody(), tall))
}

func TestSecondsBeforeAndAfterDoNotMatter(t *testing.T) {
	// The learner stands about for two seconds before and after.
	teacher := performed(motiontest.Throw, 1.6, 3, plain)
	learner := performed(motiontest.Throw, 1.6, 7, func(t float64) float64 { return min(max(t-2, 0), 3) })
	r := compared(t, teacher, learner)
	if len(r.Findings) != 0 {
		t.Error(r.Findings)
	}
	for _, m := range r.Matches {
		if m[0] > 25 && m[0] < 80 && max(m[1]-m[0]-60, m[0]+60-m[1]) > 1 {
			t.Errorf("frame %d was matched with %d, want %d", m[0], m[1], m[0]+60)
		}
	}
}

func TestTempoOfAPart(t *testing.T) {
	teacher := performed(motiontest.Run, 1.6, 6, plain)
	learner := slowed(teacher, 2, 4, 1.3)
	r := compared(t, teacher, learner)
	if len(r.Findings) != 0 || len(r.Tempo) != 1 {
		t.Fatalf("findings %v, tempo %v", r.Findings, r.Tempo)
	}
	part := r.Tempo[0]
	if part.Percent > -15 || part.Percent < -30 || max(part.Teacher[0]-60, 60-part.Teacher[0], part.Teacher[1]-120, 120-part.Teacher[1]) > 15 {
		t.Errorf("%+v, want about 23 %% slower from frame 60 to 120", part)
	}
}

func TestWaitsAreNoDifference(t *testing.T) {
	m := performed(motiontest.Run, 1.6, 6, plain)
	pause := *m
	pause.Frames = slices.Clone(m.Frames[:80])
	for range 30 {
		pause.Frames = append(pause.Frames, m.Frames[80])
	}
	pause.Frames = append(pause.Frames, m.Frames[80:]...)
	for _, c := range []struct {
		teacher, learner *motion.Motion
		longer           int
	}{{m, &pause, 1000}, {&pause, m, -1000}} {
		r := compared(t, c.teacher, c.learner)
		if len(r.Findings) != 0 || len(r.Tempo) != 1 || max(r.Tempo[0].Wait-c.longer, c.longer-r.Tempo[0].Wait) > 100 {
			t.Fatalf("findings %v, tempo %v", r.Findings, r.Tempo)
		}
		if at := r.Tempo[0].Teacher[0]; at < 75 || at > 85 {
			t.Errorf("the wait was found at %d, want 80", at)
		}
		last := r.Matches[len(r.Matches)-1]
		if gap := last[1] - last[0]; max(gap-c.longer*3/100, c.longer*3/100-gap) > 2 {
			t.Errorf("the last match is %v", last)
		}
	}
}

func TestKnownChangesAreNamed(t *testing.T) {
	teacher := performed(motiontest.Throw, 1.6, 4, plain).OnStandardBody()
	find := func(r *Result, limb, joint, measure string) *Difference {
		for _, f := range r.Findings {
			for _, d := range f.Differences {
				if f.Limb == limb && d.Joint == joint && d.Measure == measure {
					return &d
				}
			}
		}
		return nil
	}
	r := compared(t, teacher, change(teacher, 1.6, 2.2, lower(1, 0.2)))
	if d := find(r, "right_arm", "right_elbow", "height"); d == nil || d.Size > -150 || d.Limit > 200 {
		t.Errorf("a lower elbow gave %+v", r.Findings)
	}
	r = compared(t, teacher, change(teacher, 1.4, 1.9, straighten(0, 40)))
	if d := find(r, "left_leg", "left_toe", "height"); d == nil || d.Size < 100 {
		t.Errorf("a straighter knee gave %+v", r.Findings)
	}
	for _, f := range r.Findings {
		if f.Limb != "left_leg" {
			t.Errorf("a change of one leg was also seen in %v", f)
		}
	}
	// The hand reaches further to its own side; Out does not depend on the side.
	for side, name := range []string{"left", "right"} {
		aside := change(teacher, 0.5, 2, func(p *motion.Pose, share float64) {
			across := vec(p[motion.LeftHip+side].Position).sub(vec(p[motion.RightHip-side].Position))
			at := &p[motion.LeftHand+side].Position
			*at = vec(*at).add(across.mul(share * 0.4 / across.norm()))
		})
		r := &Result{}
		a, b := newPerson(teacher), newPerson(aside)
		found := refine(a, b, align(a, b, 1))
		var events []event
		for _, s := range differences(found) {
			events = append(events, s.events(1/a.rate, 1)...)
		}
		r.Findings = grouped(events, found, b.rate)
		if d := find(r, name+"_arm", name+"_hand", "place"); d == nil || d.Out < 300 {
			t.Errorf("a hand further out gave %+v", r.Findings)
		}
	}
}

func TestTheBodyAsAWhole(t *testing.T) {
	teacher := performed(motiontest.Throw, 1.6, 4, plain).OnStandardBody()
	whole := func(alter func(p, middle vec, share float64) vec) *motion.Motion {
		return change(teacher, 1, 2.2, func(p *motion.Pose, share float64) {
			middle := vec(p[motion.LeftHip].Position).add(p[motion.RightHip].Position).mul(0.5)
			for j := range p {
				p[j].Position = alter(p[j].Position, middle, share)
			}
		})
	}
	for _, c := range []struct {
		measure string
		learner *motion.Motion
		right   func(d Difference) bool
	}{
		{"turn", whole(func(p, middle vec, share float64) vec {
			sin, cos := math.Sincos(share) // 57 degrees to the left
			return p.sub(middle).turned(sin, cos).add(middle)
		}), func(d Difference) bool { return d.Size > 50 && d.Size < 65 }},
		{"place", whole(func(p, _ vec, share float64) vec { return p.add(vec{0.4 * share}) }), func(d Difference) bool { return d.Forward > 300 && d.Size < 450 }},
		{"height", whole(func(p, middle vec, share float64) vec {
			// Down into the knees: the feet stay, everything else sinks with the hips.
			return p.sub(vec{0, 0, 0.2 * share * min(max(p[2]-0.1, 0)/(middle[2]-0.1), 1)})
		}), func(d Difference) bool { return d.Size < -150 && d.Size > -250 }},
	} {
		r := compared(t, teacher, c.learner)
		if !slices.ContainsFunc(r.Findings, func(f Finding) bool {
			return f.Limb == "body" && slices.ContainsFunc(f.Differences, func(d Difference) bool { return d.Joint == "hips" && d.Measure == c.measure && c.right(d) })
		}) {
			t.Errorf("%s: %+v", c.measure, r.Findings)
		}
		for _, f := range r.Findings {
			if c.measure != "height" && f.Limb != "body" {
				t.Errorf("a different %s of the body was also seen in %v", c.measure, f)
			}
		}
	}
}

func TestUnseenJointsAreNotReported(t *testing.T) {
	teacher := performed(motiontest.Throw, 1.6, 4, plain).OnStandardBody()
	for _, state := range []motion.State{motion.Missing, motion.Estimated} {
		learner := change(teacher, 1.6, 2.2, lower(1, 0.2))
		for i := range learner.Frames {
			for _, j := range []int{motion.RightElbow, motion.RightWrist, motion.RightHand} {
				learner.Frames[i][j].State = state
				if state == motion.Missing {
					learner.Frames[i][j].Position = [3]float64{}
				}
			}
		}
		r := compared(t, teacher, learner)
		if len(r.Findings) != 0 || !slices.Contains(r.Notes, "joints_unseen") {
			t.Errorf("findings %v, notes %v", r.Findings, r.Notes)
		}
		for _, l := range r.Limits {
			if unseen := l.Joint == "right_elbow" || l.Joint == "right_wrist" || l.Joint == "right_hand"; unseen != (l.Percent == 0) || unseen != (l.Height == 0) {
				t.Errorf("%+v", l)
			}
		}
	}
}

func TestLargerErrorsHideMore(t *testing.T) {
	teacher := performed(motiontest.Throw, 1.6, 4, plain).OnStandardBody()
	learner := change(teacher, 1.6, 2.2, lower(1, 0.2))
	limit := func() int {
		r := compared(t, teacher, learner)
		if len(r.Findings) == 0 {
			return 0
		}
		return r.Findings[0].Differences[0].Limit
	}
	good := limit()
	learner.ErrorMM = 90
	if poor := limit(); good == 0 || poor < good*14/10 {
		t.Errorf("0.2 m were found above a limit of %d mm, with one poor recording of %d mm", good, poor)
	}
	teacher.ErrorMM = 90
	if poor := limit(); poor != 0 {
		t.Errorf("two poor recordings tell 0.2 m, with a limit of %d mm", poor)
	}
}

func refused(t *testing.T, reason string, teacher, learner *motion.Motion) {
	t.Helper()
	_, err := Movements(teacher, learner)
	var p *motion.Problem
	if !errors.As(err, &p) || p.Reason != reason || p.Code != Reasons[reason].Code || p.Message == "" {
		t.Errorf("%v, want %s", err, reason)
	}
}

func TestWhatCannotBeComparedIsRefused(t *testing.T) {
	throw, wheel := performed(motiontest.Throw, 1.6, 4, plain), performed(motiontest.Cartwheel, 1.6, 4, plain)
	refused(t, "other_movement", throw, wheel)
	refused(t, "other_movement", wheel, throw)
	refused(t, "too_short", throw, performed(motiontest.Throw, 1.6, 0.8, plain))
	// Thrown with the other arm.
	mirror := *throw
	mirror.Frames = make([]motion.Pose, len(throw.Frames))
	for i := range throw.Frames {
		for j, s := range throw.Frames[i] {
			s.Position[1] = -s.Position[1]
			if j >= motion.LeftShoulder {
				j ^= 1
			}
			mirror.Frames[i][j] = s
		}
	}
	refused(t, "mirrored", throw, &mirror)
	empty := *throw
	empty.Frames = make([]motion.Pose, len(throw.Frames))
	refused(t, "other_movement", throw, &empty)
}

func TestResultIsSmall(t *testing.T) {
	// The longest movement a file can hold, with something to say about it.
	teacher := performed(motiontest.Run, 1.6, 59.9, plain).OnStandardBody()
	r := compared(t, teacher, change(slowed(teacher, 20, 30, 0.8), 40, 45, lower(0, 0.2)))
	data, err := json.Marshal(r)
	if err != nil || len(data) > 40<<10 {
		t.Errorf("%d bytes: %v", len(data), err)
	}
	if strings.Contains(string(data), "null") {
		t.Error("an empty list must not be null")
	}
}

func TestReasonsAreShared(t *testing.T) {
	for reason, w := range Reasons {
		if _, taken := motion.Reasons[reason]; taken || w.Japanese == "" || w.English == "" {
			t.Errorf("%s has no words or means something else for the solver", reason)
		}
	}
	var want bytes.Buffer
	e := json.NewEncoder(&want)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(Reasons); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join("..", "..", "testdata", "motion", "compare-reasons.json")
	if *update {
		if err := os.WriteFile(file, want.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want.Bytes()) {
		t.Errorf("compare-reasons.json differs from Reasons, run with -compare.update: %v", err)
	}
}

func TestStrangeRecordingsStayWhole(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 1))
	compares := 0
	for round := range 60 {
		var both [2]*motion.Motion
		for i := range both {
			m := performed(motiontest.Moves[round%4], 1.7, 1+4*random.Float64(), func(t float64) float64 { return t * (0.7 + 0.6*random.Float64()*0.1) })
			m.FrameRate, m.ErrorMM = []float64{10, 30, 60, 120, 240}[random.IntN(5)], random.IntN(hopeless+1)
			if m.Duration() < 1 {
				m.FrameRate = 10
			}
			for range random.IntN(12) { // joints and whole bodies get lost for a while
				from, long, joint := random.IntN(len(m.Frames)), random.IntN(40), random.IntN(motion.Joints+4)
				state := motion.State(random.IntN(2))
				for k := from; k < min(from+long, len(m.Frames)); k++ {
					for j := range m.Frames[k] {
						if j == joint || joint >= motion.Joints {
							if m.Frames[k][j].State = state; state == motion.Missing {
								m.Frames[k][j].Position = [3]float64{}
							}
						}
					}
				}
			}
			both[i] = m
		}
		r, err := Movements(both[0], both[1])
		if err != nil {
			var p *motion.Problem
			if !errors.As(err, &p) {
				t.Fatal(err)
			}
			continue
		}
		compares++
		compared(t, both[0], both[1])
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
		for _, f := range r.Findings {
			for _, d := range f.Differences {
				if max(d.Size, -d.Size) < d.Limit-1 || d.Limit <= 0 || f.Teacher[0] > f.Teacher[1] || f.Learner[0] > f.Learner[1] || f.At[0] < f.Teacher[0] || f.At[0] > f.Teacher[1] {
					t.Fatalf("%+v", f)
				}
			}
		}
	}
	if compares < 10 {
		t.Errorf("only %d of the recordings were compared", compares)
	}
}
