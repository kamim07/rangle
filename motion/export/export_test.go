package export

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

func load(t *testing.T, name string) *motion.Motion {
	t.Helper()
	data, err := os.ReadFile("../../testdata/motion/" + name)
	if err != nil {
		t.Fatal(err)
	}
	m, err := motion.ParseCompact(data)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func written(t *testing.T, m *motion.Motion, format string) []byte {
	t.Helper()
	var a, b bytes.Buffer
	if err := Write(&a, m, format); err != nil {
		t.Fatal(err)
	}
	if err := Write(&b, m, format); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("two conversions differ", err)
	}
	return a.Bytes()
}

func number(t *testing.T, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func near(a, b vec, limit float64) bool { return a.sub(b).norm() <= limit }

const degrees = 180 / math.Pi

// between directions and between turns, in degrees.
func angle(a, b vec) float64 { return math.Atan2(a.cross(b).norm(), a.dot(b)) * degrees }
func apart(a, b turn) float64 {
	return math.Acos(min(max((a[0].dot(b[0])+a[1].dot(b[1])+a[2].dot(b[2])-1)/2, -1), 1)) * degrees
}

// exact is an artificial athlete recorded without any error.
func exact(move motiontest.Move, stature float64, frames int) *motion.Motion {
	a, m := motiontest.NewAthlete(move, stature, 1), &motion.Motion{FrameRate: 30, Frames: make([]motion.Pose, frames)}
	for i := range m.Frames {
		for j, at := range a.At(float64(i) / m.FrameRate) {
			m.Frames[i][j] = motion.Sample{Position: at, State: motion.Measured}
		}
	}
	return m
}

// carried repeats the first pose while the person is moved forwards at 1.4 m/s
// and turned about the vertical, so no joint bends at all.
func carried(m *motion.Motion, turned float64) *motion.Motion {
	out := *m
	out.Frames = slices.Repeat(m.Frames[:1], len(m.Frames))
	for i := range out.Frames {
		s, c := math.Sincos(turned * float64(i) / degrees)
		for j := range out.Frames[i] {
			p := &out.Frames[i][j].Position
			p[0], p[1] = c*p[0]-s*p[1]+1.4*float64(i)/m.FrameRate, s*p[0]+c*p[1]
		}
	}
	return &out
}

// without hides joints in some frames.
func without(m *motion.Motion, from, to int, joints ...int) *motion.Motion {
	out := *m
	out.Frames = slices.Clone(m.Frames)
	for i := from; i < min(to, len(m.Frames)); i++ {
		for _, j := range joints {
			out.Frames[i][j] = motion.Sample{}
		}
	}
	return &out
}

var (
	leftArm   = []int{motion.LeftElbow, motion.LeftWrist, motion.LeftHand}
	rightArm  = []int{motion.RightElbow, motion.RightWrist, motion.RightHand}
	hands     = []int{motion.LeftHand, motion.RightHand}
	heels     = []int{motion.LeftHeel, motion.RightHeel}
	feet      = []int{motion.LeftAnkle, motion.RightAnkle, motion.LeftHeel, motion.RightHeel, motion.LeftToe, motion.RightToe}
	legs      = slices.Concat([]int{motion.LeftKnee, motion.RightKnee}, feet)
	upperBody = slices.Concat([]int{motion.Head, motion.Nose, motion.LeftShoulder, motion.RightShoulder}, leftArm, rightArm)
)

// person is somebody of the standard body whose limbs, left before right, point
// in the given directions; hands go on like the forearms if nothing is said. Feet
// are flat on the floor, and rise is how far an ankle lies above heel and toe.
type person struct {
	arms, forearms, hands, thighs, shanks, toes [2]vec
	rise                                        [2]float64
}

func standing() person {
	down, front := [2]vec{{0, -1, 0}, {0, -1, 0}}, [2]vec{{0, 0, 1}, {0, 0, 1}}
	return person{down, down, [2]vec{}, down, down, front, [2]float64{0.045, 0.045}}
}

func (p person) pose() motion.Pose {
	var at [motion.Joints]vec
	x, y, z := vec{1, 0, 0}, vec{0, 1, 0}, vec{0, 0, 1}
	long := func(from, to place) float64 { return motion.SegmentLength(from, to, true) }
	limb := func(from, to int, direction vec) { // both of the same side
		at[to] = at[from].add(direction.unit(y).mul(long(one(from&^1), one(to&^1))))
	}
	at[motion.LeftHip] = x.mul(long(one(motion.LeftHip), one(motion.RightHip)) / 2)
	at[motion.RightHip] = at[motion.LeftHip].mul(-1)
	chest, wide := y.mul(long(hips, shoulders)), x.mul(long(one(motion.LeftShoulder), one(motion.RightShoulder))/2)
	at[motion.LeftShoulder], at[motion.RightShoulder] = chest.add(wide), chest.sub(wide)
	at[motion.Head] = chest.add(y.mul(long(shoulders, one(motion.Head))))
	at[motion.Nose] = at[motion.Head].add(z.mul(long(one(motion.Head), one(motion.Nose))))
	floor := math.Inf(1)
	for side := range 2 {
		limb(motion.LeftShoulder+side, motion.LeftElbow+side, p.arms[side])
		limb(motion.LeftElbow+side, motion.LeftWrist+side, p.forearms[side])
		limb(motion.LeftWrist+side, motion.LeftHand+side, p.hands[side].unit(p.forearms[side]))
		limb(motion.LeftHip+side, motion.LeftKnee+side, p.thighs[side])
		limb(motion.LeftKnee+side, motion.LeftAnkle+side, p.shanks[side])
		ankle, heel, toe, toes, rise := motion.LeftAnkle, motion.LeftHeel, motion.LeftToe, p.toes[side].unit(z), p.rise[side]
		level := func(length float64) vec { return toes.mul(math.Sqrt(length*length - rise*rise)) }
		at[heel+side] = at[ankle+side].sub(level(long(one(ankle), one(heel)))).sub(y.mul(rise))
		at[toe+side] = at[ankle+side].add(level(long(one(ankle), one(toe)))).sub(y.mul(rise))
		floor = min(floor, at[toe+side][1])
	}
	var out motion.Pose
	for j, v := range at {
		out[j] = motion.Sample{Position: [3]float64{v[2], v[0], v[1] - floor + 0.02}, State: motion.Measured}
	}
	return out
}

func filmed(frames int, pose func(i int) person) *motion.Motion {
	m := &motion.Motion{FrameRate: 30, Standard: true, Frames: make([]motion.Pose, frames)}
	for i := range m.Frames {
		m.Frames[i] = pose(i).pose()
	}
	return m
}

func TestTables(t *testing.T) {
	for _, name := range []string{"throw-standard.rgm", "throw-gaps.rgm"} {
		m, guesses := load(t, name), 0
		rows, err := csv.NewReader(bytes.NewReader(written(t, m, "csv"))).ReadAll()
		if err != nil || len(rows) != len(m.Frames)+1 || len(rows[0]) != 1+4*motion.Joints {
			t.Fatal(name, err, len(rows))
		}
		lines := strings.Split(strings.TrimSuffix(string(written(t, m, "trc")), "\n"), "\n")
		if len(lines) != 6+len(m.Frames) || strings.Count(lines[3], "\t") != 1+3*motion.Joints || strings.Count(lines[4], "\t") != 1+3*motion.Joints {
			t.Fatalf("%s: %d lines, heading %q", name, len(lines), lines[3])
		}
		for i := range m.Frames {
			row, cells := rows[i+1], strings.Split(lines[6+i], "\t")
			// The last cell stays empty: OpenSim drops one, and the toe before it
			// may be empty, too.
			if len(cells) != 3+3*motion.Joints || cells[len(cells)-1] != "" || cells[0] != strconv.Itoa(i+1) {
				t.Fatalf("%s: frame %d has %d cells", name, i, len(cells))
			}
			for j, s := range m.Frames[i] {
				at := row[1+4*j : 5+4*j]
				mm := cells[2+3*j : 5+3*j]
				if at[3] != stateNames[s.State] {
					t.Fatalf("%s: frame %d joint %d is %q", name, i, j, at[3])
				}
				// A TRC cannot say that a joint is a guess, so it must not hold one.
				if empty := strings.Join(mm, "") == ""; empty != (s.State != motion.Measured) {
					t.Fatalf("%s: frame %d joint %d is %s, but the cells of the trc are %q", name, i, j, at[3], mm)
				}
				if s.State == motion.Missing {
					if strings.Join(at[:3], "") != "" {
						t.Fatalf("%s: a missing joint has a place", name)
					}
					continue
				}
				if !near(vec{number(t, at[0]), number(t, at[1]), number(t, at[2])}, vec(s.Position), 0.0009) {
					t.Fatalf("%s: frame %d joint %d moved in csv", name, i, j)
				}
				if s.State == motion.Estimated {
					guesses++
				} else if !near(vec{number(t, mm[0]), -number(t, mm[2]), number(t, mm[1])}.mul(0.001), vec(s.Position), 0.0001) {
					t.Fatalf("%s: frame %d joint %d moved in trc", name, i, j)
				}
			}
		}
		if guesses == 0 {
			t.Error(name, "has no estimated joint")
		}
	}
}

// part is where a bone of an animation is, in metres, how it is turned in the
// world, and how it is turned against its parent.
type part struct {
	at          vec
	turn, local turn
}

// humanNames are the names of VRM for the bones of a BVH file.
var humanNames = map[string]string{"Hips": "hips", "Spine": "spine", "Chest": "chest", "Neck": "neck", "Head": "head",
	"LeftUpLeg": "leftUpperLeg", "LeftLeg": "leftLowerLeg", "LeftFoot": "leftFoot", "RightUpLeg": "rightUpperLeg", "RightLeg": "rightLowerLeg", "RightFoot": "rightFoot",
	"LeftArm": "leftUpperArm", "LeftForeArm": "leftLowerArm", "LeftHand": "leftHand", "RightArm": "rightUpperArm", "RightForeArm": "rightLowerArm", "RightHand": "rightHand"}

// playBVH plays a BVH file by its own rules. The end of a chain is called like
// its bone with "End" behind.
func playBVH(t *testing.T, text string) (frames []map[string]part, step float64) {
	t.Helper()
	type piece struct {
		name     string
		parent   int
		offset   vec
		channels int
		end      bool
	}
	var parts []piece
	var stack []int
	lines := strings.Split(strings.TrimSpace(text), "\n")
	at := 1
	for ; !strings.HasPrefix(lines[at], "MOTION"); at++ {
		f := strings.Fields(lines[at])
		switch f[0] {
		case "ROOT", "JOINT", "End":
			parent := -1
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			name := humanNames[f[1]]
			if f[0] == "End" {
				name = parts[parent].name + "End"
			}
			parts = append(parts, piece{name: name, parent: parent, end: f[0] == "End"})
		case "{":
			stack = append(stack, len(parts)-1)
		case "}":
			stack = stack[:len(stack)-1]
		case "OFFSET":
			parts[len(parts)-1].offset = vec{number(t, f[1]), number(t, f[2]), number(t, f[3])}
		case "CHANNELS":
			parts[len(parts)-1].channels = int(number(t, f[1]))
			if got := strings.Join(f[len(f)-3:], " "); got != "Zrotation Xrotation Yrotation" {
				t.Fatalf("channels %q", got)
			}
		default:
			t.Fatalf("unknown line %q", lines[at])
		}
	}
	count := int(number(t, strings.TrimPrefix(lines[at+1], "Frames: ")))
	step = number(t, strings.TrimPrefix(lines[at+2], "Frame Time: "))
	if len(lines) != at+3+count || len(stack) != 0 {
		t.Fatalf("%d lines for %d frames", len(lines)-at-3, count)
	}
	axis := func(k int, degrees float64) turn {
		s, c := math.Sincos(degrees * math.Pi / 180)
		var r turn
		r[k][k] = 1
		a, b := (k+1)%3, (k+2)%3
		r[a][a], r[a][b], r[b][a], r[b][b] = c, s, -s, c
		return r
	}
	times := func(a, b turn) turn { return turn{a.apply(b[0]), a.apply(b[1]), a.apply(b[2])} }
	for _, line := range lines[at+3:] {
		f := strings.Fields(line)
		all, where := make([]part, len(parts)), map[string]part{}
		next := 0
		take := func() float64 { next++; return number(t, f[next-1]) }
		for i, p := range parts {
			above := part{turn: turn{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
			if p.parent >= 0 {
				above = all[p.parent]
			}
			all[i].at = above.at.add(above.turn.apply(p.offset.mul(0.01)))
			if p.channels == 6 {
				all[i].at = all[i].at.add(vec{take(), take(), take()}.mul(0.01))
			}
			all[i].turn = above.turn
			if !p.end {
				z, x, y := take(), take(), take()
				all[i].local = times(axis(2, z), times(axis(0, x), axis(1, y)))
				all[i].turn = times(above.turn, all[i].local)
			}
			where[p.name] = all[i]
		}
		if next != len(f) {
			t.Fatalf("%d of %d channels used", next, len(f))
		}
		frames = append(frames, where)
	}
	return frames, step
}

// playVRMA plays a VRM animation and returns the bones by their names, and the
// height at which the hips rest.
func playVRMA(t *testing.T, data []byte) (frames []map[string]part, rest float64) {
	t.Helper()
	doc, row := binaryParts(t, data)
	extension, _ := doc.Extensions["VRMC_vrm_animation"].(map[string]any)
	if len(doc.Used) != 1 || extension["specVersion"] != "1.0" || len(doc.Meshes) != 0 {
		t.Fatal(doc.Used, extension)
	}
	turnsAt, path := map[int]int{}, -1
	for _, c := range doc.Animations[0].Channels {
		output := doc.Animations[0].Samplers[c.Sampler].Output
		switch {
		case c.Target.Path == "rotation":
			turnsAt[c.Target.Node] = output
		case c.Target.Path == "translation" && c.Target.Node == 0:
			path = output
		default:
			t.Fatalf("%s of node %d is not allowed", c.Target.Path, c.Target.Node)
		}
	}
	humans := map[int]string{}
	for name, bone := range extension["humanoid"].(map[string]any)["humanBones"].(map[string]any) {
		humans[int(bone.(map[string]any)["node"].(float64))] = name
	}
	for i := range doc.Accessors[path].Count {
		all, where := make([]part, len(doc.Nodes)), map[string]part{}
		var visit func(node, parent int)
		visit = func(node, parent int) {
			q, p := row(turnsAt[node], i, 4), &all[node]
			if n := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]); !(math.Abs(n-1) < 1e-5) {
				t.Fatalf("frame %d: the turn of %s has length %v", i, humans[node], n)
			}
			p.local = turn{rotated(q, vec{1, 0, 0}), rotated(q, vec{0, 1, 0}), rotated(q, vec{0, 0, 1})}
			p.at, p.turn = vec(row(path, i, 3)), p.local
			if parent >= 0 {
				above := all[parent]
				p.at = above.at.add(above.turn.apply(vec(*doc.Nodes[node].Translation)))
				p.turn = turn{above.turn.apply(p.local[0]), above.turn.apply(p.local[1]), above.turn.apply(p.local[2])}
			}
			where[humans[node]] = *p
			for _, child := range doc.Nodes[node].Children {
				visit(child, node)
			}
		}
		visit(0, -1)
		frames = append(frames, where)
	}
	return frames, doc.Nodes[0].Translation[1]
}

// ofTurns are the formats made of turns.
var ofTurns = []string{"bvh", "vrma"}

// play exports to one of them and plays the result.
func play(t *testing.T, m *motion.Motion, format string) []map[string]part {
	t.Helper()
	data := written(t, m, format)
	var frames []map[string]part
	if format == "bvh" {
		frames, _ = playBVH(t, string(data))
	} else {
		frames, _ = playVRMA(t, data)
	}
	if len(frames) != len(m.Frames) || len(frames[0]) < len(humanNames) {
		t.Fatalf("%s: %d frames of %d bones", format, len(frames), len(frames[0]))
	}
	return frames
}

// boneJoints tells which joint lies at the origin of a bone, or at the end of
// a chain.
var boneJoints = map[string]int{"head": motion.Head, "headEnd": motion.Nose,
	"leftUpperArm": motion.LeftShoulder, "leftLowerArm": motion.LeftElbow, "leftHand": motion.LeftWrist, "leftHandEnd": motion.LeftHand,
	"rightUpperArm": motion.RightShoulder, "rightLowerArm": motion.RightElbow, "rightHand": motion.RightWrist, "rightHandEnd": motion.RightHand,
	"leftUpperLeg": motion.LeftHip, "leftLowerLeg": motion.LeftKnee, "leftFoot": motion.LeftAnkle, "leftFootEnd": motion.LeftToe,
	"rightUpperLeg": motion.RightHip, "rightLowerLeg": motion.RightKnee, "rightFoot": motion.RightAnkle, "rightFootEnd": motion.RightToe}

func TestSkeletonAnimationKeepsEveryJoint(t *testing.T) {
	for _, name := range []string{"throw-standard.rgm", "throw-gaps.rgm"} {
		m := load(t, name)
		frames, step := playBVH(t, string(written(t, m, "bvh")))
		if len(frames) != len(m.Frames) || math.Abs(step*m.FrameRate-1) > 1e-4 {
			t.Fatal(name, len(frames), step)
		}
		for i := range frames {
			for bone, j := range boneJoints {
				s := m.Frames[i][j]
				if want := upright(s.Position); s.State != motion.Missing && !near(frames[i][bone].at, want, 0.0005) {
					t.Fatalf("%s frame %d: %s is at %.3f, want %.3f m", name, i, bone, frames[i][bone].at, want)
				}
			}
		}
	}
}

// Rotations about three axes cannot tell the first and the last one apart when
// the middle one is 90 degrees. Close to it they still can, and must.
func TestAnglesNearNinetyDegrees(t *testing.T) {
	x, y, z := vec{1, 0, 0}, vec{0, 1, 0}, vec{0, 0, 1}
	for _, middle := range []float64{89, 89.9, 89.95, 89.99, 89.999, 90, -89.95, -90} {
		want := about(z, 0.7).times(about(x, middle/degrees)).times(about(y, -1.1))
		a := angles(want, [3]float64{})
		got := about(z, a[0]/degrees).times(about(x, a[1]/degrees)).times(about(y, a[2]/degrees))
		if off := apart(got, want); off > 0.002 {
			t.Errorf("%.3f degrees about x: the turn is off by %.4f degrees", middle, off)
		}
	}
}

// binaryParts splits a glTF container and returns a reader for float rows.
func binaryParts(t *testing.T, data []byte) (gltf, func(accessor, i, n int) []float64) {
	t.Helper()
	le := binary.LittleEndian
	if le.Uint32(data) != glbMagic || le.Uint32(data[4:]) != 2 || int(le.Uint32(data[8:])) != len(data) {
		t.Fatal("container", len(data))
	}
	size := int(le.Uint32(data[12:]))
	var doc gltf
	if err := json.Unmarshal(data[20:20+size], &doc); err != nil {
		t.Fatal(err)
	}
	bin := data[28+size:]
	if len(bin) != doc.Buffers[0].Length || int(le.Uint32(data[20+size:])) != len(bin) {
		t.Fatal("binary part has the wrong length")
	}
	return doc, func(accessor, i, n int) []float64 {
		a := doc.Accessors[accessor]
		v := doc.BufferViews[a.View]
		if a.Kind != gltfFloat || v.Offset%4 != 0 || a.Count*n*4 != v.Length || i >= a.Count {
			t.Fatalf("accessor %d is inconsistent", accessor)
		}
		out := make([]float64, n)
		for k := range out {
			out[k] = float64(math.Float32frombits(le.Uint32(bin[v.Offset+4*(i*n+k):])))
		}
		return out
	}
}

// rotated applies a unit quaternion x, y, z, w.
func rotated(q []float64, v vec) vec {
	u := vec{q[0], q[1], q[2]}
	return v.add(u.cross(v).mul(2 * q[3])).add(u.cross(u.cross(v)).mul(2))
}

func TestHumanoidAnimationKeepsEveryJoint(t *testing.T) {
	m := load(t, "throw-standard.rgm")
	frames, rest := playVRMA(t, written(t, m, "vrma"))
	if rest < 0.8 || rest > 0.95 {
		t.Errorf("hips rest at %.2f m on a body of 1.60 m", rest)
	}
	for _, required := range []string{"hips", "spine", "head", "leftUpperLeg", "leftLowerLeg", "leftFoot", "rightUpperLeg", "rightLowerLeg", "rightFoot",
		"leftUpperArm", "leftLowerArm", "leftHand", "rightUpperArm", "rightLowerArm", "rightHand"} {
		if _, ok := frames[0][required]; !ok {
			t.Errorf("%s is missing", required)
		}
	}
	for i := range m.Frames {
		for name, j := range boneJoints {
			if strings.HasSuffix(name, "End") {
				continue // VRM figures have their own hands, feet and noses
			}
			if got, want := frames[i][name].at, upright(m.Frames[i][j].Position); !near(got, want, 0.0005) {
				t.Fatalf("frame %d: %s is at %.3f, want %.3f", i, name, got, want)
			}
		}
	}
}

// Every valid file must become a figure without holes: numbers everywhere, and
// each joint in its place if everything between it and the hips was shown.
func TestStrangeRecordingsStayWhole(t *testing.T) {
	above := map[string][]int{"headEnd": {motion.Head}, "head": {}, "UpperArm": {}, "LowerArm": {motion.LeftShoulder}, "Hand": {motion.LeftShoulder, motion.LeftElbow},
		"HandEnd": {motion.LeftShoulder, motion.LeftElbow, motion.LeftWrist}, "UpperLeg": {}, "LowerLeg": {motion.LeftHip}, "Foot": {motion.LeftHip, motion.LeftKnee}, "FootEnd": {motion.LeftHip, motion.LeftKnee, motion.LeftAnkle}}
	torso := []int{motion.LeftHip, motion.RightHip, motion.LeftShoulder, motion.RightShoulder}
	oneHip := without(without(exact(motiontest.Run, 1.7, 40), 10, 30, motion.RightHip), 20, 25, motion.LeftHip)
	if frames := play(t, oneHip, "bvh"); !near(frames[19]["hips"].at, frames[24]["hips"].at, 1e-4) {
		t.Errorf("hips move from %.3f to %.3f while none of them is shown", frames[19]["hips"].at, frames[24]["hips"].at)
	}
	recordings := map[string]*motion.Motion{"one hip missing": oneHip, "nothing but a head": without(oneHip, 0, 40, slices.Concat([]int{motion.Nose, motion.LeftHip, motion.LeftShoulder, motion.RightHip, motion.RightShoulder}, leftArm, rightArm, legs)...)}
	files, err := os.ReadDir("../../testdata/motion/edge")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".rgm") && !strings.HasPrefix(f.Name(), "x-") {
			recordings[f.Name()] = load(t, "edge/"+f.Name())
		}
	}
	checked := 0
	for name, m := range recordings {
		for _, format := range ofTurns {
			frames := play(t, m, format)
			for i := range frames {
				for bone, j := range boneJoints {
					p, known := frames[i][bone]
					if !known {
						continue // ends, which VRMA does not have
					}
					if !(p.at.norm() < 100) {
						t.Fatalf("%s %s frame %d: %s is at %v", name, format, i, bone, p.at)
					}
					limb := strings.TrimPrefix(strings.TrimPrefix(bone, "left"), "right")
					needed := []int{j}
					if limb != bone {
						for _, k := range above[limb] {
							needed = append(needed, k+j&1)
						}
					} else {
						needed = append(needed, above[limb]...)
					}
					if !strings.Contains(limb, "Leg") && !strings.Contains(limb, "Foot") {
						needed = append(needed, torso...)
					}
					if slices.ContainsFunc(needed, func(k int) bool { return m.Frames[i][k].State == motion.Missing }) {
						continue
					}
					checked++
					if want := upright(m.Frames[i][j].Position); !near(p.at, want, 0.001) {
						t.Fatalf("%s %s frame %d: %s is at %.4f, want %.4f", name, format, i, bone, p.at, want)
					}
				}
			}
		}
		doc, _ := binaryParts(t, written(t, m, "glb"))
		if len(doc.Nodes) < 1+len(limbs) {
			t.Errorf("%s: %d nodes", name, len(doc.Nodes))
		}
		written(t, m, "csv")
		written(t, m, "trc")
	}
	if checked < 10000 {
		t.Errorf("only %d places compared", checked)
	}
}

