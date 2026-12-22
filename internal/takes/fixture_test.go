package takes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/motion/motiontest"
	"github.com/Hosi121/rangle/internal/publisher"
)

const (
	staffRoot  = "/api/v1/publishers/club/motion"
	publicRoot = "/api/v1/motion"
)

type clock struct {
	mu   sync.Mutex
	time time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.time }
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.time = c.time.Add(d)
}

type logs struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.text.Write(p) }
func (l *logs) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.text.String() }

// desk is a running service with everything around it under the test's control.
type desk struct {
	*testing.T
	h      *Handler
	clock  *clock
	logs   *logs
	staff  *Staff
	active func(context.Context, publisher.ID) (bool, error)
}

func staffOf(account publisher.ID, name string, id publisher.StaffID, role publisher.Role) *Staff {
	return &Staff{
		Account:   publisher.Account{ID: account, Name: name, Kind: "organization", Status: publisher.Active},
		Principal: publisher.StaffPrincipal{PublisherAccountID: account, StaffAccountID: id},
		Member:    publisher.StaffAccount{ID: id, PublisherAccountID: account, Username: "login-name", Role: role},
	}
}

func newDesk(t *testing.T, store Store, solver solveFunc) *desk {
	t.Helper()
	return newPatientDesk(t, store, solver, 2*time.Minute)
}

func newPatientDesk(t *testing.T, store Store, solver solveFunc, patience time.Duration) *desk {
	t.Helper()
	d := &desk{T: t, clock: &clock{time: time.Date(2026, 5, 4, 9, 30, 0, 0, time.UTC)}, logs: &logs{},
		staff:  staffOf("club", "みどりクラブ", "staff-1", publisher.Editor),
		active: func(context.Context, publisher.ID) (bool, error) { return true, nil }}
	var err error
	d.h, err = newHandler(Config{
		Store: store, Logger: slog.New(slog.NewJSONHandler(d.logs, nil)), Now: d.clock.now,
		Staff:  func(*http.Request) (*Staff, error) { return d.staff, nil },
		Active: func(ctx context.Context, id publisher.ID) (bool, error) { return d.active(ctx, id) },
	}, solver, patience)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.h.Close() })
	return d
}

type call struct {
	token, kind string
	header      map[string]string
}

