package takes

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
)

// MemoryStore is for tests and for trying the feature on one computer. Nothing
// in it survives the process.
type MemoryStore struct {
	mu       sync.Mutex
	accounts map[publisher.ID]*memoryAccount
	keys     map[string]link
}

type memoryAccount struct {
	closed     bool
	takes      map[string]*Take
	tombstones map[string]Tombstone
}

// link is what a token's hash points to. The take decides whether it works.
type link struct {
	Account   publisher.ID `firestore:"publisher_account_id"`
	Take      string       `firestore:"take_id"`
	Viewer    string       `firestore:"viewer_id"`
	ExpiresAt time.Time    `firestore:"expires_at"`
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{accounts: map[publisher.ID]*memoryAccount{}, keys: map[string]link{}}
}

// clone keeps callers from changing a stored take, or a take they were given
// from changing under them.
func (t *Take) clone() *Take {
	c := *t
	c.Report, c.Motion = slices.Clone(t.Report), slices.Clone(t.Motion)
	c.Viewers, c.Notes = maps.Clone(t.Viewers), maps.Clone(t.Notes)
	return &c
}

// summary is a take as it appears in a list.
func (t *Take) summary() *Take {
	c := *t
	c.Report = slices.Clone(t.Report)
	c.Motion, c.Viewers, c.Notes = nil, nil, nil
	return &c
}

func (s *MemoryStore) account(id publisher.ID) *memoryAccount {
	a := s.accounts[id]
	if a == nil {
		a = &memoryAccount{takes: map[string]*Take{}, tombstones: map[string]Tombstone{}}
		s.accounts[id] = a
	}
	return a
}

func (s *MemoryStore) remove(a *memoryAccount, t *Take) {
	for _, v := range t.Viewers {
		delete(s.keys, v.Key)
	}
	delete(a.takes, t.ID)
}

// live finds a take and removes it when its time is over.
func (s *MemoryStore) live(account publisher.ID, id string, now time.Time) (*Take, error) {
	a := s.account(account)
	t := a.takes[id]
	if t != nil && t.expired(now) {
		s.remove(a, t)
		t = nil
	}
	if t == nil {
		return nil, ErrNotFound
	}
	return t, nil
}

func (s *MemoryStore) Create(_ context.Context, t *Take) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(t.Account)
	if a.closed {
		return ErrNotFound
	}
	_, deleted := a.tombstones[t.ID]
	if a.takes[t.ID] != nil || deleted {
		return ErrExists
	}
	a.takes[t.ID] = t.clone()
	return nil
}

func (s *MemoryStore) Take(_ context.Context, account publisher.ID, id string, now time.Time) (*Take, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.live(account, id, now)
	if err != nil {
		return nil, err
	}
	return t.clone(), nil
}

func (s *MemoryStore) Takes(_ context.Context, account publisher.ID, after *Cursor, limit int, now time.Time) ([]*Take, *Cursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(account)
	rows := make([]*Take, 0, len(a.takes))
	for _, t := range a.takes {
		if t.expired(now) {
			s.remove(a, t)
		} else if after == nil || after.precedes(t) {
			rows = append(rows, t.summary())
		}
	}
	slices.SortFunc(rows, func(x, y *Take) int {
		if order := y.CreatedAt.Compare(x.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(y.ID, x.ID)
	})
	if len(rows) <= limit {
		return rows, nil, nil
	}
	return rows[:limit], cursorAt(rows[limit-1]), nil
}

func (s *MemoryStore) Delete(_ context.Context, account publisher.ID, id, actor string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bury(s.account(account), id, actor, now), nil
}

func (s *MemoryStore) bury(a *memoryAccount, id, actor string, now time.Time) bool {
	t := a.takes[id]
	if t == nil {
		return false
	}
	s.remove(a, t)
	a.tombstones[id] = Tombstone{ID: id, Account: t.Account, DeletedAt: stamp(now), DeletedBy: actor}
	return true
}

func (s *MemoryStore) AddViewer(_ context.Context, account publisher.ID, id string, v Viewer, now time.Time) (Viewer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.live(account, id, now)
	if err != nil {
		return Viewer{}, err
	}
	v, dropped, err := t.addViewer(v, now)
	if err != nil {
		return Viewer{}, err
	}
	for _, old := range dropped {
		delete(s.keys, old.Key)
	}
	s.keys[v.Key] = link{Account: account, Take: id, Viewer: v.ID, ExpiresAt: v.ExpiresAt}
	return v, nil
}

func (s *MemoryStore) RevokeViewer(_ context.Context, account publisher.ID, id, viewer string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.live(account, id, now)
	if err != nil {
		return err
	}
	v, ok := t.Viewers[viewer]
	if !ok {
		return ErrNotFound
	}
	delete(s.keys, v.Key)
	v.Revoked = true
	t.Viewers[viewer] = v
	return nil
}

func (s *MemoryStore) AddNote(_ context.Context, account publisher.ID, id string, n Note, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.live(account, id, now)
	if err != nil {
		return err
	}
	return t.addNote(n, now)
}

func (s *MemoryStore) Link(_ context.Context, key string, now time.Time) (*Take, Viewer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	to, ok := s.keys[key]
	if !ok {
		return nil, Viewer{}, ErrNotFound
	}
	t, err := s.live(to.Account, to.Take, now)
	if err != nil {
		return nil, Viewer{}, err
	}
	v, err := t.viewer(to.Viewer, key, now)
	if err != nil {
		return nil, Viewer{}, err
	}
	return t.clone(), v, nil
}

func (s *MemoryStore) CountOpen(_ context.Context, account publisher.ID, id, viewer string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.live(account, id, now)
	if err != nil {
		return err
	}
	v, ok := t.Viewers[viewer]
	if !ok {
		return ErrNotFound
	}
	v.Opens++
	v.OpenedAt = stamp(now)
	t.Viewers[viewer] = v
	return nil
}

func (s *MemoryStore) CloseAccount(_ context.Context, account publisher.ID, actor string, now time.Time, limit int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(account)
	a.closed = true
	for id := range a.takes {
		if limit == 0 {
			return false, nil
		}
		s.bury(a, id, actor, now)
		limit--
	}
	return true, nil
}