// A detector may never see some joints. Their bones have nothing to point at
// and must not point at the origin of the world.
func TestNeverSeenJointsLeaveBonesAtRest(t *testing.T) {
	all := exact(motiontest.Jump, 1.6, 60)
	for name, c := range map[string]struct {
		rest   []string
		hidden []int
	}{
		"17 points":     {rest: []string{"leftHand", "rightHand", "leftFoot", "rightFoot"}, hidden: slices.Concat(hands, heels, []int{motion.LeftToe, motion.RightToe})},
		"no nose":       {rest: []string{"head"}, hidden: []int{motion.Nose}},
		"no left elbow": {rest: []string{"leftUpperArm", "leftLowerArm", "leftHand"}, hidden: leftArm},
		"no legs":       {rest: []string{"leftUpperLeg", "leftLowerLeg", "leftFoot", "rightUpperLeg", "rightLowerLeg", "rightFoot"}, hidden: legs},
		"no upper body": {rest: []string{"spine", "chest", "neck", "head", "leftUpperArm", "rightUpperArm"}, hidden: upperBody},
	} {
		m := without(all, 0, len(all.Frames), c.hidden...)
		for _, format := range ofTurns {
			for i, frame := range play(t, m, format) {
				for _, bone := range c.rest {
					if a := apart(frame[bone].local, still); a > 0.1 {
						t.Fatalf("%s, %s frame %d: %s is turned by %.0f degrees, nothing was seen of it", name, format, i, bone, a)
					}
				}
			}
		}
		first := play(t, m, "bvh")[0]
		for _, bone := range []string{"head", "leftHand", "rightHand", "leftFoot", "rightFoot"} {
			if end, ok := first[bone+"End"]; !ok || near(end.at, first[bone].at, 0.05) {
				t.Errorf("%s: the chain has no end behind the %s", name, bone)
			}
		}
	}
	// Hips alone do not tell whether somebody bends over. They stay upright, also
	// when a person who stands a little crooked turns round.
	round := without(carried(all, 5), 0, 60, upperBody...)
	for i := range round.Frames {
		round.Frames[i][motion.LeftHip].Position[2] += 0.02
	}
	for _, format := range ofTurns {
		for i, frame := range play(t, round, format) {
			if lean := angle(frame["hips"].turn[1], vec{0, 1, 0}); lean > 10 {
				t.Fatalf("%s frame %d: hips without an upper body lean by %.0f degrees", format, i, lean)
			}
		}
	}
}

