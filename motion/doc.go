// Package motion rebuilds a person's movement from joint coordinates observed
// by a few unsynchronised, uncalibrated phones. No image enters this package:
// its only input is a fixed-size record of 20 joints per frame (track.go), and
// its only output is a fixed-size record of 20 joints per frame (motion.go).
//
// The package makes no claim of anonymity. Movement itself can identify a
// person, so a motion file still needs consent, access control and deletion.
package motion
