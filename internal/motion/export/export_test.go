package export

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/internal/motion"
)

func load(t *testing.T, name string) *motion.Motion {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/motion/" + name)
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

func TestTables(t *testing.T) {
	for _, name := range []string{"throw-standard.rgm", "throw-gaps.rgm"} {
		m := load(t, name)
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
			if len(cells) != 2+3*motion.Joints || cells[0] != strconv.Itoa(i+1) {
				t.Fatalf("%s: frame %d has %d cells", name, i, len(cells))
			}
			for j, s := range m.Frames[i] {
				at := row[1+4*j : 5+4*j]
				mm := cells[2+3*j : 5+3*j]
				if at[3] != stateNames[s.State] {
					t.Fatalf("%s: frame %d joint %d is %q", name, i, j, at[3])
				}
				if s.State == motion.Missing {
					if strings.Join(at[:3], "")+strings.Join(mm, "") != "" {
						t.Fatalf("%s: a missing joint has a place", name)
					}
					continue
				}
				if !near(vec{number(t, at[0]), number(t, at[1]), number(t, at[2])}, vec(s.Position), 0.0009) {
					t.Fatalf("%s: frame %d joint %d moved in csv", name, i, j)
				}
				if !near(vec{number(t, mm[0]), -number(t, mm[2]), number(t, mm[1])}.mul(0.001), vec(s.Position), 0.0001) {
					t.Fatalf("%s: frame %d joint %d moved in trc", name, i, j)
				}
			}
		}
	}
}

// bvhPlaces plays a BVH file by its own rules and returns where every named
// joint and every chain end is, in centimetres.
func bvhPlaces(t *testing.T, text string) (frames []map[string]vec, step float64) {
	t.Helper()
	type part struct {
		name     string
		parent   int
		offset   vec
		channels int
		end      bool
	}
	var parts []part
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
			name := f[1]
			if f[0] == "End" {
				name = parts[parent].name + "End"
			}
			parts = append(parts, part{name: name, parent: parent, end: f[0] == "End"})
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
		places, world, where := make([]vec, len(parts)), make([]turn, len(parts)), map[string]vec{}
		next := 0
		take := func() float64 { next++; return number(t, f[next-1]) }
		for i, p := range parts {
			above, base := turn{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, vec{}
			if p.parent >= 0 {
				above, base = world[p.parent], places[p.parent]
			}
			places[i] = base.add(above.apply(p.offset))
			if p.channels == 6 {
				places[i] = places[i].add(vec{take(), take(), take()})
			}
			world[i] = above
			if !p.end {
				z, x, y := take(), take(), take()
				world[i] = times(above, times(axis(2, z), times(axis(0, x), axis(1, y))))
			}
			where[p.name] = places[i]
		}
		if next != len(f) {
			t.Fatalf("%d of %d channels used", next, len(f))
		}
		frames = append(frames, where)
	}
	return frames, step
}

