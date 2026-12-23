package compare

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
)

// These tests set the limits and check them. They need the movements that
// scripts/check-motion-compare.py makes, in the folders short, long, mirror and
// clocks. The third dancer of every genre is kept aside: their recordings were not
// used to set the numbers in differ.go.
var folder = flag.String("compare.dancers", "", "folder with movements of real dancers")

type take struct {
	name                              string
	genre, kind, dancer, music, dance string
	made                              map[string]*motion.Motion
}

func (k *take) heldOut() bool {
	n := 0
	fmt.Sscanf(k.dancer, "d%d", &n)
	return n%3 == 0
}

func takes(t *testing.T, kind string) []take {
	if *folder == "" {
		t.Skip("needs -compare.dancers")
	}
	files, err := filepath.Glob(filepath.Join(*folder, kind, "*.rgm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("there are no movements in", kind)
	}
	var out []take
	for _, file := range files {
		base := strings.TrimSuffix(filepath.Base(file), ".rgm")
		cut := strings.LastIndex(base, "-")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m, err := motion.Parse(data)
		if err != nil {
			t.Log(file, err)
			continue
		}
		if len(out) == 0 || out[len(out)-1].name != base[:cut] {
			f := strings.Split(base[:cut], "_")
			out = append(out, take{name: base[:cut], genre: f[0], kind: f[1], dancer: f[3], music: f[4], dance: f[5], made: map[string]*motion.Motion{}})
		}
		out[len(out)-1].made[base[cut+1:]] = m
	}
	return out
}

// twin is one performance as two sets of cameras saw it that have none in common,
// so that every difference in it is an error.
type twin struct {
	*take
	layouts string // of the teacher and the learner, such as 137/248
	way     string // how it was filmed, such as "3 and 2 phones"
	x, y    *motion.Motion
}

// twins of one folder. In the last two, one of them at least is of the new kind.
func twins(t *testing.T, kind string) []twin {
	all := takes(t, kind)
	if kind == "clocks" { // the same performances with clocks that were known
		known := map[string]map[string]*motion.Motion{}
		for _, k := range takes(t, "short") {
			known[k.name] = k.made
		}
		for _, k := range all {
			for _, layout := range []string{"137", "248", "13", "28"} {
				if m := known[k.name][layout]; m != nil {
					k.made[layout] = m
				}
			}
		}
	}
	filmed := func(layout string) string {
		switch layout[0] {
		case 'm':
			return "a mirror"
		case 'f':
			return fmt.Sprintf("%d free phones", len(layout)-1)
		}
		return fmt.Sprintf("%d phones", len(layout))
	}
	var out []twin
	for i := range all {
		k := &all[i]
		layouts := slices.Sorted(maps.Keys(k.made))
		for i, p := range layouts {
			for _, q := range layouts[i+1:] {
				if p == "reference" || q == "reference" || strings.ContainsAny(p, strings.TrimLeft(q, "mf")) ||
					(kind == "mirror" || kind == "clocks") && !strings.ContainsAny(p[:1]+q[:1], "mf") {
					continue
				}
				out = append(out, twin{k, p + "/" + q, filmed(p) + ", " + filmed(q), k.made[p], k.made[q]})
			}
		}
	}
	return out
}

func quantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return math.NaN()
	}
	v = slices.Sorted(slices.Values(v))
	return v[min(int(q*float64(len(v))), len(v)-1)]
}

// part is a joint without its side.
func part(joint string) string {
	return strings.TrimPrefix(strings.TrimPrefix(joint, "left_"), "right_")
}

