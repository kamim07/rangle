package takes

import (
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/Hosi121/rangle/internal/motion"
)

var deviceStates = []string{"waiting", "ready", "recording", "processing", "sent", "failed"}

const maxStatusMessage = 200

func (h *Handler) joinSession(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Code *string `json:"code"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Code == nil {
		return errInvalid
	}
	code := readCode(*input.Code)
	// What cannot be a code is no guess and uses up nobody's attempts.
	if len(code) != codeLength || strings.Trim(code, codeAlphabet) != "" {
		return ErrNotFound
	}
	// Before looking, so that a right guess is limited like a wrong one.
	if !h.joins.AllowN(h.now(), 1) {
		return errRate
	}
	account, err := h.captures.codeAccount(code)
	if err != nil {
		return err
	}
	if err := h.organisation(r.Context(), account); err != nil {
		return err
	}
	joined, err := h.captures.join(code)
	if err != nil {
		return err
	}
	return reply(w, r, 201, joined)
}

func (h *Handler) hearDevice(w http.ResponseWriter, r *http.Request, key string) error {
	answer, err := h.captures.hear(key, nil, arrivedAt(r))
	if err != nil {
		return err
	}
	return reply(w, r, 200, answer)
}

func (h *Handler) deviceStatus(w http.ResponseWriter, r *http.Request, key string) error {
	var status deviceStatus
	if err := decode(w, r, &status); err != nil {
		return err
	}
	if !slices.Contains(deviceStates, status.State) || status.Seen < 0 || status.Seen > motion.Joints || !(status.ClockMS >= 0 && status.ClockMS <= 60000) {
		return errInvalid
	}
	status.Message = oneLine(status.Message)
	answer, err := h.captures.hear(key, &status, arrivedAt(r))
	if err != nil {
		return err
	}
	return reply(w, r, 200, answer)
}

// oneLine makes any text fit for the status display. A strange message is no
// reason to refuse the report that a phone is in trouble.
func oneLine(s string) string {
	s = strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s))
	if text := []rune(s); len(text) > maxStatusMessage {
		s = string(text[:maxStatusMessage])
	}
	return s
}

func (h *Handler) deliverTrack(w http.ResponseWriter, r *http.Request, key string) error {
	data, err := body(w, r, "application/octet-stream", errNotTrack, motion.MaxTrackBytes)
	if err != nil {
		return err
	}
	track, err := motion.ParseTrack(data)
	if err != nil {
		return errTrack
	}
	if err := h.captures.deliver(key, recordNumber(r), track); err != nil {
		return err
	}
	return nothing(w)
}

func (h *Handler) leaveSession(w http.ResponseWriter, _ *http.Request, key string) error {
	h.captures.leave(key)
	return nothing(w)
}
