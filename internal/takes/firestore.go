package takes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/publisher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The layout, in the database that also holds the organisations:
//
//	motion_accounts/{account}                          only once the account is closed
//	motion_accounts/{account}/motion_takes/{take}      a whole take, links and notes included
//	motion_accounts/{account}/motion_tombstones/{take} what remains of a deleted one
//	motion_keys/{sha256 of a token}                    which take and link the token is for
//
// A take is one document, so that one write ends it, and so that a TTL policy
// on expires_at (for motion_takes and motion_keys) cannot leave parts behind. A
// key without its take opens nothing. The list needs no composite index because
// it stays within one account.
const (
	accountsCollection   = "motion_accounts"
	takesCollection      = "motion_takes"
	tombstonesCollection = "motion_tombstones"
	keysCollection       = "motion_keys"
)

// Expired takes are deleted when a list comes across them, a few at a time so
// that nobody waits long for a page.
const (
	expiredPerPage = 5
	roundsPerPage  = 5
)

// FirestoreStore uses the runtime identity on Google Cloud, or
// FIRESTORE_EMULATOR_HOST for local verification.
type FirestoreStore struct{ client *firestore.Client }

func NewFirestoreStore(ctx context.Context, project, database string) (*FirestoreStore, error) {
	if project == "" || database == "" {
		return nil, fmt.Errorf("Firestore project and database are required")
	}
	client, err := firestore.NewClientWithDatabase(ctx, project, database)
	if err != nil {
		return nil, fmt.Errorf("open motion database: %w", err)
	}
	return &FirestoreStore{client: client}, nil
}

func (s *FirestoreStore) Close() error { return s.client.Close() }

func (s *FirestoreStore) account(id publisher.ID) *firestore.DocumentRef {
	return s.client.Collection(accountsCollection).Doc(string(id))
}
func (s *FirestoreStore) take(account publisher.ID, id string) *firestore.DocumentRef {
	return s.account(account).Collection(takesCollection).Doc(id)
}
func (s *FirestoreStore) tombstone(account publisher.ID, id string) *firestore.DocumentRef {
	return s.account(account).Collection(tombstonesCollection).Doc(id)
}
func (s *FirestoreStore) key(key string) *firestore.DocumentRef {
	return s.client.Collection(keysCollection).Doc(key)
}

// readTake returns the take whether or not its time is over.
func readTake(doc *firestore.DocumentSnapshot, err error, account publisher.ID, id string) (*Take, error) {
	if status.Code(err) == codes.NotFound {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read take: %w", err)
	}
	t := &Take{}
	if err := doc.DataTo(t); err != nil {
		return nil, fmt.Errorf("decode take: %w", err)
	}
	if t.ID != id || t.Account != account {
		return nil, fmt.Errorf("take does not belong to its path")
	}
	// A look that was counted just after its link had made room for another one
	// leaves a number behind, but no link.
	maps.DeleteFunc(t.Viewers, func(id string, v Viewer) bool { return v.ID != id })
	return t, nil
}

// closed is the fence that CloseAccount puts up. Create reads it in its own
// transaction: a take is either stored before the fence and then deleted with
// the others, or not stored at all.
type closed struct {
	Account  publisher.ID `firestore:"publisher_account_id"`
	ClosedAt time.Time    `firestore:"closed_at"`
	ClosedBy string       `firestore:"closed_by"`
}

func (s *FirestoreStore) Create(ctx context.Context, t *Take) error {
	if len(t.Motion) > motion.MaxCompactBytes {
		return fmt.Errorf("motion of %d bytes is too large to store", len(t.Motion))
	}
	doc := s.take(t.Account, t.ID)
	return s.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		found, err := tx.GetAll([]*firestore.DocumentRef{s.account(t.Account), doc, s.tombstone(t.Account, t.ID)})
		if err != nil {
			return err
		}
		if found[0].Exists() {
			return ErrNotFound
		}
		if found[1].Exists() || found[2].Exists() {
			return ErrExists
		}
		return tx.Create(doc, t)
	})
}

func (s *FirestoreStore) Take(ctx context.Context, account publisher.ID, id string, now time.Time) (*Take, error) {
	doc, err := s.take(account, id).Get(ctx)
	t, err := readTake(doc, err, account, id)
	if err != nil {
		return nil, err
	}
	if t.expired(now) {
		return nil, ErrNotFound
	}
	return t, nil
}

