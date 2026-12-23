package takes

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
	"github.com/Hosi121/rangle/motion"
)

// takeView is a take without anything a browser has no use for: keys, staff IDs
// and the motion, which has its own address.
type takeView struct {
	ID        string          `json:"id"`
	Label     string          `json:"label"`
	Adult     bool            `json:"adult"`
	ConsentBy string          `json:"consent_by"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Seconds   float64         `json:"seconds"`
	Bytes     int             `json:"bytes"`
	Report    json.RawMessage `json:"report"`
	Viewers   []viewerView    `json:"viewers,omitzero"` // absent from a list
	Notes     []noteView      `json:"notes,omitzero"`
}

type viewerView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Role      Role       `json:"role"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	Revoked   bool       `json:"revoked"`
	OpenedAt  *time.Time `json:"opened_at"`
	Opens     int64      `json:"opens"`
}

type noteView struct {
	ID     string    `json:"id"`
	Author string    `json:"author"`
	Role   Role      `json:"role"`
	At     time.Time `json:"at"`
	Frame  int       `json:"frame"`
	Joint  int       `json:"joint"`
	Text   string    `json:"text"`
}

func listed(t *Take) takeView {
	return takeView{ID: t.ID, Label: t.Label, Adult: t.Adult, ConsentBy: t.ConsentBy, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
		Seconds: t.Seconds, Bytes: t.Bytes, Report: t.Report}
}

func complete(t *Take) takeView {
	v := listed(t)
	v.Viewers, v.Notes = []viewerView{}, noteViews(t)
	for _, viewer := range t.sortedViewers() {
		v.Viewers = append(v.Viewers, viewer.view())
	}
	return v
}

func (v Viewer) view() viewerView {
	out := viewerView{ID: v.ID, Name: v.Name, Role: v.Role, CreatedAt: v.CreatedAt, ExpiresAt: v.ExpiresAt, Revoked: v.Revoked, Opens: v.Opens}
	if !v.OpenedAt.IsZero() {
		out.OpenedAt = &v.OpenedAt
	}
	return out
}

func (n Note) view() noteView {
	return noteView{ID: n.ID, Author: n.Author, Role: n.Role, At: n.At, Frame: n.Frame, Joint: n.Joint, Text: n.Text}
}

func noteViews(t *Take) []noteView {
	out := []noteView{}
	for _, n := range t.sortedNotes() {
		out = append(out, n.view())
	}
	return out
}

// audit records who did what, by ID. Names, labels, texts and secrets never go
// into a log, because nobody could delete them there.
func (h *Handler) audit(r *http.Request, staff *Staff, event string, more ...any) {
	h.logger.With("publisher_account_id", staff.Account.ID, "staff_id", staff.Member.ID).InfoContext(r.Context(), event, more...)
}

func (h *Handler) openSession(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	if err := decode(w, r, &struct{}{}); err != nil {
		return err
	}
	s, err := h.captures.open(staff.owner(), arrivedAt(r))
	if err != nil {
		return err
	}
	h.audit(r, staff, "motion session opened")
	return reply(w, r, 201, map[string]any{"session": s})
}

// showSession leaves the results out with ?results=0.
func (h *Handler) showSession(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	s, err := h.captures.show(staff.owner(), r.PathValue("session"), arrivedAt(r), r.URL.Query().Get("results") != "0")
	if err != nil {
		return err
	}
	return reply(w, r, 200, map[string]any{"session": s})
}

func (h *Handler) endSession(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	if err := h.captures.end(staff.owner(), r.PathValue("session")); err != nil {
		return err
	}
	return nothing(w)
}

func (h *Handler) announceRecord(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	var input struct {
		Seconds *float64 `json:"seconds"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Seconds == nil || !(*input.Seconds >= minSeconds && *input.Seconds <= maxSeconds) {
		return errInvalid
	}
	record, err := h.captures.announce(staff.owner(), r.PathValue("session"), *input.Seconds)
	if err != nil {
		return err
	}
	return reply(w, r, 201, map[string]any{"record": record})
}

func (h *Handler) storeTake(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	var input struct {
		Session   *string `json:"session"`
		Record    *int    `json:"record"`
		Label     *string `json:"label"`
		Adult     *bool   `json:"adult"`
		ConsentBy *string `json:"consent_by"`
		Confirmed *bool   `json:"consent_confirmed"`
		Days      *int    `json:"days"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Session == nil || input.Record == nil || input.Label == nil || input.Adult == nil || input.ConsentBy == nil || input.Confirmed == nil {
		return errInvalid
	}
	d := draft{label: *input.Label, adult: *input.Adult, consentBy: *input.ConsentBy, confirmed: *input.Confirmed, days: defaultDays}
	if input.Days != nil {
		d.days = *input.Days
	}
	if err := d.check(); err != nil {
		return err
	}
	result, err := h.captures.result(staff.owner(), *input.Session, *input.Record)
	if err != nil {
		return err
	}
	take, err := newTake(takeID(*input.Session, *input.Record), staff, d, result, h.now())
	if err != nil {
		return err
	}
	if take, err = h.create(r, take); err != nil {
		return err
	}
	h.captures.stored(staff.owner(), *input.Session, *input.Record)
	h.audit(r, staff, "motion take stored", "take_id", take.ID, "bytes", take.Bytes)
	return reply(w, r, 201, map[string]any{"take": complete(take)})
}

// create lets a repeated request succeed. After an answer was lost on the way,
// nobody can tell whether the first request had stored the take.
func (h *Handler) create(r *http.Request, take *Take) (*Take, error) {
	err := h.store.Create(r.Context(), take)
	if !errors.Is(err, ErrExists) {
		return take, err
	}
	first, readErr := h.store.Take(r.Context(), take.Account, take.ID, h.now())
	if readErr != nil || !first.repeats(take) {
		return nil, err
	}
	return first, nil
}

func (h *Handler) listTakes(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return errCursor
	}
	after, err := parseCursor(query.Get("cursor"), staff.Account.ID)
	if err != nil {
		return err
	}
	page, next, err := h.store.Takes(r.Context(), staff.Account.ID, after, takesOnPage, h.now())
	if err != nil {
		return err
	}
	rows := make([]takeView, 0, len(page))
	for _, t := range page {
		rows = append(rows, listed(t))
	}
	return reply(w, r, 200, map[string]any{"takes": rows, "next_cursor": next.String()})
}

