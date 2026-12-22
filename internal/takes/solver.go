package takes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Hosi121/rangle/motion"
)

// solution is what the solver made of a recording. It is never changed.
type solution struct {
	question        // never stored with a take
	report   []byte // motion.Report as JSON
	motion   []byte // compact form
}

// solveFunc is motion.Solve within solveLimit, except in tests.
type solveFunc func([]*motion.Track, motion.Options) (*motion.Motion, *motion.Report, error)

// solveLimit ends a calculation while everybody else waits for the solver. Good
// recordings take seconds.
const solveLimit = 90 * time.Second

func solveWithin(limit time.Duration) solveFunc {
	return func(tracks []*motion.Track, options motion.Options) (*motion.Motion, *motion.Report, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		return motion.SolveContext(ctx, tracks, options)
	}
}

// solve runs the solver on tracks that came from phones we do not control. A
// panic must not end the process with everybody else's requests in it.
func (run solveFunc) solve(raw [][]byte, q question) (result *solution, err error) {
	defer func() {
		if p := recover(); p != nil {
			result, err = nil, fmt.Errorf("motion solver stopped: %v", p)
		}
	}()
	tracks := make([]*motion.Track, len(raw))
	for i, data := range raw {
		if tracks[i], err = motion.ParseTrack(data); err != nil {
			return nil, fmt.Errorf("read track: %w", err)
		}
	}
	m, report, err := run(tracks, motion.Options{Stature: q.stature / 100, Standard: true})
	if err != nil {
		return nil, err
	}
	compact, err := m.Compact(motion.DefaultTolerance)
	if err != nil {
		return nil, fmt.Errorf("compact motion: %w", err)
	}
	summary, err := json.Marshal(report)
	if err != nil {
		return nil, fmt.Errorf("encode report: %w", err)
	}
	return &solution{question: q, report: summary, motion: compact}, nil
}

// solveRecord answers within the request's time limit. A calculation that takes
// longer goes on and keeps the only slot, and what it found waits in the session
// for the next request.
func (h *Handler) solveRecord(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	var input struct {
		Stature *float64 `json:"stature_cm"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Stature == nil || !(*input.Stature >= 70 && *input.Stature <= 230) {
		return errInvalid
	}
	id, number := r.PathValue("session"), recordNumber(r)
	_, _, known, err := h.captures.solvable(staff.owner(), id, number, *input.Stature)
	if err != nil {
		return err
	}
	if known != nil {
		return reply(w, r, 200, map[string]any{"record": known})
	}
	select {
	case h.solving <- struct{}{}:
	default:
		return errBusy
	}
	type outcome struct {
		record *recordView
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		record, err := h.workOut(r, staff, id, number, *input.Stature)
		<-h.solving
		done <- outcome{record, err}
	}()
	select {
	case out := <-done:
		if out.err != nil {
			return out.err
		}
		return reply(w, r, 200, map[string]any{"record": out.record})
	case <-r.Context().Done():
		return errBusy
	}
}

// workOut answers a request for a solution. A track that arrives while the
// solver runs was accepted, so it has to count: the solver then runs once more.
func (h *Handler) workOut(r *http.Request, staff *Staff, id string, number int, stature float64) (*recordView, error) {
	for last := false; ; last = true {
		// Asked again here, because the answer may have come while this request
		// was waiting for its turn.
		tracks, q, known, err := h.captures.solvable(staff.owner(), id, number, stature)
		if known != nil || err != nil {
			return known, err
		}
		started := h.now()
		result, err := h.solver.solve(tracks, q)
		h.logSolve(r, staff, len(tracks), h.now().Sub(started), err)
		if h.tried != nil {
			trial := Trial{Session: id, Record: number, Stature: stature, Tracks: tracks, Err: err, Finished: h.now()}
			if result != nil {
				trial.Motion, trial.Report = result.motion, result.report
			}
			h.tried(trial)
		}
		known, err = h.captures.solved(staff.owner(), id, number, q, result, solverRefusal(err))
		if last {
			return known, err
		}
	}
}

// solverRefusal is what people are told about an error. Repeating the same
// calculation cannot change it, whether the tracks or the solver are to blame.
func solverRefusal(err error) error {
	var p *motion.Problem
	switch {
	case err == nil:
		return nil
	case errors.As(err, &p):
		return refusal{status: 422, code: p.Code, reason: p.Reason, message: p.Message}
	}
	return errUnsolvable
}

func (h *Handler) logSolve(r *http.Request, staff *Staff, cameras int, spent time.Duration, err error) {
	log := h.logger.With("publisher_account_id", staff.Account.ID, "cameras", cameras, "duration_ms", spent.Milliseconds())
	var p *motion.Problem
	switch {
	case err == nil:
		log.InfoContext(r.Context(), "motion solved")
	case errors.As(err, &p):
		log.InfoContext(r.Context(), "motion refused", "code", p.Code)
	default:
		log.ErrorContext(r.Context(), "motion solver failed", "error", err)
	}
}

// recordNumber is 0, which no recording has, for anything that is no number.
func recordNumber(r *http.Request) int {
	n, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || strconv.Itoa(n) != r.PathValue("number") {
		return 0
	}
	return n
}
