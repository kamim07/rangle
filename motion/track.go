package motion

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// A track is everything one phone may send: joint coordinates and timing.
//
//	offset size  field
//	0      8     "RANGLEK1"
//	8      2     analysed image width, pixels
//	10     2     analysed image height, pixels
//	12     2     frame count
//	14     1     joints per frame, always 20
//	15     1     flags; bit 0: the up vector is known, other bits zero
//	16     12    float32[3] up direction in camera axes (x right, y down, z forward)
//	28     4     float32 uncertainty of the clock, seconds, see Track.ClockSigma
//	32     8     float64 time of the first frame, seconds: on the session clock at
//	             most 1e9 away from zero and so never a calendar time, on the
//	             phone's own clock 0 to 3600, within the hour
//	40     104×n uint32 microseconds since the first frame, then
//	             20 × (uint16 x, uint16 y, uint8 confidence)
//
// Every frame costs exactly 104 bytes and the length must match the frame
// count, so there is no field in which a picture could travel.
const (
	trackMagic       = "RANGLEK1"
	trackHeaderBytes = 40
	trackFrameBytes  = 4 + Joints*5

	MinTrackFrames = 15
	MaxTrackFrames = 1800
	maxTrackSpan   = 30.0   // seconds
	minTrackStep   = 1000.0 // microseconds

	// NoClock is the ClockSigma of a phone whose times have nothing to do with
	// those of any other phone. More than that is the error of its own clock.
	NoClock     = 1.0
	maxOwnClock = 60.0
	hour        = 3600.0
	// MaxTrackBytes bounds a request body before any parsing.
	MaxTrackBytes = trackHeaderBytes + MaxTrackFrames*trackFrameBytes
)

var ErrTrack = errors.New("invalid joint track")

// Point is one joint in the analysed image, in pixels. Zero confidence means
// the joint was not seen; its coordinates are then zero as well.
type Point struct{ X, Y, Confidence float64 }

type TrackFrame struct {
	Time   float64 // seconds, on the clock that ClockSigma speaks of
	Points [Joints]Point
}

type Track struct {
	Width, Height int
	Up            [3]float64 // unit vector, or zero when the phone has no sensor
	// ClockSigma says what the times of the frames mean.
	//   - Up to 1 they are on a clock that all phones share after comparing
	//     theirs, and this is the standard deviation of the error in seconds.
	//     Solve believes them up to 0.2.
	//   - Exactly 1 (NoClock) they mean nothing outside this track.
	//   - Above 1, up to 60, they are what the phone's own clock said, as the
	//     network has set it, and this is again the standard deviation of its
	//     error. The first time is within the hour, 0 to 3600: enough to tell
	//     recordings apart, and neither day nor hour of anybody's recording.
	ClockSigma float64
	Frames     []TrackFrame
}

// ownClock tells that the times are those of the phone's own clock.
func (t *Track) ownClock() bool { return t.ClockSigma > NoClock }

func trackError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrTrack, fmt.Sprintf(format, args...))
}

func (t *Track) validate() error {
	if t.Width < 64 || t.Width > 4096 || t.Height < 64 || t.Height > 4096 {
		return trackError("image size %dx%d is outside 64..4096", t.Width, t.Height)
	}
	if n := len(t.Frames); n < MinTrackFrames || n > MaxTrackFrames {
		return trackError("%d frames, want %d..%d", n, MinTrackFrames, MaxTrackFrames)
	}
	if !(t.ClockSigma >= 0 && t.ClockSigma <= maxOwnClock) {
		return trackError("clock uncertainty is outside 0..%g s", maxOwnClock)
	}
	if n := vecOf(t.Up).norm(); n != 0 && !(math.Abs(n-1) < 1e-3) {
		return trackError("up direction is not a unit vector")
	}
	first := t.Frames[0].Time
	// Seconds since 1970 are refused on purpose: a track must not say on which
	// day somebody was recorded.
	if !(math.Abs(first) <= 1e9) {
		return trackError("time origin is out of range")
	}
	if t.ownClock() && !(first >= 0 && first < hour) {
		return trackError("the time of a phone's own clock is not within the hour")
	}
	before := -minTrackStep
	for i := range t.Frames {
		f := &t.Frames[i]
		// Whole microseconds, as in the file: sums of fractions would refuse
		// some tracks that sit exactly on a limit.
		at := math.Round((f.Time - first) * 1e6)
		if !(at-before >= minTrackStep && at <= maxTrackSpan*1e6) {
			return trackError("frame %d is not in time order within %g s", i, maxTrackSpan)
		}
		before = at
		for j, p := range f.Points {
			if !(p.Confidence >= 0 && p.Confidence <= 1) ||
				!(p.X >= 0 && p.X <= float64(t.Width)) || !(p.Y >= 0 && p.Y <= float64(t.Height)) ||
				p.Confidence == 0 && (p.X != 0 || p.Y != 0) {
				return trackError("frame %d %s is outside the image", i, JointNames[j])
			}
		}
	}
	return nil
}