// send makes one request and checks what is promised for every answer.
func (d *desk) send(method, path, body string, c call) (*http.Response, []byte) {
	d.Helper()
	r := httptest.NewRequest(method, "https://rangle.test"+path, strings.NewReader(body))
	if c.kind == "" && body != "" {
		c.kind = "application/json"
	}
	if c.kind != "" {
		r.Header.Set("Content-Type", c.kind)
	}
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	for name, value := range c.header {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	answer := w.Result()
	defer answer.Body.Close()
	data, err := io.ReadAll(answer.Body)
	if err != nil {
		d.Fatal(err)
	}
	if answer.Header.Get("Cache-Control") != "no-store" || answer.Header.Get("X-Content-Type-Options") != "nosniff" {
		d.Fatalf("%s %s: cacheable or sniffable answer %v", method, path, answer.Header)
	}
	if answer.StatusCode >= 400 {
		var problem struct{ Error, Message string }
		if json.Unmarshal(data, &problem) != nil || problem.Error == "" || (problem.Message != "") != (answer.StatusCode == 422) {
			d.Fatalf("%s %s: malformed error %d %s", method, path, answer.StatusCode, data)
		}
	}
	return answer, data
}

// ask expects a status and decodes the answer.
func ask[T any](d *desk, method, path, body, token string, want int) T {
	d.Helper()
	answer, data := d.send(method, path, body, call{token: token})
	var out T
	if answer.StatusCode != want {
		d.Fatalf("%s %s: %d %s, want %d", method, path, answer.StatusCode, data, want)
	}
	if want != http.StatusNoContent {
		if err := json.Unmarshal(data, &out); err != nil {
			d.Fatalf("%s %s: %v in %s", method, path, err, data)
		}
	}
	return out
}

type none struct{}

func (d *desk) refused(method, path, body, token string, status int, code string) {
	d.Helper()
	got := ask[struct{ Error string }](d, method, path, body, token, status)
	if got.Error != code {
		d.Fatalf("%s %s: refused with %q, want %q", method, path, got.Error, code)
	}
}

func (d *desk) openSession() sessionView {
	d.Helper()
	return ask[struct{ Session sessionView }](d, "POST", staffRoot+"/sessions", "{}", "", 201).Session
}

func (d *desk) join(code string) joined {
	d.Helper()
	return ask[joined](d, "POST", publicRoot+"/join", `{"code":"`+code+`"}`, "", 201)
}

func (d *desk) announce(session string, seconds float64) recordView {
	d.Helper()
	return ask[struct{ Record recordView }](d, "POST", staffRoot+"/sessions/"+session+"/records", fmt.Sprintf(`{"seconds":%g}`, seconds), "", 201).Record
}

func (d *desk) upload(token string, number int, track []byte, want int) {
	d.Helper()
	answer, data := d.send("PUT", fmt.Sprintf("%s/device/records/%d", publicRoot, number), string(track), call{token: token, kind: "application/octet-stream"})
	if answer.StatusCode != want {
		d.Fatalf("upload: %d %s, want %d", answer.StatusCode, data, want)
	}
}

// film returns what phones around an artificial athlete would send for an
// announced recording.
func film(t *testing.T, bearings []float64, from, to float64) [][]byte {
	t.Helper()
	athlete := motiontest.NewAthlete(motiontest.Throw, 1.52, 3)
	out := make([][]byte, len(bearings))
	for i, track := range motiontest.Film(athlete, motiontest.Place(bearings, 3.8, 3), to-from, motiontest.Typical, 3) {
		for f := range track.Frames {
			track.Frames[f].Time += from
		}
		data, err := track.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = data
	}
	return out
}

// sample is a movement that was solved before; most tests need no solver.
var sample = sync.OnceValue(func() *motion.Motion {
	data, err := os.ReadFile("../../testdata/motion/throw-standard.rgm")
	if err != nil {
		panic(err)
	}
	m, err := motion.ParseCompact(data)
	if err != nil {
		panic(err)
	}
	return m
})

func solveSample([]*motion.Track, motion.Options) (*motion.Motion, *motion.Report, error) {
	return sample(), &motion.Report{Seconds: sample().Duration(), ErrorMM: 27, MeasuredPercent: 95, Warnings: []string{}, Cameras: []motion.CameraReport{}}, nil
}

// recorded returns a session whose first recording has two tracks.
func (d *desk) recorded() (session string, phones []joined) {
	d.Helper()
	s := d.openSession()
	phones = []joined{d.join(s.Code), d.join(s.Code)}
	r := d.announce(s.ID, 3)
	d.clock.advance(8 * time.Second)
	for i, track := range film(d.T, []float64{20, 105}, r.From, r.To) {
		d.upload(phones[i].Token, r.Number, track, 204)
	}
	return s.ID, phones
}

func (d *desk) solve(session string) recordView {
	d.Helper()
	return ask[struct{ Record recordView }](d, "POST", staffRoot+"/sessions/"+session+"/records/1/solve", `{"stature_cm":152}`, "", 200).Record
}

func takeBody(session, label string, adult bool, days int) string {
	by := "self"
	if !adult {
		by = "guardian"
	}
	return fmt.Sprintf(`{"session":%q,"record":1,"label":%q,"adult":%t,"consent_by":%q,"consent_confirmed":true,"days":%d}`, session, label, adult, by, days)
}

// stored returns a take made from a new recording.
func (d *desk) stored(adult bool, days int) takeView {
	d.Helper()
	session, _ := d.recorded()
	d.solve(session)
	return ask[struct{ Take takeView }](d, "POST", staffRoot+"/takes", takeBody(session, "練習1", adult, days), "", 201).Take
}

type invitation struct {
	Viewer viewerView
	Token  string
}

func (d *desk) invite(take string, role Role, days int) invitation {
	d.Helper()
	return ask[invitation](d, "POST", staffRoot+"/takes/"+take+"/viewers", fmt.Sprintf(`{"name":"%s-san","role":%q,"days":%d}`, role, role, days), "", 201)
}

type look struct {
	Take     sharedTake
	Viewer   reader
	Audience []person
	Notes    []noteView
}

func (d *desk) look(token string) look {
	d.Helper()
	return ask[look](d, "GET", publicRoot+"/view", "", token, 200)
}

// holds searches a value and everything it points to, private fields included.
func holds(v reflect.Value, needle string, seen map[uintptr]bool) bool {
	switch v.Kind() {
	case reflect.String:
		return strings.Contains(v.String(), needle)
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return false
		}
		seen[v.Pointer()] = true
		return holds(v.Elem(), needle, seen)
	case reflect.Interface:
		return !v.IsNil() && holds(v.Elem(), needle, seen)
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			return bytes.Contains(v.Bytes(), []byte(needle))
		}
		for i := range v.Len() {
			if holds(v.Index(i), needle, seen) {
				return true
			}
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if holds(key, needle, seen) || holds(v.MapIndex(key), needle, seen) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if holds(v.Field(i), needle, seen) {
				return true
			}
		}
	}
	return false
}

// counted waits for the worker that counts looks beside the requests.
func (d *desk) counted() {
	done := make(chan struct{})
	d.h.opens <- func() { close(done) }
	<-done
}

// viewer returns a link as the staff sees it, after every look was counted.
func (d *desk) viewer(take, id string) viewerView {
	d.Helper()
	d.counted()
	viewers := ask[struct{ Take takeView }](d, "GET", staffRoot+"/takes/"+take, "", "", 200).Take.Viewers
	i := slices.IndexFunc(viewers, func(v viewerView) bool { return v.ID == id })
	if i < 0 {
		d.Fatal("no such link", viewers)
	}
	return viewers[i]
}

// remembers reports whether the service still holds a text or some bytes.
func (d *desk) remembers(needle string) bool {
	d.counted()
	return holds(reflect.ValueOf(d.h.store), needle, map[uintptr]bool{}) || holds(reflect.ValueOf(d.h.captures), needle, map[uintptr]bool{})
}
