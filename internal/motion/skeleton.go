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
	// share of standing height. Coarse adult proportions: a weak prior while
	// solving, and the exact proportions of the published standard body.
	share float64
	links [][2][2]int
}

var segments = [...]segment{
	{"upper_arm", 0.172, [][2][2]int{{one(LeftShoulder), one(LeftElbow)}, {one(RightShoulder), one(RightElbow)}}},
	{"forearm", 0.150, [][2][2]int{{one(LeftElbow), one(LeftWrist)}, {one(RightElbow), one(RightWrist)}}},
	{"hand", 0.050, [][2][2]int{{one(LeftWrist), one(LeftHand)}, {one(RightWrist), one(RightHand)}}},
	{"thigh", 0.245, [][2][2]int{{one(LeftHip), one(LeftKnee)}, {one(RightHip), one(RightKnee)}}},
	{"shank", 0.243, [][2][2]int{{one(LeftKnee), one(LeftAnkle)}, {one(RightKnee), one(RightAnkle)}}},
	{"heel", 0.040, [][2][2]int{{one(LeftAnkle), one(LeftHeel)}, {one(RightAnkle), one(RightHeel)}}},
	{"foot", 0.095, [][2][2]int{{one(LeftAnkle), one(LeftToe)}, {one(RightAnkle), one(RightToe)}}},
	{"shoulders", 0.200, [][2][2]int{{one(LeftShoulder), one(RightShoulder)}}},
	{"hips", 0.115, [][2][2]int{{one(LeftHip), one(RightHip)}}},
	{"trunk", 0.288, [][2][2]int{{middle(LeftHip, RightHip), middle(LeftShoulder, RightShoulder)}}},
	{"neck", 0.130, [][2][2]int{{middle(LeftShoulder, RightShoulder), one(Head)}}},
	{"face", 0.060, [][2][2]int{{one(Head), one(Nose)}}},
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

func (l link) ends(at func(int) vec3) (vec3, vec3) {
	return at(l.from[0]).mid(at(l.from[1])), at(l.to[0]).mid(at(l.to[1]))
}
