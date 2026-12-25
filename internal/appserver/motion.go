package appserver

import (
	"net/http"
	"path"
	"slices"
	"strings"
)

// motionPolicy allows the motion pages to talk to this origin only. The
// pose library tries to send usage reports to its maker about a minute after it
// starts; connect-src 'self' is what stops them, so it must never be loosened.
// A worker obeys the policy sent with its own script, not that of its page.
const motionPolicy = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; img-src 'self' data: blob:; " +
	"media-src 'self' blob:; style-src 'self' 'unsafe-inline'; worker-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// Folders with compiled programs: the pose library and the solver.
var programFolders = []string{"/demo/viewer/pose/", "/demo/viewer/engine/"}

// motionHeaders completes the answer for the two pages that use the camera, for
// the page that is opened with a personal link, for the workers of all these,
// and for the files that they load.
func motionHeaders(header http.Header, url string) {
	switch url {
	case "/demo/capture.html", "/demo/anywhere.html":
		header.Set("Permissions-Policy", "camera=(self), microphone=(), geolocation=()")
		fallthrough
	case "/demo/motion.html", "/demo/viewer/capture-worker.js", "/demo/viewer/engine-worker.js", "/demo/motion-offline.js":
		header.Set("Content-Security-Policy", motionPolicy)
		header.Set("Referrer-Policy", "no-referrer")
		return
	}
	if !slices.ContainsFunc(programFolders, func(folder string) bool { return strings.HasPrefix(url, folder) }) {
		return
	}
	// Browsers check these types before they run a module or compile while
	// loading, and the system's own table of types is not ours to rely on.
	switch path.Ext(url) {
	case ".mjs":
		header.Set("Content-Type", "text/javascript; charset=utf-8")
	case ".wasm":
		header.Set("Content-Type", "application/wasm")
	case ".task":
		header.Set("Content-Type", "application/octet-stream")
	}
}
