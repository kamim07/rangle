package motion

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// A motion file is everything a viewer receives: joint positions and nothing
// about the person's looks.
//
//	offset size  field
//	0      8     "RANGLEM1"
//	8      2     frame count
//	10     1     joints per frame, always 20
//	11     1     flags; bit 0: standard body, other bits zero
//	12     4     float32 frames per second
//	16     2     typical position error estimated by the solver, millimetres
//	18     1     cameras used
//	19     1     percentage of joints measured by two or more cameras
//	20     120×n 20 × int16[3], millimetres, z up, floor at zero
//	…      3×n   one bit per joint: measured (1) or filled in from its neighbours (0)
//
// An unknown joint is (-32768,-32768,-32768) with its bit clear.
const (
	motionMagic       = "RANGLEM1"
	motionHeaderBytes = 20
	motionFrameBytes  = Joints*6 + 3
	absent            = math.MinInt16

	MaxMotionFrames = 1800
	MaxMotionBytes  = motionHeaderBytes + MaxMotionFrames*motionFrameBytes
	// Limits for the length of a link. The odd tenth of a millimetre keeps them
	// away from every length that whole millimetres can form, so all readers
	// decide alike whatever their last bit is.
	standardTolerance = 0.0031 // rounding both ends to a millimetre
	longestLink       = 0.0501
	shortestLink      = 0.0301
)

var ErrMotion = errors.New("invalid motion file")

type State uint8

const (
	Missing State = iota
	Estimated
	Measured
)

// Sample is one joint in metres: z is up and the floor is at zero.
type Sample struct {
	Position [3]float64
	State    State
}

type Pose [Joints]Sample

type Motion struct {
	FrameRate float64
	// Standard is true when the subject's own proportions were replaced by the
	// published standard body. Parse proves the claim, it does not trust it.
	Standard        bool
	Cameras         int
	ErrorMM         int
	MeasuredPercent int
	Frames          []Pose
}

func motionError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMotion, fmt.Sprintf(format, args...))
}

// Duration is the time of the last frame.
func (m *Motion) Duration() float64 { return float64(len(m.Frames)-1) / m.FrameRate }

func (m *Motion) AppendBinary(out []byte) ([]byte, error) {
	if len(m.Frames) < 2 || len(m.Frames) > MaxMotionFrames {
		return nil, motionError("%d frames, want 2..%d", len(m.Frames), MaxMotionFrames)
	}
	if m.Cameras < 0 || m.Cameras > 255 || m.ErrorMM < 0 || m.ErrorMM > 65535 || m.MeasuredPercent < 0 || m.MeasuredPercent > 100 {
		return nil, motionError("summary is out of range")
	}
	start := len(out)
	out = append(out, motionMagic...)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(m.Frames)))
	flags := byte(0)
	if m.Standard {
		flags = 1
	}
	out = append(out, Joints, flags)
	out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(m.FrameRate)))
	out = binary.LittleEndian.AppendUint16(out, uint16(m.ErrorMM))
	out = append(out, byte(m.Cameras), byte(m.MeasuredPercent))
	for i := range m.Frames {
		for _, s := range m.Frames[i] {
			for _, v := range s.Position {
				q := int16(absent)
				if s.State != Missing {
					mm := math.Round(v * 1000)
					if !(math.Abs(mm) <= math.MaxInt16) {
						return nil, motionError("position is out of range")
					}
					q = int16(mm)
				}
				out = binary.LittleEndian.AppendUint16(out, uint16(q))
			}
		}
	}
	for i := range m.Frames {
		bits := uint32(0)
		for j, s := range m.Frames[i] {
			if s.State == Measured {
				bits |= 1 << j
			}
		}
		out = append(out, byte(bits), byte(bits>>8), byte(bits>>16))
	}
	if _, err := ParseMotion(out[start:]); err != nil {
		return nil, err
	}
	return out, nil
}

// ParseMotion accepts exactly the layout above, and only a moving human figure:
// link lengths must be plausible, and must equal the standard body when the
// file says so. A file that parses therefore cannot hold a hidden payload in a
// spare field, and a standard file cannot hold the subject's proportions.
func ParseMotion(data []byte) (*Motion, error) {
	if len(data) < motionHeaderBytes || string(data[:8]) != motionMagic {
		return nil, motionError("missing %s header", motionMagic)
	}
	le := binary.LittleEndian
	n := int(le.Uint16(data[8:]))
	if n < 2 || n > MaxMotionFrames || len(data) != motionHeaderBytes+n*motionFrameBytes {
		return nil, motionError("%d bytes do not match %d frames", len(data), n)
	}
	if data[10] != Joints || data[11]&^1 != 0 || data[19] > 100 {
		return nil, motionError("unknown joint layout, flags or summary")
	}
	m := &Motion{FrameRate: float64(math.Float32frombits(le.Uint32(data[12:]))), Standard: data[11] == 1,
		ErrorMM: int(le.Uint16(data[16:])), Cameras: int(data[18]), MeasuredPercent: int(data[19]), Frames: make([]Pose, n)}
	if !(m.FrameRate >= 1 && m.FrameRate <= 240) {
		return nil, motionError("frame rate is outside 1..240")
	}
	bitsAt := motionHeaderBytes + n*Joints*6
	present := 0
	for i := range n {
		row := data[motionHeaderBytes+i*Joints*6:]
		b := data[bitsAt+3*i:]
		bits := uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
		if bits>>Joints != 0 {
			return nil, motionError("reserved bits are set")
		}
		for j := range Joints {
			var q [3]int16
			gone := 0
			for k := range 3 {
				q[k] = int16(le.Uint16(row[6*j+2*k:]))
				if q[k] == absent {
					gone++
				}
			}
			measured := bits>>j&1 == 1
			switch {
			case gone == 3 && !measured:
				continue
			case gone != 0:
				return nil, motionError("frame %d %s is partly missing", i, JointNames[j])
			}
			present++
			s := &m.Frames[i][j]
			s.State = Estimated
			if measured {
				s.State = Measured
			}
			for k := range 3 {
				s.Position[k] = float64(q[k]) / 1000
			}
		}
	}
	if present == 0 {
		return nil, motionError("no joint is present")
	}
	if name := m.unlikelyLink(); name != "" {
		return nil, motionError("%s length does not belong to a person", name)
	}
	return m, nil
}

// unlikelyLink names a visible link whose length no person has, if there is one.
func (m *Motion) unlikelyLink() string {
	body := bodyOf(StandardStature)
	for i := range m.Frames {
		pose := &m.Frames[i]
		for _, l := range links {
			if pose[l.from[0]].State == Missing || pose[l.from[1]].State == Missing ||
				pose[l.to[0]].State == Missing || pose[l.to[1]].State == Missing {
				continue
			}
			a, b := l.ends(func(j int) vec3 { return vecOf(pose[j].Position) })
			d, usual := a.distance(b), body[l.segment]
			likely := d <= 2.2*usual+longestLink && 0.3*usual-shortestLink <= d
			if m.Standard {
				likely = math.Abs(d-usual) <= standardTolerance
			}
			if !likely {
				return segments[l.segment].name
			}
		}
	}
	return ""
}
