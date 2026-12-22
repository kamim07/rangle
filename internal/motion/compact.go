package motion

import (
	"encoding/binary"
	"hash/crc32"
	"math"
)

// The compact form carries the same motion in a few hundred bytes per second.
//
// Segments do not change length, so a joint is sent as the direction of its
// segment: two numbers instead of three. Instants are visited from coarse to
// fine; each is predicted by interpolating instants already decoded, and only
// the rounded difference is sent. Because the encoder predicts from decoded
// values, errors do not accumulate in time or along a limb.
//
// Quality is a contract, not a setting: Compact decodes its own output, compares
// every joint of every frame with the original and refuses to return anything
// that deviates by more than the tolerance.
//
//	byte  0xB6
//	byte  flags; bit 0: standard body, other bits zero
//	byte  frames per second, 1..240
//	byte  quantiser step in 1/16 mm, 1..255
//	varint frame count, varint error mm, byte cameras, byte measured percent
//	12 × uint16 segment lengths in 0.1 mm, only when not the standard body
//	range coded body (rangecoder.go), trailing zero bytes removed
//	uint32 CRC-32 of everything before it
const (
	compactMagic = 0xB6
	coarsest     = 4 // frames between independently predicted anchors

	// DefaultTolerance is one pixel for a person filling a phone screen, and a
	// tenth of what the best phone set-up can measure.
	DefaultTolerance = 0.002
)

// channels are visited in this order; parents always come first.
type channel struct {
	segment int
	from    [2]int // decoded points whose midpoint is the start
	to      [2]int // target points whose midpoint is the end
	across  bool   // direction from right to left, start is the middle
	group   int    // context group
}

const (
	groupRoot = iota
	groupTrunk
	groupUpper
	groupLower
	groupTip
	groups
)

var channels = [...]channel{
	{hips, [2]int{LeftHip, RightHip}, [2]int{LeftHip, RightHip}, true, groupTrunk},
	{trunk, [2]int{LeftHip, RightHip}, [2]int{LeftShoulder, RightShoulder}, false, groupTrunk},
	{shoulders, [2]int{LeftShoulder, RightShoulder}, [2]int{LeftShoulder, RightShoulder}, true, groupTrunk},
	{neck, [2]int{LeftShoulder, RightShoulder}, one(Head), false, groupTrunk},
	{face, one(Head), one(Nose), false, groupTip},
	{upperArm, one(LeftShoulder), one(LeftElbow), false, groupUpper},
	{upperArm, one(RightShoulder), one(RightElbow), false, groupUpper},
	{forearm, one(LeftElbow), one(LeftWrist), false, groupLower},
	{forearm, one(RightElbow), one(RightWrist), false, groupLower},
	{hand, one(LeftWrist), one(LeftHand), false, groupTip},
	{hand, one(RightWrist), one(RightHand), false, groupTip},
	{thigh, one(LeftHip), one(LeftKnee), false, groupUpper},
	{thigh, one(RightHip), one(RightKnee), false, groupUpper},
	{shank, one(LeftKnee), one(LeftAnkle), false, groupLower},
	{shank, one(RightKnee), one(RightAnkle), false, groupLower},
	{heel, one(LeftAnkle), one(LeftHeel), false, groupTip},
	{heel, one(RightAnkle), one(RightHeel), false, groupTip},
	{foot, one(LeftAnkle), one(LeftToe), false, groupTip},
	{foot, one(RightAnkle), one(RightToe), false, groupTip},
}

// Floating point below is limited to + - * / and square root on doubles, which
// every platform rounds identically. The float64 conversions stop Go from
// fusing a product into a sum on machines that could.
func dot3(a, b vec3) float64 {
	return float64(float64(float64(a[0]*b[0])+float64(a[1]*b[1])) + float64(a[2]*b[2]))
}
func scale3(a vec3, s float64) vec3 {
	return vec3{float64(a[0] * s), float64(a[1] * s), float64(a[2] * s)}
}
func unit3(a vec3) vec3 {
	n := math.Sqrt(dot3(a, a))
	if !(n > 1e-9) {
		return vec3{0, 0, 1}
	}
	return vec3{a[0] / n, a[1] / n, a[2] / n}
}

