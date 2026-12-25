package appserver

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMotionPagesAndPoseFiles(t *testing.T) {
	config := fixture(t)
	// A model starts like the ZIP archive it is; guessing would call it one.
	files := map[string]string{
		"capture.html": "<html>capture</html>", "anywhere.html": "<html>anywhere</html>", "motion.html": "<html>motion</html>", "delivery.html": "<html>delivery</html>",
		"nested/capture.html": "<html>other</html>", "motion.html.txt": "text",
		"viewer/pose/vision_bundle.js": "export {};", "viewer/pose/vision.wasm": "\x00asm\x01\x00\x00\x00", "viewer/pose/pose.task": "PK\x03\x04model",
		"viewer/capture-worker.js": "var w;", "viewer/engine-worker.js": "var e;", "viewer/engine.js": "var e;", "viewer/engine/engine.wasm": "\x00asm\x01\x00\x00\x00", "viewer/engine/wasm_exec.js": "var g;", "motion-offline.js": "var o;", "viewer/capture.js": "var c;", "viewer/pose/runtime.js": "var a;", "viewer/pose/LICENSE": "license", "viewer/other.task": "PK\x03\x04model",
	}
	for name, data := range files {
		write(t, filepath.Join(config.UIRoot, name), data)
	}
	h, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	const policy = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; worker-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"
	const camera = "camera=(self), microphone=(), geolocation=()"
	for _, c := range []struct {
		target, kind, policy, permissions string
	}{
		{"/demo/capture.html", "text/html; charset=utf-8", policy, camera},
		{"/demo/anywhere.html", "text/html; charset=utf-8", policy, camera},
		{"/demo/motion.html", "text/html; charset=utf-8", policy, ""},
		{"/demo/viewer/capture-worker.js", "text/javascript; charset=utf-8", policy, ""},
		{"/demo/viewer/engine-worker.js", "text/javascript; charset=utf-8", policy, ""},
		{"/demo/motion-offline.js", "text/javascript; charset=utf-8", policy, ""},
		{"/demo/viewer/engine/engine.wasm", "application/wasm", "", ""},
		{"/demo/viewer/engine/wasm_exec.js", "text/javascript; charset=utf-8", "", ""},
		{"/demo/viewer/engine.js", "text/javascript; charset=utf-8", "", ""},
		{"/demo/viewer/capture.js", "text/javascript; charset=utf-8", "", ""},
		{"/demo/viewer/pose/vision_bundle.js", "text/javascript; charset=utf-8", "", ""},
		{"/demo/viewer/pose/vision.wasm", "application/wasm", "", ""},
		{"/demo/viewer/pose/pose.task", "application/octet-stream", "", ""},
		{"/demo/", "text/html; charset=utf-8", "", ""},
		{"/demo/index.html", "text/html; charset=utf-8", "", ""},
		{"/demo/delivery.html", "text/html; charset=utf-8", "", ""},
		{"/demo/nested/capture.html", "text/html; charset=utf-8", "", ""},
		{"/demo/viewer/pose/LICENSE", "text/plain; charset=utf-8", "", ""},
		{"/", "text/html; charset=utf-8", "", ""},
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			r, _ := sentResponse(t, h, httptest.NewRequest(method, c.target, nil))
			referrer := ""
			if c.policy != "" {
				referrer = "no-referrer"
			}
			if r.StatusCode != 200 || r.Header.Get("Content-Type") != c.kind || r.Header.Get("Content-Security-Policy") != c.policy ||
				r.Header.Get("Permissions-Policy") != c.permissions || r.Header.Get("Referrer-Policy") != referrer || r.Header.Get("Cache-Control") != "no-cache" {
				t.Errorf("%s %s: %d %v", method, c.target, r.StatusCode, r.Header)
			}
		}
	}
	// A browser that kept the page gets the policy again with "not modified".
	request := httptest.NewRequest(http.MethodGet, "/demo/capture.html", nil)
	request.Header.Set("If-Modified-Since", testModified.Add(time.Hour).Format(http.TimeFormat))
	if r, body := sentResponse(t, h, request); r.StatusCode != 304 || body != "" || r.Header.Get("Content-Security-Policy") != policy || r.Header.Get("Permissions-Policy") != camera {
		t.Error("revalidated page", r.StatusCode, r.Header)
	}
	// Other files keep what they had, and a missing page promises nothing.
	if r, _ := sentResponse(t, h, httptest.NewRequest(http.MethodGet, "/demo/viewer/other.task", nil)); r.StatusCode != 200 || r.Header.Get("Content-Type") == "application/octet-stream" {
		t.Error("a type outside of the pose files changed", r.Header)
	}
	if r, _ := sentResponse(t, h, httptest.NewRequest(http.MethodGet, "/capture.html", nil)); r.StatusCode != 404 || r.Header.Get("Content-Security-Policy") != "" {
		t.Error("page outside of its path", r.StatusCode, r.Header)
	}
}

func TestPoseFilesKeepTheirTypeWhenCompressed(t *testing.T) {
	config := fixture(t)
	script := "export const text = '" + strings.Repeat("a", 200) + "';"
	name := filepath.Join(config.UIRoot, "viewer/pose/vision_bundle.js")
	write(t, name, script)
	write(t, name+".gz", string(gzipBytes(t, []byte(script))))
	r, _ := gzipRequest(t, openCompressed(t, config), http.MethodGet, "/demo/viewer/pose/vision_bundle.js", "gzip", nil)
	if r.StatusCode != 200 || r.Header.Get("Content-Encoding") != "gzip" || r.Header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatal(r.StatusCode, r.Header)
	}
}
