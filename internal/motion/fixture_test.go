package motion_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/motion/motiontest"
)

var update = flag.Bool("motion.update", false, "rewrite testdata/motion")

const fixtures = "../../testdata/motion"

// fixture describes a file that Go and JavaScript must decode to the same bytes.
type fixture struct {
	File      string `json:"file"`
	Frames    int    `json:"frames"`
	Standard  bool   `json:"standard"`
	RawSHA256 string `json:"raw_sha256"`
	Bytes     int    `json:"bytes"`
}

func sum(data []byte) string { s := sha256.Sum256(data); return hex.EncodeToString(s[:]) }

// TestSharedFixtures keeps the format stable: old files must decode to the same
// millimetres for ever, on both sides.
func TestSharedFixtures(t *testing.T) {
	index := filepath.Join(fixtures, "cases.json")
	if *update {
		writeFixtures(t, index)
	}
	data, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	var rows []fixture
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) == 0 {
		t.Fatal("no cases", err)
	}
	for _, row := range rows {
		compact, err := os.ReadFile(filepath.Join(fixtures, row.File))
		if err != nil {
			t.Fatal(err)
		}
		m, err := motion.ParseCompact(compact)
		if err != nil {
			t.Errorf("%s: %v", row.File, err)
			continue
		}
		raw, err := m.AppendBinary(nil)
		if err != nil || sum(raw) != row.RawSHA256 || len(m.Frames) != row.Frames || m.Standard != row.Standard || len(compact) != row.Bytes {
			t.Errorf("%s decodes differently than recorded: %v", row.File, err)
		}
	}
	// The track that JavaScript encodes from track.json must be these bytes.
	track, err := os.ReadFile(filepath.Join(fixtures, "track.rgk"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := motion.ParseTrack(track); err != nil {
		t.Error(err)
	}
}

// TestRulesOneByOne reads files that each depend on one rule of the text. They
// were made with a writer built from the text alone.
func TestRulesOneByOne(t *testing.T) {
	folder := filepath.Join(fixtures, "edge")
	load := func(name string, rows any) {
		data, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, rows); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var good []struct {
		fixture
		Tests string `json:"tests"`
	}
	load("cases.json", &good)
	for _, c := range good {
		m, err := motion.ParseCompact(read(c.File))
		if err != nil {
			t.Errorf("%s (%s): %v", c.File, c.Tests, err)
			continue
		}
		if raw, err := m.AppendBinary(nil); err != nil || sum(raw) != c.RawSHA256 {
			t.Errorf("%s reads differently (%s): %v", c.File, c.Tests, err)
		}
	}
	var bad []struct{ File, Breaks string }
	load("reject.json", &bad)
	for _, c := range bad {
		if _, err := motion.ParseCompact(read(c.File)); !errors.Is(err, motion.ErrMotion) {
			t.Errorf("%s was accepted (%s): %v", c.File, c.Breaks, err)
		}
	}
	if len(good) < 15 || len(bad) < 15 {
		t.Error("files are missing")
	}
}

func writeFixtures(t *testing.T, index string) {
	var rows []fixture
	add := func(name string, m *motion.Motion, tolerance float64) {
		measured := 0
		for i := range m.Frames {
			for _, s := range m.Frames[i] {
				if s.State == motion.Measured {
					measured++
				}
			}
		}
		m.MeasuredPercent = measured * 100 / (len(m.Frames) * motion.Joints)
		compact, err := m.Compact(tolerance)
		if err != nil {
			t.Fatal(name, err)
		}
		back, err := motion.ParseCompact(compact)
		if err != nil {
			t.Fatal(name, err)
		}
		raw, err := back.AppendBinary(nil)
		if err != nil {
			t.Fatal(name, err)
		}
		if err := os.WriteFile(filepath.Join(fixtures, name), compact, 0o644); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, fixture{name, len(back.Frames), back.Standard, sum(raw), len(compact)})
	}
	// The sample shown on the replay page: an artificial athlete, no real person.
	a := motiontest.NewAthlete(motiontest.Throw, 1.6, 3)
	tracks := motiontest.Film(a, motiontest.Place([]float64{20, 95, 175}, 3.8, 3), 3.4, motiontest.Typical, 3)
	m, _, err := motion.Solve(tracks, motion.Options{Stature: 1.6, Standard: true})
	if err != nil {
		t.Fatal(err)
	}
	add("throw-standard.rgm", m, motion.DefaultTolerance)
	for i, move := range motiontest.Moves {
		m := exact(move, 2+37*i, uint64(i))
		for f := range m.Frames {
			if f%11 > 7 {
				for _, j := range []int{motion.RightElbow, motion.RightWrist, motion.RightHand} {
					m.Frames[f][j] = motion.Sample{}
				}
				m.Frames[f][motion.Nose].State = motion.Estimated
			}
			if f == 20 || f == 21 {
				m.Frames[f] = motion.Pose{}
			}
		}
		add(string(move)+"-gaps.rgm", m, []float64{0.001, 0.002, 0.004, 0.01}[i])
	}
	out, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	track := tracks[0]
	track.Frames = track.Frames[:16]
	data, err := track.AppendBinary(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixtures, "track.rgk"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	// JavaScript receives the decoded values, so both encoders start equal.
	parsed, err := motion.ParseTrack(data)
	if err != nil {
		t.Fatal(err)
	}
	var j bytes.Buffer
	if err := json.NewEncoder(&j).Encode(parsed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixtures, "track.json"), j.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