func (h *Handler) ownTake(r *http.Request, staff *Staff) (*Take, error) {
	return h.store.Take(r.Context(), staff.Account.ID, r.PathValue("take"), h.now())
}

func (h *Handler) showTake(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	t, err := h.ownTake(r, staff)
	if err != nil {
		return err
	}
	return reply(w, r, 200, map[string]any{"take": complete(t)})
}

func (h *Handler) takeFile(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	t, err := h.ownTake(r, staff)
	if err != nil {
		return err
	}
	return sendMotion(w, r, t)
}

func (h *Handler) deleteTake(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	id := r.PathValue("take")
	deleted, err := h.store.Delete(r.Context(), staff.Account.ID, id, string(staff.Member.ID), h.now())
	if err != nil {
		return err
	}
	h.captures.forget(staff.Account.ID, id)
	if deleted {
		h.audit(r, staff, "motion take deleted", "take_id", id)
	}
	return nothing(w)
}

func (h *Handler) invite(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	var input struct {
		Name *string `json:"name"`
		Role *Role   `json:"role"`
		Days *int    `json:"days"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	if input.Name == nil || input.Role == nil || !input.Role.invited() || input.Days == nil || *input.Days < 1 || *input.Days > maxDays {
		return errInvalid
	}
	name, ok := plainText(*input.Name, maxName, false)
	if !ok {
		return errInvalid
	}
	id, now := r.PathValue("take"), stamp(h.now())
	token, key := newToken()
	v := Viewer{ID: newID(), Name: name, Role: *input.Role, Key: key, CreatedAt: now, ExpiresAt: now.Add(time.Duration(*input.Days) * day)}
	if err := h.store.Change(r.Context(), staff.Account.ID, id, now, func(t *Take) (err error) {
		v, err = t.addViewer(v, now)
		return err
	}); err != nil {
		return err
	}
	h.audit(r, staff, "motion link created", "take_id", id, "viewer_id", v.ID, "role", v.Role)
	return reply(w, r, 201, map[string]any{"viewer": v.view(), "token": token})
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	id, viewer := r.PathValue("take"), r.PathValue("viewer")
	if err := h.store.Change(r.Context(), staff.Account.ID, id, h.now(), func(t *Take) error { return t.revokeViewer(viewer) }); err != nil {
		return err
	}
	h.audit(r, staff, "motion link revoked", "take_id", id, "viewer_id", viewer)
	return nothing(w)
}

// staffNote is signed with the organisation's name: the viewers know that name,
// while a staff member's name is half of a login.
func (h *Handler) staffNote(w http.ResponseWriter, r *http.Request, staff *Staff) error {
	n, err := h.readNote(w, r)
	if err != nil {
		return err
	}
	n.Author, n.Role, n.Staff = staff.Account.Name, OwnStaff, staff.Member.ID
	return h.addNote(w, r, staff.Account.ID, r.PathValue("take"), n)
}

func (h *Handler) addNote(w http.ResponseWriter, r *http.Request, account publisher.ID, take string, n Note) error {
	if err := h.store.Change(r.Context(), account, take, n.At, func(t *Take) error { return t.addNote(n, n.At) }); err != nil {
		return err
	}
	return reply(w, r, 201, map[string]any{"note": n.view()})
}

func (h *Handler) readNote(w http.ResponseWriter, r *http.Request) (Note, error) {
	var input struct {
		Frame *int    `json:"frame"`
		Joint *int    `json:"joint"`
		Text  *string `json:"text"`
	}
	if err := decode(w, r, &input); err != nil {
		return Note{}, err
	}
	if input.Frame == nil || input.Joint == nil || input.Text == nil || *input.Joint < -1 || *input.Joint >= motion.Joints {
		return Note{}, errInvalid
	}
	text, ok := plainText(*input.Text, maxNote, true)
	if !ok {
		return Note{}, errInvalid
	}
	return Note{ID: newID(), At: stamp(h.now()), Frame: *input.Frame, Joint: *input.Joint, Text: text}, nil
}