// TestDancersLimits prints what the numbers in differ.go are made from: how large
// the largest error in a comparison is, in units of a limit of one, and by how
// much longer recordings and other ways of filming enlarge it.
func TestDancersLimits(t *testing.T) {
	type row struct {
		seconds, claim, tempo, worst float64
		largest                      map[string]float64
	}
	var usual []row
	for _, kind := range []string{"short", "long", "mirror", "clocks"} {
		t.Run(kind, func(t *testing.T) {
			ways := map[string][]row{}
			for _, k := range twins(t, kind) {
				if k.heldOut() {
					continue
				}
				a, b := newPerson(k.x), newPerson(k.y)
				rough, err := pathOf(a, b)
				if err != nil {
					continue
				}
				found, dt := refine(a, b, rough), 1/a.rate
				all := differences(found)
				one := row{seconds: float64(len(found)) * dt, claim: math.Sqrt((a.error*a.error + b.error*b.error) / 2), largest: map[string]float64{}}
				for _, s := range all {
					for _, seconds := range windows {
						s.least = 0
						one.worst = max(one.worst, slices.Max(s.judge(s.known, seconds, dt, strictness(a, b, found, rough.tempo)).ratio))
						single := s
						single.limit = 1
						key := part(s.joint) + " " + s.measure
						one.largest[key] = max(one.largest[key], slices.Max(single.judge(s.known, seconds, dt, 1).ratio))
					}
				}
				for _, seconds := range paces {
					half := halfOf(seconds, dt)
					for i := 2 * half; i < len(found); i++ {
						p, q := &found[i-2*half], &found[i]
						passed := q.at - p.at
						one.tempo = max(one.tempo, math.Abs(passed/(q.time-p.time)-1)*passed/math.Sqrt(p.doubt+q.doubt))
					}
				}
				for _, way := range []string{"all", k.way} {
					ways[way] = append(ways[way], one)
				}
			}
			for _, way := range slices.Sorted(maps.Keys(ways)) {
				rows := ways[way]
				slices.SortFunc(rows, func(a, b row) int { return cmp.Compare(a.seconds, b.seconds) })
				for third := range 3 {
					some := rows[third*len(rows)/3 : (third+1)*len(rows)/3]
					var worst, tempo, claim []float64
					over, seconds := 0, 0.0
					for _, r := range some {
						worst, tempo, claim = append(worst, r.worst), append(tempo, r.tempo), append(claim, r.claim*1000)
						if seconds += r.seconds; r.worst > 1 {
							over++
						}
					}
					if len(some) > 0 {
						t.Logf("%-30s %3d of %4.1f s, claimed error %.0f mm: above a limit in %4.1f %%; 5 %% would be above limits %.2f times as large; instants off by %.1f expected errors in 5 %%",
							way, len(some), seconds/float64(len(some)), quantile(claim, .5), 100*float64(over)/float64(len(some)), quantile(worst, .95), quantile(tempo, .95))
					}
				}
			}
			if kind == "short" {
				usual = ways["all"]
			}
		})
	}
	column := func(key string) []float64 {
		var out []float64
		for _, r := range usual {
			out = append(out, r.largest[key])
		}
		return out
	}
	if len(usual) == 0 {
		return
	}
	for _, key := range slices.Sorted(maps.Keys(usual[0].largest)) {
		if v := column(key); quantile(v, 0.9) > 0 && !strings.HasPrefix(key, "head") && !strings.HasPrefix(key, "nose") { // hardly ever measured by these detectors
			t.Logf("%-16s 50 %% %.3f  90 %% %.3f  95 %% %.3f  98 %% %.3f  99 %% %.3f", key, quantile(v, .5), quantile(v, .9), quantile(v, .95), quantile(v, .98), quantile(v, .99))
		}
	}
}

// anything tells whether a comparison says of two movements that they differ.
func (r *Result) anything() bool {
	return len(r.Findings)+len(r.Tempo)+len(r.Only) > 0 || r.Pace != nil
}

// untrue leaves out what is said rightly: of phones that were started and stopped
// by hand, one set really has seconds at an end that the other one has not.
func (k *twin) untrue(r *Result) *Result {
	out := *r
	near := func(frame int, m *motion.Motion) bool {
		return float64(min(frame, len(m.Frames)-1-frame)) <= 0.4*m.FrameRate
	}
	out.Only = slices.DeleteFunc(slices.Clone(r.Only), func(o Only) bool {
		return o.Learner[0] == o.Learner[1] && near(o.Learner[0], k.y) || o.Teacher[0] == o.Teacher[1] && near(o.Teacher[0], k.x)
	})
	return &out
}

