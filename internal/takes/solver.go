package takes

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
)

// solution is what the solver made of a recording. It is never changed.
type solution struct {
	report  []byte  // motion.Report as JSON
	motion  []byte  // compact form
	stature float64 // centimetres, to recognise a repeated request; never stored
}

// solveFunc is motion.Solve, except in tests.
type solveFunc func([]*motion.Track, motion.Options) (*motion.Motion, *motion.Report, error)

// solve runs the solver on tracks that came from phones we do not control. A
// panic must not end the process with everybody else's requests in it.
func (run solveFunc) solve(raw [][]byte, stature float64) (result *solution, err error) {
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
	m, report, err := run(tracks, motion.Options{Stature: stature / 100, Standard: true})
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
	return &solution{report: summary, motion: compact, stature: stature}, nil
}

// solveRecord answers within the request's time limit. The solver itself cannot
// be interrupted, so one that takes longer keeps the only slot, and its result
// waits in the session for the next request.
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
	o, id, number := staff.owner(), r.PathValue("session"), recordNumber(r)
	tracks, known, err := h.captures.solvable(o, id, number, *input.Stature)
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
		record recordView
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		var out outcome
		started := h.now()
		result, err := h.solver.solve(tracks, *input.Stature)
		h.logSolve(r, staff, len(tracks), h.now().Sub(started), err)
		if err == nil {
			out.record, out.err = h.captures.solved(o, id, number, result)
		} else {
			out.err = solverRefusal(err)
		}
		<-h.solving
		done <- out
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

func solverRefusal(err error) error {
	var p *motion.Problem
	if errors.As(err, &p) {
		return refusal{status: 422, code: p.Code, message: p.Message}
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
