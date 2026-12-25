package takes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
	"golang.org/x/time/rate"
)

// The two places in the API that belong to this package.
const (
	StaffPattern  = "/api/v1/publishers/{account}/motion/"
	PublicPattern = "/api/v1/motion/"
)

const (
	maxJSON     = 4096
	takesOnPage = 20
	// Deleting an organisation asks again until all takes are gone, so one
	// request only has to do a part that surely fits its time limit.
	takesPerRequest = 40

	quick     = 5 * time.Second
	solveTime = 25 * time.Second // the platform ends a request after 30 s
	readTime  = 20 * time.Second // for a take with a hundred notes on a bad connection
)

// Staff is who is signed in for an organisation, read from storage for this
// request. Nothing in it may come from the request itself.
type Staff struct {
	Account   publisher.Account
	Principal publisher.StaffPrincipal
	Member    publisher.StaffAccount
}

func (s *Staff) owner() owner { return owner{s.Account.ID, s.Member.ID} }

type Config struct {
	Store Store
	// Staff returns nil when nobody is signed in. It has to read the current
	// organisation and staff member on every call.
	Staff func(*http.Request) (*Staff, error)
	// Active reports whether an organisation may be used. It is asked for every
	// request that shows only a token, and its answer is never kept.
	Active func(context.Context, publisher.ID) (bool, error)
	Logger *slog.Logger
	Now    func() time.Time // nil is the system clock
	// Tried receives what each calculation was given and what came of it. It is
	// meant for measuring with real phones on one's own computer: people who are
	// recorded elsewhere were not told that anything is kept.
	Tried func(Trial)
}

// Trial is one calculation. Motion and Report are nil when it failed with Err.
type Trial struct {
	Session  string
	Record   int
	Stature  float64  // centimetres
	Tracks   [][]byte // as the phones sent them
	Motion   []byte   // compact form, on the standard body
	Report   []byte   // JSON
	Err      error
	Finished time.Time
}

type Handler struct {
	store    Store
	staff    func(*http.Request) (*Staff, error)
	active   func(context.Context, publisher.ID) (bool, error)
	logger   *slog.Logger
	now      func() time.Time
	captures *captures
	joins    *rate.Limiter
	solver   solveFunc
	solving  chan struct{} // holds the one solver that may run
	tried    func(Trial)
	routes   http.Handler
	stop     chan struct{}

	opens   chan func()      // looks at takes that wait to be counted
	visits  map[string]visit // by link; only the counter uses it
	counted chan struct{}    // closed once nothing is left to count
}

func New(cfg Config) (*Handler, error) { return newHandler(cfg, solveWithin(solveLimit), solveTime) }

func newHandler(cfg Config, solver solveFunc, patience time.Duration) (*Handler, error) {
	if cfg.Store == nil || cfg.Staff == nil || cfg.Active == nil {
		return nil, errors.New("motion takes need a store, a staff authority and an organisation check")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &Handler{
		store: cfg.Store, staff: cfg.Staff, active: cfg.Active, logger: cfg.Logger, now: cfg.Now,
		captures: newCaptures(cfg.Now),
		// The code is short, so all guesses together are limited, not each guesser.
		// There are 31^8 codes: at this rate an hour of guessing finds one of 32
		// sessions with a chance of three in a million. A lower limit would only
		// make it easier to keep everybody else from joining.
		joins:  rate.NewLimiter(20, 40),
		solver: solver, solving: make(chan struct{}, 1), tried: cfg.Tried, stop: make(chan struct{}),
		opens: make(chan func(), 64), visits: map[string]visit{}, counted: make(chan struct{}),
	}
	h.routes = h.newRoutes(patience)
	go h.sweep()
	go h.countOpens()
	return h, nil
}

// sweep ends sessions that nobody asks for any more. Requests never depend on
// it: they check the time themselves.
func (h *Handler) sweep() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			h.captures.sweep()
		case <-h.stop:
			return
		}
	}
}

// countOpens works beside the requests, on one look after the other.
func (h *Handler) countOpens() {
	defer close(h.counted)
	for {
		select {
		case count := <-h.opens:
			count()
		case <-h.stop:
			for len(h.opens) > 0 {
				(<-h.opens)()
			}
			return
		}
	}
}

// Close ends all capture sessions. Looks that still wait are counted if storage
// answers soon. Call it once, after the last request.
func (h *Handler) Close() error {
	close(h.stop)
	select {
	case <-h.counted:
	case <-time.After(countTime):
	}
	h.captures.endAll()
	return nil
}