// Somebody is carried forwards in one pose and slowly turned. Whatever is
// hidden for a second, no joint may turn, because none did.
func TestGapsBendNothing(t *testing.T) {
	handsUp := standing()
	handsUp.arms, handsUp.forearms = [2]vec{{1, 0, 0}, {-1, 0, 0}}, [2]vec{{0, 1, 0}, {0, 1, 0}}
	poses := []*motion.Motion{exact(motiontest.Throw, 1.6, 90), filmed(90, func(int) person { return handsUp })}
	cases := map[string]struct {
		from, to int
		joints   []int
		feet     float64 // limit in degrees; without a heel the foot is judged by ankle and toe
	}{
		"arm": {30, 60, leftArm, 1}, "wrist": {30, 60, leftArm[1:], 1}, "legs at first": {0, 30, legs, 1}, "legs at last": {60, 90, legs, 1},
		"upper body": {30, 60, upperBody, 1}, "upper body at first": {0, 30, upperBody, 1}, "nose": {30, 60, []int{motion.Nose}, 1},
		"feet": {30, 60, feet, 1}, "heels": {30, 60, heels, 10},
	}
	for k, pose := range poses {
		stiff := carried(pose, 1.5)
		for _, format := range ofTurns {
			want := play(t, stiff, format)
			for name, c := range cases {
				for i, frame := range play(t, without(stiff, c.from, c.to, c.joints...), format) {
					for bone := range frame {
						limit := 1.0
						if strings.Contains(bone, "Foot") {
							limit = c.feet
						}
						if a := apart(want[i][bone].turn, frame[bone].turn); a > limit {
							t.Fatalf("pose %d, %s hidden, %s frame %d: %s turns by %.0f degrees", k, name, format, i, bone, a)
						}
					}
				}
			}
		}
	}
	// In a real movement the last pose stays, and the first one serves before.
	m := exact(motiontest.Jump, 1.6, 90)
	for _, format := range ofTurns {
		later, sooner := play(t, without(m, 20, 45, leftArm...), format), play(t, without(m, 0, 27, legs...), format)
		for _, bone := range []string{"leftUpperArm", "leftLowerArm", "leftHand"} {
			for i := 20; i < 45; i++ {
				if a := apart(later[i][bone].local, later[19][bone].local); a > 0.1 {
					t.Fatalf("%s frame %d: %s does not keep its last turn, %.1f degrees", format, i, bone, a)
				}
			}
		}
		for _, bone := range []string{"rightUpperLeg", "rightLowerLeg", "rightFoot"} {
			for i := range 27 {
				if a := apart(sooner[i][bone].local, sooner[27][bone].local); a > 0.1 {
					t.Fatalf("%s frame %d: %s does not have its first turn, %.1f degrees", format, i, bone, a)
				}
			}
		}
	}
}

