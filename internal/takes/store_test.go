package takes

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
)

func fullTake(account publisher.ID, number int, at time.Time, days int) *Take {
	return &Take{ID: takeID("session", number), Account: account, Label: fmt.Sprintf("label %d", number), Adult: true, ConsentBy: "self", CreatedBy: "staff-1",
		CreatedAt: at, ExpiresAt: at.Add(time.Duration(days) * day), Seconds: 2.7, Frames: 82, Bytes: 5, Report: []byte(`{"error_mm":27}`), Motion: []byte{0xb6, 1, 30, 9, 0},
		Viewers: map[string]Viewer{}, Notes: map[string]Note{}}
}

// changing gives a store the changes that requests ask for.
type changing struct{ Store }

func (s changing) AddViewer(ctx context.Context, account publisher.ID, id string, v Viewer, now time.Time) (Viewer, error) {
	err := s.Change(ctx, account, id, now, func(t *Take) (err error) { v, err = t.addViewer(v, now); return err })
	return v, err
}

func (s changing) RevokeViewer(ctx context.Context, account publisher.ID, id, viewer string, now time.Time) error {
	return s.Change(ctx, account, id, now, func(t *Take) error { return t.revokeViewer(viewer) })
}

func (s changing) AddNote(ctx context.Context, account publisher.ID, id string, n Note, now time.Time) error {
	return s.Change(ctx, account, id, now, func(t *Take) error { return t.addNote(n, now) })
}

