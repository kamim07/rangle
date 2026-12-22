package motion

import "testing"

// passing returns a view of somebody whose middle is at x(k) in frame k.
func passing(frames int, rate float64, x func(k int) float64) *view {
	v := &view{}
	for k := range frames {
		var xy [Joints][2]float64
		var conf [Joints]float64
		for j := range Joints {
			xy[j], conf[j] = [2]float64{x(k) + float64(j%5)*20, float64(j) * 15}, 0.9
		}
		v.times, v.xy, v.conf = append(v.times, float64(k)/rate), append(v.xy, xy), append(v.conf, conf)
	}
	return v
}

func (v *view) framesSeen() int {
	n := 0
	for k := range v.conf {
		if v.conf[k][0] > 0 {
			n++
		}
	}
	return n
}

func TestSprinterStaysOnePerson(t *testing.T) {
	// 9 m/s across the picture of a phone 3 m away, at 15 pictures a second:
	// about 220 image units from one picture to the next.
	v := passing(12, 15, func(k int) float64 { return -600 + 220*float64(max(k-6, 0)) })
	if v.oneSubject(); v.framesSeen() != 12 {
		t.Errorf("only %d of 12 frames were kept", v.framesSeen())
	}
}

func TestJumpToSomebodyElseIsDropped(t *testing.T) {
	v := passing(40, 15, func(k int) float64 {
		if k >= 15 && k < 22 {
			return 420 + 3*float64(k)
		}
		return 5 * float64(k)
	})
	if v.oneSubject(); v.framesSeen() != 33 {
		t.Errorf("%d frames were kept, want the 33 of the athlete", v.framesSeen())
	}
}
