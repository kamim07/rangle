package takes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
)

// Store keeps takes. Each method decides at the time it is given whether a take
// or a link still works; the clean-up of a database is never what ends one.
type Store interface {
	// Create fails with ErrExists for a take that is stored or was deleted, and
	// with ErrNotFound once the account is closed.
	Create(context.Context, *Take) error
	Take(ctx context.Context, account publisher.ID, id string, now time.Time) (*Take, error)
	// Takes lists the newest first, without motion, viewers and notes. The
	// cursor is nil on the last page.
	Takes(ctx context.Context, account publisher.ID, after *Cursor, limit int, now time.Time) ([]*Take, *Cursor, error)
	// Delete removes a take, its links and its notes in one step and leaves a
	// Tombstone. It reports whether there was one; none is no error.
	Delete(ctx context.Context, account publisher.ID, id, actor string, now time.Time) (bool, error)

	AddViewer(ctx context.Context, account publisher.ID, id string, v Viewer, now time.Time) (Viewer, error)
	RevokeViewer(ctx context.Context, account publisher.ID, id, viewer string, now time.Time) error
	AddNote(ctx context.Context, account publisher.ID, id string, n Note, now time.Time) error

	// Link finds what a token opens, by the token's key.
	Link(ctx context.Context, key string, now time.Time) (*Take, Viewer, error)
	CountOpen(ctx context.Context, account publisher.ID, id, viewer string, now time.Time) error

	// CloseAccount refuses new takes for good and deletes up to limit of the old
	// ones. It reports whether none is left; repeat it until then.
	CloseAccount(ctx context.Context, account publisher.ID, actor string, now time.Time, limit int) (done bool, err error)
}

// Cursor is the last take of a page. It names the account so that it cannot be
// used for another one.
type Cursor struct {
	Account   publisher.ID `json:"account"`
	ID        string       `json:"id"`
	CreatedAt time.Time    `json:"created_at"`
}

func cursorAt(t *Take) *Cursor { return &Cursor{t.Account, t.ID, t.CreatedAt} }

// precedes reports whether a take belongs to the pages after this cursor.
func (c *Cursor) precedes(t *Take) bool {
	if order := t.CreatedAt.Compare(c.CreatedAt); order != 0 {
		return order < 0
	}
	return strings.Compare(t.ID, c.ID) < 0
}

func (c *Cursor) String() string {
	if c == nil {
		return ""
	}
	data, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(data)
}

func parseCursor(text string, account publisher.ID) (*Cursor, error) {
	if text == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(text)
	var c Cursor
	if err != nil || len(text) > 512 || json.Unmarshal(data, &c) != nil || c.Account != account || !validID(c.ID) || c.CreatedAt.IsZero() {
		return nil, errCursor
	}
	return &c, nil
}
