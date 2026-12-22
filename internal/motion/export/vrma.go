package export

import (
	"io"
	"math"

	"github.com/Hosi121/rangle/internal/motion"
)

// ankleHeight is how high an ankle is above the ground, as a share of the leg.
const ankleHeight = 0.096

// writeVRMA writes a VRM Animation 1.0: only the turns of a humanoid's bones and
// the path of its hips, to be played by any VRM figure.
// https://github.com/vrm-c/vrm-specification/tree/master/specification/VRMC_vrm_animation-1.0
func writeVRMA(w io.Writer, m *motion.Motion) error {
	points, shown := filled(m)
	bones := skeleton(points, shown)
	p := newPacker()
	humans := map[string]any{}
	for i, b := range bones {
		offset := [3]float64(b.offset)
		if i == 0 {
			// Players scale the path of the hips by their resting height.
			offset[1] = -(bones[2].offset[1] + bones[3].offset[1]) * (1 + ankleHeight)
		}
		p.doc.Nodes = append(p.doc.Nodes, gltfNode{Name: b.name, Translation: &offset})
		if b.parent >= 0 {
			parent := &p.doc.Nodes[b.parent]
			parent.Children = append(parent.Children, i)
		}
		humans[b.human] = map[string]int{"node": i}
	}
	p.doc.Used = []string{"VRMC_vrm_animation"}
	p.doc.Extensions = map[string]any{"VRMC_vrm_animation": map[string]any{"specVersion": "1.0", "humanoid": map[string]any{"humanBones": humans}}}

	turns := make([][]float32, len(bones))
	before := make([]quaternion, len(bones))
	var path []float32
	for i := range points {
		world := turnsOf(&points[i])
		for k, b := range bones {
			local := world[k]
			if b.parent >= 0 {
				local = local.under(world[b.parent])
			}
			q := local.quaternion()
			if q[0]*before[k][0]+q[1]*before[k][1]+q[2]*before[k][2]+q[3]*before[k][3] < 0 {
				q = quaternion{-q[0], -q[1], -q[2], -q[3]}
			}
			before[k] = q
			turns[k] = append(turns[k], float32(q[0]), float32(q[1]), float32(q[2]), float32(q[3]))
		}
		root := points[i][hips[0]].mid(points[i][hips[1]])
		path = append(path, float32(root[0]), float32(root[1]), float32(root[2]))
	}
	clock := p.clock(len(points), m.FrameRate)
	animation := gltfAnimation{Name: "motion"}
	animation.channel(0, "translation", "LINEAR", clock, p.floats(path, 3, 0, false))
	for k := range bones {
		animation.channel(k, "rotation", "LINEAR", clock, p.floats(turns[k], 4, 0, false))
	}
	return p.finish(w, animation)
}

// quaternion converts a turn whose axes are unit vectors.
func (t turn) quaternion() quaternion {
	x, y, z := t[0], t[1], t[2]
	var q quaternion
	switch trace := x[0] + y[1] + z[2]; {
	case trace > 0:
		q = quaternion{y[2] - z[1], z[0] - x[2], x[1] - y[0], trace + 1}
	case x[0] > y[1] && x[0] > z[2]:
		q = quaternion{1 + x[0] - y[1] - z[2], y[0] + x[1], z[0] + x[2], y[2] - z[1]}
	case y[1] > z[2]:
		q = quaternion{y[0] + x[1], 1 + y[1] - x[0] - z[2], z[1] + y[2], z[0] - x[2]}
	default:
		q = quaternion{z[0] + x[2], z[1] + y[2], 1 + z[2] - x[0] - y[1], x[1] - y[0]}
	}
	n := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	return quaternion{q[0] / n, q[1] / n, q[2] / n, q[3] / n}
}