// TestDancersFalse counts how often a difference is shown where there is none.
func TestDancersFalse(t *testing.T) {
	type tally struct {
		n, refused, any, findings, tempo, only, silent, unclear int
		seconds                                                 float64
		size                                                    map[string]int
		seen                                                    map[string]float64 // percent, summed
	}
	for _, kind := range []string{"short", "long", "mirror", "clocks"} {
		for _, set := range []string{"calibration", "heldout"} {
			t.Run(kind+"/"+set, func(t *testing.T) {
				count, people := map[string]*tally{}, map[string]*tally{}
				of := func(m map[string]*tally, key string) *tally {
					if m[key] == nil {
						m[key] = &tally{size: map[string]int{}, seen: map[string]float64{}}
					}
					return m[key]
				}
				for _, k := range twins(t, kind) {
					if k.heldOut() != (set == "heldout") {
						continue
					}
					r, err := Movements(k.x, k.y)
					if err == nil {
						r = k.untrue(r)
					}
					for _, c := range []*tally{of(count, "all"), of(count, k.way), of(people, k.dancer)} {
						if c.n++; err != nil {
							c.refused++
							continue
						}
						c.seconds += float64(len(r.Matches)) / k.x.FrameRate
						c.findings += len(r.Findings)
						for _, part := range []struct {
							n  *int
							so bool
						}{{&c.any, r.anything()}, {&c.tempo, len(r.Tempo) > 0 || r.Pace != nil}, {&c.only, len(r.Only) > 0},
							{&c.silent, slices.Contains(r.Notes, "little_compared")}, {&c.unclear, slices.Contains(r.Notes, "part_only")}} {
							if part.so {
								*part.n++
							}
						}
						for _, l := range r.Limits {
							share := 0.5 // of two sides
							if l.Joint == "hips" {
								share = 1
							}
							c.seen[part(l.Joint)] += float64(l.Percent) * share
						}
						for _, f := range r.Findings {
							for _, d := range f.Differences {
								c.size[part(d.Joint)+" "+d.Measure]++
							}
						}
					}
					if err == nil && r.anything() {
						t.Log("  ", k.name, k.layouts, r.Findings, r.Pace, r.Tempo, r.Only)
					}
				}
				for _, key := range slices.Sorted(maps.Keys(count)) {
					c := count[key]
					good := float64(max(c.n-c.refused, 1))
					t.Logf("%-30s %4d comparisons of %.1f s, %2d refused, %3d show something (%.1f %%): %2d in tempo, %d something only one does, %d findings; %d (%.0f %%) say that little was compared, %d that a part was not; %v",
						key, c.n, c.seconds/good, c.refused, c.any, 100*float64(c.any)/good, c.tempo, c.only, c.findings, c.silent, 100*float64(c.silent)/good, c.unclear, c.size)
					line := ""
					for _, joint := range []string{"shoulder", "elbow", "wrist", "hips", "knee", "ankle"} {
						line += fmt.Sprintf("  %s %.0f %%", joint, c.seen[joint]/good)
					}
					t.Logf("%30s compared moments:%s", "", line)
				}
				// Recordings of one dancer are alike, so people are drawn, not comparisons.
				random, names := rand.New(rand.NewPCG(1, 2)), slices.Sorted(maps.Keys(people))
				var shares []float64
				for range 4000 {
					any, n := 0, 0
					for range names {
						c := people[names[random.IntN(len(names))]]
						any, n = any+c.any, n+c.n-c.refused
					}
					shares = append(shares, 100*float64(any)/float64(max(n, 1)))
				}
				t.Logf("with other dancers 95 %% of the shares are between %.1f and %.1f %%", quantile(shares, .025), quantile(shares, .975))
			})
		}
	}
}

// change alters the learner between two times, fully in between and fading in
// and out within a tenth of a second.
func change(m *motion.Motion, from, to float64, alter func(pose *motion.Pose, share float64)) *motion.Motion {
	const fade = 0.1
	out := *m
	out.Frames = slices.Clone(m.Frames)
	for i := range out.Frames {
		at := float64(i) / m.FrameRate
		if share := min((at-from)/fade+1, (to-at)/fade+1, 1); share > 0 {
			alter(&out.Frames[i], share)
		}
	}
	return &out
}

// lower brings an elbow down by turning the upper arm; forearm and hand follow.
func lower(side int, by float64) func(*motion.Pose, float64) {
	return func(p *motion.Pose, share float64) {
		shoulder, elbow := vec(p[motion.LeftShoulder+side].Position), vec(p[motion.LeftElbow+side].Position)
		arm := elbow.sub(shoulder)
		long, flat := arm.norm(), math.Hypot(arm[0], arm[1])
		z := max(arm[2]-by*share, -0.999*long)
		wide := math.Sqrt(long*long-z*z) / max(flat, 1e-6)
		move := vec{arm[0] * wide, arm[1] * wide, z}.sub(arm)
		for _, j := range []int{motion.LeftElbow, motion.LeftWrist, motion.LeftHand} {
			p[j+side].Position = vec(p[j+side].Position).add(move)
		}
	}
}

// straighten takes degrees off the bend of a knee by turning the lower leg.
func straighten(side int, by float64) func(*motion.Pose, float64) {
	return func(p *motion.Pose, share float64) {
		hip, knee, ankle := vec(p[motion.LeftHip+side].Position), vec(p[motion.LeftKnee+side].Position), vec(p[motion.LeftAnkle+side].Position)
		u, v := knee.sub(hip), ankle.sub(knee)
		axis := vec{v[1]*u[2] - v[2]*u[1], v[2]*u[0] - v[0]*u[2], v[0]*u[1] - v[1]*u[0]}
		if axis.norm() < 1e-6 {
			return
		}
		axis = axis.mul(1 / axis.norm())
		sin, cos := math.Sincos(by * share * math.Pi / 180)
		for _, j := range []int{motion.LeftAnkle, motion.LeftHeel, motion.LeftToe} {
			w := vec(p[j+side].Position).sub(knee)
			cross := vec{axis[1]*w[2] - axis[2]*w[1], axis[2]*w[0] - axis[0]*w[2], axis[0]*w[1] - axis[1]*w[0]}
			p[j+side].Position = knee.add(w.mul(cos)).add(cross.mul(sin)).add(axis.mul(axis.dot(w) * (1 - cos)))
		}
	}
}

