package takes

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
)

type sharedTake struct {
	Label     string          `json:"label"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Seconds   float64         `json:"seconds"`
	Report    json.RawMessage `json:"report"`
}

type person struct {
	Name string `json:"name"`
	Role Role   `json:"role"`
}

// reader is the person who asks. Their own access may end long before the take.
type reader struct {
	person
	ExpiresAt time.Time `json:"expires_at"`
}

// view tells a viewer who else can read the notes, because everybody can.
func (h *Handler) view(w http.ResponseWriter, r *http.Request, t *Take, v Viewer) error {
	audience, now := []person{}, h.now()
	for _, other := range t.sortedViewers() {
		if t.admits(other, now) {
			audience = append(audience, person{other.Name, other.Role})
		}
	}
	h.countOpen(r, t, v, false)
	return reply(w, r, 200, map[string]any{
		"take":     sharedTake{t.Label, t.CreatedAt, t.ExpiresAt, t.Seconds, t.Report},
		"viewer":   reader{person{v.Name, v.Role}, t.until(v, now)},
		"audience": audience,
		"notes":    noteViews(t),
	})
}

const (
	oneMoment = 10 * time.Second // between the requests of a page that is opened
	onePause  = 5 * time.Minute  // without a request, which a page sends every minute
	countTime = 2 * time.Second  // more than one write to storage takes
)

// visit is what the counter remembers of a link for a while.
type visit struct{ heard, counted time.Time }

// countOpen leaves the counting to a worker, so that neither the answer nor the
// place of this request waits for storage. The number is a courtesy to the
// staff: when storage is slow, looks are missed instead of piling up.
func (h *Handler) countOpen(r *http.Request, t *Take, v Viewer, movement bool) {
	if r.Method != http.MethodGet {
		return
	}
	account, take, viewer, at := t.Account, t.ID, v.ID, h.now()
	select {
	case h.opens <- func() { h.count(account, take, viewer, movement, at) }:
	default:
	}
}

// count is for the worker alone, which is why it needs no lock. A page asks for
// the take and its movement at the same time and later, while somebody looks, for
// the take again to learn of new notes. All of that is one look. Another one
// begins with the movement or, for whoever reads only the notes, after a pause.
func (h *Handler) count(account publisher.ID, take, viewer string, movement bool, at time.Time) {
	maps.DeleteFunc(h.visits, func(_ string, v visit) bool { return at.Sub(v.heard) >= onePause })
	last, known := h.visits[viewer]
	if !known || movement && at.Sub(last.counted) >= oneMoment {
		ctx, cancel := context.WithTimeout(context.Background(), countTime)
		defer cancel()
		if err := h.store.CountOpen(ctx, account, take, viewer, at); err != nil {
			if !errors.Is(err, ErrNotFound) { // not deleted meanwhile
				h.logger.WarnContext(ctx, "motion open not counted", "take_id", take, "viewer_id", viewer, "error", err)
			}
			return
		}
		last.counted = at
	}
	last.heard = at
	h.visits[viewer] = last
}

func (h *Handler) viewFile(w http.ResponseWriter, r *http.Request, t *Take, v Viewer) error {
	h.countOpen(r, t, v, true)
	return sendMotion(w, r, t)
}

func (h *Handler) viewerNote(w http.ResponseWriter, r *http.Request, t *Take, v Viewer) error {
	n, err := h.readNote(w, r)
	if err != nil {
		return err
	}
	n.Author, n.Role, n.Viewer = v.Name, v.Role, v.ID
	if err := h.store.AddNote(r.Context(), t.Account, t.ID, n, n.At); err != nil {
		return err
	}
	return reply(w, r, 201, map[string]any{"note": n.view()})
}
