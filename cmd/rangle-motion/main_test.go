package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/motiontest"
)

func recording(t *testing.T) [][]byte {
	t.Helper()
	tracks := motiontest.Film(motiontest.NewAthlete(motiontest.Throw, 1.6, 2), motiontest.Place([]float64{20, 95, 175}, 4.6, 2), 2, motiontest.Typical, 2)
	out := make([][]byte, len(tracks))
	for i, track := range tracks {
		data, err := track.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = data
	}
	return out
}

func silent() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestSolveInspectExport(t *testing.T) {
	dir := t.TempDir()
	args := []string{"solve", "-stature", "1.6", "-standard", "-o", filepath.Join(dir, "movement.rgm")}
	for i, data := range recording(t) {
		name := filepath.Join(dir, string(rune('a'+i))+".rgk")
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, name)
	}
	var out bytes.Buffer
	if err := run(args, &out, silent()); err != nil {
		t.Fatal(err)
	}
	var report motion.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || len(report.Cameras) != 3 || report.ErrorMM <= 0 {
		t.Fatalf("report %s: %v", out.String(), err)
	}
	out.Reset()
	if err := run([]string{"inspect", args[5], args[6]}, &out, silent()); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); !strings.Contains(text, `"standard_body":true`) || !strings.Contains(text, `"kind":"track"`) {
		t.Error(text)
	}
	for format, start := range map[string]string{"csv": "time_s,head_x_m", "trc": "PathFileType", "bvh": "HIERARCHY", "vrma": "glTF", "glb": "glTF", "json": `{"FrameRate":30`} {
		out.Reset()
		if err := run([]string{"export", "-format", format, args[5]}, &out, silent()); err != nil || !strings.HasPrefix(out.String(), start) {
			t.Errorf("%s: %v, %.40q", format, err, out.String())
		}
	}
	for _, bad := range [][]string{nil, {"unknown"}, {"solve", args[6]}, {"solve", "-o", args[5], args[6]}, {"solve", "-rate", "29.97", "-o", args[5], args[6], args[7]}, {"inspect"}, {"inspect", "main.go"}, {"export", "-format", "fbx", args[5]}, {"export"}} {
		if err := run(bad, io.Discard, silent()); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestOnePhoneAndAMirror(t *testing.T) {
	mirror := motiontest.Mirror{Bearing: 90, Distance: 1.5}
	person, reflection := motiontest.FilmMirror(motiontest.NewAthlete(motiontest.Throw, 1.6, 2), mirror, motiontest.PlaceAtMirror(mirror, 3, 3, false, 2), 3, motiontest.Typical, 2)
	dir := t.TempDir()
	var tracks [][]byte
	var names []string
	for i, track := range []*motion.Track{person, reflection} {
		data, err := track.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		tracks, names = append(tracks, data), append(names, filepath.Join(dir, string(rune('a'+i))+".rgk"))
		if err := os.WriteFile(names[i], data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	result := filepath.Join(dir, "movement.rgm")
	if err := run([]string{"solve", "-mirror", "-stature", "1.6", "-o", result, names[0], names[1]}, &out, silent()); err != nil {
		t.Fatal(err)
	}
	var report motion.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Mirror == nil || len(report.Notes) != 0 {
		t.Fatalf("report %s: %v", out.String(), err)
	}
	file, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	h := newService(1, silent())
	body, kind := form(t, map[string]string{"stature": "1.6", "mirror": "true"}, tracks...)
	status, answer := post(t, h, body, kind)
	var data []byte
	if err := json.Unmarshal(answer["motion"], &data); status != 200 || err != nil || !bytes.Equal(data, file) {
		t.Errorf("the service answers %d, and not the movement of the command: %v", status, err)
	}
	body, kind = form(t, map[string]string{"mirror": "true"}, recording(t)...)
	if status, answer := post(t, h, body, kind); status != 400 {
		t.Error("three tracks and a mirror:", status, answer)
	}
}

// Three phones that were never connected: each counts from its own first
// picture, and one was started almost a second before the others.
func TestSolveWithoutACommonClock(t *testing.T) {
	dir := t.TempDir()
	args := []string{"-stature", "1.6", "-o", filepath.Join(dir, "movement.rgm")}
	tracks := motiontest.Film(motiontest.NewAthlete(motiontest.Cartwheel, 1.6, 2), motiontest.Place([]float64{20, 95, 175}, 4.6, 2), 4.5, motiontest.Typical, 2)
	tracks[1].Frames = tracks[1].Frames[25:]
	for i, track := range tracks {
		for k, first := len(track.Frames)-1, track.Frames[0].Time; k >= 0; k-- {
			track.Frames[k].Time -= first
		}
		data, err := track.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, filepath.Join(dir, string(rune('a'+i))+".rgk"))
		if err := os.WriteFile(args[len(args)-1], data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := run(append([]string{"solve", "-free-clocks"}, args...), &out, silent()); err != nil {
		t.Fatal(err)
	}
	var report motion.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || len(report.Cameras) != 3 {
		t.Fatal(out.String(), err)
	}
	if shift := report.Cameras[1].ClockShiftMS - report.Cameras[0].ClockShiftMS; shift > -780 || shift < -880 {
		t.Errorf("the second phone was started 0.83 s later, but its clock is %.0f ms ahead", shift)
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestSolveNeverLosesARecording(t *testing.T) {
	dir := t.TempDir()
	var names []string
	for i, data := range recording(t) {
		names = append(names, filepath.Join(dir, string(rune('a'+i))+".rgk"))
		if err := os.WriteFile(names[i], data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := os.ReadFile(names[0])
	if err := run([]string{"solve", "-o", names[0], names[1], names[2]}, io.Discard, silent()); err == nil {
		t.Error("the output replaced what a phone recorded")
	}
	if after, _ := os.ReadFile(names[0]); !bytes.Equal(before, after) {
		t.Error("the recording was changed")
	}
	// The movement is kept even if nobody can read the report, and only its
	// owner may read it.
	result := filepath.Join(dir, "movement.rgm")
	if err := run(append([]string{"solve", "-stature", "1.6", "-o", result}, names...), fullDisk{}, silent()); err == nil {
		t.Error("the lost report was not mentioned")
	}
	info, err := os.Stat(result)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
}

func form(t *testing.T, fields map[string]string, tracks ...[]byte) (io.Reader, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := w.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range tracks {
		part, err := w.CreateFormFile("track", "track.rgk")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, w.FormDataContentType()
}

func post(t *testing.T, h http.Handler, body io.Reader, kind string) (int, map[string]json.RawMessage) {
	t.Helper()
	r := httptest.NewRequest("POST", "/v1/solve", body)
	r.Header.Set("Content-Type", kind)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %q: %v", w.Code, w.Body.String(), err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the answer may be stored")
	}
	return w.Code, out
}

func TestServeSolvesWithoutKeepingAnything(t *testing.T) {
	h, tracks := newService(2, silent()), recording(t)
	body, kind := form(t, map[string]string{"stature": "1.6", "standard": "true"}, tracks...)
	status, out := post(t, h, body, kind)
	var data []byte
	if err := json.Unmarshal(out["motion"], &data); status != 200 || err != nil {
		t.Fatal(status, out, err)
	}
	if m, err := motion.ParseCompact(data); err != nil || !m.Standard || m.Cameras != 3 {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		fields map[string]string
		tracks [][]byte
		status int
		code   string
	}{
		"one phone":     {nil, tracks[:1], 422, motion.CodeCameras},
		"no phone":      {nil, nil, 422, motion.CodeCameras},
		"damaged track": {nil, [][]byte{tracks[0], tracks[1][:500]}, 400, "invalid_request"},
		"long track":    {nil, [][]byte{tracks[0], make([]byte, motion.MaxTrackBytes+1)}, 400, "invalid_request"},
		"seven tracks":  {nil, [][]byte{tracks[0], tracks[0], tracks[0], tracks[0], tracks[0], tracks[0], tracks[0]}, 400, "invalid_request"},
		"giant":         {map[string]string{"stature": "17"}, tracks, 400, "invalid_request"},
		"not a number":  {map[string]string{"stature": "NaN"}, tracks, 400, "invalid_request"},
		"rate of video": {map[string]string{"rate": "29.97"}, tracks, 400, "invalid_request"},
		"unknown field": {map[string]string{"name": "somebody"}, tracks, 400, "invalid_request"},
	} {
		body, kind := form(t, c.fields, c.tracks...)
		status, out := post(t, h, body, kind)
		if status != c.status || string(out["error"]) != `"`+c.code+`"` {
			t.Errorf("%s: %d %s", name, status, out["error"])
		}
	}
	if status, _ := post(t, h, strings.NewReader("{}"), "application/json"); status != 415 {
		t.Error("JSON:", status)
	}
}

func TestServeReadsEveryOption(t *testing.T) {
	var got motion.Options
	s := &service{slots: make(chan struct{}, 1), room: make(chan struct{}, 2), logger: silent(), solve: func(_ context.Context, _ []*motion.Track, options motion.Options) (*motion.Motion, *motion.Report, error) {
		got = options
		return nil, nil, errors.New("only the options matter")
	}}
	body, kind := form(t, map[string]string{"stature": "1.72", "standard": "true", "partial": "1", "mirror": "true", "free_clocks": "true", "ignore_clocks": "true", "rate": "25"}, recording(t)...)
	post(t, http.HandlerFunc(s.answer), body, kind)
	if want := (motion.Options{Stature: 1.72, Standard: true, Partial: true, Mirror: true, FreeClocks: true, IgnoreClocks: true, FrameRate: 25}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestServeRefusesWhenBusyAndSurvivesFailures(t *testing.T) {
	release, entered := make(chan struct{}), make(chan struct{})
	s := &service{slots: make(chan struct{}, 1), room: make(chan struct{}, 2), logger: silent(), solve: func(context.Context, []*motion.Track, motion.Options) (*motion.Motion, *motion.Report, error) {
		close(entered)
		<-release
		return nil, nil, errors.New("not today")
	}}
	h, tracks := http.HandlerFunc(s.answer), recording(t)
	first := make(chan int)
	body, kind := form(t, nil, tracks...)
	go func() { status, _ := post(t, h, body, kind); first <- status }()
	<-entered
	again, kind2 := form(t, nil, tracks...)
	if status, out := post(t, h, again, kind2); status != 503 || string(out["error"]) != `"busy"` {
		t.Error(status, out)
	}
	close(release)
	if status := <-first; status != 400 {
		t.Error(status)
	}
}

func TestServeRefusesFormsThatWereCutOff(t *testing.T) {
	h, tracks := newService(1, silent()), recording(t)
	body, kind := form(t, map[string]string{"stature": "1.6"}, tracks...)
	whole, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	// Without the third track the movement would be solved from two phones, and
	// nobody would learn that one was missing.
	cut := whole[:len(whole)-len(tracks[2])-200]
	if status, out := post(t, h, bytes.NewReader(cut), kind); status != 400 {
		t.Error("cut off:", status, out)
	}
	if status, out := post(t, h, bytes.NewReader(whole), strings.Replace(kind, "boundary=", "boundary=x", 1)); status != 400 {
		t.Error("another boundary:", status, out)
	}
}

func TestServeForgetsAbandonedRequestsAndLimitsWaitingOnes(t *testing.T) {
	entered, tracks := make(chan struct{}), recording(t)
	s := &service{slots: make(chan struct{}, 1), room: make(chan struct{}, 1), logger: silent(), solve: func(ctx context.Context, _ []*motion.Track, _ motion.Options) (*motion.Motion, *motion.Report, error) {
		close(entered)
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}}
	body, kind := form(t, nil, tracks...)
	ctx, leave := context.WithCancel(context.Background())
	r := httptest.NewRequest("POST", "/v1/solve", body).WithContext(ctx)
	r.Header.Set("Content-Type", kind)
	done := make(chan struct{})
	go func() { defer close(done); s.answer(httptest.NewRecorder(), r) }()
	<-entered
	if status, out := post(t, http.HandlerFunc(s.answer), strings.NewReader("never read"), kind); status != 503 || string(out["error"]) != `"busy"` {
		t.Error("the waiting room is full:", status, out)
	}
	leave()
	<-done
	if len(s.slots)+len(s.room) != 0 {
		t.Error("the abandoned request keeps its place")
	}
}