// tangent returns two axes perpendicular to a unit vector.
func tangent(d vec3) (vec3, vec3) {
	k := 0
	for i := 1; i < 3; i++ {
		if math.Abs(d[i]) < math.Abs(d[k]) {
			k = i
		}
	}
	var axis vec3
	axis[k] = 1
	e1 := unit3(cross3(d, axis))
	return e1, cross3(d, e1)
}
func cross3(a, b vec3) vec3 {
	return vec3{float64(a[1]*b[2]) - float64(a[2]*b[1]), float64(a[2]*b[0]) - float64(a[0]*b[2]), float64(a[0]*b[1]) - float64(a[1]*b[0])}
}

// symbols is either side of the coder: get returns the value that was decoded,
// or passes through the value to encode.
type symbols interface {
	bit(c *chance, value int) int
	even(value int) int
}
type writing struct{ *encoder }
type reading struct{ *decoder }

func (w writing) bit(c *chance, v int) int { w.encoder.bit(c, v); return v }
func (w writing) even(v int) int           { w.encoder.even(v); return v }
func (r reading) bit(c *chance, _ int) int { return r.decoder.bit(c) }
func (r reading) even(int) int             { return r.decoder.even() }

const (
	levels    = 4 // first anchor, later anchors, then strides 2 and 1
	sizeSteps = 10
	maxBits   = 20
	maxValue  = 1<<maxBits - 1
)

type model struct {
	// size[level][group][expected][k] answers "is the number longer than k bits".
	size   [levels][groups][sizeSteps][maxBits]chance
	top    [maxBits + 1]chance // the bit after the leading one
	far    chance
	state  [2][3]chance
	recent [len(channels) + 1][3]int // running length of each number, in eighths of a bit
}