// limbAxes are the bones of the limbs with the axis that runs along them.
var limbAxes = map[string]int{"leftUpperArm": 0, "leftLowerArm": 0, "rightUpperArm": 0, "rightLowerArm": 0, "leftUpperLeg": 1, "leftLowerLeg": 1, "rightUpperLeg": 1, "rightLowerLeg": 1, "leftFoot": 2, "rightFoot": 2}

// atOnce is how many degrees a limb may turn on the spot between two frames: its
// own step and what the body adds.
const atOnce = 35

// spin finds the largest turn of a limb from one frame to the next while the
// limb itself points almost where it did.
func spin(frames []map[string]part) (most float64, bone string, frame int) {
	for i := 1; i < len(frames); i++ {
		for name, along := range limbAxes {
			a, b := frames[i-1][name].turn, frames[i][name].turn
			if turned := apart(a, b); turned > most && angle(a[along], b[along]) < 15 {
				most, bone, frame = turned, name, i
			}
		}
	}
	return most, bone, frame
}

func TestLimbsDoNotSpin(t *testing.T) {
	// Straight arms circle six times, with a hint of a bend in the elbows.
	circling := filmed(240, func(i int) person {
		p := standing()
		s, c := math.Sincos(2 * math.Pi * float64(i) / 40)
		for side, sign := range [2]float64{1, -1} {
			p.arms[side] = vec{sign, -c, s}.unit(vec{})
			p.forearms[side] = p.arms[side].add(vec{0, 0, 0.02})
			p.hands[side] = p.forearms[side].add(vec{0, s, c}) // the wrists circle, too
		}
		return p
	})
	recordings := map[string]*motion.Motion{
		// Straight arms that swing past the vertical, elbows bent by 5 degrees.
		"swinging arms": filmed(90, func(i int) person {
			p := standing()
			for side, sign := range [2]float64{1, -1} {
				swing := sign * 15 / degrees * math.Sin(2*math.Pi*float64(i)/45)
				p.arms[side] = vec{0, -math.Cos(swing), math.Sin(swing)}
				p.forearms[side] = vec{0, -math.Cos(swing + 5/degrees), math.Sin(swing + 5/degrees)}
			}
			return p
		}),
		"circling arms": circling,
	}
	for _, move := range motiontest.Moves {
		recordings[string(move)] = exact(move, 1.6, 100)
		recordings[string(move)+" with gaps"] = without(exact(move, 1.6, 100), 30, 50, slices.Concat(leftArm, legs)...)
	}
	for name, m := range recordings {
		for _, format := range ofTurns {
			if most, bone, frame := spin(play(t, m, format)); most > atOnce {
				t.Errorf("%s, %s frame %d: %s turns by %.0f degrees on the spot", name, format, frame, bone, most)
			}
		}
	}
	// Every circle ends where it began. Nothing may be left of it in the arm.
	frames := play(t, circling, "bvh")
	for i := 40; i < len(frames); i += 40 {
		for _, bone := range []string{"leftUpperArm", "leftLowerArm", "leftHand"} {
			if a := apart(frames[i][bone].local, frames[0][bone].local); a > 45 {
				t.Fatalf("after %d circles the %s is wound up by %.0f degrees", i/40, bone, a)
			}
		}
	}
	// The sample of the replay page is the result of a solved take.
	for _, format := range ofTurns {
		frames := play(t, load(t, "throw-standard.rgm"), format)
		if a := apart(frames[63]["leftUpperArm"].turn, frames[64]["leftUpperArm"].turn); a > 15 {
			t.Errorf("%s: the left upper arm of the sample turns by %.0f degrees between frames 63 and 64", format, a)
		}
		if most, bone, frame := spin(frames); most > atOnce {
			t.Errorf("%s frame %d: %s of the sample turns by %.0f degrees on the spot", format, frame, bone, most)
		}
	}
}