func TestSkeletonAnimationKeepsEveryJoint(t *testing.T) {
	names := map[int]string{motion.Head: "Head", motion.Nose: "HeadEnd",
		motion.LeftShoulder: "LeftArm", motion.LeftElbow: "LeftForeArm", motion.LeftWrist: "LeftHand", motion.LeftHand: "LeftHandEnd",
		motion.RightShoulder: "RightArm", motion.RightElbow: "RightForeArm", motion.RightWrist: "RightHand", motion.RightHand: "RightHandEnd",
		motion.LeftHip: "LeftUpLeg", motion.LeftKnee: "LeftLeg", motion.LeftAnkle: "LeftFoot", motion.LeftToe: "LeftFootEnd",
		motion.RightHip: "RightUpLeg", motion.RightKnee: "RightLeg", motion.RightAnkle: "RightFoot", motion.RightToe: "RightFootEnd"}
	for _, name := range []string{"throw-standard.rgm", "throw-gaps.rgm"} {
		m := load(t, name)
		frames, step := bvhPlaces(t, string(written(t, m, "bvh")))
		if len(frames) != len(m.Frames) || math.Abs(step*m.FrameRate-1) > 1e-4 {
			t.Fatal(name, len(frames), step)
		}
		for i := range frames {
			for j, part := range names {
				s := m.Frames[i][j]
				if want := upright(s.Position).mul(100); s.State != motion.Missing && !near(frames[i][part], want, 0.05) {
					t.Fatalf("%s frame %d: %s is at %.1f, want %.1f cm", name, i, part, frames[i][part], want)
				}
			}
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
	doc, row := binaryParts(t, written(t, m, "vrma"))
	extension, _ := doc.Extensions["VRMC_vrm_animation"].(map[string]any)
	if len(doc.Used) != 1 || extension["specVersion"] != "1.0" || len(doc.Meshes) != 0 {
		t.Fatal(doc.Used, extension)
	}
	humans := extension["humanoid"].(map[string]any)["humanBones"].(map[string]any)
	for _, required := range []string{"hips", "spine", "head", "leftUpperLeg", "leftLowerLeg", "leftFoot", "rightUpperLeg", "rightLowerLeg", "rightFoot",
		"leftUpperArm", "leftLowerArm", "leftHand", "rightUpperArm", "rightLowerArm", "rightHand"} {
		if humans[required] == nil {
			t.Errorf("%s is missing", required)
		}
	}
	if rest := doc.Nodes[0].Translation[1]; rest < 0.8 || rest > 0.95 {
		t.Errorf("hips rest at %.2f m on a body of 1.60 m", rest)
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
	joints := map[string]int{"head": motion.Head, "leftUpperArm": motion.LeftShoulder, "leftLowerArm": motion.LeftElbow, "leftHand": motion.LeftWrist,
		"rightUpperArm": motion.RightShoulder, "rightLowerArm": motion.RightElbow, "rightHand": motion.RightWrist,
		"leftUpperLeg": motion.LeftHip, "leftLowerLeg": motion.LeftKnee, "leftFoot": motion.LeftAnkle,
		"rightUpperLeg": motion.RightHip, "rightLowerLeg": motion.RightKnee, "rightFoot": motion.RightAnkle}
	parent := make([]int, len(doc.Nodes))
	for i, n := range doc.Nodes {
		for _, c := range n.Children {
			parent[c] = i
		}
	}
	for i := range m.Frames {
		var place func(node int) vec
		turned := func(node int, v vec) vec {
			for ; ; node = parent[node] {
				v = rotated(row(turnsAt[node], i, 4), v)
				if node == 0 {
					return v
				}
			}
		}
		place = func(node int) vec {
			if node == 0 {
				return vec(row(path, i, 3))
			}
			return place(parent[node]).add(turned(parent[node], vec(*doc.Nodes[node].Translation)))
		}
		for name, j := range joints {
			node := int(humans[name].(map[string]any)["node"].(float64))
			if got, want := place(node), upright(m.Frames[i][j].Position); !near(got, want, 0.0005) {
				t.Fatalf("frame %d: %s is at %.3f, want %.3f", i, name, got, want)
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
		hidden := 0
		for index, l := range limbs {
			node := index + 1
			outputs := map[string]int{}
			for _, c := range animation.Channels {
				if c.Target.Node == node {
					outputs[c.Target.Path] = animation.Samplers[c.Sampler].Output
				}
			}
			for i := range m.Frames {
				f := &m.Frames[i]
				there := f[l.from[0]].State != motion.Missing && f[l.from[1]].State != motion.Missing && f[l.to[0]].State != motion.Missing && f[l.to[1]].State != motion.Missing
				if scale, ok := outputs["scale"]; ok {
					if got := row(scale, i, 3); (got[0] == 1) != there {
						t.Fatalf("%s frame %d: %s is shown wrongly", name, i, l.name)
					}
				} else if !there {
					t.Fatalf("%s frame %d: %s is missing but cannot be hidden", name, i, l.name)
				}
				if !there {
					hidden++
					continue
				}
				at, q := row(outputs["translation"], i, 3), row(outputs["rotation"], i, 4)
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
		}
		if (name == "throw-gaps.rgm") != (hidden > 0) {
			t.Errorf("%s hides %d pieces", name, hidden)
		}
	}
}

func TestUnknownFormat(t *testing.T) {
	if err := Write(&bytes.Buffer{}, load(t, "throw-standard.rgm"), "fbx"); err == nil {
		t.Error("accepted")
	}
}