func newModel() *model {
	m := new(model)
	for i := range m.size {
		for j := range m.size[i] {
			for k := range m.size[i][j] {
				for l := range m.size[i][j][k] {
					m.size[i][j][k][l].init()
				}
			}
		}
	}
	for i := range m.top {
		m.top[i].init()
	}
	m.far.init()
	for i := range m.state {
		for j := range m.state[i] {
			m.state[i][j].init()
		}
	}
	return m
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

// number codes one signed integer as its length in bits, which resembles the
// length of its predecessors, followed by the bits themselves.
func (m *model) number(s symbols, level, group int, recent *int, value int) int {
	size := value
	if size < 0 {
		size = -size
	}
	context := &m.size[level][group][min((*recent+4)>>3, sizeSteps-1)]
	length := 0
	for length < maxBits && s.bit(&context[length], flag(size>>length > 0)) == 1 {
		length++
	}
	*recent = (*recent*2 + length*8 + 1) / 3
	if length == 0 {
		return 0
	}
	out := 1
	for k := length - 2; k >= 0; k-- {
		if k == length-2 {
			out = out<<1 | s.bit(&m.top[length], size>>k&1)
		} else {
			out = out<<1 | s.even(size>>k&1)
		}
	}
	if s.even(flag(value < 0)) == 1 {
		return -out
	}
	return out
}

// order lists the frames of each level: anchors first, then ever finer halves.
func order(frames int, visit func(frame, stride, level int)) {
	for i := 0; i < frames; i += coarsest {
		visit(i, coarsest, min(i, 1))
	}
	level := 2
	for stride := coarsest / 2; stride >= 1; stride /= 2 {
		for i := stride; i < frames; i += 2 * stride {
			visit(i, stride, level)
		}
		level++
	}
}

// predict interpolates one frame from decoded neighbours of the same stride.
func predict(at func(int) vec3, i, stride, frames int) vec3 {
	blend := func(rows ...[2]float64) vec3 {
		var out vec3
		for _, r := range rows {
			v := at(i + int(r[0])*stride)
			for k := range 3 {
				out[k] = out[k] + float64(v[k]*r[1])
			}
		}
		return out
	}
	if stride == coarsest {
		switch {
		case i == 0:
			return vec3{}
		case i < 2*stride:
			return at(i - stride)
		}
		return blend([2]float64{-1, 1.5}, [2]float64{-2, -0.5})
	}
	near, far := i+stride < frames, i+3*stride < frames
	early := i-3*stride >= 0
	switch {
	case i-5*stride >= 0 && i+5*stride < frames:
		return blend([2]float64{-5, 0.01171875}, [2]float64{-3, -0.09765625}, [2]float64{-1, 0.5859375},
			[2]float64{1, 0.5859375}, [2]float64{3, -0.09765625}, [2]float64{5, 0.01171875})
	case near && far && early:
		return blend([2]float64{-3, -0.0625}, [2]float64{-1, 0.5625}, [2]float64{1, 0.5625}, [2]float64{3, -0.0625})
	case near && far:
		return blend([2]float64{-1, 0.375}, [2]float64{1, 0.75}, [2]float64{3, -0.125})
	case near && early:
		return blend([2]float64{-3, -0.125}, [2]float64{-1, 0.75}, [2]float64{1, 0.375})
	case near:
		return blend([2]float64{-1, 0.5}, [2]float64{1, 0.5})
	case early:
		return blend([2]float64{-1, 1.5}, [2]float64{-3, -0.5})
	}
	return at(i - stride)
}

// transcode walks the motion once. When source is nil it decodes; otherwise it
// encodes source and returns exactly what a decoder would obtain.
func transcode(s symbols, frames int, body *lengths, step float64, source []Pose) []Pose {
	m := newModel()
	out := make([]Pose, frames)
	var before [Joints]State
	for i := range out {
		for j := range Joints {
			missing, estimated := 0, 0
			if source != nil {
				if source[i][j].State == Missing {
					missing = 1
				}
				if source[i][j].State == Estimated {
					estimated = 1
				}
			}
			state := Measured
			if s.bit(&m.state[0][before[j]], missing) == 1 {
				state = Missing
			} else if s.bit(&m.state[1][before[j]], estimated) == 1 {
				state = Estimated
			}
			out[i][j].State, before[j] = state, state
		}
	}
	roots := make([]vec3, frames)
	directions := make([][len(channels)]vec3, frames)
	order(frames, func(i, stride, level int) {
		pose := &out[i]
		seen := func(pair [2]int) bool { return pose[pair[0]].State != Missing && pose[pair[1]].State != Missing }
		here := func(p *Pose, pair [2]int) vec3 {
			a, b := p[pair[0]].Position, p[pair[1]].Position
			return vec3{float64((a[0] + b[0]) * 0.5), float64((a[1] + b[1]) * 0.5), float64((a[2] + b[2]) * 0.5)}
		}
		pelvis := [2]int{LeftHip, RightHip}
		root := predict(func(k int) vec3 { return roots[k] }, i, stride, frames)
		if seen(pelvis) {
			var want vec3
			if source != nil {
				want = here(&source[i], pelvis)
			}
			for k := range 3 {
				v := 0
				if source != nil {
					v = int(math.Floor((want[k]-root[k])/step + 0.5))
				}
				v = m.number(s, level, groupRoot, &m.recent[len(channels)][k], v)
				root[k] = root[k] + float64(float64(v)*step)
			}
		}
		roots[i] = root
		var points [Joints]vec3
		middle := func(pair [2]int) vec3 {
			a, b := points[pair[0]], points[pair[1]]
			return vec3{float64((a[0] + b[0]) * 0.5), float64((a[1] + b[1]) * 0.5), float64((a[2] + b[2]) * 0.5)}
		}
		chest := vec3{}
		for c := range channels {
			ch := &channels[c]
			length := body[ch.segment]
			start := root
			switch {
			case ch.segment == shoulders:
				start = chest
			case ch.segment == neck:
				start = chest
			case ch.segment != hips && ch.segment != trunk:
				start = middle(ch.from)
			}
			d := predict(func(k int) vec3 { return directions[k][c] }, i, stride, frames)
			if i == 0 {
				d = vec3{0, 0, 1}
			}
			d = unit3(d)
			if seen(ch.from) && seen(ch.to) {
				var want vec3
				if source != nil {
					if ch.across {
						a, b := source[i][ch.to[0]].Position, source[i][ch.to[1]].Position
						want = unit3(vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]})
					} else {
						t := here(&source[i], ch.to)
						want = unit3(vec3{t[0] - start[0], t[1] - start[1], t[2] - start[2]})
					}
				}
				far := 0
				if source != nil && dot3(want, d) < 0.3 {
					far = 1
				}
				if s.bit(&m.far, far) == 1 {
					// Too far from the prediction: restart from the nearest axis.
					axis := 0
					if source != nil {
						for k := range 3 {
							if math.Abs(want[k]) > math.Abs(want[axis>>1]) {
								axis = 2 * k
							}
						}
						if want[axis>>1] < 0 {
							axis++
						}
					}
					v := 0
					for k := 2; k >= 0; k-- {
						v = v<<1 | s.even(axis>>k&1)
					}
					v = min(v, 5)
					d = vec3{}
					d[v>>1] = 1 - 2*float64(v&1)
				}
				grain := step / length
				if ch.across {
					grain = step / (length * 0.5)
				}
				e1, e2 := tangent(d)
				var move [2]int
				for k, e := range [2]vec3{e1, e2} {
					v := 0
					if source != nil {
						v = int(math.Floor(dot3(want, e)/dot3(want, d)/grain + 0.5))
						v = min(max(v, -maxValue), maxValue)
					}
					move[k] = m.number(s, level, ch.group, &m.recent[c][k], v)
				}
				a, b := scale3(e1, float64(float64(move[0])*grain)), scale3(e2, float64(float64(move[1])*grain))
				d = unit3(vec3{d[0] + a[0] + b[0], d[1] + a[1] + b[1], d[2] + a[2] + b[2]})
			}
			directions[i][c] = d
			if ch.across {
				h := scale3(d, float64(length*0.5))
				points[ch.to[0]] = vec3{start[0] + h[0], start[1] + h[1], start[2] + h[2]}
				points[ch.to[1]] = vec3{start[0] - h[0], start[1] - h[1], start[2] - h[2]}
				continue
			}
			h := scale3(d, length)
			end := vec3{start[0] + h[0], start[1] + h[1], start[2] + h[2]}
			if ch.segment == trunk {
				chest = end
			} else {
				points[ch.to[0]] = end
			}
		}
		for j := range Joints {
			if pose[j].State != Missing {
				pose[j].Position = points[j]
			}
		}
	})
	return out
}