// The limb above a joint that nobody ever saw has no bend to turn towards.
func TestLimbsAboveUnseenJointsDoNotSpin(t *testing.T) {
	leftFoot, wrists := []int{motion.LeftAnkle, motion.LeftHeel, motion.LeftToe}, slices.Concat([]int{motion.LeftWrist, motion.RightWrist}, hands)
	for _, move := range motiontest.Moves {
		m := exact(move, 1.6, 100)
		for name, hidden := range map[string][]int{"feet": feet, "left foot": leftFoot, "wrists": wrists} {
			for _, format := range ofTurns {
				if most, bone, frame := spin(play(t, without(m, 0, 100, hidden...), format)); most > atOnce {
					t.Errorf("%s without %s, %s frame %d: %s turns by %.0f degrees on the spot", move, name, format, frame, bone, most)
				}
			}
		}
	}
}

// Joints that bend only one way must do so in the export, too: forwards for an
// elbow and backwards for a knee, seen from the limb above.
func TestJointsBendTheirOwnWay(t *testing.T) {
	folds := func(m *motion.Motion, from int) {
		t.Helper()
		for _, format := range ofTurns {
			for i, frame := range play(t, m, format) {
				for _, c := range []struct {
					upper, lower string
					along        int
					front        float64
				}{{"leftUpperArm", "leftLowerArm", 0, 1}, {"rightUpperArm", "rightLowerArm", 0, 1}, {"leftUpperLeg", "leftLowerLeg", 1, -1}, {"rightUpperLeg", "rightLowerLeg", 1, -1}} {
					u, l := frame[c.upper].turn, frame[c.lower].turn
					sign := 1.0
					if strings.HasPrefix(c.upper, "right") || c.along == 1 {
						sign = -1
					}
					if bend := angle(u[c.along], l[c.along]); i >= from && bend > 35 {
						side := l[c.along].mul(sign).without(u[c.along])
						if off := angle(u[2].mul(c.front), side); off > 25 {
							t.Fatalf("%s frame %d: %s is bent by %.0f degrees, but %.0f degrees beside its own way", format, i, c.upper, bend, off)
						}
					}
				}
			}
		}
	}
	for _, move := range motiontest.Moves {
		folds(exact(move, 1.6, 100), 0)
	}
	// Bent arms are stretched, lifted sideways and folded behind the head: the
	// elbows now bend to the side that was away from the bend before. They may
	// take some frames to turn there, but not the whole way at once.
	behind := filmed(90, func(i int) person {
		p := standing()
		for side, sign := range [2]float64{1, -1} {
			s, c := math.Sincos(math.Pi * 0.97 * ramp(float64(i), 10, 40))
			p.arms[side] = vec{sign * s, -c, 0.05}.unit(vec{})
			bend := (60*(1-ramp(float64(i), 0, 10)) - 90*ramp(float64(i), 40, 50)) / degrees
			front := vec{0, 0, 1}.without(p.arms[side]).unit(vec{})
			p.forearms[side] = p.arms[side].mul(math.Cos(bend)).add(front.mul(math.Sin(bend)))
		}
		return p
	})
	folds(behind, 62)
	if most, bone, frame := spin(play(t, behind, "bvh")); most > atOnce {
		t.Errorf("frame %d: %s turns by %.0f degrees on the spot to fold behind the head", frame, bone, most)
	}
	// A throwing arm turns inwards by 170 degrees within 0.12 s. The bent elbow
	// shows it all along, so the export keeps up, also when it was hidden for it.
	pitch := filmed(60, func(i int) person {
		p := standing()
		s, c := math.Sincos((80 - 170*ramp(float64(i), 30, 34)) / degrees)
		p.arms[1], p.forearms[1] = vec{-1, 0, 0}, vec{0, s, c}
		return p
	})
	folds(pitch, 0)
	folds(without(pitch, 26, 38, rightArm...), 38)
	// Arms that are straight from the beginning need no time: the first bend
	// tells how they were rolled all along.
	behind.Frames = behind.Frames[40:]
	folds(behind, 0)
}

