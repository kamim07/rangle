package main_test

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/compare"
	"github.com/Hosi121/rangle/motion/export"
	"github.com/Hosi121/rangle/motion/motiontest"
)

// Runs a list of calls in one instance of the engine and prints the answers.
const caller = `
const fs = require('fs'), [folder] = process.argv.slice(1);
require(folder + '/wasm_exec.js');
const go = new Go();
WebAssembly.instantiate(fs.readFileSync(folder + '/engine.wasm'), go.importObject).then(({ instance }) => {
  void go.run(instance);
  const answers = JSON.parse(fs.readFileSync(0)).map(({ name, files, text }) => {
    try {
      const answer = rangleMotion[name](files && files.map(file => new Uint8Array(Buffer.from(file, 'base64'))), text);
      return answer ? { ...answer, file: answer.file && Buffer.from(answer.file).toString('base64') } : { stopped: true };
    } catch (error) { return { stopped: true }; }
  });
  fs.writeFileSync(folder + '/answers.json', JSON.stringify(answers));
  process.exit(0);
});`

type call struct {
	Name  string   `json:"name"`
	Files [][]byte `json:"files"`
	Text  string   `json:"text"`
}

type answer struct {
	File    []byte `json:"file"`
	JSON    string `json:"json"`
	Failure string `json:"failure"`
	Stopped bool   `json:"stopped"`
}

func (a answer) failure(t *testing.T) (code, reason, message string) {
	t.Helper()
	var f struct{ Code, Reason, Message string }
	if err := json.Unmarshal([]byte(a.Failure), &f); err != nil {
		t.Fatalf("no failure but %+v", a)
	}
	return f.Code, f.Reason, f.Message
}