func (s *FirestoreStore) Takes(ctx context.Context, account publisher.ID, after *Cursor, limit int, now time.Time) ([]*Take, *Cursor, error) {
	page, removed := []*Take{}, 0
	for range roundsPerPage {
		rows, err := s.rows(ctx, account, after, limit+1)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range rows {
			if len(page) == limit {
				return page, after, nil
			}
			after = cursorAt(t)
			if !t.expired(now) {
				page = append(page, t)
			} else if removed < expiredPerPage {
				// Nobody waits for this. What fails now is tried by the next list.
				removed++
				_, _ = s.end(ctx, account, t.ID, func(t *Take) bool { return t.expired(now) }, nil)
			}
		}
		if len(rows) <= limit {
			return page, nil, nil
		}
	}
	return page, after, nil
}

func (s *FirestoreStore) rows(ctx context.Context, account publisher.ID, after *Cursor, limit int) ([]*Take, error) {
	takes := s.account(account).Collection(takesCollection)
	query := takes.Select("id", "publisher_account_id", "label", "adult", "consent_by", "created_at", "expires_at", "seconds", "frames", "bytes", "report").
		OrderBy("created_at", firestore.Desc).OrderBy(firestore.DocumentID, firestore.Desc).Limit(limit)
	if after != nil {
		query = query.StartAfter(after.CreatedAt, takes.Doc(after.ID))
	}
	docs, err := query.Documents(ctx).GetAll()
	if err != nil {
		return nil, fmt.Errorf("list takes: %w", err)
	}
	rows := make([]*Take, 0, len(docs))
	for _, doc := range docs {
		t, err := readTake(doc, nil, account, doc.Ref.ID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, t)
	}
	return rows, nil
}

// end deletes a take, its links and its notes in one transaction, so that no
// interruption can leave a link that still opens something.
func (s *FirestoreStore) end(ctx context.Context, account publisher.ID, id string, due func(*Take) bool, remains *Tombstone) (ended bool, err error) {
	doc := s.take(account, id)
	err = s.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		ended = false // a repeated attempt starts over
		snapshot, err := tx.Get(doc)
		t, err := readTake(snapshot, err, account, id)
		if errors.Is(err, ErrNotFound) || err == nil && !due(t) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, v := range t.Viewers {
			if err := tx.Delete(s.key(v.Key)); err != nil {
				return err
			}
		}
		if remains != nil {
			if err := tx.Set(s.tombstone(account, id), remains); err != nil {
				return err
			}
		}
		ended = true
		return tx.Delete(doc)
	})
	if err != nil {
		return false, fmt.Errorf("delete take: %w", err)
	}
	return ended, nil
}

func (s *FirestoreStore) Delete(ctx context.Context, account publisher.ID, id, actor string, now time.Time) (bool, error) {
	return s.end(ctx, account, id, func(*Take) bool { return true },
		&Tombstone{ID: id, Account: account, DeletedAt: stamp(now), DeletedBy: actor})
}

// change applies the writes that edit adds for a take that still works.
func (s *FirestoreStore) change(ctx context.Context, account publisher.ID, id string, now time.Time, edit func(*firestore.Transaction, *firestore.DocumentRef, *Take) error) error {
	doc := s.take(account, id)
	return s.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		snapshot, err := tx.Get(doc)
		t, err := readTake(snapshot, err, account, id)
		if err != nil {
			return err
		}
		if t.expired(now) {
			return ErrNotFound
		}
		return edit(tx, doc, t)
	})
}

func (s *FirestoreStore) AddViewer(ctx context.Context, account publisher.ID, id string, v Viewer, now time.Time) (Viewer, error) {
	var stored Viewer
	err := s.change(ctx, account, id, now, func(tx *firestore.Transaction, doc *firestore.DocumentRef, t *Take) error {
		added, dropped, err := t.addViewer(v, now)
		if err != nil {
			return err
		}
		stored = added
		if err := tx.Create(s.key(v.Key), link{Account: account, Take: id, Viewer: v.ID, ExpiresAt: stored.ExpiresAt}); err != nil {
			return err
		}
		updates := []firestore.Update{{FieldPath: firestore.FieldPath{"viewers", v.ID}, Value: stored}}
		for _, old := range dropped {
			if err := tx.Delete(s.key(old.Key)); err != nil {
				return err
			}
			updates = append(updates, firestore.Update{FieldPath: firestore.FieldPath{"viewers", old.ID}, Value: firestore.Delete})
		}
		return tx.Update(doc, updates)
	})
	if err != nil {
		return Viewer{}, err
	}
	return stored, nil
}

