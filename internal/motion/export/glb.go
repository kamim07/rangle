package export

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"

	"github.com/Hosi121/rangle/internal/motion"
)

// limb is one rigid piece of the shown figure: a rounded cone between two
// places. Rigid pieces need no skinning, so every glTF viewer can play them.
type limb struct {
	name     string
	from, to [2]int
	r0, r1   float64 // metres
	paint    int
}

const (
	neutral = iota
	leftSide
	rightSide
)

var limbs = func() []limb {
	rows := []limb{
		{"trunk", hips, shoulders, 0.105, 0.115, neutral},
		{"hips", one(motion.LeftHip), one(motion.RightHip), 0.085, 0.085, neutral},
		{"shoulders", one(motion.LeftShoulder), one(motion.RightShoulder), 0.052, 0.052, neutral},
		{"neck", shoulders, one(motion.Head), 0.050, 0.046, neutral},
		{"head", one(motion.Head), one(motion.Head), 0.100, 0.100, neutral},
		{"nose", one(motion.Head), one(motion.Nose), 0.024, 0.016, neutral},
	}
	for side, prefix := range [2]string{"left_", "right_"} {
		add := func(name string, a, b int, r0, r1 float64) {
			rows = append(rows, limb{prefix + name, one(a + side), one(b + side), r0, r1, leftSide + side})
		}
		add("upper_arm", motion.LeftShoulder, motion.LeftElbow, 0.045, 0.036)
		add("forearm", motion.LeftElbow, motion.LeftWrist, 0.036, 0.024)
		add("hand", motion.LeftWrist, motion.LeftHand, 0.028, 0.022)
		add("thigh", motion.LeftHip, motion.LeftKnee, 0.075, 0.050)
		add("shank", motion.LeftKnee, motion.LeftAnkle, 0.050, 0.032)
		add("foot", motion.LeftAnkle, motion.LeftToe, 0.034, 0.028)
		add("heel", motion.LeftAnkle, motion.LeftHeel, 0.034, 0.030)
	}
	return rows
}()

type gltf struct {
	Asset struct {
		Version   string `json:"version"`
		Generator string `json:"generator"`
	} `json:"asset"`
	Scene  int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes       []gltfNode       `json:"nodes"`
	Meshes      []gltfMesh       `json:"meshes,omitempty"`
	Materials   []gltfMaterial   `json:"materials,omitempty"`
	Animations  []gltfAnimation  `json:"animations"`
	Accessors   []gltfAccessor   `json:"accessors"`
	BufferViews []gltfBufferView `json:"bufferViews"`
	Buffers     []gltfBuffer     `json:"buffers"`
	Used        []string         `json:"extensionsUsed,omitempty"`
	Extensions  map[string]any   `json:"extensions,omitempty"`
}
type gltfNode struct {
	Name        string      `json:"name"`
	Mesh        *int        `json:"mesh,omitempty"`
	Children    []int       `json:"children,omitempty"`
	Translation *[3]float64 `json:"translation,omitempty"`
}
type gltfMesh struct {
	Name       string          `json:"name"`
	Primitives []gltfPrimitive `json:"primitives"`
}
type gltfPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    int            `json:"indices"`
	Material   int            `json:"material"`
}
type gltfMaterial struct {
	Name string `json:"name"`
	PBR  struct {
		Colour    [4]float64 `json:"baseColorFactor"`
		Metallic  float64    `json:"metallicFactor"`
		Roughness float64    `json:"roughnessFactor"`
	} `json:"pbrMetallicRoughness"`
}
type gltfAnimation struct {
	Name     string        `json:"name"`
	Samplers []gltfSampler `json:"samplers"`
	Channels []gltfChannel `json:"channels"`
}
type gltfSampler struct {
	Input         int    `json:"input"`
	Output        int    `json:"output"`
	Interpolation string `json:"interpolation"`
}
type gltfChannel struct {
	Sampler int `json:"sampler"`
	Target  struct {
		Node int    `json:"node"`
		Path string `json:"path"`
	} `json:"target"`
}
type gltfAccessor struct {
	View  int       `json:"bufferView"`
	Type  string    `json:"type"`
	Kind  int       `json:"componentType"`
	Count int       `json:"count"`
	Min   []float32 `json:"min,omitempty"`
	Max   []float32 `json:"max,omitempty"`
}
type gltfBufferView struct {
	Buffer int `json:"buffer"`
	Offset int `json:"byteOffset"`
	Length int `json:"byteLength"`
	Target int `json:"target,omitempty"`
}
type gltfBuffer struct {
	Length int `json:"byteLength"`
}