// AppendBinary writes the canonical form of a track.
func (t *Track) AppendBinary(out []byte) ([]byte, error) {
	if err := t.validate(); err != nil {
		return nil, err
	}
	out = append(out, trackMagic...)
	out = binary.LittleEndian.AppendUint16(out, uint16(t.Width))
	out = binary.LittleEndian.AppendUint16(out, uint16(t.Height))
	out = binary.LittleEndian.AppendUint16(out, uint16(len(t.Frames)))
	flags := byte(0)
	if t.Up != [3]float64{} {
		flags = 1
	}
	out = append(out, Joints, flags)
	for _, v := range t.Up {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(v)))
	}
	out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(t.ClockSigma)))
	first := t.Frames[0].Time
	out = binary.LittleEndian.AppendUint64(out, math.Float64bits(first))
	for i := range t.Frames {
		f := &t.Frames[i]
		out = binary.LittleEndian.AppendUint32(out, uint32(math.Round((f.Time-first)*1e6)))
		for _, p := range f.Points {
			c := byte(math.Round(p.Confidence * 255))
			if c == 0 {
				p = Point{}
			}
			out = binary.LittleEndian.AppendUint16(out, uint16(math.Round(p.X/float64(t.Width)*65535)))
			out = binary.LittleEndian.AppendUint16(out, uint16(math.Round(p.Y/float64(t.Height)*65535)))
			out = append(out, c)
		}
	}
	return out, nil
}

// ParseTrack accepts exactly the layout above and nothing after it.
func ParseTrack(data []byte) (*Track, error) {
	if len(data) < trackHeaderBytes || string(data[:8]) != trackMagic {
		return nil, trackError("missing %s header", trackMagic)
	}
	le := binary.LittleEndian
	n := int(le.Uint16(data[12:]))
	if n < MinTrackFrames || n > MaxTrackFrames || len(data) != trackHeaderBytes+n*trackFrameBytes {
		return nil, trackError("%d bytes do not match %d frames", len(data), n)
	}
	if data[14] != Joints || data[15]&^1 != 0 {
		return nil, trackError("unknown joint layout or flags")
	}
	t := &Track{Width: int(le.Uint16(data[8:])), Height: int(le.Uint16(data[10:])), Frames: make([]TrackFrame, n)}
	for i := range 3 {
		t.Up[i] = float64(math.Float32frombits(le.Uint32(data[16+4*i:])))
	}
	if (data[15] == 1) != (t.Up != [3]float64{}) {
		return nil, trackError("up direction and its flag disagree")
	}
	t.ClockSigma = float64(math.Float32frombits(le.Uint32(data[28:])))
	first := math.Float64frombits(le.Uint64(data[32:]))
	for i := range n {
		row := data[trackHeaderBytes+i*trackFrameBytes:]
		offset := le.Uint32(row)
		if i == 0 && offset != 0 {
			return nil, trackError("first frame must start at zero")
		}
		f := &t.Frames[i]
		f.Time = first + float64(offset)/1e6
		for j := range Joints {
			p := row[4+5*j:]
			x, y, c := le.Uint16(p), le.Uint16(p[2:]), p[4]
			if c == 0 && (x != 0 || y != 0) {
				return nil, trackError("unseen joint carries coordinates")
			}
			f.Points[j] = Point{X: float64(x) / 65535 * float64(t.Width), Y: float64(y) / 65535 * float64(t.Height), Confidence: float64(c) / 255}
		}
	}
	return t, t.validate()
}