// IsCapture reports whether a path is one that phones ask many times a minute
// while they record.
func IsCapture(path string) bool {
	return path == PublicPattern+"join" || path == PublicPattern+"device" || strings.HasPrefix(path, PublicPattern+"device/")
}

// SendsTrack reports whether a request is the upload of a phone that has joined.
// Only such a phone deserves patience while a large body arrives.
func (h *Handler) SendsTrack(r *http.Request) bool {
	if r.Method != http.MethodPut || !strings.HasPrefix(r.URL.Path, PublicPattern+"device/records/") {
		return false
	}
	_, err := h.captures.deviceAccount(bearerKey(r))
	return err == nil
}

// Unavailable answers for a server that runs without the feature.
func Unavailable() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		private(w)
		_ = refuse(w, r, errUnavailable)
	})
}

func (h *Handler) newRoutes(solveTime time.Duration) http.Handler {
	const staff, public = "/api/v1/publishers/{account}/motion", "/api/v1/motion"
	mux := http.NewServeMux()
	allowed := map[string][]string{}
	for _, route := range []struct {
		method, path string
		limit        time.Duration
		serve        func(http.ResponseWriter, *http.Request) error
	}{
		{"POST", staff + "/sessions", quick, h.asStaff(publisher.RecordMotion, h.openSession)},
		{"GET", staff + "/sessions/{session}", quick, h.asStaff(publisher.RecordMotion, h.showSession)},
		{"DELETE", staff + "/sessions/{session}", quick, h.asStaff(publisher.RecordMotion, h.endSession)},
		{"POST", staff + "/sessions/{session}/records", quick, h.asStaff(publisher.RecordMotion, h.announceRecord)},
		{"POST", staff + "/sessions/{session}/records/{number}/solve", solveTime, h.asStaff(publisher.RecordMotion, h.solveRecord)},
		{"POST", staff + "/takes", quick, h.asStaff(publisher.RecordMotion, h.storeTake)},
		{"GET", staff + "/takes", quick, h.asStaff(publisher.RecordMotion, h.listTakes)},
		{"GET", staff + "/takes/{take}", quick, h.asStaff(publisher.RecordMotion, h.showTake)},
		{"GET", staff + "/takes/{take}/file", quick, h.asStaff(publisher.RecordMotion, h.takeFile)},
		{"DELETE", staff + "/takes/{take}", quick, h.asStaff(publisher.DeleteMotion, h.deleteTake)},
		{"POST", staff + "/takes/{take}/viewers", quick, h.asStaff(publisher.ShareMotion, h.invite)},
		{"DELETE", staff + "/takes/{take}/viewers/{viewer}", quick, h.asStaff(publisher.ShareMotion, h.revoke)},
		{"POST", staff + "/takes/{take}/notes", quick, h.asStaff(publisher.ShareMotion, h.staffNote)},

		{"POST", public + "/join", quick, h.joinSession},
		{"GET", public + "/device", quick, h.asDevice(h.hearDevice)},
		{"PUT", public + "/device/status", quick, h.asDevice(h.deviceStatus)},
		{"PUT", public + "/device/records/{number}", quick, h.asDevice(h.deliverTrack)},
		{"DELETE", public + "/device", quick, h.asDevice(h.leaveSession)},

		{"GET", public + "/view", quick, h.asViewer(h.view)},
		{"GET", public + "/view/file", quick, h.asViewer(h.viewFile)},
		{"POST", public + "/view/notes", quick, h.asViewer(h.viewerNote)},
	} {
		allowed[route.path] = append(allowed[route.path], route.method)
		mux.HandleFunc(route.method+" "+route.path, func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), arrival{}, h.now()), route.limit)
			defer cancel()
			r = r.WithContext(ctx)
			h.finish(w, r, route.serve(w, r))
		})
	}
	// Keep the promise that every error is JSON, for the mux's own answers too.
	for path, methods := range allowed {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", strings.Join(methods, ", "))
			h.finish(w, r, errMethod)
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { h.finish(w, r, ErrNotFound) })
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.finish(w, r, errCrossOrigin) }))
	return protection.Handler(mux)
}

// arrival is the context key for the moment a request came in, before anything
// was read from storage for it.
type arrival struct{}

func arrivedAt(r *http.Request) time.Time { return r.Context().Value(arrival{}).(time.Time) }

func private(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	private(w)
	h.routes.ServeHTTP(w, r)
}

// DeleteAccount ends the recordings of an organisation that is being deleted
// and deletes a part of its takes. It reports whether all are gone; repeating it
// continues where an interrupted deletion stopped.
func (h *Handler) DeleteAccount(ctx context.Context, account publisher.ID, operator string) (bool, error) {
	h.captures.endAccount(account)
	done, err := h.store.CloseAccount(ctx, account, "operator:"+operator, h.now(), takesPerRequest)
	if err != nil {
		return false, fmt.Errorf("delete takes of organisation: %w", err)
	}
	return done, nil
}