const (
	gltfFloat, gltfShort      = 5126, 5123
	gltfVertices, gltfFaces   = 34962, 34963
	glbMagic, glbJSON, glbBin = 0x46546C67, 0x4E4F534A, 0x004E4942
)

// packer collects numbers in the binary part and describes them.
type packer struct {
	doc  *gltf
	data []byte
}

func (p *packer) view(from, target int) int {
	p.doc.BufferViews = append(p.doc.BufferViews, gltfBufferView{Offset: from, Length: len(p.data) - from, Target: target})
	for len(p.data)%4 != 0 {
		p.data = append(p.data, 0)
	}
	return len(p.doc.BufferViews) - 1
}

// floats stores rows of size numbers; bounded adds the range that glTF demands
// for positions and times.
func (p *packer) floats(values []float32, size, target int, bounded bool) int {
	from := len(p.data)
	a := gltfAccessor{Type: [5]string{"", "SCALAR", "", "VEC3", "VEC4"}[size], Kind: gltfFloat, Count: len(values) / size}
	if bounded {
		a.Min, a.Max = append([]float32(nil), values[:size]...), append([]float32(nil), values[:size]...)
	}
	for i, v := range values {
		p.data = binary.LittleEndian.AppendUint32(p.data, math.Float32bits(v))
		if bounded {
			a.Min[i%size], a.Max[i%size] = min(a.Min[i%size], v), max(a.Max[i%size], v)
		}
	}
	a.View = p.view(from, target)
	p.doc.Accessors = append(p.doc.Accessors, a)
	return len(p.doc.Accessors) - 1
}

func (p *packer) faces(index []uint16) int {
	from := len(p.data)
	for _, v := range index {
		p.data = binary.LittleEndian.AppendUint16(p.data, v)
	}
	p.doc.Accessors = append(p.doc.Accessors, gltfAccessor{View: p.view(from, gltfFaces), Type: "SCALAR", Kind: gltfShort, Count: len(index)})
	return len(p.doc.Accessors) - 1
}

// roundCone is a closed surface around the y axis from 0 to length.
func roundCone(length, r0, r1 float64) (positions, normals []float32, index []uint16) {
	const around, cap = 14, 5
	var rings [][3]float64 // height, radius, slope angle of the normal
	for i := 1; i <= cap; i++ {
		s, c := math.Sincos(-math.Pi/2 + math.Pi/2*float64(i)/cap)
		rings = append(rings, [3]float64{r0 * s, r0 * c, math.Asin(s)})
	}
	for i := range cap {
		s, c := math.Sincos(math.Pi / 2 * float64(i) / cap)
		rings = append(rings, [3]float64{length + r1*s, r1 * c, math.Asin(s)})
	}
	point := func(y, r, slope, turn float64) {
		s, c := math.Sincos(turn)
		up, out := math.Sincos(slope)
		positions = append(positions, float32(r*c), float32(y), float32(r*s))
		normals = append(normals, float32(out*c), float32(up), float32(out*s))
	}
	point(-r0, 0, -math.Pi/2, 0)
	for _, ring := range rings {
		for k := range around {
			point(ring[0], ring[1], ring[2], 2*math.Pi*float64(k)/around)
		}
	}
	top := uint16(1 + len(rings)*around)
	point(length+r1, 0, math.Pi/2, 0)
	at := func(ring, k int) uint16 { return uint16(1 + ring*around + k%around) }
	for k := range around {
		index = append(index, 0, at(0, k), at(0, k+1))
		for r := range len(rings) - 1 {
			index = append(index, at(r, k), at(r+1, k), at(r, k+1), at(r, k+1), at(r+1, k), at(r+1, k+1))
		}
		index = append(index, top, at(len(rings)-1, k+1), at(len(rings)-1, k))
	}
	return positions, normals, index
}

type quaternion [4]float64 // x, y, z, w

func (a quaternion) times(b quaternion) quaternion {
	return quaternion{
		a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1],
		a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3],
		a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2],
	}
}

// between is the shortest turn that carries unit vector a to unit vector b.
func between(a, b vec) quaternion {
	c, d := a.cross(b), 1+a.dot(b)
	if d < 1e-6 {
		spare := vec{1, 0, 0}
		if math.Abs(a[0]) > 0.9 {
			spare = vec{0, 0, 1}
		}
		c, d = a.cross(spare).unit(vec{}), 0
	}
	n := math.Sqrt(c.dot(c) + d*d)
	return quaternion{c[0] / n, c[1] / n, c[2] / n, d / n}
}