func ask(t *testing.T, calls []call) []answer {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil || testing.Short() {
		t.Skip("needs Node and some seconds")
	}
	folder := t.TempDir()
	if out, err := exec.Command("go", "run", "build.go", folder).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	input, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	run := exec.Command(node, "-e", caller, folder)
	run.Stdin = bytes.NewReader(input)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(folder, "answers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var answers []answer
	if err := json.Unmarshal(data, &answers); err != nil || len(answers) != len(calls) {
		t.Fatal(len(answers), err)
	}
	return answers
}

func film(t *testing.T, bearings []float64, gravity bool) ([]*motion.Track, [][]byte) {
	t.Helper()
	conditions := motiontest.Typical
	conditions.NoGravity = !gravity
	athlete, phones := motiontest.NewAthlete(motiontest.Throw, 1.75, 1), motiontest.Place(bearings, 4.5, 1)
	var tracks []*motion.Track
	var files [][]byte
	for _, track := range motiontest.Film(athlete, phones, 2, conditions, 1) {
		data, err := track.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		// What a file holds is rounded, so both sides read the file.
		read, err := motion.ParseTrack(data)
		if err != nil {
			t.Fatal(err)
		}
		tracks, files = append(tracks, read), append(files, data)
	}
	return tracks, files
}

// same allows for the last bits: the native program rounds some functions of
// package math differently.
func same(t *testing.T, a answer, file []byte, report *motion.Report) {
	t.Helper()
	got, err := motion.Parse(a.File)
	if err != nil {
		t.Fatal(err, a.Failure)
	}
	want, err := motion.Parse(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Frames) != len(want.Frames) || got.FrameRate != want.FrameRate || got.Standard != want.Standard {
		t.Fatal("another movement", len(got.Frames), len(want.Frames))
	}
	for i, pose := range want.Frames {
		for j, joint := range pose {
			p, q := joint.Position, got.Frames[i][j].Position
			if math.Hypot(math.Hypot(p[0]-q[0], p[1]-q[1]), p[2]-q[2]) > 2*motion.DefaultTolerance || joint.State != got.Frames[i][j].State {
				t.Fatalf("frame %d %s: %v, want %v", i, motion.JointNames[j], got.Frames[i][j], joint)
			}
		}
	}
	var told motion.Report
	if err := json.Unmarshal([]byte(a.JSON), &told); err != nil {
		t.Fatal(err)
	}
	for i, c := range report.Cameras {
		for k, v := range c.Position {
			if math.Abs(told.Cameras[i].Position[k]-v) > 1e-6 {
				t.Errorf("camera %d: %v, want %v", i, told.Cameras[i].Position, c.Position)
			}
			told.Cameras[i].Position[k], told.Cameras[i].Forward[k] = v, c.Forward[k]
		}
	}
	if !reflect.DeepEqual(&told, report) {
		t.Errorf("report %+v, want %+v", told, report)
	}
}

func TestEngineAnswersLikeTheNativeSolver(t *testing.T) {
	tracks, files := film(t, []float64{0, 90, 200}, true)
	close, closeFiles := film(t, []float64{0, 3}, true)
	options := motion.Options{Stature: 1.75, Standard: true, FrameRate: 25}
	const text = `{"stature":1.75,"standard":true,"frameRate":25}`
	m, report, err := motion.Solve(tracks, options)
	if err != nil {
		t.Fatal(err)
	}
	file, err := m.Compact(motion.DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	_, _, refusal := motion.Solve(close, options)
	problem, ok := refusal.(*motion.Problem)
	if !ok {
		t.Fatal(refusal)
	}

	calls := []call{
		{"solve", files, text},
		{"solve", closeFiles, text},
		{"solve", files, text},
		{"solve", files, `{"stature":1.75,"unheardOf":true}`},
		{"solve", [][]byte{files[0], files[1][:50]}, text},
		{"solve", files, `{"stature":17.5}`},
		{"inspect", [][]byte{file}, ""},
		{"inspect", [][]byte{files[0]}, ""},
		{"inspect", [][]byte{[]byte("a picture")}, ""},
		{"export", [][]byte{file}, "fbx"},
		{"export", [][]byte{}, "csv"},
		{"solve", files, `{"stature":1.75,"frameRate":29.97}`},
	}
	formats := len(calls)
	for _, format := range export.Formats {
		calls = append(calls, call{"export", [][]byte{file}, format})
	}
	compared := len(calls)
	calls = append(calls, call{"compare", [][]byte{file, file}, ""}, call{"compare", [][]byte{file}, ""})
	// Without files the program runs into a panic, and that is its end.
	calls = append(calls, call{"solve", nil, text}, call{"solve", files, text})
	answers := ask(t, calls)

	for _, i := range []int{0, 2} {
		same(t, answers[i], file, report)
	}
	if !bytes.Equal(answers[0].File, answers[2].File) || answers[0].JSON != answers[2].JSON {
		t.Error("the second answer differs from the first")
	}
	if code, reason, message := answers[1].failure(t); code != problem.Code || reason != problem.Reason || message != problem.Message {
		t.Error("refusal", code, reason, message)
	}
	for i, want := range map[int]string{3: "unheardOf", 4: "track 2", 5: "out of range", 8: "", 9: "fbx", 10: "missing", 11: "29.97"} {
		cause := "invalid_request"
		if i == 3 || i == 5 || i == 11 {
			cause = "invalid_options"
		}
		if code, reason, message := answers[i].failure(t); code != "invalid_request" || reason != cause || !strings.Contains(message, want) {
			t.Error(i, code, reason, message)
		}
	}
	marshal := func(v any) string { data, _ := json.Marshal(v); return string(data) }
	for i, data := range map[int][]byte{6: file, 7: files[0]} {
		if summary, err := motion.Inspect(data); err != nil || answers[i].JSON != marshal(summary) {
			t.Error("inspect", answers[i].JSON, err)
		}
	}
	if m, err = motion.Parse(file); err != nil {
		t.Fatal(err)
	}
	for i, format := range export.Formats {
		var want bytes.Buffer
		if err := export.Write(&want, m, format); err != nil {
			t.Fatal(err)
		}
		// Others than amd64 may fuse a multiplication and an addition, which rounds once less.
		if got := answers[formats+i].File; runtime.GOARCH == "amd64" && !bytes.Equal(got, want.Bytes()) || len(got) == 0 {
			t.Errorf("%s: %d bytes, want %d", format, len(got), want.Len())
		}
	}
	var result compare.Result
	if err := json.Unmarshal([]byte(answers[compared].JSON), &result); err != nil || len(result.Matches) == 0 || len(result.Findings) != 0 {
		t.Errorf("a movement against itself: %v %+v", err, answers[compared])
	}
	if code, _, message := answers[compared+1].failure(t); code != "invalid_request" || !strings.Contains(message, "missing") {
		t.Error("one movement alone", code, message)
	}
	if n := len(answers); !answers[n-2].Stopped || !answers[n-1].Stopped {
		t.Errorf("after a panic: %+v", answers[n-2:])
	}
}