// eachJoint alters every joint, given the middle of the hips.
func eachJoint(alter func(p, hips vec, share float64) vec) func(*motion.Pose, float64) {
	return func(p *motion.Pose, share float64) {
		hips := vec(p[motion.LeftHip].Position).add(p[motion.RightHip].Position).mul(0.5)
		for j := range p {
			if p[j].State != motion.Missing {
				p[j].Position = alter(p[j].Position, hips, share)
			}
		}
	}
}

// sink takes the body down into the knees: the feet stay where they are.
func sink(by float64) func(*motion.Pose, float64) {
	return eachJoint(func(p, hips vec, share float64) vec {
		return p.sub(vec{0, 0, by * share * min(max(p[2]-0.1, 0)/max(hips[2]-0.1, 0.1), 1)})
	})
}

// twist turns the whole body to its left.
func twist(degrees float64) func(*motion.Pose, float64) {
	return eachJoint(func(p, hips vec, share float64) vec {
		sin, cos := math.Sincos(degrees * share * math.Pi / 180)
		return p.sub(hips).turned(sin, cos).add(hips)
	})
}

// slowed plays a part of a movement slower.
func slowed(m *motion.Motion, from, to, factor float64) *motion.Motion {
	out := *m
	out.Frames = nil
	extra := (to - from) * (factor - 1)
	for i := 0; ; i++ {
		at := float64(i) / m.FrameRate
		if at > m.Duration()+extra {
			return &out
		}
		if at > from+(to-from)*factor {
			at -= extra
		} else if at > from {
			at = from + (at-from)/factor
		}
		k := min(int(at*m.FrameRate), len(m.Frames)-2)
		u := at*m.FrameRate - float64(k)
		var f motion.Pose
		for j := range f {
			p, q := m.Frames[k][j], m.Frames[k+1][j]
			if f[j].State = min(p.State, q.State); f[j].State != motion.Missing {
				f[j].Position = vec(p.Position).mul(1 - u).add(vec(q.Position).mul(u))
			}
		}
		out.Frames = append(out.Frames, f)
	}
}

// TestDancersPower puts known changes into the movement of a learner that is
// otherwise the same performance, and counts how often they are found: in the
// right limb, at the right time and to the right side. Half of the trials are at
// a moment at which both saw the joint, the other half at any moment, as nobody
// chooses when to be seen.
func TestDancersPower(t *testing.T) {
	for _, kind := range []string{"short", "long", "mirror", "clocks"} {
		t.Run(kind, func(t *testing.T) { power(t, kind) })
	}
}