// ---- who is asking ----------------------------------------------------------

func (h *Handler) asStaff(permission publisher.Permission, next func(http.ResponseWriter, *http.Request, *Staff) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		staff, err := h.staff(r)
		if err != nil {
			return fmt.Errorf("read staff session: %w", err)
		}
		if staff == nil {
			return errNobody
		}
		if string(staff.Account.ID) != r.PathValue("account") {
			return ErrNotFound
		}
		if !staff.Account.Allows(staff.Principal, staff.Member, permission) {
			return errDenied
		}
		for _, name := range []string{"take", "viewer"} {
			if id := r.PathValue(name); id != "" && !validID(id) {
				return ErrNotFound
			}
		}
		return next(w, r, staff)
	}
}

// organisation fails for one that may not be used any more, which also ends
// what it was recording.
func (h *Handler) organisation(ctx context.Context, account publisher.ID) error {
	ok, err := h.active(ctx, account)
	if err != nil {
		return fmt.Errorf("read organisation: %w", err)
	}
	if !ok {
		h.captures.endAccount(account)
		return ErrNotFound
	}
	return nil
}

func (h *Handler) asDevice(next func(w http.ResponseWriter, r *http.Request, key string) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		key := bearerKey(r)
		account, err := h.captures.deviceAccount(key)
		if err != nil {
			return err
		}
		if err := h.organisation(r.Context(), account); err != nil {
			return err
		}
		return next(w, r, key)
	}
}

func (h *Handler) asViewer(next func(http.ResponseWriter, *http.Request, *Take, Viewer) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		key := bearerKey(r)
		if key == "" {
			return ErrNotFound
		}
		take, viewer, err := h.store.Link(r.Context(), key, h.now())
		if err != nil {
			return err
		}
		if err := h.organisation(r.Context(), take.Account); err != nil {
			return err
		}
		return next(w, r, take, viewer)
	}
}

// ---- requests and answers ---------------------------------------------------

func (h *Handler) finish(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	var known refusal
	if errors.As(err, &known) {
		_ = refuse(w, r, known)
		return
	}
	// A client that went away is no failure of ours.
	if !errors.Is(r.Context().Err(), context.Canceled) {
		h.logger.ErrorContext(r.Context(), "motion request failed", "operation", r.Pattern, "error", err)
	}
	_ = refuse(w, r, errUnavailable)
}

func refuse(w http.ResponseWriter, r *http.Request, err error) error {
	known := err.(refusal)
	if known.retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(known.retry))
	}
	body := map[string]string{"error": known.code}
	if known.reason != "" {
		body["reason"] = known.reason
	}
	if known.message != "" {
		body["message"] = known.message
	}
	return reply(w, r, known.status, body)
}

func reply(w http.ResponseWriter, r *http.Request, status int, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode answer: %w", err)
	}
	return send(w, r, status, append(data, '\n'))
}

// send also ends when nobody reads what it writes. The time limit of a request
// does not reach a blocked connection, and somebody who asks for a long answer
// and then does nothing must not keep a place.
func send(w http.ResponseWriter, r *http.Request, status int, data []byte) error {
	connection := http.NewResponseController(w)
	_ = connection.SetWriteDeadline(time.Now().Add(readTime))
	defer connection.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data) // the client may be gone; there is nobody to tell
	}
	return nil
}

func sendMotion(w http.ResponseWriter, r *http.Request, t *Take) error {
	w.Header().Set("Content-Type", "application/octet-stream")
	return send(w, r, 200, t.Motion)
}

func nothing(w http.ResponseWriter) error {
	w.Header().Del("Content-Type")
	w.WriteHeader(204)
	return nil
}

// body reads a request of a declared type. It does not limit the time: the
// server has to see to it that the body is there before it calls this handler,
// because a slow sender must not occupy a place that others wait for.
func body(w http.ResponseWriter, r *http.Request, kind string, wrong error, limit int64) ([]byte, error) {
	if got, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || got != kind {
		return nil, wrong
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return nil, errTooLarge
	}
	if err != nil {
		return nil, errInvalid
	}
	return data, nil
}

// decode reads one strict JSON object. The targets use pointers, so that a
// missing field can be refused instead of becoming a zero.
func decode(w http.ResponseWriter, r *http.Request, target any) error {
	data, err := body(w, r, "application/json", errNotJSON, maxJSON)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		return errInvalid
	}
	return nil
}
