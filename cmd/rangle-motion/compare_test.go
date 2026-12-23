package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/compare"
	"github.com/Hosi121/rangle/motion/motiontest"
)

func TestCompare(t *testing.T) {
	dir := t.TempDir()
	// stoop leans the upper body forward for a second, in radians.
	perform := func(name string, move motiontest.Move, stoop float64) string {
		a := motiontest.NewAthlete(move, 1.7, 5)
		m := &motion.Motion{FrameRate: 30, Cameras: 3, ErrorMM: 30, MeasuredPercent: 100}
		for i := range 120 {
			var p motion.Pose
			joints := a.At(float64(i) / 30)
			sin, cos := math.Sincos(stoop)
			for j, at := range joints {
				if i >= 40 && i < 70 && j < motion.LeftHip {
					x, z := (joints[motion.LeftHip][0]+joints[motion.RightHip][0])/2, (joints[motion.LeftHip][2]+joints[motion.RightHip][2])/2
					at[0], at[2] = x+cos*(at[0]-x)+sin*(at[2]-z), z+cos*(at[2]-z)-sin*(at[0]-x)
				}
				p[j] = motion.Sample{Position: at, State: motion.Measured}
			}
			m.Frames = append(m.Frames, p)
		}
		file := filepath.Join(dir, name)
		if err := save(file, m); err != nil {
			t.Fatal(err)
		}
		return file
	}
	teacher, learner, other := perform("a.rgm", motiontest.Run, 0), perform("b.rgm", motiontest.Run, 0.7), perform("c.rgm", motiontest.Cartwheel, 0)
	var out bytes.Buffer
	if err := run([]string{"compare", teacher, learner}, &out, silent()); err != nil {
		t.Fatal(err)
	}
	var r compare.Result
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Matches) < 100 || len(r.Findings) == 0 {
		t.Fatalf("%v in %.200s", err, out.String())
	}
	out.Reset()
	if err := run([]string{"compare", "-text", teacher, learner}, &out, silent()); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); !strings.Contains(text, "trunk") || !strings.Contains(text, "cm forward") || !strings.Contains(text, "limit") {
		t.Error(text)
	}
	var refusal *motion.Problem
	if err := run([]string{"compare", teacher, other}, io.Discard, silent()); !errors.As(err, &refusal) || refusal.Reason != "other_movement" {
		t.Error(err)
	}
	for _, bad := range [][]string{{"compare"}, {"compare", teacher}, {"compare", teacher, "main.go"}} {
		if err := run(bad, io.Discard, silent()); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestSummaryNamesWhatIsMissing(t *testing.T) {
	// The teacher begins with something of one second, the learner is half as fast
	// and ends with something else.
	text := summary(&compare.Result{
		Matches: [][2]int{{0, 0}, {30, 0}, {60, 60}, {60, 120}},
		Pace:    &compare.Pace{Percent: -50, Limit: 5},
		Only:    []compare.Only{{Teacher: [2]int{0, 30}}, {Teacher: [2]int{60, 60}, Learner: [2]int{60, 120}}},
		Limits:  []compare.Limit{{Joint: "left_elbow", Percent: 12}, {Joint: "right_elbow", Percent: 50}},
		Notes:   []string{"joints_unseen"},
	}, 30, 60)
	for _, want := range []string{"compared: 1.0-2.0 s", "the whole movement 50% slower (limit 5 %)", "0.0-1.0 s  only the teacher", "only the learner does what is at 1.0-2.0 s there", "less than half of the time: left elbow 12 %\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in\n%s", want, text)
		}
	}
	text = summary(&compare.Result{Matches: [][2]int{{0, 0}, {60, 90}}, Only: []compare.Only{{Teacher: [2]int{0, 45}, Learner: [2]int{0, 90}, About: 1500}, {Teacher: [2]int{50, 60}, Learner: [2]int{90, 90}, About: -700}}}, 30, 30)
	for _, want := range []string{"compared: 1.5-1.7 s", "0.0-1.5 s  somewhere in this, about 1500 ms more by the learner", "1.7-2.0 s  somewhere in this, about 700 ms more by the teacher"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in\n%s", want, text)
		}
	}
}