func power(t *testing.T, kind string) {
	random := rand.New(rand.NewPCG(5, 6))
	type trial struct{ right, n, unseen int }
	type way struct{ what, filmed string }
	count := map[way]*[2]trial{}
	tried := func(w way) *[2]trial {
		if count[w] == nil {
			count[w] = &[2]trial{}
		}
		return count[w]
	}
	alike := []string{"137/248", "13/28", "f137/f248", "f13/f28"} // both filmed in the same way, or by a mirror
	for _, k := range twins(t, kind) {
		if !k.heldOut() || kind != "mirror" && !slices.Contains(alike, k.layouts) {
			continue
		}
		a, b := newPerson(k.x), newPerson(k.y)
		rough, err := pathOf(a, b)
		if err != nil {
			continue
		}
		matched := refine(a, b, rough)
		try := func(what, limb string, joint int, lasting float64, able func(p *pose) bool, alter func(*motion.Pose, float64), right func(d Difference) bool) {
			frames := int(lasting * a.rate)
			for any := range 2 {
				// A moment at which the change is possible.
				var starts []int
				for i := 10; i+frames+10 < len(matched); i++ {
					ok := true
					for k := i; k <= i+frames && ok; k++ {
						ok = able(&matched[k].b) && (any == 1 || both(&matched[k].a, &matched[k].b, joint))
					}
					if ok {
						starts = append(starts, i)
					}
				}
				c := &tried(way{fmt.Sprintf("%s for %.1f s", what, lasting), k.way})[any]
				if len(starts) == 0 {
					c.unseen++
					continue
				}
				i := starts[random.IntN(len(starts))]
				r, err := Movements(k.x, change(k.y, matched[i].time, matched[i+frames].time, alter))
				if c.n++; err != nil {
					continue
				}
				if slices.ContainsFunc(r.Findings, func(f Finding) bool {
					return f.Limb == limb && f.Teacher[0] <= matched[i+frames].frame && f.Teacher[1] >= matched[i].frame && slices.ContainsFunc(f.Differences, right)
				}) {
					c.right++
				}
			}
		}
		for _, lasting := range []float64{0.3, 1} {
			side := random.IntN(2)
			name := [2]string{"left", "right"}[side]
			for _, by := range []float64{0.05, 0.1, 0.15, 0.2} {
				try(fmt.Sprintf("elbow %2.0f cm lower", by*100), name+"_arm", motion.LeftElbow+side, lasting,
					func(p *pose) bool {
						return p.state[motion.LeftElbow+side] != motion.Missing && p.at[motion.LeftElbow+side][2]-p.at[motion.LeftShoulder+side][2]-by > -0.27
					}, lower(side, by), func(d Difference) bool { return d.Measure == "height" && d.Size < 0 })
			}
			for _, by := range []float64{10, 20, 30, 40} {
				try(fmt.Sprintf("knee %.0f degrees straighter", by), name+"_leg", motion.LeftKnee+side, lasting,
					func(p *pose) bool {
						return p.state[motion.LeftKnee+side] != motion.Missing && p.state[motion.LeftAnkle+side] != motion.Missing && bend(p, motion.LeftKnee+side) > by+3
					}, straighten(side, by), func(d Difference) bool { return d.Measure == "bend" && d.Size < 0 || d.Measure == "place" })
			}
		}
		there := func(p *pose) bool { return p.here() }
		for _, by := range []float64{0.05, 0.1, 0.15, 0.2} {
			try(fmt.Sprintf("body %2.0f cm lower", by*100), "body", motion.LeftHip, 1, func(p *pose) bool { return p.here() && p.hips[2] > 0.6 }, sink(by),
				func(d Difference) bool { return d.Measure == "height" && d.Size < 0 })
		}
		for _, by := range []float64{15, 30, 45} {
			try(fmt.Sprintf("body turned by %.0f degrees", by), "body", motion.LeftHip, 1, there, twist(by),
				func(d Difference) bool { return d.Measure == "turn" && d.Size > 0 })
		}
		for _, lasting := range []float64{1, 2} {
			for _, factor := range []float64{1.1, 1.2, 1.4} {
				c := &tried(way{fmt.Sprintf("%.0f %% longer for a part of %.0f s", (factor-1)*100, lasting), k.way})[1]
				// Within what both recordings have.
				first, last := matched[0].time+1, matched[len(matched)-1].time-lasting-1
				if last < first {
					c.unseen++
					continue
				}
				from := first + random.Float64()*(last-first)
				r, err := Movements(k.x, slowed(k.y, from, from+lasting, factor))
				if c.n++; err != nil {
					continue
				}
				middle := int((from + lasting*factor/2) * k.y.FrameRate)
				if slices.ContainsFunc(r.Tempo, func(part Tempo) bool {
					return part.Learner[0] <= middle && middle <= part.Learner[1] && part.Percent < 0
				}) {
					c.right++
				}
			}
		}
	}
	keys := slices.SortedFunc(maps.Keys(count), func(a, b way) int {
		return cmp.Or(cmp.Compare(a.filmed, b.filmed), cmp.Compare(a.what, b.what))
	})
	for _, key := range keys {
		c := count[key]
		line := ""
		for i, name := range []string{"both saw it", "any moment"} {
			if one := c[i]; one.n+one.unseen > 0 {
				line += fmt.Sprintf("  %s: %3d of %3d (%3.0f %%)", name, one.right, one.n, 100*float64(one.right)/float64(max(one.n, 1)))
			}
		}
		t.Logf("%-28s %-36s%s", key.filmed, key.what, line)
	}
}

