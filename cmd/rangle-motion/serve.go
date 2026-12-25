package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/Hosi121/rangle/motion"
)

const (
	maxTracks  = 6
	maxRequest = maxTracks*motion.MaxTrackBytes + 64<<10
	// Good recordings take seconds. Pictures that do not fit together take
	// longest, and never get better by waiting.
	longestSolve = time.Minute
	// Uploads per place in the solver that may be read or wait at a time.
	waitingRoom = 4
)

// serve answers solve requests of other applications. It keeps nothing, knows
// no users and logs no coordinates, so it belongs behind the application that
// decides who may use it.
func serve(args []string, logger *slog.Logger) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	address := flags.String("listen", "127.0.0.1:8095", "address; there is no login, so keep it private")
	parallel := flags.Int("parallel", runtime.GOMAXPROCS(0), "movements solved at the same time, each on one processor with up to about 120 MB")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *parallel < 1 {
		return errors.New(usage)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Addr: *address, Handler: newService(*parallel, logger), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: time.Minute,
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError)}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	logger.Info("server started", "address", *address, "parallel", *parallel)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}

type service struct {
	slots  chan struct{} // recordings being solved
	room   chan struct{} // requests being read, waiting or solved
	logger *slog.Logger
	solve  func(context.Context, []*motion.Track, motion.Options) (*motion.Motion, *motion.Report, error)
}

func newService(parallel int, logger *slog.Logger) http.Handler {
	s := &service{slots: make(chan struct{}, parallel), room: make(chan struct{}, waitingRoom*parallel), logger: logger, solve: motion.SolveContext}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /v1/solve", s.answer)
	return mux
}

type refusal struct {
	status  int
	Code    string         `json:"error"`
	Reason  string         `json:"reason,omitempty"` // a key of motion.Reasons, for words in other languages
	Message string         `json:"message,omitempty"`
	Report  *motion.Report `json:"report,omitempty"`
}

func (r *refusal) Error() string { return r.Code }

func (s *service) answer(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	var tracks []*motion.Track
	var body any
	err := error(busy)
	select {
	case s.room <- struct{}{}:
		defer func() { <-s.room }()
		var options motion.Options
		if tracks, options, err = readRequest(w, r); err == nil {
			body, err = s.run(r.Context(), tracks, options)
		}
	default:
		w.Header().Set("Connection", "close") // do not read what cannot be used
	}
	status, code := http.StatusOK, ""
	var no *refusal
	if errors.As(err, &no) {
		status, code, body = no.status, no.Code, no
		if status == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "2")
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
	s.logger.Info("solve answered", "status", status, "code", code, "cameras", len(tracks), "duration_ms", time.Since(started).Milliseconds())
}

type answer struct {
	Motion []byte         `json:"motion"` // compact form, base64 in JSON
	Report *motion.Report `json:"report"`
}

var busy = &refusal{status: http.StatusServiceUnavailable, Code: "busy"}

func (s *service) run(ctx context.Context, tracks []*motion.Track, options motion.Options) (*answer, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, busy
	case <-time.After(2 * time.Second):
		return nil, busy
	}
	// Nobody waits for the answer to an abandoned request.
	ctx, cancel := context.WithTimeout(ctx, longestSolve)
	defer cancel()
	m, report, err := s.solve(ctx, tracks, options)
	var problem *motion.Problem
	switch {
	case ctx.Err() != nil:
		return nil, &refusal{status: http.StatusUnprocessableEntity, Code: "too_long", Message: "計算が時間内に終わりませんでした。端末ごとの見え方が合っていない可能性があります"}
	case errors.As(err, &problem):
		return nil, &refusal{status: http.StatusUnprocessableEntity, Code: problem.Code, Reason: problem.Reason, Message: problem.Message, Report: report}
	case err != nil:
		return nil, invalid(err.Error())
	}
	data, err := m.Compact(motion.DefaultTolerance)
	if err != nil {
		s.logger.Error("result could not be stored", "error", err)
		return nil, &refusal{status: http.StatusInternalServerError, Code: "internal"}
	}
	return &answer{Motion: data, Report: report}, nil
}

func invalid(message string) error {
	return &refusal{status: http.StatusBadRequest, Code: "invalid_request", Message: message}
}

// readRequest accepts multipart/form-data with two to six files named "track"
// and the optional fields stature (metres), standard, partial, mirror,
// free_clocks, ignore_clocks and rate. With mirror the first file is the person and the second
// the reflection.
func readRequest(w http.ResponseWriter, r *http.Request) ([]*motion.Track, motion.Options, error) {
	var options motion.Options
	kind, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/form-data" || parameters["boundary"] == "" {
		return nil, options, &refusal{status: http.StatusUnsupportedMediaType, Code: "multipart_required"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	var tracks []*motion.Track
	seen := map[string]bool{}
	for reader := multipart.NewReader(r.Body, parameters["boundary"]); ; {
		part, err := reader.NextPart()
		if err == io.EOF { // a wrapped one means that the form was cut off
			return tracks, options, nil
		}
		if err != nil {
			return tracks, options, unreadable(err)
		}
		name, limit := part.FormName(), int64(32)
		if name == "track" {
			limit = motion.MaxTrackBytes
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return tracks, options, unreadable(err)
		}
		if int64(len(data)) > limit {
			return tracks, options, invalid(name + " is too long")
		}
		if name == "track" {
			track, err := motion.ParseTrack(data)
			if err != nil {
				return tracks, options, invalid(err.Error())
			}
			if tracks = append(tracks, track); len(tracks) > maxTracks {
				return tracks, options, invalid(fmt.Sprintf("more than %d tracks", maxTracks))
			}
			continue
		}
		if seen[name] {
			return tracks, options, invalid(name + " is given twice")
		}
		seen[name] = true
		switch name {
		case "stature":
			options.Stature, err = strconv.ParseFloat(string(data), 64)
			if err == nil && !(options.Stature >= 0.7 && options.Stature <= 2.5) {
				err = errors.New("out of range")
			}
		case "rate":
			options.FrameRate, err = strconv.ParseFloat(string(data), 64)
			if err == nil {
				err = checkRate(options.FrameRate)
			}
		case "standard":
			options.Standard, err = strconv.ParseBool(string(data))
		case "partial":
			options.Partial, err = strconv.ParseBool(string(data))
		case "mirror":
			options.Mirror, err = strconv.ParseBool(string(data))
		case "free_clocks":
			options.FreeClocks, err = strconv.ParseBool(string(data))
		case "ignore_clocks":
			options.IgnoreClocks, err = strconv.ParseBool(string(data))
		default:
			err = errors.New("unknown field")
		}
		if err != nil {
			return tracks, options, invalid(name + " is not valid: " + err.Error())
		}
	}
}

// checkRate names the frame rates a movement file can hold. The rate of the
// phones does not matter here: 29.97 pictures a second become 30 poses.
func checkRate(rate float64) error {
	if !(rate >= 10 && rate <= 120) || rate != math.Trunc(rate) {
		return errors.New("rate must be a whole number from 10 to 120")
	}
	return nil
}

func unreadable(err error) error {
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return &refusal{status: http.StatusRequestEntityTooLarge, Code: "too_large"}
	}
	return invalid("the form could not be read")
}
