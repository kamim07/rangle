package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/takes"
)

const (
	// Handlers accept a few kilobytes of JSON at most, except for the track that
	// a phone sends after a recording.
	smallBody = 8 << 10
	smallTime = 5 * time.Second
	// A phone at the edge of the network has the only copy of a recording. It
	// gives up by itself after 30 s, which is also when the platform does.
	trackTime = 28 * time.Second
)

// allowance is how many bytes of a body the server reads in advance, and how
// long they may take to arrive.
func allowance(r *http.Request, phones *takes.Handler) (size int64, patience time.Duration) {
	if phones != nil && phones.SendsTrack(r) {
		return motion.MaxTrackBytes + 1, trackTime // one more shows the handler that a track is too large
	}
	return smallBody, smallTime
}

// awaitBody reads the body of a request before next has anything to do with it.
// The places behind next are few and meant for work. If a request took one and
// then waited for its body, a handful of idle connections could stop everybody
// else, on purpose or because of a bad network. The server itself waits as well:
// before an answer leaves, it reads what the handler has left of the body.
func awaitBody(next http.Handler, allow func(*http.Request) (int64, time.Duration)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength == 0 {
			next.ServeHTTP(w, r)
			return
		}
		size, patience := allow(r)
		connection := http.NewResponseController(w)
		_ = connection.SetReadDeadline(time.Now().Add(patience))
		data, err := io.ReadAll(io.LimitReader(r.Body, size))
		if err != nil {
			// The deadline stays. Without it, neither this answer nor the end of the
			// connection would come before the rest of the body.
			refuseBody(w, err)
			return
		}
		if int64(len(data)) < size { // that was all of it
			_ = connection.SetReadDeadline(time.Time{})
		}
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(data), r.Body), r.Body}
		next.ServeHTTP(w, r)
	})
}

// refuseBody tells a slow sender to try again: a pause in the network is not a
// mistake in the request.
func refuseBody(w http.ResponseWriter, err error) {
	status, code := http.StatusBadRequest, "invalid_request"
	if errors.Is(err, os.ErrDeadlineExceeded) {
		status, code = http.StatusServiceUnavailable, "body_timeout"
		w.Header().Set("Retry-After", "1")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"error":"`+code+`"}`+"\n")
}
