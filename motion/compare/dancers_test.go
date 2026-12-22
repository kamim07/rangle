package compare

import (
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
// scripts/check-motion-compare.py makes. The third dancer of every genre is kept
// aside: their recordings were not used to set the numbers in differ.go.
var folder = flag.String("compare.dancers", "", "folder with movements of real dancers")

// apart are layouts without a common camera, for the teacher and the learner.
var apart = [][2]string{{"137", "248"}, {"13", "248"}, {"137", "28"}, {"13", "28"}, {"1357", "248"}, {"1357", "28"}}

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

func takes(t *testing.T) []take {
	if *folder == "" {
		t.Skip("needs -compare.dancers")
	}
	files, err := filepath.Glob(filepath.Join(*folder, "*.rgm"))
	if err != nil {
		t.Fatal(err)
	}
	var out []take
	for _, file := range files {
		base := strings.TrimSuffix(filepath.Base(file), ".rgm")
		cut := strings.LastIndex(base, "-")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m, err := motion.ParseMotion(data)
		if err != nil {
			if m, err = motion.ParseCompact(data); err != nil {
				t.Log(file, err)
				continue
			}
		}
		if len(out) == 0 || out[len(out)-1].name != base[:cut] {
			f := strings.Split(base[:cut], "_")
			out = append(out, take{name: base[:cut], genre: f[0], kind: f[1], dancer: f[3], music: f[4], dance: f[5], made: map[string]*motion.Motion{}})
		}
		out[len(out)-1].made[base[cut+1:]] = m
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

func mistakeOf(a, b *person) float64 { return math.Sqrt((a.error*a.error + b.error*b.error) / 2) }

// part is a joint without its side.
func part(joint string) string {
	return strings.TrimPrefix(strings.TrimPrefix(joint, "left_"), "right_")
}

// TestDancersLimits prints what the tables in differ.go are made from: how large
// the largest error in a comparison is, in units of a limit of one.
func TestDancersLimits(t *testing.T) {
	var rows []map[string]float64
	var ratios []float64
	all := takes(t)
	for i := range all {
		if all[i].heldOut() {
			continue
		}
		for _, layouts := range apart {
			x, y := all[i].made[layouts[0]], all[i].made[layouts[1]]
			if x == nil || y == nil {
				continue
			}
			a, b := newPerson(x), newPerson(y)
			found, dt, row := refine(a, b, align(a, b)), 1/a.rate, map[string]float64{}
			for _, s := range differences(found) {
				s.limit, s.least = 1, 0
				for _, seconds := range windows {
					key := part(s.joint) + " " + s.measure
					row[key] = max(row[key], slices.Max(s.judge(s.known, seconds, dt, mistakeOf(a, b)).ratio))
				}
			}
			rows = append(rows, row)
			worst := 0.0
			for _, seconds := range paces {
				half := int(math.Round(seconds/dt)) / 2
				for i := 2 * half; i < len(found); i++ {
					p, q := &found[i-2*half], &found[i]
					passed := q.at - p.at
					worst = max(worst, math.Abs(passed/(q.time-p.time)-1)*passed/math.Sqrt(p.doubt+q.doubt))
				}
			}
			ratios = append(ratios, worst)
		}
	}
	column := func(key string) []float64 {
		var out []float64
		for _, row := range rows {
			out = append(out, row[key])
		}
		return out
	}
	t.Logf("%d comparisons without a true difference; largest error of each, shares of comparisons below", len(rows))
	var keys []string
	for _, key := range slices.Sorted(maps.Keys(rows[0])) {
		v := column(key)
		if quantile(v, 0.9) == 0 || strings.HasPrefix(key, "head") || strings.HasPrefix(key, "nose") {
			continue // hardly ever measured by these detectors
		}
		t.Logf("%-16s 50 %% %.3f  90 %% %.3f  95 %% %.3f  98 %% %.3f  99 %% %.3f", key, quantile(v, .5), quantile(v, .9), quantile(v, .95), quantile(v, .98), quantile(v, .99))
		keys = append(keys, key)
	}
	for _, share := range []float64{.96, .97, .975, .98, .985, .99, .995} {
		// Every limit is passed by the same share of comparisons.
		line, limit := "", map[string]float64{}
		for _, key := range keys {
			limit[key] = quantile(column(key), share)
			line += fmt.Sprintf("  %s %.3f", key, limit[key])
		}
		wrong := 0
		for _, row := range rows {
			if slices.ContainsFunc(keys, func(key string) bool { return row[key] > limit[key] }) {
				wrong++
			}
		}
		t.Logf("%.1f %% of comparisons show something with limits of%s", 100*float64(wrong)/float64(len(rows)), line)
	}
	t.Logf("instants off by expected errors: 95 %% %.1f, 98 %% %.1f, 99 %% %.1f", quantile(ratios, .95), quantile(ratios, .98), quantile(ratios, .99))
}

// TestDancersFalse counts how often a difference is shown where there is none.
func TestDancersFalse(t *testing.T) {
	type tally struct {
		n, refused, any, findings, tempo int
		seconds, told, flagged           float64
		size                             map[string]int
		seen                             map[string]float64 // percent, summed
	}
	all := takes(t)
	for _, set := range []string{"calibration", "heldout"} {
		t.Run(set, func(t *testing.T) {
			count := map[string]*tally{}
			for i := range all {
				k := &all[i]
				if k.heldOut() != (set == "heldout") {
					continue
				}
				for _, layouts := range apart {
					x, y := k.made[layouts[0]], k.made[layouts[1]]
					if x == nil || y == nil {
						continue
					}
					r, err := Movements(x, y)
					for _, key := range []string{"all", layouts[0] + "/" + layouts[1], k.kind, k.dancer} {
						c := count[key]
						if c == nil {
							c = &tally{size: map[string]int{}, seen: map[string]float64{}}
							count[key] = c
						}
						if c.n++; err != nil {
							c.refused++
							continue
						}
						c.seconds += float64(len(r.Matches)) / x.FrameRate
						c.findings += len(r.Findings)
						if len(r.Findings) > 0 || len(r.Tempo) > 0 {
							c.any++
						}
						if len(r.Tempo) > 0 {
							c.tempo++
						}
						for _, l := range r.Limits {
							c.told += float64(l.Percent) / 100 * float64(len(r.Matches))
							if part(l.Joint) == "hips" {
								c.seen["hips"] += float64(l.Percent)
							} else {
								c.seen[part(l.Joint)] += float64(l.Percent) / 2
							}
						}
						for _, f := range r.Findings {
							for _, d := range f.Differences {
								c.size[part(d.Joint)+" "+d.Measure]++
								c.flagged += float64(f.Teacher[1] - f.Teacher[0] + 1)
							}
						}
					}
					if err == nil && len(r.Findings)+len(r.Tempo) > 0 {
						t.Log("  ", k.name, layouts, r.Findings, r.Tempo)
					}
				}
			}
			for _, key := range slices.Sorted(maps.Keys(count)) {
				c := count[key]
				t.Logf("%-10s %4d comparisons, %2d refused, %3d show something (%.1f %%), %2d of them in tempo; %3d findings in %.0f s, %.3f %% of joint moments %v",
					key, c.n, c.refused, c.any, 100*float64(c.any)/float64(c.n), c.tempo, c.findings, c.seconds, 100*c.flagged/max(c.told, 1), c.size)
				line := ""
				for _, joint := range []string{"shoulder", "elbow", "wrist", "hips", "knee", "ankle"} {
					line += fmt.Sprintf("  %s %.0f %%", joint, c.seen[joint]/float64(max(c.n-c.refused, 1)))
				}
				t.Logf("           compared moments:%s", line)
			}
		})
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
// right limb, at the right time and to the right side.
func TestDancersPower(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	all := takes(t)
	type trial struct{ found, right, n, unseen int }
	count := map[string]*trial{}
	var order []string
	tried := func(key string) *trial {
		if count[key] == nil {
			count[key] = &trial{}
			order = append(order, key)
		}
		return count[key]
	}
	for i := range all {
		if !all[i].heldOut() {
			continue
		}
		for _, layouts := range apart {
			x, y := all[i].made[layouts[0]], all[i].made[layouts[1]]
			if x == nil || y == nil {
				continue
			}
			cameras := fmt.Sprintf("%d and %d phones", len(layouts[0]), len(layouts[1]))
			if len(layouts[0]) != len(layouts[1]) {
				continue
			}
			a, b := newPerson(x), newPerson(y)
			matched := refine(a, b, align(a, b))
			try := func(what, limb string, joint int, lasting float64, able func(p *pose) bool, alter func(*motion.Pose, float64), right func(f Finding) bool) {
				// A moment at which the change is possible and both saw the joint.
				var starts []int
				frames := int(lasting * a.rate)
				for i := 10; i+frames+10 < len(matched); i++ {
					ok := true
					for k := i; k <= i+frames && ok; k++ {
						ok = able(&matched[k].b) && both(&matched[k].a, &matched[k].b, joint)
					}
					if ok {
						starts = append(starts, i)
					}
				}
				c := tried(fmt.Sprintf("%s, %.1f s, %s", what, lasting, cameras))
				if len(starts) == 0 {
					c.unseen++
					return
				}
				i := starts[random.IntN(len(starts))]
				r, err := Movements(x, change(y, matched[i].time, matched[i+frames].time, alter))
				if c.n++; err != nil {
					return
				}
				hit, same := false, false
				for _, f := range r.Findings {
					if f.Limb == limb && f.Teacher[0] <= matched[i+frames].frame && f.Teacher[1] >= matched[i].frame {
						hit = true
						same = same || right(f)
					}
				}
				if hit {
					c.found++
				}
				if same {
					c.right++
				}
			}
			for _, lasting := range []float64{0.3, 1} {
				side := random.IntN(2)
				name := [2]string{"left", "right"}[side]
				for _, by := range []float64{0.05, 0.1, 0.15, 0.2} {
					try(fmt.Sprintf("elbow %.0f cm lower", by*100), name+"_arm", motion.LeftElbow+side, lasting,
						func(p *pose) bool {
							return p.state[motion.LeftElbow+side] != motion.Missing && p.at[motion.LeftElbow+side][2]-p.at[motion.LeftShoulder+side][2]-by > -0.27
						}, lower(side, by), func(f Finding) bool {
							return slices.ContainsFunc(f.Differences, func(d Difference) bool { return d.Measure == "height" && d.Size < 0 })
						})
				}
				for _, by := range []float64{10, 20, 30, 40} {
					try(fmt.Sprintf("knee %.0f degrees straighter", by), name+"_leg", motion.LeftKnee+side, lasting,
						func(p *pose) bool {
							return p.state[motion.LeftKnee+side] != motion.Missing && p.state[motion.LeftAnkle+side] != motion.Missing && bend(p, motion.LeftKnee+side) > by+3
						}, straighten(side, by), func(f Finding) bool {
							return slices.ContainsFunc(f.Differences, func(d Difference) bool { return d.Measure == "bend" && d.Size < 0 })
						})
				}
			}
			for _, lasting := range []float64{1, 2} {
				for _, factor := range []float64{1.1, 1.2, 1.4} {
					c := tried(fmt.Sprintf("%.0f %% longer for a part of %.0f s, %s", (factor-1)*100, lasting, cameras))
					from := 1 + random.Float64()*(y.Duration()-lasting-2)
					r, err := Movements(x, slowed(y, from, from+lasting, factor))
					if c.n++; err != nil {
						continue
					}
					middle := int((from + lasting*factor/2) * y.FrameRate)
					for _, part := range r.Tempo {
						if part.Learner[0] <= middle && middle <= part.Learner[1] {
							c.found++
							if part.Percent < 0 {
								c.right++
							}
							break
						}
					}
				}
			}
		}
	}
	for _, key := range slices.Sorted(slices.Values(order)) {
		c := count[key]
		t.Logf("%-56s found %3d and named rightly %3d of %3d (%3.0f %%), no such moment in %d", key, c.found, c.right, c.n, 100*float64(c.right)/float64(max(c.n, 1)), c.unseen)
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
	all := takes(t)
	for _, same := range []bool{true, false} {
		n, refused := 0, map[string]int{}
		var off, within []float64
		silent := 0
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
				if len(r.Tempo) == 0 {
					silent++
				}
				if math.Abs(got-truth) < 5 {
					within = append(within, 1)
				}
			}
		}
		t.Logf("same dancer %v: %d comparisons, refused %v, %d without a finding about the tempo; the whole tempo is off by 50 %% %.1f, 90 %% %.1f percent, below 5 percent in %d", same, n, refused, silent, quantile(off, .5), quantile(off, .9), len(within))
	}
}

// TestDancersKinds counts which pairs are accepted as the same movement.
func TestDancersKinds(t *testing.T) {
	all := takes(t)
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
	all := takes(t)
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
				for _, e := range mine[s].events(dt, mistakeOf(p, q)) {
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
	found := refine(p, reference, align(p, reference))
	var shifts []float64
	for i := range found {
		shifts = append(shifts, found[i].time-found[i].at)
	}
	shift := median(shifts)
	return func(t float64) float64 { return t + shift }
}
