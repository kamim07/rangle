package takes

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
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

// view tells a viewer who else can read the notes, because everybody can.
func (h *Handler) view(w http.ResponseWriter, r *http.Request, t *Take, v Viewer) error {
	audience, now := []person{}, h.now()
	for _, other := range t.sortedViewers() {
		if t.admits(other, now) {
			audience = append(audience, person{other.Name, other.Role})
		}
	}
	err := reply(w, r, 200, map[string]any{
		"take":     sharedTake{t.Label, t.CreatedAt, t.ExpiresAt, t.Seconds, t.Report},
		"viewer":   person{v.Name, v.Role},
		"audience": audience,
		"notes":    noteViews(t),
	})
	if err == nil && r.Method == http.MethodGet {
		h.countOpen(w, r, t, v)
	}
	return err
}

// countOpen runs after the answer was sent. The number is a courtesy to the
// staff; it may be wrong, but it must never delay or prevent a look at the take.
func (h *Handler) countOpen(w http.ResponseWriter, r *http.Request, t *Take, v Viewer) {
	_ = http.NewResponseController(w).Flush()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
	defer cancel()
	if err := h.store.CountOpen(ctx, t.Account, t.ID, v.ID, h.now()); err != nil {
		h.logger.WarnContext(ctx, "motion open not counted", "take_id", t.ID, "viewer_id", v.ID, "error", err)
	}
}

func (h *Handler) viewFile(w http.ResponseWriter, r *http.Request, t *Take, _ Viewer) error {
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