// TestDancersPace plays one of two recordings of the same performance evenly
// slower. That is one pace and nothing else.
func TestDancersPace(t *testing.T) {
	all := twins(t, "short")
	for _, factor := range []float64{1, 1.2, 1.5, 2.5, 4, 1 / 1.5, 1 / 2.5, 1.0 / 4} {
		n, refused, right, findings, tempo, only, compared := 0, 0, 0, 0, 0, 0, 0.0
		var off []float64
		for i := range all {
			k := &all[i]
			if k.layouts != "137/248" || k.x.Duration()*max(factor, 1/factor) > 59 {
				continue
			}
			x, y := k.x, k.y
			if factor > 1 {
				y = slowed(y, 0, y.Duration(), factor)
			} else {
				x = slowed(x, 0, x.Duration(), 1/factor)
			}
			n++
			r, err := Movements(x, y)
			if err != nil {
				refused++
				continue
			}
			first, last := r.Matches[0], r.Matches[len(r.Matches)-1]
			compared += float64(last[0]-first[0]) / float64(len(x.Frames))
			if factor == 1 && r.Pace == nil {
				right++
			} else if r.Pace != nil {
				truth := 100 * (1/factor - 1)
				off = append(off, math.Abs(float64(r.Pace.Percent)-truth))
				if factor != 1 && math.Abs(float64(r.Pace.Percent)-truth) <= float64(r.Pace.Limit) {
					right++
				}
			}
			for _, what := range []struct {
				n  *int
				so bool
			}{{&findings, len(r.Findings) > 0}, {&tempo, len(r.Tempo) > 0}, {&only, len(r.Only) > 0}} {
				if what.so {
					*what.n++
				}
			}
		}
		good := float64(max(n-refused, 1))
		t.Logf("learner %.2f times as long: %d comparisons, %d refused, %.0f %% of the time matched; pace right in %.0f %%, off by 90 %% %.1f points; a difference in %.1f %%, another tempo in %.1f %%, something only one does in %.1f %%",
			factor, n, refused, 100*compared/good, 100*float64(right)/good, quantile(off, .9), 100*float64(findings)/good, 100*float64(tempo)/good, 100*float64(only)/good)
	}
}

// TestDancersSplice lets real learners leave something out or do something else:
// a part of another performance of the same dancer, laid where this one stands.
func TestDancersSplice(t *testing.T) {
	for _, kind := range []string{"short", "mirror"} {
		t.Run(kind, func(t *testing.T) { splice(t, kind) })
	}
}

