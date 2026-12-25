// Package export writes a motion in formats that other tools already read:
//
//	csv  spreadsheets and statistics; metres, z up
//	trc  biomechanics (OpenSim and others); millimetres, y up
//	bvh  character animation; centimetres, y up, a skeleton with joint turns
//	vrma VRM figures; metres, y up, the turns of a humanoid's bones
//	glb  any 3D viewer; metres, y up, an animated figure made of simple shapes
//
// The files hold what the motion holds: joint positions, and whether a joint was
// measured or only estimated, as far as the format has a place for that. csv
// names the state of every joint, trc leaves a gap wherever nothing was measured,
// and glb paints limbs on estimated joints pale. bvh and vrma carry turns and
// nothing else: they bridge gaps by holding the last turn, and a guess looks like
// a measurement. No file carries a name, date or place.
package export

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/Hosi121/rangle/motion"
)

// Formats lists the accepted names.
var Formats = []string{"csv", "trc", "bvh", "vrma", "glb"}

// Write converts m. The result is the same for the same motion.
func Write(w io.Writer, m *motion.Motion, format string) error {
	if len(m.Frames) < 2 || !(m.FrameRate > 0) {
		return fmt.Errorf("a motion needs two frames and a frame rate")
	}
	switch format {
	case "csv":
		return writeCSV(w, m)
	case "trc":
		return writeTRC(w, m)
	case "bvh":
		return writeBVH(w, m)
	case "vrma":
		return writeVRMA(w, m)
	case "glb":
		return writeGLB(w, m)
	}
	return fmt.Errorf("unknown format %q, want one of %s", format, strings.Join(Formats, ", "))
}

func decimal(v float64, digits int) string {
	if v = math.Round(v*math.Pow10(digits)) / math.Pow10(digits); v == 0 {
		v = 0 // no "-0.000"
	}
	return strconv.FormatFloat(v, 'f', digits, 64)
}

var stateNames = map[motion.State]string{motion.Missing: "missing", motion.Estimated: "estimated", motion.Measured: "measured"}

func writeCSV(w io.Writer, m *motion.Motion) error {
	var b strings.Builder
	b.WriteString("time_s")
	for _, name := range motion.JointNames {
		fmt.Fprintf(&b, ",%[1]s_x_m,%[1]s_y_m,%[1]s_z_m,%[1]s_state", name)
	}
	for i := range m.Frames {
		b.WriteString("\n" + decimal(float64(i)/m.FrameRate, 6))
		for _, s := range m.Frames[i] {
			for _, v := range s.Position {
				b.WriteString(",")
				if s.State != motion.Missing {
					b.WriteString(decimal(v, 3))
				}
			}
			b.WriteString("," + stateNames[s.State])
		}
	}
	b.WriteString("\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// writeTRC follows the layout OpenSim reads: x forward, y up, z to the right,
// and empty cells for gaps. The format has no place for a doubt, so a joint that
// was only estimated is a gap too.
func writeTRC(w io.Writer, m *motion.Motion) error {
	var b strings.Builder
	rate := decimal(m.FrameRate, 3)
	fmt.Fprintf(&b, "PathFileType\t4\t(X/Y/Z)\tmotion.trc\n")
	fmt.Fprintf(&b, "DataRate\tCameraRate\tNumFrames\tNumMarkers\tUnits\tOrigDataRate\tOrigDataStartFrame\tOrigNumFrames\n")
	fmt.Fprintf(&b, "%s\t%s\t%d\t%d\tmm\t%s\t1\t%d\n", rate, rate, len(m.Frames), motion.Joints, rate, len(m.Frames))
	b.WriteString("Frame#\tTime")
	for _, name := range motion.JointNames {
		b.WriteString("\t" + name + "\t\t")
	}
	b.WriteString("\n\t")
	for j := range motion.Joints {
		fmt.Fprintf(&b, "\tX%d\tY%d\tZ%d", j+1, j+1, j+1)
	}
	b.WriteString("\n\n")
	for i := range m.Frames {
		fmt.Fprintf(&b, "%d\t%s", i+1, decimal(float64(i)/m.FrameRate, 6))
		for _, s := range m.Frames[i] {
			if s.State != motion.Measured {
				b.WriteString("\t\t\t")
				continue
			}
			p := s.Position
			fmt.Fprintf(&b, "\t%s\t%s\t%s", decimal(p[0]*1000, 1), decimal(p[2]*1000, 1), decimal(-p[1]*1000, 1))
		}
		b.WriteString("\t\n") // OpenSim ends rows like this, too: it drops the last cell of a row if that is empty
	}
	_, err := io.WriteString(w, b.String())
	return err
}
