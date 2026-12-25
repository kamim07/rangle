// Package takes keeps short recordings of one person's movement for an
// organisation, and lets invited people look at them and answer with notes.
//
// A take is one small record: joint positions on a standard body, how far they
// can be trusted, the links that were handed out and the notes. Every request
// reads that record again and nothing is cached, so a deleted or expired take,
// a revoked link and a closed organisation stop working at the next request.
//
// Recording happens in a capture session: a few phones joined by a short code,
// held in the memory of this process only. A server that offers the feature
// therefore has to run as a single instance.
package takes

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Hosi121/rangle/internal/publisher"
	"github.com/Hosi121/rangle/motion"
)

const (
	day         = 24 * time.Hour
	maxDays     = 180
	defaultDays = 30

	maxLabel = 80 // characters
	maxName  = 40
	maxNote  = 300

	// With the largest motion the format allows, these keep a record below half
	// of the 1 MiB a Firestore document may have. Real takes need a few kilobytes.
	maxViewers = 30
	maxNotes   = 100
	// Nobody can delete a note, so one link may not use up the notes of the
	// others, and all links together not those of the organisation.
	maxLinkNotes = 25
	staffNotes   = 20
)

type Role string

const (
	Athlete  Role = "athlete"
	Guardian Role = "guardian"
	Coach    Role = "coach"
	Manager  Role = "manager"
	// OwnStaff marks notes of the organisation itself. No link ever has it.
	OwnStaff Role = "staff"
)

func (r Role) invited() bool {
	return r == Athlete || r == Guardian || r == Coach || r == Manager
}

// Take is the only stored copy of a recording.
type Take struct {
	ID        string            `firestore:"id"`
	Account   publisher.ID      `firestore:"publisher_account_id"`
	Label     string            `firestore:"label"`
	Adult     bool              `firestore:"adult"`
	ConsentBy string            `firestore:"consent_by"`
	CreatedBy publisher.StaffID `firestore:"created_by"` // confirmed the consent
	CreatedAt time.Time         `firestore:"created_at"`
	ExpiresAt time.Time         `firestore:"expires_at"`
	Seconds   float64           `firestore:"seconds"`
	Frames    int               `firestore:"frames"`
	Bytes     int               `firestore:"bytes"`
	Report    []byte            `firestore:"report"` // motion.Report as JSON
	Motion    []byte            `firestore:"motion"` // compact form on the standard body
	Viewers   map[string]Viewer `firestore:"viewers"`
	Notes     map[string]Note   `firestore:"notes"`
}

// Viewer is a link that was handed out. Its token is not known to the server.
type Viewer struct {
	ID        string    `firestore:"id"`
	Name      string    `firestore:"name"`
	Role      Role      `firestore:"role"`
	Key       string    `firestore:"key"` // SHA-256 of the token
	CreatedAt time.Time `firestore:"created_at"`
	ExpiresAt time.Time `firestore:"expires_at"`
	Revoked   bool      `firestore:"revoked"`
	OpenedAt  time.Time `firestore:"opened_at,omitempty"` // latest; zero when never opened
	Opens     int64     `firestore:"opens"`
}

// Note is seen by every viewer of the take and by the organisation. There is
// deliberately no field that could address it to one of them.
type Note struct {
	ID     string            `firestore:"id"`
	Author string            `firestore:"author"`
	Role   Role              `firestore:"role"`
	Viewer string            `firestore:"viewer_id,omitempty"`
	Staff  publisher.StaffID `firestore:"staff_id,omitempty"`
	At     time.Time         `firestore:"at"`
	Frame  int               `firestore:"frame"`
	Joint  int               `firestore:"joint"` // -1 is the whole body
	Text   string            `firestore:"text"`
}

// Tombstone is all that remains of a deleted take.
type Tombstone struct {
	ID        string       `firestore:"id"`
	Account   publisher.ID `firestore:"publisher_account_id"`
	DeletedAt time.Time    `firestore:"deleted_at"`
	DeletedBy string       `firestore:"deleted_by"` // staff ID, or "operator:" and an operator ID
}

// draft is what a staff member states about a recording when storing it.
type draft struct {
	label     string
	adult     bool
	consentBy string
	confirmed bool
	days      int
}

func (d *draft) check() error {
	label, ok := plainText(d.label, maxLabel, false)
	if !ok || d.days < 1 || d.days > maxDays || d.consentBy != "self" && d.consentBy != "guardian" {
		return errInvalid
	}
	d.label = label
	if !d.confirmed {
		return errConsent
	}
	if !d.adult && d.consentBy != "guardian" {
		return errGuardianConsent
	}
	return nil
}

// newTake builds the record to store from a checked draft. It reads the motion
// back first: nothing may be stored that a viewer cannot open, or that still has
// the proportions of the person who was recorded.
func newTake(id string, staff *Staff, d draft, s *solution, now time.Time) (*Take, error) {
	m, err := motion.ParseCompact(s.motion)
	if err != nil {
		return nil, fmt.Errorf("read solved motion: %w", err)
	}
	if !m.Standard {
		return nil, errors.New("solved motion is not on the standard body")
	}
	now = stamp(now)
	return &Take{
		ID: id, Account: staff.Account.ID, Label: d.label, Adult: d.adult, ConsentBy: d.consentBy,
		CreatedBy: staff.Member.ID, CreatedAt: now, ExpiresAt: now.Add(time.Duration(d.days) * day),
		Seconds: m.Duration(), Frames: len(m.Frames), Bytes: len(s.motion), Report: s.report, Motion: s.motion,
		Viewers: map[string]Viewer{}, Notes: map[string]Note{},
	}, nil
}