func (s *FirestoreStore) RevokeViewer(ctx context.Context, account publisher.ID, id, viewer string, now time.Time) error {
	return s.change(ctx, account, id, now, func(tx *firestore.Transaction, doc *firestore.DocumentRef, t *Take) error {
		v, ok := t.Viewers[viewer]
		if !ok {
			return ErrNotFound
		}
		if err := tx.Delete(s.key(v.Key)); err != nil {
			return err
		}
		return tx.Update(doc, []firestore.Update{{FieldPath: firestore.FieldPath{"viewers", viewer, "revoked"}, Value: true}})
	})
}

func (s *FirestoreStore) AddNote(ctx context.Context, account publisher.ID, id string, n Note, now time.Time) error {
	return s.change(ctx, account, id, now, func(tx *firestore.Transaction, doc *firestore.DocumentRef, t *Take) error {
		if err := t.addNote(n, now); err != nil {
			return err
		}
		return tx.Update(doc, []firestore.Update{{FieldPath: firestore.FieldPath{"notes", n.ID}, Value: n}})
	})
}

func (s *FirestoreStore) Link(ctx context.Context, key string, now time.Time) (*Take, Viewer, error) {
	if key == "" {
		return nil, Viewer{}, ErrNotFound
	}
	doc, err := s.key(key).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return nil, Viewer{}, ErrNotFound
	}
	if err != nil {
		return nil, Viewer{}, fmt.Errorf("read link: %w", err)
	}
	var to link
	if err := doc.DataTo(&to); err != nil {
		return nil, Viewer{}, fmt.Errorf("decode link: %w", err)
	}
	if !to.Account.Valid() || !validID(to.Take) {
		return nil, Viewer{}, fmt.Errorf("link points nowhere")
	}
	t, err := s.Take(ctx, to.Account, to.Take, now)
	if err != nil {
		return nil, Viewer{}, err
	}
	v, err := t.viewer(to.Viewer, key, now)
	if err != nil {
		return nil, Viewer{}, err
	}
	return t, v, nil
}

// CountOpen adds to the counter without reading the take. An update never
// creates a document, so it cannot bring back a take deleted meanwhile.
func (s *FirestoreStore) CountOpen(ctx context.Context, account publisher.ID, id, viewer string, now time.Time) error {
	_, err := s.take(account, id).Update(ctx, []firestore.Update{
		{FieldPath: firestore.FieldPath{"viewers", viewer, "opens"}, Value: firestore.Increment(1)},
		{FieldPath: firestore.FieldPath{"viewers", viewer, "opened_at"}, Value: stamp(now)},
	})
	if status.Code(err) == codes.NotFound {
		return ErrNotFound
	}
	return err
}

func (s *FirestoreStore) CloseAccount(ctx context.Context, account publisher.ID, actor string, now time.Time, limit int) (bool, error) {
	if !account.Valid() {
		return false, fmt.Errorf("invalid account")
	}
	fence := s.account(account)
	err := s.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		_, err := tx.Get(fence)
		if status.Code(err) == codes.NotFound {
			return tx.Create(fence, closed{Account: account, ClosedAt: stamp(now), ClosedBy: actor})
		}
		return err
	})
	if err != nil {
		return false, fmt.Errorf("close account: %w", err)
	}
	// One more than may be deleted now tells whether any would be left.
	docs, err := s.account(account).Collection(takesCollection).Select().Limit(limit + 1).Documents(ctx).GetAll()
	if err != nil {
		return false, fmt.Errorf("list takes: %w", err)
	}
	for i, doc := range docs {
		if i == limit {
			return false, nil
		}
		if _, err := s.Delete(ctx, account, doc.Ref.ID, actor, now); err != nil {
			return false, err
		}
	}
	return true, nil
}
