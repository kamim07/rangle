package export

import (
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/Hosi121/rangle/internal/motion"
)

// writeBVH describes the movement as turns of a fixed skeleton.
func writeBVH(w io.Writer, m *motion.Motion) error {
	points, shown := filled(m)
	bones := skeleton(points, shown)

	var b strings.Builder
	b.WriteString("HIERARCHY\n")
	var tree func(i, depth int)
	tree = func(i, depth int) {
		pad, o := strings.Repeat("\t", depth), bones[i].offset.mul(100)
		kind, channels := "JOINT", "3"
		if i == 0 {
			kind, channels = "ROOT", "6 Xposition Yposition Zposition"
		}
		fmt.Fprintf(&b, "%s%s %s\n%s{\n%s\tOFFSET %s %s %s\n%s\tCHANNELS %s Zrotation Xrotation Yrotation\n", pad, kind, bones[i].name, pad,
			pad, decimal(o[0], 3), decimal(o[1], 3), decimal(o[2], 3), pad, channels)
		for k := i + 1; k < len(bones); k++ {
			if bones[k].parent == i {
				tree(k, depth+1)
			}
		}
		if t := bones[i].tip.mul(100); t != (vec{}) {
			fmt.Fprintf(&b, "%s\tEnd Site\n%s\t{\n%s\t\tOFFSET %s %s %s\n%s\t}\n", pad, pad, pad, decimal(t[0], 3), decimal(t[1], 3), decimal(t[2], 3), pad)
		}
		fmt.Fprintf(&b, "%s}\n", pad)
	}
	tree(0, 0)

	fmt.Fprintf(&b, "MOTION\nFrames: %d\nFrame Time: %s\n", len(points), decimal(1/m.FrameRate, 7))
	before := make([][3]float64, len(bones))
	for i := range points {
		world := turnsOf(&points[i])
		root := points[i][hips[0]].mid(points[i][hips[1]]).mul(100)
		fmt.Fprintf(&b, "%s %s %s", decimal(root[0], 3), decimal(root[1], 3), decimal(root[2], 3))
		// The hierarchy is written depth first; bones are listed in that order.
		for k := range bones {
			local := world[k]
			if p := bones[k].parent; p >= 0 {
				local = local.under(world[p])
			}
			before[k] = angles(local, before[k])
			fmt.Fprintf(&b, " %s %s %s", decimal(before[k][0], 4), decimal(before[k][1], 4), decimal(before[k][2], 4))
		}
		b.WriteByte('\n')
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// angles splits a turn into rotations about z, x and y, in degrees, applied in
// that order from the parent inwards, and picks the variant closest to the
// previous frame so that no channel jumps by a full circle.
func angles(t turn, before [3]float64) [3]float64 {
	// R = Rz Rx Ry; element [row][column] is t[column][row].
	x := math.Asin(min(max(t[1][2], -1), 1))
	var z, y float64
	if math.Abs(t[1][2]) < 0.999999 {
		z, y = math.Atan2(-t[1][0], t[1][1]), math.Atan2(-t[0][2], t[2][2])
	} else {
		z = math.Atan2(t[0][1], t[0][0])
	}
	const degrees = 180 / math.Pi
	variants := [2][3]float64{{z * degrees, x * degrees, y * degrees}, {z*degrees + 180, 180 - x*degrees, y*degrees + 180}}
	best, least := variants[0], math.Inf(1)
	for _, v := range variants {
		far := 0.0
		for k := range v {
			v[k] -= 360 * math.Round((v[k]-before[k])/360)
			far += math.Abs(v[k] - before[k])
		}
		if far < least-1e-9 {
			best, least = v, far
		}
	}
	return best
}
