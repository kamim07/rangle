package motion

import (
	"math"
	"math/rand/v2"
	"testing"
)

// walked is somebody who stands so many metres before a mirror 3 m from the
// phone, for each picture, sways and is placed with errors of some centimetres.
func walked(before func(i int) float64, n int) (rows []moment, normal vec3, distance float64) {
	r := rand.New(rand.NewPCG(1, 2))
	normal, distance = vec3{math.Sin(0.7), 0, math.Cos(0.7)}, 3
	along := vec3{normal.z, 0, -normal.x}
	for i := range n {
		m := moment{at: float64(i) / 30, frame: [2]int{i, i}, known: true}
		var distances []float64
		for k := range middles {
			at := normal.mul(distance - before(i)).add(along.mul(0.4*math.Sin(float64(i)/20) + 0.1*float64(k%3))).add(vec3{0, 0.15 * float64(k), 0})
			at = at.add(vec3{r.NormFloat64(), r.NormFloat64(), r.NormFloat64()}.mul(0.03))
			m.place[k], m.seen[k] = at, true
			distances = append(distances, distance-normal.dot(at))
		}
		m.before = median(distances)
		rows = append(rows, m)
	}
	return rows, normal, distance
}

// reverse shows the other body, which stands as far behind the mirror.
func (m *moment) reverse(normal vec3, distance float64) {
	for k := range m.place {
		m.place[k] = reflect(m.place[k], normal).add(normal.mul(2 * distance))
	}
	m.before = -m.before
}

func TestExchangedPicturesAreFound(t *testing.T) {
	const n = 150
	step := func(i int) float64 { return 0.6 + 0.3*math.Sin(float64(i)/15) }
	for name, c := range map[string]struct {
		before func(i int) float64
		wrong  func(i int) bool
		lost   func(i int) bool
	}{
		"none":                 {step, func(int) bool { return false }, nil},
		"one stretch":          {step, func(i int) bool { return i > 40 && i < 90 }, nil},
		"all":                  {step, func(int) bool { return true }, nil},
		"single pictures":      {step, func(i int) bool { return i%13 == 5 }, nil},
		"close to it":          {func(int) float64 { return 0.25 }, func(i int) bool { return i > 60 }, nil},
		"while one was hidden": {step, func(i int) bool { return i > 60 && i < 100 }, func(i int) bool { return i > 55 && i < 65 || i > 95 && i < 105 }},
	} {
		rows, normal, distance := walked(c.before, n)
		for i := range rows {
			if c.wrong(i) {
				rows[i].reverse(normal, distance)
			}
			if c.lost != nil && c.lost(i) {
				rows[i] = moment{at: rows[i].at, frame: rows[i].frame}
			}
		}
		exchanged, unsure := crossed(rows, normal, distance)
		for i, e := range exchanged {
			if rows[i].known && e != c.wrong(i) {
				t.Errorf("%s: picture %d is taken for exchanged: %v", name, i, e)
				break
			}
		}
		if unsure > 3 {
			t.Errorf("%s: not sure about %d pictures", name, unsure)
		}
	}
}

// A body that goes through the mirror step by step was not exchanged.
func TestNobodyIsExchangedWhoWalksThere(t *testing.T) {
	rows, normal, distance := walked(func(i int) float64 { return 0.7 - 1.1*math.Sin(float64(i)*math.Pi/150) }, 150)
	exchanged, unsure := crossed(rows, normal, distance)
	for i, e := range exchanged {
		if e {
			t.Fatalf("picture %d was exchanged", i)
		}
	}
	if unsure < 40 {
		t.Errorf("not sure about only %d pictures", unsure)
	}
}

func TestPicturesOfTwoFilesArePaired(t *testing.T) {
	var got [][2]int
	// The second file misses a picture, and rounds against its own first one.
	together([]float64{1, 1.033333, 1.066667, 1.1}, []float64{1.0333324, 1.1000011, 1.2}, func(i, j int) { got = append(got, [2]int{i, j}) })
	want := [][2]int{{0, -1}, {1, 0}, {2, -1}, {3, 1}, {-1, 2}}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for k := range want {
		if got[k] != want[k] {
			t.Errorf("%v instead of %v", got[k], want[k])
		}
	}
}
