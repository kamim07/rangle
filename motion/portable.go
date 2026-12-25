package motion

import "math"

// portableExp is math.Exp without its assembly version for amd64, whose last
// bits differ from what a browser computes. The solver lets such bits grow to
// centimetres in single poses, and one recording should have one result
// wherever it is solved. Use it in place of math.Exp in this package.
func portableExp(x float64) float64 { return math.Expm1(x) + 1 }
