package motion

// Joints is the number of points kept for a person. Eyes, ears and mouth are
// deliberately absent: the head is one point plus the nose, so neither a track
// nor a motion file can carry facial geometry.
const Joints = 20

// Joint order is part of both wire formats. Left and right are the subject's.
const (
	Head = iota // midpoint between the ears
	Nose
	LeftShoulder
	RightShoulder
	LeftElbow
	RightElbow
	LeftWrist
	RightWrist
	LeftHand // base of the index finger
	RightHand
	LeftHip
	RightHip
	LeftKnee
	RightKnee
	LeftAnkle
	RightAnkle
	LeftHeel
	RightHeel
	LeftToe
	RightToe
)

// JointNames are stable identifiers for reports and exports.
var JointNames = [Joints]string{
	"head", "nose", "left_shoulder", "right_shoulder", "left_elbow", "right_elbow",
	"left_wrist", "right_wrist", "left_hand", "right_hand", "left_hip", "right_hip",
	"left_knee", "right_knee", "left_ankle", "right_ankle", "left_heel", "right_heel",
	"left_toe", "right_toe",
}

// link is a straight body part between two points. Each end is one joint, or the
// midpoint of a left/right pair when both entries of the end differ.
type link struct {
	from, to [2]int
	segment  int
}

func one(joint int) [2]int { return [2]int{joint, joint} }

// A segment keeps its length while a person moves. Mirrored links share one
// segment, so left and right are forced to agree.
type segment struct {
	name string
	// share of standing height on the published standard body.
	share float64
	// usual share in what detectors report for real people, the weak prior while
	// solving. Detectors put hips and shoulders deeper inside the body, so they
	// see a longer trunk and shorter legs. These are medians of 30 dancers and
	// agree with other footage and another detector (docs/motion-accuracy.md).
	usual float64
}

var segments = [...]segment{
	{"upper_arm", 0.172, 0.168},
	{"forearm", 0.150, 0.147},
	{"hand", 0.050, 0.050},
	{"thigh", 0.245, 0.232},
	{"shank", 0.243, 0.232},
	{"heel", 0.040, 0.040},
	{"foot", 0.095, 0.095},
	{"shoulders", 0.200, 0.209},
	{"hips", 0.115, 0.122},
	{"trunk", 0.288, 0.320},
	{"neck", 0.130, 0.121},
	{"face", 0.060, 0.064},
}

const (
	upperArm = iota
	forearm
	hand
	thigh
	shank
	heel
	foot
	shoulders
	hips
	trunk
	neck
	face
)

// channels list the parts of the body once for all, those that others hang from
// first. The compact form visits them in this order.
type channel struct {
	segment int
	from    [2]int // points whose midpoint is the start
	to      [2]int // points whose midpoint is the end
	across  bool   // lies between the two points of to instead, with its middle at the start
	group   int    // of contexts in the compact form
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

// links are the same parts in the order of the segments. The order decides how
// sums over them are rounded.
var links = func() []link {
	var rows []link
	for index := range segments {
		for _, c := range channels {
			if c.segment == index && c.across {
				rows = append(rows, link{one(c.to[0]), one(c.to[1]), index})
			} else if c.segment == index {
				rows = append(rows, link{c.from, c.to, index})
			}
		}
	}
	return rows
}()

// lengths holds one length in metres per segment.
type lengths [len(segments)]float64

// StandardStature is the height of the body used when a motion is published
// without the subject's own proportions.
const StandardStature = 1.60

func bodyOf(stature float64) lengths {
	var out lengths
	for i, s := range segments {
		out[i] = s.share * stature
	}
	return out
}

// usualBody is what to expect of somebody of this height before looking.
func usualBody(stature float64) lengths {
	var out lengths
	for i, s := range segments {
		out[i] = s.usual * stature
	}
	return out
}

func (l link) ends(at func(int) vec3) (vec3, vec3) {
	return at(l.from[0]).mid(at(l.from[1])), at(l.to[0]).mid(at(l.to[1]))
}

// all tells that something holds for every joint of a link.
func (l link) all(holds func(int) bool) bool {
	return holds(l.from[0]) && holds(l.from[1]) && holds(l.to[0]) && holds(l.to[1])
}

// hipsOf is the middle between the hips.
func hipsOf(p *[Joints]vec3) vec3 { return p[LeftHip].mid(p[RightHip]) }

// legs are the joints of a leg from the hip down.
var legs = [2][5]int{{LeftHip, LeftKnee, LeftAnkle, LeftHeel, LeftToe}, {RightHip, RightKnee, RightAnkle, RightHeel, RightToe}}
