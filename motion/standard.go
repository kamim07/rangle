package motion

// SegmentLength is the length in metres of a body segment at a height of
// StandardStature: on the published standard body, or as detectors usually see
// it on people. Each end is one joint named twice, or a left and a right joint
// for the middle between them, ordered as in the segment table of the file
// format. Ends that form no segment have length 0.
func SegmentLength(from, to [2]int, standard bool) float64 {
	for _, l := range links {
		if l.from != from || l.to != to {
			continue
		}
		if standard {
			return segments[l.segment].share * StandardStature
		}
		return segments[l.segment].usual * StandardStature
	}
	return 0
}