func splice(t *testing.T, kind string) {
	type tally struct{ n, told, right, spans, side, more, refused, same, note int }
	all := twins(t, kind)
	const seconds = 2
	count := map[string]*tally{}
	for i := range all {
		x, y := all[i].x, all[i].y
		if kind == "short" && all[i].layouts != "137/248" || y.Duration() < 7 {
			continue
		}
		base, err := Movements(x, y)
		if err != nil || base.anything() {
			continue // it shows something by itself
		}
		var z *motion.Motion
		for k := range all {
			o := &all[(i+k+1)%len(all)]
			if _, layout, _ := strings.Cut(all[i].layouts, "/"); o.dancer == all[i].dancer && o.dance != all[i].dance && (kind == "mirror" || o.made[layout] == o.y) {
				z = o.y
				break
			}
		}
		if z == nil {
			continue
		}
		with := func(parts ...[]motion.Pose) *motion.Motion {
			m := *y
			m.Frames = slices.Concat(parts...)
			return &m
		}
		rate, last := int(y.FrameRate), len(y.Frames)
		long, middle, tail, short := seconds*rate, last/2, last*12/100, last*8/100
		other := z.Frames[2*rate : 2*rate+max(long, tail)]
		for _, c := range []struct {
			name             string
			learner          *motion.Motion
			teacher, learned [2]int // what only one of them has, in its own frames
		}{
			{"nothing changed", y, [2]int{}, [2]int{}},
			{"2 s left out", with(y.Frames[:middle-rate], y.Frames[middle+rate:]), [2]int{middle - rate, middle + rate}, [2]int{}},
			{"2 s of something else put in", with(y.Frames[:middle], other[:long], y.Frames[middle:]), [2]int{}, [2]int{middle, middle + long}},
			{"last 12 % done differently", with(y.Frames[:last-tail], other[:tail]), [2]int{last - tail, last}, [2]int{last - tail, last}},
			{"first 12 % done differently", with(other[:tail], y.Frames[tail:]), [2]int{0, tail}, [2]int{0, tail}},
			{"last 8 % done differently", with(y.Frames[:last-short], other[:short]), [2]int{last - short, last}, [2]int{last - short, last}},
			{"first 8 % done differently", with(other[:short], y.Frames[short:]), [2]int{0, short}, [2]int{0, short}},
			{"last 2 s left out", with(y.Frames[:last-long]), [2]int{last - long, last}, [2]int{}},
			{"2 s of standing put in", with(y.Frames[:middle], slices.Repeat(y.Frames[middle:middle+1], long), y.Frames[middle:]), [2]int{}, [2]int{}},
		} {
			if count[c.name] == nil {
				count[c.name] = &tally{}
			}
			n := count[c.name]
			n.n++
			r, err := Movements(x, c.learner)
			if err != nil {
				n.refused++
				continue
			}
			// Told rightly when at least half of either is the same, or when it is somewhere
			// in a stretch that is told as such.
			covers := func(got, want [2]int, about int) bool {
				shared := min(got[1], want[1]) - max(got[0], want[0])
				return got[1] > got[0] && 2*shared >= want[1]-want[0] && (2*shared >= got[1]-got[0] || about != 0)
			}
			right, side := 0, 0
			for _, o := range r.Only {
				if o.About < 0 {
					o.Learner[1] = o.Learner[0]
				} else if o.About > 0 {
					o.Teacher[1] = o.Teacher[0]
				}
				switch {
				case covers(o.Teacher, c.teacher, o.About) || covers(o.Learner, c.learned, o.About):
					right++
				case o.Teacher[1] > o.Teacher[0] && c.teacher[1] > 0 || o.Learner[1] > o.Learner[0] && c.learned[1] > 0:
					side++
				}
			}
			want := 0
			for _, side := range [][2]int{c.teacher, c.learned} {
				if side[1] > side[0] {
					want++
				}
			}
			for _, what := range []struct {
				n  *int
				so bool
			}{{&n.told, want > 0 && right == want}, {&n.right, want > 0 && right > 0}, {&n.spans, right > 0 && slices.ContainsFunc(r.Only, func(o Only) bool { return o.About != 0 })}, {&n.side, right == 0 && side > 0}, {&n.more, len(r.Only) > right+side}, {&n.same, slices.Contains(r.Notes, "nothing_larger")}, {&n.note, right+side == 0 && slices.Contains(r.Notes, "part_only")}} {
				if what.so {
					*what.n++
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(count)) {
		c := count[name]
		t.Logf("%-30s %3d: told where it is in %3d, one of two in %3d, with a stretch in %d; told of the right one, but elsewhere, in %d; of the wrong one in %d; no difference claimed in %d, nothing but a note that a part was not compared in %d, refused %d", name, c.n, c.told, c.right-c.told, c.spans, c.side, c.more, c.same, c.note, c.refused)
	}
}

// beats of the music per minute. Every basic dance lasts 16 beats, as the
// lengths of the reference recordings confirm.
func (k *take) beats() float64 {
	n := float64(k.music[len(k.music)-1] - '0')
	if k.genre == "gHO" {
		return 110 + 5*n
	}
	return 80 + 10*n
}

// TestDancersMusic compares dancers with themselves and with each other in the
// same choreography to faster or slower music, which gives the true tempo.
func TestDancersMusic(t *testing.T) {
	all := takes(t, "short")
	for _, same := range []bool{true, false} {
		n, refused := 0, map[string]int{}
		var off, within []float64
		silent, paced, only, waits := 0, 0, 0, 0
		for i := range all {
			for j := range all {
				a, b := &all[i], &all[j]
				if i == j || a.kind != "sBM" || a.genre != b.genre || b.kind != a.kind || a.dance != b.dance || same != (a.dancer == b.dancer) || a.music == b.music || a.made["137"] == nil || b.made["248"] == nil {
					continue
				}
				n++
				r, err := Movements(a.made["137"], b.made["248"])
				if err != nil {
					var p *motion.Problem
					errors.As(err, &p)
					refused[p.Reason]++
					continue
				}
				truth := 100 * (b.beats()/a.beats() - 1)
				// The whole common part, whether or not a part was reported.
				first, last := r.Matches[0], r.Matches[len(r.Matches)-1]
				got := 100 * (float64(last[0]-first[0])/float64(last[1]-first[1]) - 1)
				off = append(off, math.Abs(got-truth))
				if len(r.Tempo) == 0 && r.Pace == nil {
					silent++
				}
				if r.Pace != nil {
					paced++
				}
				if len(r.Only) > 0 {
					only++
				}
				if slices.ContainsFunc(r.Tempo, func(t Tempo) bool { return t.Wait != 0 }) {
					waits++
				}
				if math.Abs(got-truth) < 5 {
					within = append(within, 1)
				}
			}
		}
		t.Logf("same dancer %v: %d comparisons, refused %v; %d with a pace, %d with waits, %d with something only one does, %d without a finding about the tempo; the whole tempo is off by 50 %% %.1f, 90 %% %.1f percent, below 5 percent in %d", same, n, refused, paced, waits, only, silent, quantile(off, .5), quantile(off, .9), len(within))
	}
}

// TestDancersKinds counts which pairs are accepted as the same movement.
func TestDancersKinds(t *testing.T) {
	all := takes(t, "short")
	count := map[string]map[string]int{}
	for i := range all {
		for j := range all {
			a, b := &all[i], &all[j]
			if a.made["137"] == nil || b.made["248"] == nil {
				continue
			}
			kind := "another genre"
			switch {
			case i == j:
				kind = "same performance"
			case a.genre == b.genre && a.dance == b.dance && a.kind == "sBM" && b.kind == "sBM" && a.dancer == b.dancer:
				kind = "same dancer and choreography"
			case a.genre == b.genre && a.dance == b.dance && a.kind == "sBM" && b.kind == "sBM":
				kind = "same choreography, another dancer"
			case a.genre == b.genre && (i+j)%5 == 0:
				kind = "same genre, another choreography"
			case a.genre == b.genre || (i*7+j*13)%31 != 0:
				continue // a sample is enough
			}
			if count[kind] == nil {
				count[kind] = map[string]int{}
			}
			count[kind]["n"]++
			if _, err := pathOf(newPerson(a.made["137"]), newPerson(b.made["248"])); err != nil {
				var p *motion.Problem
				errors.As(err, &p)
				count[kind][p.Reason]++
			}
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(count)) {
		c := count[kind]
		t.Logf("%-36s %4d pairs, %4d too different, %3d mirrored, %.1f %% accepted", kind, c["n"], c["other_movement"], c["mirrored"], 100*float64(c["n"]-c["other_movement"]-c["mirrored"])/float64(c["n"]))
	}
}

// TestDancersReference looks at two people dancing the same choreography. The
// published reference, computed from nine calibrated cameras, tells how far they
// really differed at the matched moments.
func TestDancersReference(t *testing.T) {
	all := takes(t, "short")
	type tally struct {
		n, agree, half int
		off            []float64
	}
	count := map[string]*tally{}
	pairs, findings := 0, 0
	var shown []float64 // findings per comparison
	for i := range all {
		for j := range all {
			a, b := &all[i], &all[j]
			if i == j || a.kind != "sBM" || b.kind != "sBM" || a.genre != b.genre || a.dance != b.dance || a.dancer == b.dancer ||
				a.made["137"] == nil || b.made["248"] == nil || a.made["reference"] == nil || b.made["reference"] == nil {
				continue
			}
			p, q, truthA, truthB := newPerson(a.made["137"]), newPerson(b.made["248"]), newPerson(a.made["reference"]), newPerson(b.made["reference"])
			rough, err := pathOf(p, q)
			if err != nil {
				continue
			}
			pairs++
			found := refine(p, q, rough)
			// The same moments in the references, whose clocks differ from ours.
			ofA, ofB := clock(p, truthA), clock(q, truthB)
			truth := slices.Clone(found)
			for k := range truth {
				truth[k].a, truth[k].b = truthA.when(ofA(found[k].at)), truthB.when(ofB(found[k].time))
			}
			face(truth, 1/p.rate)
			mine, theirs, dt := differences(found), differences(truth), 1/p.rate
			var events []event
			for s := range mine {
				for k := range found {
					mine[s].known[k] = mine[s].known[k] && !found[k].vague
				}
				for _, e := range mine[s].events(dt, strictness(p, q, found, rough.tempo)) {
					events = append(events, e)
					var sum vec
					seen := 0.0
					for k := max(e.peak-int(0.15/dt), 0); k <= min(e.peak+int(0.15/dt), len(found)-1); k++ {
						if theirs[s].known[k] {
							sum, seen = sum.add(theirs[s].value[k]), seen+1
						}
					}
					if seen == 0 {
						continue
					}
					findings++
					sum = sum.mul(1 / seen)
					along := sum.dot(e.size) / e.size.norm()
					for _, key := range []string{"all", mine[s].measure} {
						if count[key] == nil {
							count[key] = &tally{}
						}
						c := count[key]
						c.n++
						if along > 0 {
							c.agree++
						}
						if along > e.size.norm()/2 {
							c.half++
						}
						c.off = append(c.off, sum.sub(e.size).norm()/e.limit)
					}
				}
			}
			shown = append(shown, float64(len(grouped(events, found, q.rate))))
		}
	}
	t.Logf("%d comparisons of two dancers, %d differences in 50 %% %.0f, 90 %% %.0f findings each", pairs, findings, quantile(shown, .5), quantile(shown, .9))
	for _, key := range slices.Sorted(maps.Keys(count)) {
		c := count[key]
		t.Logf("%-8s %5d: %.1f %% point the same way in the reference, %.1f %% are at least half as large there; they are off by 50 %% %.2f, 90 %% %.2f, 95 %% %.2f of their limit",
			key, c.n, 100*float64(c.agree)/float64(c.n), 100*float64(c.half)/float64(c.n), quantile(c.off, .5), quantile(c.off, .9), quantile(c.off, .95))
	}
}

// clock gives the instant of the reference at which it shows the same.
func clock(p, reference *person) func(float64) float64 {
	found := refine(p, reference, align(p, reference, 1))
	var shifts []float64
	for i := range found {
		shifts = append(shifts, found[i].time-found[i].at)
	}
	shift := median(shifts)
	return func(t float64) float64 { return t + shift }
}