// repeats reports whether two requests meant to store the same thing. Somebody
// who asks for a shorter time must not believe that they got it.
func (t *Take) repeats(other *Take) bool {
	return t.Label == other.Label && t.Adult == other.Adult && t.ConsentBy == other.ConsentBy &&
		t.ExpiresAt.Sub(t.CreatedAt) == other.ExpiresAt.Sub(other.CreatedAt)
}

func (t *Take) expired(now time.Time) bool { return !now.Before(t.ExpiresAt) }
func (v Viewer) live(now time.Time) bool   { return !v.Revoked && now.Before(v.ExpiresAt) }

// guardedUntil is when the last guardian link ends that works now. It is zero
// when there is none.
func (t *Take) guardedUntil(now time.Time) time.Time {
	var until time.Time
	for _, v := range t.Viewers {
		if v.Role == Guardian && v.live(now) && v.ExpiresAt.After(until) {
			until = v.ExpiresAt
		}
	}
	return until
}

func (t *Take) guarded(now time.Time) bool { return !t.guardedUntil(now).IsZero() }

// admits is the whole rule for links. What an adult and a minor write to each
// other must be visible to a guardian, so every other link of a minor's take,
// the minor's own included, needs a guardian link that works.
func (t *Take) admits(v Viewer, now time.Time) bool {
	return !t.expired(now) && v.live(now) && (t.Adult || v.Role == Guardian || t.guarded(now))
}

// until is when a link that works now will stop, as things stand.
func (t *Take) until(v Viewer, now time.Time) time.Time {
	if guarded := t.guardedUntil(now); !t.Adult && v.Role != Guardian && guarded.Before(v.ExpiresAt) {
		return guarded
	}
	return v.ExpiresAt
}

// viewer returns the link that a token belongs to, if it may be used now.
func (t *Take) viewer(id, key string, now time.Time) (Viewer, error) {
	v, ok := t.Viewers[id]
	if !ok || v.Key != key || !t.admits(v, now) {
		return Viewer{}, ErrNotFound
	}
	return v, nil
}

// keys are the tokens, by hash, that a store has to know for this take.
func (t *Take) keys() map[string]link {
	out := map[string]link{}
	for _, v := range t.Viewers {
		if !v.Revoked {
			out[v.Key] = link{Account: t.Account, Take: t.ID, Viewer: v.ID, ExpiresAt: v.ExpiresAt}
		}
	}
	return out
}

// addViewer returns the link as stored: it never outlives the take. When there
// is no space left, the oldest links that ended make room, and their names go.
func (t *Take) addViewer(v Viewer, now time.Time) (Viewer, error) {
	if !t.Adult && v.Role != Guardian && !t.guarded(now) {
		return Viewer{}, errGuardianLink
	}
	for _, old := range t.sortedViewers() {
		if len(t.Viewers) >= maxViewers && !old.live(now) {
			delete(t.Viewers, old.ID)
		}
	}
	if len(t.Viewers) >= maxViewers {
		return Viewer{}, errViewerLimit
	}
	if v.ExpiresAt.After(t.ExpiresAt) {
		v.ExpiresAt = t.ExpiresAt
	}
	t.Viewers[v.ID] = v
	return v, nil
}

func (t *Take) revokeViewer(id string) error {
	v, ok := t.Viewers[id]
	if !ok {
		return ErrNotFound
	}
	v.Revoked = true
	t.Viewers[id] = v
	return nil
}

// addNote checks a link once more, because it may have been revoked since the
// request was let in.
func (t *Take) addNote(n Note, now time.Time) error {
	if n.Viewer != "" {
		if v, ok := t.Viewers[n.Viewer]; !ok || !t.admits(v, now) {
			return ErrNotFound
		}
	}
	if n.Frame < 0 || n.Frame >= t.Frames {
		return errInvalid
	}
	own, invited := 0, 0
	for _, other := range t.Notes {
		if other.Viewer != "" {
			invited++
		}
		if other.Viewer == n.Viewer {
			own++
		}
	}
	if len(t.Notes) >= maxNotes || n.Viewer != "" && (own >= maxLinkNotes || invited >= maxNotes-staffNotes) {
		return errNoteLimit
	}
	t.Notes[n.ID] = n
	return nil
}

func (t *Take) sortedViewers() []Viewer {
	return slices.SortedFunc(maps.Values(t.Viewers), func(a, b Viewer) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
	})
}

func (t *Take) sortedNotes() []Note {
	return slices.SortedFunc(maps.Values(t.Notes), func(a, b Note) int {
		return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID))
	})
}

// plainText trims a text that other people will read. It reports false when
// nothing is left, when it is too long or when it hides control characters.
func plainText(s string, limit int, lines bool) (string, bool) {
	s = strings.TrimSpace(s)
	hidden := func(r rune) bool { return unicode.IsControl(r) && !(lines && r == '\n') }
	return s, s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, hidden)
}

// stamp keeps the precision that Firestore stores, so both stores and the list
// cursor agree about a time.
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
