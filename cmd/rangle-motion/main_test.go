package main

import (
	"bytes"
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

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/motion/motiontest"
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
	s := &service{slots: make(chan struct{}, 1), logger: silent(), solve: func(_ []*motion.Track, options motion.Options) (*motion.Motion, *motion.Report, error) {
		got = options
		return nil, nil, errors.New("only the options matter")
	}}
	body, kind := form(t, map[string]string{"stature": "1.72", "standard": "true", "partial": "1", "rate": "25"}, recording(t)...)
	post(t, http.HandlerFunc(s.answer), body, kind)
	if want := (motion.Options{Stature: 1.72, Standard: true, Partial: true, FrameRate: 25}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestServeRefusesWhenBusyAndSurvivesFailures(t *testing.T) {
	release, entered := make(chan struct{}), make(chan struct{})
	s := &service{slots: make(chan struct{}, 1), logger: silent(), solve: func([]*motion.Track, motion.Options) (*motion.Motion, *motion.Report, error) {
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