// Knees and elbows can be locked a little backwards. A knee is still in front of
// the leg, and an elbow does not turn the arm over.
func TestLockedJointsStayInFront(t *testing.T) {
	m := filmed(120, func(i int) person {
		p := standing()
		for side := range 2 {
			bend, back := 40*(1-ramp(float64(i), 0, 10))/degrees, 17*ramp(float64(i), 10, 20)/degrees
			p.thighs[side], p.shanks[side] = vec{0, -math.Cos(bend), math.Sin(bend)}, vec{0, -math.Cos(back), math.Sin(back)}
			sign := 1 - 2*float64(side)
			fold := 40*(1-ramp(float64(i), 0, 10))/degrees - 15*ramp(float64(i), 10, 20)/degrees
			p.arms[side], p.forearms[side] = vec{sign, 0, 0}, vec{sign * math.Cos(fold), 0, math.Sin(fold)}
		}
		return p
	})
	for _, format := range ofTurns {
		for i, frame := range play(t, m, format) {
			if a := angle(frame["leftUpperLeg"].turn[2].without(vec{0, 1, 0}), vec{0, 0, 1}); a > 10 {
				t.Fatalf("%s frame %d: the front of the thigh is turned away by %.0f degrees", format, i, a)
			}
			if a := angle(frame["leftUpperArm"].turn[2], vec{0, 0, 1}); a > 10 {
				t.Fatalf("%s frame %d: the front of the upper arm is turned away by %.0f degrees", format, i, a)
			}
		}
	}
}