func writeGLB(w io.Writer, m *motion.Motion) error {
	points, shown := filled(m)
	p := newPacker()
	doc := p.doc
	doc.Nodes = append(doc.Nodes, gltfNode{Name: "figure"})
	for _, paint := range []struct {
		name string
		rgb  [3]float64
	}{{"middle", [3]float64{0.80, 0.75, 0.68}}, {"left", [3]float64{0.15, 0.52, 0.79}}, {"right", [3]float64{0.90, 0.32, 0.08}}} {
		material := gltfMaterial{Name: paint.name}
		material.PBR.Colour = [4]float64{paint.rgb[0], paint.rgb[1], paint.rgb[2], 1}
		material.PBR.Roughness = 0.7
		doc.Materials = append(doc.Materials, material)
	}
	clock := p.clock(len(points), m.FrameRate)
	animation := gltfAnimation{Name: "motion"}
	for _, l := range limbs {
		length := span(points, shown, l.from, l.to)
		positions, normals, index := roundCone(length, l.r0, l.r1)
		mesh := len(doc.Meshes)
		doc.Meshes = append(doc.Meshes, gltfMesh{Name: l.name, Primitives: []gltfPrimitive{{
			Attributes: map[string]int{"POSITION": p.floats(positions, 3, gltfVertices, true), "NORMAL": p.floats(normals, 3, gltfVertices, false)},
			Indices:    p.faces(index), Material: l.paint,
		}}})
		node := len(doc.Nodes)
		doc.Nodes = append(doc.Nodes, gltfNode{Name: l.name, Mesh: &mesh})
		doc.Nodes[0].Children = append(doc.Nodes[0].Children, node)

		var places, turns, sizes []float32
		direction, orientation := vec{0, 1, 0}, quaternion{0, 0, 0, 1}
		hidden := false
		for i := range points {
			at := points[i][l.from[0]].mid(points[i][l.from[1]])
			next := points[i][l.to[0]].mid(points[i][l.to[1]]).sub(at).unit(direction)
			orientation = between(direction, next).times(orientation)
			n := math.Sqrt(orientation[0]*orientation[0] + orientation[1]*orientation[1] + orientation[2]*orientation[2] + orientation[3]*orientation[3])
			for k := range orientation {
				orientation[k] /= n
				turns = append(turns, float32(orientation[k]))
			}
			direction = next
			size := float32(0)
			if s := &shown[i]; s[l.from[0]] && s[l.from[1]] && s[l.to[0]] && s[l.to[1]] {
				size = 1
			} else {
				hidden = true
			}
			places = append(places, float32(at[0]), float32(at[1]), float32(at[2]))
			sizes = append(sizes, size, size, size)
		}
		animation.channel(node, "translation", "LINEAR", clock, p.floats(places, 3, 0, false))
		animation.channel(node, "rotation", "LINEAR", clock, p.floats(turns, 4, 0, false))
		if hidden {
			animation.channel(node, "scale", "STEP", clock, p.floats(sizes, 3, 0, false))
		}
	}
	return p.finish(w, animation)
}

// channel animates one property of one node.
func (a *gltfAnimation) channel(node int, path, interpolation string, input, output int) {
	a.Samplers = append(a.Samplers, gltfSampler{Input: input, Output: output, Interpolation: interpolation})
	c := gltfChannel{Sampler: len(a.Samplers) - 1}
	c.Target.Node, c.Target.Path = node, path
	a.Channels = append(a.Channels, c)
}

func newPacker() *packer {
	p := &packer{doc: &gltf{}}
	p.doc.Asset.Version, p.doc.Asset.Generator = "2.0", "rangle-motion"
	p.doc.Scenes = append(p.doc.Scenes, struct {
		Nodes []int `json:"nodes"`
	}{[]int{0}})
	return p
}

// clock stores the times of all frames, which every channel shares.
func (p *packer) clock(frames int, rate float64) int {
	times := make([]float32, frames)
	for i := range times {
		times[i] = float32(float64(i) / rate)
	}
	return p.floats(times, 1, 0, true)
}

// finish writes the binary container.
func (p *packer) finish(w io.Writer, animation gltfAnimation) error {
	doc := p.doc
	doc.Animations = []gltfAnimation{animation}
	doc.Buffers = []gltfBuffer{{Length: len(p.data)}}

	text, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	for len(text)%4 != 0 {
		text = append(text, ' ')
	}
	le := binary.LittleEndian
	head := le.AppendUint32(nil, glbMagic)
	head = le.AppendUint32(head, 2)
	head = le.AppendUint32(head, uint32(12+8+len(text)+8+len(p.data)))
	head = le.AppendUint32(head, uint32(len(text)))
	head = le.AppendUint32(head, glbJSON)
	middle := le.AppendUint32(nil, uint32(len(p.data)))
	middle = le.AppendUint32(middle, glbBin)
	for _, part := range [][]byte{head, text, middle, p.data} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}