// storeContract holds for every store. Times are exact to the microsecond, as
// in Firestore.
func storeContract(t *testing.T, store Store) {
	s := changing{store}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	missing := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v, want not found", what, err)
		}
	}
	now := noon.Add(123456 * time.Microsecond)

	t.Run("roundtrip", func(t *testing.T) {
		take := fullTake("club", 1, now, 30)
		must(s.Create(ctx, take))
		if err := s.Create(ctx, take); !errors.Is(err, ErrExists) {
			t.Fatal("stored the same recording twice", err)
		}
		got, err := s.Take(ctx, "club", take.ID, now)
		if err != nil || !reflect.DeepEqual(got, take) {
			t.Fatalf("read %+v, want %+v, %v", got, take, err)
		}
		got.Motion[0], got.Label = 0, "changed"
		got.Viewers["x"] = Viewer{}
		if again, err := s.Take(ctx, "club", take.ID, now); err != nil || !reflect.DeepEqual(again, take) {
			t.Fatal("a caller changed the stored take", err)
		}
		_, err = s.Take(ctx, "other", take.ID, now)
		missing("another organisation's take", err)
		_, err = s.Take(ctx, "club", take.ID, take.ExpiresAt)
		missing("expired take", err)
	})

	t.Run("links and notes", func(t *testing.T) {
		take := fullTake("club", 2, now, 30)
		take.Adult, take.ConsentBy = false, "guardian"
		must(s.Create(ctx, take))
		if _, err := s.AddViewer(ctx, "club", take.ID, linkFor("coach", Coach, now, 5), now); !errors.Is(err, errGuardianLink) {
			t.Fatal("coach link without a guardian", err)
		}
		_, _, err := s.Link(ctx, "key-coach", now)
		missing("refused link", err)
		_, err = s.AddViewer(ctx, "other", take.ID, linkFor("foreign", Guardian, now, 5), now)
		missing("link to another organisation's take", err)

		guardian, err := s.AddViewer(ctx, "club", take.ID, linkFor("guardian", Guardian, now, 90), now)
		if err != nil || !guardian.ExpiresAt.Equal(take.ExpiresAt) {
			t.Fatal("link outlives its take", guardian, err)
		}
		_, err = s.AddViewer(ctx, "club", take.ID, linkFor("coach", Coach, now, 5), now)
		must(err)
		opened, v, err := s.Link(ctx, "key-coach", now)
		if err != nil || opened.ID != take.ID || opened.Account != "club" || len(opened.Motion) != 5 || v.ID != "coach" || len(opened.Viewers) != 2 {
			t.Fatal("coach link", opened, v, err)
		}

		first := Note{ID: newID(), Author: "coach", Role: Coach, Viewer: "coach", At: now, Frame: 81, Joint: 3, Text: "もっと前\nへ"}
		must(s.AddNote(ctx, "club", take.ID, first, now))
		second := Note{ID: newID(), Author: "Club", Role: OwnStaff, Staff: "staff-1", At: now.Add(time.Second), Joint: -1, Text: "はい"}
		must(s.AddNote(ctx, "club", take.ID, second, now))
		if err := s.AddNote(ctx, "club", take.ID, Note{ID: newID(), Frame: 82}, now); !errors.Is(err, errInvalid) {
			t.Fatal("note on a missing frame", err)
		}
		missing("note on another organisation's take", s.AddNote(ctx, "other", take.ID, second, now))
		if err := s.Change(ctx, "club", take.ID, now, func(t *Take) error { t.Notes["x"] = second; return errInvalid }); !errors.Is(err, errInvalid) {
			t.Fatal("a change that failed half way", err) // it must not show up below
		}
		must(s.Change(ctx, "club", take.ID, now, func(t *Take) error { t.Label = "changed"; return nil }))
		if got, err := s.Take(ctx, "club", take.ID, now); err != nil || got.Label != take.Label {
			t.Fatal("a change stored more than links and notes", got, err)
		}

		must(s.CountOpen(ctx, "club", take.ID, "coach", now))
		must(s.CountOpen(ctx, "club", take.ID, "coach", now.Add(time.Hour)))
		got, err := s.Take(ctx, "club", take.ID, now)
		must(err)
		if v := got.Viewers["coach"]; v.Opens != 2 || !v.OpenedAt.Equal(now.Add(time.Hour)) || v.Role != Coach || v.Name != "coach" || !got.Viewers["guardian"].OpenedAt.IsZero() {
			t.Fatalf("opens %+v", got.Viewers)
		}
		if notes := got.sortedNotes(); len(notes) != 2 || notes[0] != first || notes[1] != second {
			t.Fatalf("notes %+v", notes)
		}

		missing("revoking an unknown link", s.RevokeViewer(ctx, "club", take.ID, "nobody", now))
		missing("revoking for another organisation", s.RevokeViewer(ctx, "other", take.ID, "guardian", now))
		for range 2 {
			must(s.RevokeViewer(ctx, "club", take.ID, "guardian", now))
		}
		_, _, err = s.Link(ctx, "key-guardian", now)
		missing("revoked guardian", err)
		_, _, err = s.Link(ctx, "key-coach", now)
		missing("coach without a guardian", err)
		missing("note by a coach without a guardian", s.AddNote(ctx, "club", take.ID, Note{ID: newID(), Viewer: "coach"}, now))
		_, err = s.AddViewer(ctx, "club", take.ID, linkFor("second", Guardian, now, 1), now)
		must(err)
		_, _, err = s.Link(ctx, "key-coach", now)
		must(err)
		_, _, err = s.Link(ctx, "key-coach", now.Add(day))
		missing("coach after the second guardian's link expired", err)
	})

	t.Run("links that ended", func(t *testing.T) {
		take := fullTake("club", 4, now, 30)
		must(s.Create(ctx, take))
		for i := range maxViewers {
			_, err := s.AddViewer(ctx, "club", take.ID, linkFor(fmt.Sprintf("short-%02d", i), Coach, now.Add(time.Duration(i)*time.Second), 1), now)
			must(err)
		}
		if _, err := s.AddViewer(ctx, "club", take.ID, linkFor("new", Coach, now, 5), now); !errors.Is(err, errViewerLimit) {
			t.Fatal("unlimited links", err)
		}
		later := now.Add(2 * day)
		_, err := s.AddViewer(ctx, "club", take.ID, linkFor("new", Coach, later, 5), later)
		must(err)
		_, _, err = s.Link(ctx, "key-new", later)
		must(err)
		got, err := s.Take(ctx, "club", take.ID, later)
		must(err)
		if _, ok := got.Viewers["short-00"]; ok || len(got.Viewers) != maxViewers {
			t.Fatalf("%d links, the oldest among them: %v", len(got.Viewers), ok)
		}
		// Looks are counted a little later. One through the link that made room must
		// not bring a part of it back, whether or not the store notices.
		if err := s.CountOpen(ctx, "club", take.ID, "short-00", now); err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		if again, err := s.Take(ctx, "club", take.ID, later); err != nil || !reflect.DeepEqual(again, got) {
			t.Fatal("a late count changed the take", err)
		}
		if deleted, err := s.Delete(ctx, "club", take.ID, "staff-1", later); !deleted || err != nil {
			t.Fatal("a late count keeps the take from being deleted", err)
		}
		_, _, err = s.Link(ctx, "key-new", later)
		missing("link of a deleted take", err)
	})

	t.Run("after its time", func(t *testing.T) {
		take := fullTake("late", 1, now, 1)
		must(s.Create(ctx, take))
		_, err := s.AddViewer(ctx, "late", take.ID, linkFor("late", Coach, now, 5), now)
		must(err)
		over := now.Add(day)
		_, err = s.AddViewer(ctx, "late", take.ID, linkFor("later", Coach, now, 5), over)
		missing("link to an expired take", err)
		missing("note on an expired take", s.AddNote(ctx, "late", take.ID, Note{ID: newID()}, over))
		missing("revoking a link of an expired take", s.RevokeViewer(ctx, "late", take.ID, "late", over))
		_, _, err = s.Link(ctx, "key-late", over)
		missing("link of an expired take", err)
	})

	t.Run("delete", func(t *testing.T) {
		take := fullTake("club", 3, now, 30)
		must(s.Create(ctx, take))
		_, err := s.AddViewer(ctx, "club", take.ID, linkFor("leaving", Coach, now, 5), now)
		must(err)
		if deleted, err := s.Delete(ctx, "other", take.ID, "staff-9", now); deleted || err != nil {
			t.Fatal("another organisation deleted a take", err)
		}
		for i := range 3 {
			if deleted, err := s.Delete(ctx, "club", take.ID, fmt.Sprintf("staff-%d", i+1), now.Add(time.Duration(i)*time.Hour)); err != nil || deleted != (i == 0) {
				t.Fatal("deletion", i, deleted, err)
			}
		}
		_, err = s.Take(ctx, "club", take.ID, now)
		missing("deleted take", err)
		_, _, err = s.Link(ctx, "key-leaving", now)
		missing("link of a deleted take", err)
		missing("counter of a deleted take", s.CountOpen(ctx, "club", take.ID, "leaving", now))
		missing("note on a deleted take", s.AddNote(ctx, "club", take.ID, Note{ID: newID()}, now))
		_, err = s.AddViewer(ctx, "club", take.ID, linkFor("late", Guardian, now, 5), now)
		missing("link to a deleted take", err)
		if err := s.Create(ctx, take); !errors.Is(err, ErrExists) {
			t.Fatal("a deleted take came back", err)
		}
		_, err = s.Take(ctx, "club", take.ID, now)
		missing("take after a repeated creation", err)
	})

	t.Run("pages", func(t *testing.T) {
		var want []string
		for i := range 47 {
			// Several takes share a time, and every fifth is over soon.
			take := fullTake("pages", i, now.Add(time.Duration(i/3)*time.Minute), 1+29*min(i%5, 1))
			must(s.Create(ctx, take))
			if i%5 != 0 {
				want = append(want, take.ID)
			}
		}
		later := now.Add(2 * day)
		var got []string
		var previous *Take
		var after *Cursor
		for pages := 0; ; pages++ {
			page, next, err := s.Takes(ctx, "pages", after, 10, later)
			if err != nil || pages > 8 || len(page) > 10 || len(page) == 0 && next != nil {
				t.Fatal("page", pages, len(page), next, err)
			}
			for _, take := range page {
				if previous != nil && !cursorAt(previous).precedes(take) {
					t.Fatal("not newest first")
				}
				if take.Motion != nil || take.Viewers != nil || take.Notes != nil || take.Label == "" || len(take.Report) == 0 || take.Bytes != 5 || take.Seconds != 2.7 {
					t.Fatalf("a list row carries too much or too little: %+v", take)
				}
				got, previous = append(got, take.ID), take
			}
			if next == nil {
				break
			}
			if after, err = parseCursor(next.String(), "pages"); err != nil {
				t.Fatal(err)
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%d takes listed, want %d", len(got), len(want))
		}
		if page, next, err := s.Takes(ctx, "nobody", nil, 10, later); err != nil || len(page) != 0 || next != nil {
			t.Fatal("takes of an organisation without any", err)
		}
	})

	t.Run("close account", func(t *testing.T) {
		for i := range 5 {
			must(s.Create(ctx, fullTake("leaving", i, now, 30)))
			_, err := s.AddViewer(ctx, "leaving", takeID("session", i), linkFor(fmt.Sprintf("leaving-%d", i), Coach, now, 5), now)
			must(err)
		}
		must(s.Create(ctx, fullTake("staying", 0, now, 30)))
		for i, want := range []bool{false, false, true, true} {
			done, err := s.CloseAccount(ctx, "leaving", "operator:admin", now, 2)
			if err != nil || done != want {
				t.Fatal("round", i, done, err)
			}
			// New takes are refused from the first round on, so the work ends.
			missing("take for a closed organisation", s.Create(ctx, fullTake("leaving", 10+i, now, 30)))
		}
		for i := range 5 {
			_, _, err := s.Link(ctx, fmt.Sprintf("key-leaving-%d", i), now)
			missing("link of a closed organisation", err)
			if err := s.Create(ctx, fullTake("leaving", i, now, 30)); err == nil {
				t.Fatal("a take came back")
			}
		}
		if _, err := s.Take(ctx, "staying", takeID("session", 0), now); err != nil {
			t.Fatal("another organisation lost its take", err)
		}
	})

	t.Run("together", func(t *testing.T) {
		take := fullTake("busy", 0, now, 30)
		var stored sync.WaitGroup
		var mu sync.Mutex
		wins := 0
		for range 6 {
			stored.Go(func() {
				err := s.Create(ctx, take)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					wins++
				} else if !errors.Is(err, ErrExists) {
					t.Error(err)
				}
			})
		}
		stored.Wait()
		if wins != 1 {
			t.Fatal("one recording became several takes", wins)
		}
		_, err := s.AddViewer(ctx, "busy", take.ID, linkFor("busy", Coach, now, 5), now)
		must(err)
		// Opens and notes separately: a store may give up counting an open while a
		// note is being written, because nobody waits for the counter.
		for what, change := range map[string]func(i int) error{
			"open": func(int) error { return s.CountOpen(ctx, "busy", take.ID, "busy", now) },
			"note": func(i int) error {
				return s.AddNote(ctx, "busy", take.ID, Note{ID: fmt.Sprintf("%032d", i), Viewer: "busy", At: now, Text: "x"}, now)
			},
		} {
			var work sync.WaitGroup
			for i := range 5 {
				work.Go(func() {
					if err := change(i); err != nil {
						t.Error(what, err)
					}
				})
			}
			work.Wait()
		}
		got, err := s.Take(ctx, "busy", take.ID, now)
		if err != nil || len(got.Notes) != 5 || got.Viewers["busy"].Opens != 5 {
			t.Fatalf("lost a note or an open: %d notes, %+v, %v", len(got.Notes), got.Viewers, err)
		}
		// Whatever was counted has to survive a note that is written at the same time.
		counted := got.Viewers["busy"].Opens
		var work sync.WaitGroup
		for range 5 {
			work.Go(func() {
				if err := s.AddNote(ctx, "busy", take.ID, Note{ID: newID(), Viewer: "busy", At: now, Text: "x"}, now); err != nil {
					t.Error(err)
				}
			})
			work.Go(func() {
				if s.CountOpen(ctx, "busy", take.ID, "busy", now) == nil {
					mu.Lock()
					defer mu.Unlock()
					counted++
				}
			})
		}
		work.Wait()
		if got, err := s.Take(ctx, "busy", take.ID, now); err != nil || len(got.Notes) != 10 || got.Viewers["busy"].Opens != counted {
			t.Fatalf("%d notes, %d opens, want 10 and %d, %v", len(got.Notes), got.Viewers["busy"].Opens, counted, err)
		}
	})
}