func TestFlatFeetAreFlat(t *testing.T) {
	outwards := func(side int) vec { s, c := math.Sincos(30 / degrees); return vec{s * (1 - 2*float64(side)), 0, c} }
	straight := filmed(20, func(int) person { return standing() })
	apartLegs := filmed(20, func(int) person {
		p := standing()
		for side, sign := range [2]float64{1, -1} {
			p.thighs[side], p.shanks[side], p.toes[side] = vec{sign * 0.5, -1, 0.6}, vec{sign * 0.3, -1, -0.5}, outwards(side)
		}
		return p
	})
	uneven := filmed(20, func(int) person { p := standing(); p.rise = [2]float64{0.030, 0.055}; return p })
	for name, c := range map[string]struct {
		m         *motion.Motion
		outward   bool
		bvh, vrma float64 // limits in degrees
	}{
		"upright": {straight, false, 0.5, 0.5}, "no heel at times": {without(straight, 5, 15, heels...), false, 0.5, 0.5},
		"no heel at all": {without(straight, 0, 20, heels...), false, 2, 2}, "legs apart and knees bent": {apartLegs, true, 0.5, 0.5},
		// One slope serves both feet of a skeleton, but VRM looks at the soles.
		"ankles of different height": {uneven, false, 6, 0.5},
	} {
		for _, format := range ofTurns {
			limit := c.bvh
			if format == "vrma" {
				limit = c.vrma
			}
			for i, frame := range play(t, c.m, format) {
				for side, bone := range []string{"leftFoot", "rightFoot"} {
					want := vec{0, 0, 1}
					if c.outward {
						want = outwards(side)
					}
					foot := frame[bone].turn
					if tilt, off := angle(foot[1], vec{0, 1, 0}), angle(foot[2], want); tilt > limit || off > limit {
						t.Fatalf("%s, %s frame %d: %s leans by %.1f degrees and points %.1f degrees beside", name, format, i, bone, tilt, off)
					}
				}
				// The toes themselves must not pay for it.
				for bone, j := range boneJoints {
					if end, ok := frame[bone]; ok && c.m.Frames[i][j].State != motion.Missing && !near(end.at, upright(c.m.Frames[i][j].Position), 0.001) {
						t.Fatalf("%s, %s frame %d: %s is not in its place", name, format, i, bone)
					}
				}
			}
		}
	}
}

// Players divide by the height at which the hips rest, so it must be right even
// if nobody ever saw the legs.
func TestHipsRestAtLegHeight(t *testing.T) {
	rest := func(m *motion.Motion, hidden ...int) float64 {
		_, height := playVRMA(t, written(t, without(m, 0, len(m.Frames), hidden...), "vrma"))
		return height
	}
	leftLeg := []int{motion.LeftKnee, motion.LeftAnkle, motion.LeftHeel, motion.LeftToe}
	for name, c := range map[string]struct {
		m     *motion.Motion
		limit float64 // people differ in their proportions, the standard body does not
	}{
		"standard body": {filmed(10, func(int) person { return standing() }), 0.001},
		"child":         {exact(motiontest.Run, 1.3, 30), 0.08}, "tall": {exact(motiontest.Throw, 1.9, 30), 0.08},
	} {
		want := rest(c.m)
		if leg := c.m.Frames[0][motion.LeftHip].Position[2]; want < 0.85*leg || want > 1.15*leg {
			t.Errorf("%s: hips rest at %.3f m and begin at %.3f m", name, want, leg)
		}
		if got := rest(c.m, leftLeg...); math.Abs(got-want) > 0.001*want {
			t.Errorf("%s: with one leg the hips rest at %.3f m, want %.3f m", name, got, want)
		}
		for part, hidden := range map[string][]int{"feet": feet, "legs": legs} {
			if got := rest(c.m, hidden...); math.Abs(got-want) > c.limit*want {
				t.Errorf("%s: without %s the hips rest at %.3f m, want %.3f m", name, part, got, want)
			}
		}
	}
}

