package takes

import (
	"context"
	"fmt"
	"net"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/Hosi121/rangle/motion"
	"google.golang.org/api/iterator"
)

func emulatorStore(t *testing.T) *FirestoreStore {
	t.Helper()
	endpoint := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if endpoint == "" {
		t.Skip("set FIRESTORE_EMULATOR_HOST to a loopback emulator")
	}
	host, _, err := net.SplitHostPort(endpoint)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		t.Fatal("integration tests require a loopback emulator")
	}
	s, err := NewFirestoreStore(context.Background(), fmt.Sprintf("demo-motion-%x", time.Now().UnixNano()), "community")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// everything returns all documents of the database, by path.
func everything(t *testing.T, s *FirestoreStore) map[string]map[string]any {
	t.Helper()
	ctx := context.Background()
	out := map[string]map[string]any{}
	var walk func(*firestore.CollectionIterator)
	walk = func(collections *firestore.CollectionIterator) {
		for {
			collection, err := collections.Next()
			if err == iterator.Done {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			refs, err := collection.DocumentRefs(ctx).GetAll()
			if err != nil {
				t.Fatal(err)
			}
			for _, ref := range refs {
				if doc, err := ref.Get(ctx); err == nil {
					_, path, _ := strings.Cut(ref.Path, "/documents/")
					out[path] = doc.Data()
				}
				walk(ref.Collections(ctx))
			}
		}
	}
	walk(s.client.Collections(ctx))
	return out
}

func TestFirestoreStore(t *testing.T) {
	s := emulatorStore(t)
	storeContract(t, s)
	kept := everything(t, s)
	for _, key := range []string{"key-guardian", "key-short-00", "key-short-01", "key-new"} {
		if kept[keysCollection+"/"+key] != nil {
			t.Errorf("%s is still there after its link", key)
		}
	}
	for path, data := range kept {
		for _, part := range strings.Split(path, "/") {
			if strings.Contains(part, "motion") && !strings.HasPrefix(part, "motion_") {
				t.Errorf("collection of %s lacks the prefix", path)
			}
		}
		if strings.Contains(path, "/"+tombstonesCollection+"/") {
			if len(data) != 4 || data["deleted_by"] == "" || data["publisher_account_id"] == "" || data["deleted_at"] == nil || !strings.HasSuffix(path, data["id"].(string)) {
				t.Errorf("tombstone %s holds %v", path, data)
			}
		}
		// Whatever a TTL policy may delete has a time to do so.
		if strings.HasPrefix(path, keysCollection) || strings.Contains(path, "/"+takesCollection+"/") {
			if _, ok := data["expires_at"].(time.Time); !ok {
				t.Errorf("%s cannot expire", path)
			}
		}
	}
}

func TestFirestoreKeepsNothingOfADeletedTake(t *testing.T) {
	s, ctx := emulatorStore(t), context.Background()
	take := fullTake("club", 1, noon, 30)
	take.Label, take.Motion = "a private label", []byte("private motion")
	if err := s.Create(ctx, take); err != nil {
		t.Fatal(err)
	}
	for id, days := range map[string]int{"one": 9, "two": 90} {
		if _, err := (changing{s}).AddViewer(ctx, "club", take.ID, linkFor(id, Guardian, noon, days), noon); err != nil {
			t.Fatal(err)
		}
	}
	if err := (changing{s}).AddNote(ctx, "club", take.ID, Note{ID: newID(), Author: "private name", Text: "private text"}, noon); err != nil {
		t.Fatal(err)
	}
	kept := everything(t, s)
	if len(kept) != 3 { // the take and two keys
		t.Fatal("documents of one take", len(kept))
	}
	for id, expires := range map[string]time.Time{"one": noon.Add(9 * day), "two": take.ExpiresAt} {
		want := map[string]any{"publisher_account_id": "club", "take_id": take.ID, "viewer_id": id, "expires_at": expires}
		if got := kept[keysCollection+"/key-"+id]; !reflect.DeepEqual(got, want) {
			t.Fatalf("key %v, want %v", got, want)
		}
	}
	if err := (changing{s}).RevokeViewer(ctx, "club", take.ID, "one", noon); err != nil {
		t.Fatal(err)
	}
	if kept := everything(t, s); len(kept) != 2 || kept[keysCollection+"/key-one"] != nil {
		t.Fatal("a revoked link keeps its key", kept)
	}
	if _, err := s.Delete(ctx, "club", take.ID, "staff-1", noon); err != nil {
		t.Fatal(err)
	}
	left := everything(t, s)
	want := map[string]map[string]any{"motion_accounts/club/motion_tombstones/" + take.ID: {
		"id": take.ID, "publisher_account_id": "club", "deleted_at": noon, "deleted_by": "staff-1"}}
	if !reflect.DeepEqual(left, want) {
		t.Fatalf("left over: %v", left)
	}
}

// A deletion policy may remove either document first. Neither half may open
// anything, and a list has to clean up what it comes across.
func TestFirestoreExpiryInAnyOrder(t *testing.T) {
	s, ctx := emulatorStore(t), context.Background()
	for i, days := range []int{1, 30, 1} {
		if err := s.Create(ctx, fullTake("club", i, noon.Add(time.Duration(i)*time.Second), days)); err != nil {
			t.Fatal(err)
		}
		if _, err := (changing{s}).AddViewer(ctx, "club", takeID("session", i), linkFor(fmt.Sprint("v", i), Coach, noon, 30), noon); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.take("club", takeID("session", 1)).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Link(ctx, "key-v1", noon); err != ErrNotFound {
		t.Fatal("a key without its take", err)
	}
	if page, next, err := s.Takes(ctx, "club", nil, 10, noon.Add(2*day)); err != nil || len(page) != 0 || next != nil {
		t.Fatal("expired takes are listed", page, next, err)
	}
	left := everything(t, s)
	if _, ok := left[keysCollection+"/key-v1"]; !ok || len(left) != 1 {
		t.Fatalf("a list left expired takes, or an expiry left a tombstone: %v", left)
	}
}

func TestFirestoreRefusesOversizedMotion(t *testing.T) {
	s := emulatorStore(t)
	take := fullTake("club", 1, noon, 30)
	take.Motion = make([]byte, motion.MaxCompactBytes+1)
	if err := s.Create(context.Background(), take); err == nil {
		t.Fatal("stored a motion above the format's limit")
	}
	// The largest record the rules allow must still fit one document.
	take.Motion = take.Motion[:motion.MaxCompactBytes]
	for range maxViewers {
		v := linkFor(newID(), Manager, noon, 30)
		v.Name, v.Key = strings.Repeat("😀", maxName), strings.Repeat("f", 64)
		take.Viewers[v.ID] = v
	}
	for range maxNotes {
		id := newID()
		take.Notes[id] = Note{ID: id, Author: strings.Repeat("😀", maxName), Role: Manager, Viewer: newID(), At: noon, Text: strings.Repeat("😀", maxNote)}
	}
	if err := s.Create(context.Background(), take); err != nil {
		t.Fatal("the largest take does not fit", err)
	}
}