// Compact encodes a motion so that no joint moves by more than tolerance metres.
func (m *Motion) Compact(tolerance float64) ([]byte, error) {
	if !(tolerance >= 0.0005 && tolerance <= 0.05) {
		return nil, motionError("tolerance must be 0.5 to 50 mm")
	}
	if m.FrameRate != math.Trunc(m.FrameRate) || m.FrameRate < 1 || m.FrameRate > 240 {
		return nil, motionError("compact form needs a whole frame rate up to 240")
	}
	if _, err := m.AppendBinary(nil); err != nil {
		return nil, err
	}
	body := bodyOf(StandardStature)
	if !m.Standard {
		body = m.measureLengths()
	}
	head := []byte{compactMagic, 0, byte(m.FrameRate), 0}
	if m.Standard {
		head[1] = 1
	}
	head = binary.AppendUvarint(head, uint64(len(m.Frames)))
	head = binary.AppendUvarint(head, uint64(m.ErrorMM))
	head = append(head, byte(m.Cameras), byte(m.MeasuredPercent))
	if !m.Standard {
		for i, l := range body {
			tenths := math.Floor(l*10000 + 0.5)
			head = binary.LittleEndian.AppendUint16(head, uint16(tenths))
			body[i] = tenths / 10000
		}
	}
	for units := min(int(tolerance*1000*16*1.3), 255); units >= 1; units = min(units-1, units*9/10) {
		head[3] = byte(units)
		w := writing{newEncoder()}
		decoded := transcode(w, len(m.Frames), &body, float64(units)/16000, m.Frames)
		if m.deviation(decoded) > tolerance {
			continue
		}
		out := append(append([]byte(nil), head...), w.finish()...)
		out = binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(out))
		// Trust nothing but an independent decode of the final bytes.
		back, err := ParseCompact(out)
		if err != nil {
			return nil, err
		}
		if d := m.deviation(back.Frames); d > tolerance {
			return nil, motionError("decoded motion deviates by %.2f mm", d*1000)
		}
		return out, nil
	}
	return nil, motionError("this motion cannot be kept within %.1f mm", tolerance*1000)
}

