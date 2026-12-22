package motion

// StandardLength is the length of a segment of the standard body in metres. Each
// end is one joint named twice, or a left and a right joint for the middle
// between them, ordered as in the segment table of the file format. Ends that
// form no segment have length 0.
func StandardLength(from, to [2]int) float64 {
	for _, l := range links {
		if l.from == from && l.to == to {
			return segments[l.segment].share * StandardStature
		}
	}
	return 0
}