func TestMemoryStore(t *testing.T) {
	s := NewMemoryStore()
	storeContract(t, s)
	// The hour of an expired take is over for good, not only hidden.
	if a := s.accounts["pages"]; len(a.takes) != 37 {
		t.Errorf("%d takes kept, want only the 37 that still work", len(a.takes))
	}
	for _, key := range []string{"key-guardian", "key-short-00", "key-short-01", "key-new"} {
		if _, ok := s.keys[key]; ok {
			t.Errorf("%s is still there after its link", key)
		}
	}
	if holds(reflect.ValueOf(s.accounts["leaving"]), "label", map[uintptr]bool{}) {
		t.Error("a closed organisation's labels are still there")
	}
}

func TestCursor(t *testing.T) {
	c := Cursor{"club", strings.Repeat("a", 32), noon.Add(time.Microsecond)}
	if got, err := parseCursor(c.String(), "club"); err != nil || *got != c {
		t.Fatal(got, err)
	}
	if got, err := parseCursor("", "club"); got != nil || err != nil {
		t.Fatal("first page", got, err)
	}
	for _, bad := range []string{"x", "e30", "bnVsbA", strings.Repeat("A", 600), (&Cursor{"club", "../secret", noon}).String(), (&Cursor{"club", c.ID, time.Time{}}).String()} {
		if _, err := parseCursor(bad, "club"); !errors.Is(err, errCursor) {
			t.Errorf("%.30q accepted: %v", bad, err)
		}
	}
	if _, err := parseCursor(c.String(), "other"); !errors.Is(err, errCursor) {
		t.Error("a cursor of another organisation was accepted")
	}
}