// shortest reads a number and refuses any spelling but the shortest one.
func shortest(data []byte) (uint64, int) {
	v, n := binary.Uvarint(data[:min(len(data), 4)])
	if n > 1 && data[n-1] == 0 {
		return 0, 0
	}
	return v, n
}

// deviation is the largest distance between corresponding visible joints.
func (m *Motion) deviation(other []Pose) float64 {
	worst := 0.0
	for i := range m.Frames {
		for j := range Joints {
			a, b := m.Frames[i][j], other[i][j]
			if a.State != b.State {
				return math.Inf(1)
			}
			if a.State != Missing {
				worst = max(worst, vec3(a.Position).distance(b.Position))
			}
		}
	}
	return worst
}

// measureLengths reads segment lengths back from the frames.
func (m *Motion) measureLengths() lengths {
	body := bodyOf(StandardStature)
	var rows [len(segments)][]float64
	for i := range m.Frames {
		p := &m.Frames[i]
		for _, l := range links {
			if p[l.from[0]].State != Missing && p[l.from[1]].State != Missing && p[l.to[0]].State != Missing && p[l.to[1]].State != Missing {
				a, b := l.ends(func(j int) vec3 { return p[j].Position })
				rows[l.segment] = append(rows[l.segment], a.distance(b))
			}
		}
	}
	for s := range rows {
		if len(rows[s]) > 0 {
			body[s] = max(median(rows[s]), 0.005)
		}
	}
	return body
}

// MaxCompactBytes bounds input before parsing; real files are far smaller.
const MaxCompactBytes = 256 << 10

// ParseCompact decodes the compact form and applies every check of ParseMotion.
func ParseCompact(data []byte) (*Motion, error) {
	if len(data) < 14 || len(data) > MaxCompactBytes || data[0] != compactMagic || data[1]&^1 != 0 {
		return nil, motionError("not a compact motion")
	}
	end := len(data) - 4
	if crc32.ChecksumIEEE(data[:end]) != binary.LittleEndian.Uint32(data[end:]) {
		return nil, motionError("compact motion is damaged")
	}
	m := &Motion{Standard: data[1] == 1, FrameRate: float64(data[2])}
	units, rest := data[3], data[4:end]
	frames, n := shortest(rest)
	if n <= 0 || frames < 2 || frames > MaxMotionFrames || units == 0 {
		return nil, motionError("frame count or step is out of range")
	}
	rest = rest[n:]
	mistake, n := shortest(rest)
	if n <= 0 || mistake > 65535 || len(rest) < n+2 {
		return nil, motionError("summary is out of range")
	}
	m.ErrorMM, m.Cameras, m.MeasuredPercent = int(mistake), int(rest[n]), int(rest[n+1])
	rest = rest[n+2:]
	body := bodyOf(StandardStature)
	if !m.Standard {
		if len(rest) < 2*len(body) {
			return nil, motionError("segment lengths are missing")
		}
		for i := range body {
			body[i] = float64(binary.LittleEndian.Uint16(rest[2*i:])) / 10000
			if body[i] == 0 {
				return nil, motionError("segment length is zero")
			}
		}
		rest = rest[2*len(body):]
	}
	d := newDecoder(rest)
	m.Frames = transcode(reading{d}, int(frames), &body, float64(units)/16000, nil)
	if d.at > len(rest)+spareBytes {
		return nil, motionError("compact motion is cut short")
	}
	if d.at < len(rest) {
		return nil, motionError("compact motion has bytes left over")
	}
	for i := range m.Frames {
		for j := range Joints {
			if !vec3(m.Frames[i][j].Position).finite() {
				return nil, motionError("position is not a number")
			}
		}
	}
	if _, err := m.AppendBinary(nil); err != nil {
		return nil, err
	}
	return m, nil
}
