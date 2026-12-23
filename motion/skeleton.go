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

func one(joint int) [2]int          { return [2]int{joint, joint} }
func middle(left, right int) [2]int { return [2]int{left, right} }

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
	links [][2][2]int
}

var segments = [...]segment{
	{"upper_arm", 0.172, 0.168, [][2][2]int{{one(LeftShoulder), one(LeftElbow)}, {one(RightShoulder), one(RightElbow)}}},
	{"forearm", 0.150, 0.147, [][2][2]int{{one(LeftElbow), one(LeftWrist)}, {one(RightElbow), one(RightWrist)}}},
	{"hand", 0.050, 0.050, [][2][2]int{{one(LeftWrist), one(LeftHand)}, {one(RightWrist), one(RightHand)}}},
	{"thigh", 0.245, 0.232, [][2][2]int{{one(LeftHip), one(LeftKnee)}, {one(RightHip), one(RightKnee)}}},
	{"shank", 0.243, 0.232, [][2][2]int{{one(LeftKnee), one(LeftAnkle)}, {one(RightKnee), one(RightAnkle)}}},
	{"heel", 0.040, 0.040, [][2][2]int{{one(LeftAnkle), one(LeftHeel)}, {one(RightAnkle), one(RightHeel)}}},
	{"foot", 0.095, 0.095, [][2][2]int{{one(LeftAnkle), one(LeftToe)}, {one(RightAnkle), one(RightToe)}}},
	{"shoulders", 0.200, 0.209, [][2][2]int{{one(LeftShoulder), one(RightShoulder)}}},
	{"hips", 0.115, 0.122, [][2][2]int{{one(LeftHip), one(RightHip)}}},
	{"trunk", 0.288, 0.320, [][2][2]int{{middle(LeftHip, RightHip), middle(LeftShoulder, RightShoulder)}}},
	{"neck", 0.130, 0.121, [][2][2]int{{middle(LeftShoulder, RightShoulder), one(Head)}}},
	{"face", 0.060, 0.064, [][2][2]int{{one(Head), one(Nose)}}},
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

var links = func() []link {
	var rows []link
	for index, s := range segments {
		for _, ends := range s.links {
			rows = append(rows, link{ends[0], ends[1], index})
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