func TestViewerFileIsWellFormed(t *testing.T) {
	for _, name := range []string{"throw-standard.rgm", "throw-gaps.rgm"} {
		m := load(t, name)
		data := written(t, m, "glb")
		if len(data) > 400_000 {
			t.Error(name, "takes", len(data), "bytes")
		}
		doc, row := binaryParts(t, data)
		animation := doc.Animations[0]
		hidden, guessed := 0, 0
		for index, l := range limbs {
			// A limb on measured joints, and the same one on estimated joints.
			nodes := [2]int{index + 1, slices.IndexFunc(doc.Nodes, func(n gltfNode) bool { return n.Name == l.name+"_estimated" })}
			outputs := [2]map[string]int{{}, {}}
			for k, node := range nodes {
				for _, c := range animation.Channels {
					if c.Target.Node == node {
						outputs[k][c.Target.Path] = animation.Samplers[c.Sampler].Output
						if step := animation.Samplers[c.Sampler].Interpolation == "STEP"; step != (c.Target.Path == "scale") {
							t.Fatalf("%s: %s of %s changes wrongly between frames", name, c.Target.Path, l.name)
						}
					}
				}
			}
			for i := range m.Frames {
				f := &m.Frames[i]
				worst := min(f[l.from[0]].State, f[l.from[1]].State, f[l.to[0]].State, f[l.to[1]].State)
				for k, state := range [2]motion.State{motion.Measured, motion.Estimated} {
					there := false
					if nodes[k] >= 0 {
						there = true
						if scale, ok := outputs[k]["scale"]; ok {
							there = row(scale, i, 3)[0] == 1
						}
					}
					if there != (worst == state) {
						t.Fatalf("%s frame %d: %s rests on %s joints and is shown wrongly", name, i, l.name, stateNames[worst])
					}
				}
				if worst == motion.Missing {
					hidden++
					continue
				}
				shown := outputs[0]
				if worst == motion.Estimated {
					guessed++
					shown = outputs[1]
				}
				at, q := row(shown["translation"], i, 3), row(shown["rotation"], i, 4)
				from := upright(f[l.from[0]].Position).mid(upright(f[l.from[1]].Position))
				to := upright(f[l.to[0]].Position).mid(upright(f[l.to[1]].Position))
				if !near(vec(at), from, 1e-5) {
					t.Fatalf("%s frame %d: %s starts at %v, want %v", name, i, l.name, at, from)
				}
				// The y axis of the piece must point along the limb.
				pointing := rotated(q, vec{0, 1, 0})
				if along := to.sub(from); along.norm() > 0.01 && !near(pointing, along.unit(vec{}), 1e-3) {
					t.Fatalf("%s frame %d: %s points to %v", name, i, l.name, pointing)
				}
			}
			if nodes[1] < 0 {
				continue
			}
			// Nobody may take a guess for a measurement.
			sure, guess := doc.Materials[doc.Meshes[*doc.Nodes[nodes[0]].Mesh].Primitives[0].Material], doc.Materials[doc.Meshes[*doc.Nodes[nodes[1]].Mesh].Primitives[0].Material]
			if sure.Alpha != "" || sure.PBR.Colour[3] != 1 || guess.Alpha != "BLEND" || guess.PBR.Colour[3] > 0.6 {
				t.Errorf("%s: the paint of %s covers %v %v and %v %v", name, l.name, sure.Alpha, sure.PBR.Colour[3], guess.Alpha, guess.PBR.Colour[3])
			}
			for k := range 3 {
				if guess.PBR.Colour[k] < sure.PBR.Colour[k]+0.4*(1-sure.PBR.Colour[k]) {
					t.Errorf("%s: %s is not much paler when guessed: %v and %v", name, l.name, sure.PBR.Colour, guess.PBR.Colour)
				}
			}
		}
		if (name == "throw-gaps.rgm") != (hidden > 0) || guessed == 0 {
			t.Errorf("%s hides %d pieces and guesses %d", name, hidden, guessed)
		}
	}
}

// Programs that do not play the movement, and viewers that place the camera
// before they do, see the nodes as they are written.
func TestViewerFileRestsInAPose(t *testing.T) {
	run := exact(motiontest.Run, 1.6, 40)
	guessed := without(run, 0, 12, legs...)
	guessed.Frames[12][motion.LeftKnee].State = motion.Estimated
	for name, c := range map[string]struct {
		m            *motion.Motion
		frame, drawn int
	}{
		"complete": {run, 0, 20}, "legs only later": {guessed, 12, 20}, "never a foot": {without(without(run, 0, 40, feet...), 0, 7, motion.Nose), 7, 14}, "sample": {load(t, "throw-standard.rgm"), 0, 20},
	} {
		doc, row := binaryParts(t, written(t, c.m, "glb"))
		low, high, drawn := math.Inf(1), math.Inf(-1), 0
		for _, n := range doc.Nodes[1:] {
			if n.Translation == nil || n.Rotation == nil || n.Scale == nil {
				t.Fatalf("%s: %s has no pose at rest", name, n.Name)
			}
			l := limbs[slices.IndexFunc(limbs, func(l limb) bool { return l.name == strings.TrimSuffix(n.Name, "_estimated") })]
			f := &c.m.Frames[c.frame]
			worst := min(f[l.from[0]].State, f[l.from[1]].State, f[l.to[0]].State, f[l.to[1]].State)
			want := motion.Measured
			if strings.HasSuffix(n.Name, "_estimated") {
				want = motion.Estimated
			}
			if size := *n.Scale; size != [3]float64{1, 1, 1} && size != [3]float64{} || (size[0] == 1) != (worst == want) {
				t.Fatalf("%s: %s rests with size %v on %s joints", name, n.Name, size, stateNames[worst])
			}
			if n.Scale[0] == 0 {
				if near(vec(*n.Translation), vec{}, 0.05) {
					t.Errorf("%s: %s hides at the origin, where it spoils the frame of a camera", name, n.Name)
				}
				continue
			}
			drawn++
			from := upright(f[l.from[0]].Position).mid(upright(f[l.from[1]].Position))
			to := upright(f[l.to[0]].Position).mid(upright(f[l.to[1]].Position))
			position := doc.Accessors[doc.Meshes[*n.Mesh].Primitives[0].Attributes["POSITION"]]
			tip := vec(*n.Translation).add(rotated(n.Rotation[:], vec{0, float64(position.Max[1]) - l.r1, 0}))
			if !near(vec(*n.Translation), from, 1e-4) || !near(tip, to, 0.002) {
				t.Errorf("%s: %s rests from %.3f to %.3f, want %.3f to %.3f", name, n.Name, *n.Translation, tip, from, to)
			}
			low, high = min(low, from[1], to[1]), max(high, from[1], to[1])
		}
		if height := high - low; height < 0.9 || height > 1.7 || drawn != c.drawn {
			t.Errorf("%s: the still figure has %d limbs and is %.2f m tall", name, drawn, height)
		}
		if row(doc.Animations[0].Samplers[0].Input, 0, 1)[0] != 0 {
			t.Errorf("%s does not start at once", name)
		}
	}
}

func TestUnknownFormat(t *testing.T) {
	if err := Write(&bytes.Buffer{}, load(t, "throw-standard.rgm"), "fbx"); err == nil {
		t.Error("accepted")
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestAFullDiskIsNoticed(t *testing.T) {
	m := load(t, "throw-standard.rgm")
	for _, format := range Formats {
		if Write(fullDisk{}, m, format) == nil {
			t.Errorf("%s: nobody is told that the file is not there", format)
		}
	}
}
