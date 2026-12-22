package takes

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/publisher"
)

func sorted(values []string) []string { slices.Sort(values); return values }

func (d *desk) show(session string) sessionView {
	d.Helper()
	return ask[struct{ Session sessionView }](d, "GET", staffRoot+"/sessions/"+session, "", "", 200).Session
}

func (s sessionView) indexes() []int {
	out := []int{}
	for _, device := range s.Devices {
		out = append(out, device.Index)
	}
	return out
}

func TestFourPhonesPerSession(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	var phones []joined
	for i := range maxDevices {
		phones = append(phones, d.join(s.Code))
		if phones[i].Index != i {
			t.Fatal(phones)
		}
	}
	d.refused("POST", publicRoot+"/join", `{"code":"`+s.Code+`"}`, "", 409, "session_full")
	ask[none](d, "DELETE", publicRoot+"/device", "", phones[1].Token, 204)
	d.refused("GET", publicRoot+"/device", "", phones[1].Token, 404, "not_found")
	if again := d.join(s.Code); again.Index != 1 {
		t.Fatal("a free place was not reused", again)
	}
	// A page that was reloaded lost its token. Its silent place is given away,
	// but never the place of a phone that still answers.
	d.clock.advance(silence)
	for _, i := range []int{0, 3} {
		ask[signal](d, "GET", publicRoot+"/device", "", phones[i].Token, 200)
	}
	if replaced := d.join(s.Code); replaced.Index != 1 && replaced.Index != 2 {
		t.Fatal(replaced)
	}
	if replaced := d.join(s.Code); replaced.Index != 1 && replaced.Index != 2 {
		t.Fatal(replaced)
	}
	d.refused("POST", publicRoot+"/join", `{"code":"`+s.Code+`"}`, "", 409, "session_full")
	d.refused("GET", publicRoot+"/device", "", phones[2].Token, 404, "not_found")
	if got := d.show(s.ID).indexes(); !slices.Equal(got, []int{0, 1, 2, 3}) {
		t.Fatal(got)
	}
}

func TestJoiningIsLimitedForEverybodyTogether(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	for range 29 {
		d.refused("POST", publicRoot+"/join", `{"code":"AAAA-AAAA"}`, "", 404, "not_found")
	}
	d.join(strings.ToLower(s.Code[:4] + " " + s.Code[4:]))
	// The right code is refused as well; otherwise guessing would not be limited.
	answer, _ := d.send("POST", publicRoot+"/join", `{"code":"`+s.Code+`"}`, call{})
	if answer.StatusCode != 429 || answer.Header.Get("Retry-After") != "2" {
		t.Fatal(answer.StatusCode, answer.Header)
	}
	d.clock.advance(2 * time.Second)
	d.join(s.Code)
	d.refused("POST", publicRoot+"/join", `{"code":"`+s.Code+`"}`, "", 429, "rate_limited")
}

func TestRecordingsOfASession(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	phone := d.join(s.Code)
	d.clock.advance(1234567 * time.Microsecond)
	first := d.announce(s.ID, 12)
	if first.Number != 1 || first.From != 5.234567 || first.To != 17.234567 {
		t.Fatalf("%+v", first)
	}
	d.refused("POST", staffRoot+"/sessions/"+s.ID+"/records", `{"seconds":3}`, "", 409, "record_running")
	d.clock.advance(16*time.Second - time.Microsecond)
	if heard := ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200); heard.Record == nil {
		t.Fatal("the recording ended early")
	}
	d.clock.advance(time.Microsecond)
	if heard := ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200); heard.Record != nil || heard.Now != 17.234567 {
		t.Fatalf("a finished recording is still announced: %+v", heard)
	}
	d.announce(s.ID, 3)
	d.clock.advance(7 * time.Second)
	if heard := ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200); heard.Record != nil {
		t.Fatal("the first recording is announced again", heard.Record)
	}
}

func TestSixthRecordingReplacesTheLeastMissed(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	phones := []joined{d.join(s.Code), d.join(s.Code)}
	record := func(solve, store bool) int {
		t.Helper()
		r := d.announce(s.ID, 3)
		d.clock.advance(8 * time.Second)
		if solve {
			for i, track := range film(t, []float64{20, 105}, r.From, r.To) {
				d.upload(phones[i].Token, r.Number, track, 204)
			}
			ask[none](d, "POST", fmt.Sprintf("%s/sessions/%s/records/%d/solve", staffRoot, s.ID, r.Number), `{"stature_cm":152}`, "", 200)
		}
		if store {
			ask[none](d, "POST", staffRoot+"/takes", strings.Replace(takeBody(s.ID, "練習", true, 30), `"record":1`, fmt.Sprintf(`"record":%d`, r.Number), 1), "", 201)
		}
		return r.Number
	}
	kept := func() []int {
		numbers := []int{}
		for _, r := range d.show(s.ID).Records {
			numbers = append(numbers, r.Number)
		}
		return numbers
	}
	record(true, false)
	record(false, false)
	record(true, true)
	record(true, false)
	record(true, false)
	for _, want := range [][]int{
		{1, 2, 4, 5, 6}, // the third is stored as a take
		{1, 4, 5, 6, 7}, // the second led to nothing
		{4, 5, 6, 7, 8}, // the first is the oldest of the rest
	} {
		if record(true, false); !slices.Equal(kept(), want) {
			t.Fatalf("kept %v, want %v", kept(), want)
		}
	}
	d.refused("POST", staffRoot+"/sessions/"+s.ID+"/records/1/solve", `{"stature_cm":152}`, "", 404, "not_found")
}

func TestSessionsEnd(t *testing.T) {
	for name, end := range map[string]func(d *desk, session string){
		"after an hour": func(d *desk, _ string) { d.clock.advance(sessionLifetime - 8*time.Second) },
		"on request": func(d *desk, session string) {
			ask[none](d, "DELETE", staffRoot+"/sessions/"+session, "", "", 204)
			ask[none](d, "DELETE", staffRoot+"/sessions/"+session, "", "", 204)
		},
		"when replaced": func(d *desk, _ string) { d.openSession() },
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t, NewMemoryStore(), solveSample)
			session, phones := d.recorded()
			code := d.show(session).Code
			if !d.remembers("RANGLEK1") {
				t.Fatal("no track to lose")
			}
			end(d, session)
			d.refused("GET", staffRoot+"/sessions/"+session, "", "", 404, "not_found")
			d.refused("POST", staffRoot+"/sessions/"+session+"/records", `{"seconds":3}`, "", 404, "not_found")
			d.refused("POST", staffRoot+"/sessions/"+session+"/records/1/solve", `{"stature_cm":152}`, "", 404, "not_found")
			d.refused("POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 404, "not_found")
			d.refused("GET", publicRoot+"/device", "", phones[0].Token, 404, "not_found")
			d.refused("POST", publicRoot+"/join", `{"code":"`+code+`"}`, "", 404, "not_found")
			d.upload(phones[0].Token, 1, film(t, []float64{20}, 4, 7)[0], 404)
			if d.remembers("RANGLEK1") {
				t.Error("tracks outlive their session")
			}
		})
	}
}

func TestSweepNeedsNoRequest(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	d.recorded()
	d.clock.advance(sessionLifetime)
	d.h.captures.sweep()
	if len(d.h.captures.sessions) != 0 {
		t.Fatal("an abandoned session keeps its tracks")
	}
}

func TestSessionsPerProcess(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	codes := map[string]bool{}
	for i := range maxSessions {
		d.staff = staffOf("club", "Club", publisher.StaffID(fmt.Sprintf("staff-%d", i)), publisher.Editor)
		codes[d.openSession().Code] = true
	}
	if len(codes) != maxSessions {
		t.Fatal("two sessions share a code")
	}
	d.openSession() // replaces the last one
	d.staff = staffOf("club", "Club", "one-more", publisher.Editor)
	answer, data := d.send("POST", staffRoot+"/sessions", "{}", call{})
	if answer.StatusCode != 503 || answer.Header.Get("Retry-After") != "60" || !strings.Contains(string(data), "session_limit") {
		t.Fatal(answer.StatusCode, string(data))
	}
	d.clock.advance(sessionLifetime)
	d.openSession()
}

func TestTracks(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	phones := []joined{d.join(s.Code), d.join(s.Code)}
	r := d.announce(s.ID, 3)
	d.clock.advance(8 * time.Second)
	good := film(t, []float64{20, 105}, r.From, r.To)
	path := publicRoot + "/device/records/1"
	for name, c := range map[string]struct {
		body, kind string
		status     int
		code       string
	}{
		"no track":             {"not a track", "application/octet-stream", 400, "invalid_track"},
		"empty":                {"", "application/octet-stream", 400, "invalid_track"},
		"cut short":            {string(good[0][:len(good[0])-1]), "application/octet-stream", 400, "invalid_track"},
		"something after it":   {string(good[0]) + "\xff\xd8\xff\xe0", "application/octet-stream", 400, "invalid_track"},
		"picture":              {"\x89PNG\r\n\x1a\n" + strings.Repeat("x", 5000), "application/octet-stream", 400, "invalid_track"},
		"picture as a picture": {string(good[0]), "image/png", 415, "track_required"},
		"too large":            {strings.Repeat("x", motion.MaxTrackBytes+1), "application/octet-stream", 413, "too_large"},
		"another time":         {string(film(t, []float64{20}, r.To+1, r.To+4)[0]), "application/octet-stream", 400, "track_outside_record"},
	} {
		answer, data := d.send("PUT", path, c.body, call{token: phones[0].Token, kind: c.kind})
		if answer.StatusCode != c.status || !strings.Contains(string(data), c.code) {
			t.Errorf("%s: %d %s", name, answer.StatusCode, data)
		}
	}
	if got := d.show(s.ID).Records[0].Received; len(got) != 0 {
		t.Fatal("a refused track counts as received", got)
	}
	d.upload(phones[0].Token, 2, good[0], 404)
	d.upload(phones[0].Token, 0, good[0], 404)
	d.refused("POST", staffRoot+"/sessions/"+s.ID+"/records/1/solve", `{"stature_cm":152}`, "", 409, "tracks_missing")
	d.upload(phones[0].Token, 1, good[1], 204)
	d.upload(phones[0].Token, 1, good[0], 204)
	d.refused("POST", staffRoot+"/sessions/"+s.ID+"/records/1/solve", `{"stature_cm":152}`, "", 409, "tracks_missing")

	// What a phone recorded outside the announced time is dropped on arrival.
	long := film(t, []float64{105}, r.From-3, r.To+4)[0]
	d.upload(phones[1].Token, 1, long, 204)
	o := owner{"club", "staff-1"}
	kept, _, err := d.h.captures.solvable(o, s.ID, 1, 152)
	if err != nil || string(kept[0]) != string(good[0]) {
		t.Fatal("a track inside the announced time was changed", err)
	}
	before, _ := motion.ParseTrack(long)
	after, err := motion.ParseTrack(kept[1])
	if err != nil {
		t.Fatal(err)
	}
	first, last := after.Frames[0].Time, after.Frames[len(after.Frames)-1].Time
	if first < r.From-margin || first > r.From || last > r.To+margin || last < r.To {
		t.Fatalf("kept %.2f to %.2f of a recording from %.2f to %.2f", first, last, r.From, r.To)
	}
	skipped := slices.IndexFunc(before.Frames, func(f motion.TrackFrame) bool { return f.Time >= r.From-margin })
	for i, f := range after.Frames {
		want := before.Frames[skipped+i]
		if math.Abs(f.Time-want.Time) > 1e-6 || f.Points != want.Points {
			t.Fatal("a kept frame was changed", i)
		}
	}
	d.solve(s.ID)
	answer, data := d.send("PUT", path, string(good[0]), call{token: phones[0].Token, kind: "application/octet-stream"})
	if answer.StatusCode != 409 || !strings.Contains(string(data), "record_solved") {
		t.Fatal("a solved recording got another track", answer.StatusCode)
	}
}

func TestStatusOfPhones(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	phone := d.join(s.Code)
	if got := d.show(s.ID).Devices; len(got) != 1 || got[0] != (deviceView{deviceStatus: deviceStatus{State: "waiting"}}) {
		t.Fatalf("new phone %+v", got)
	}
	d.clock.advance(3 * time.Second)
	for body, want := range map[string]deviceStatus{
		`{"state":"recording","seen":7,"gravity":true,"clock_ms":31.5,"message":"  "}`: {"recording", 7, true, 31.5, ""},
		`{"state":"waiting"}`: {State: "waiting"},
		`{"state":"ready","seen":20,"gravity":false,"clock_ms":null,"message":null}`: {State: "ready", Seen: 20},
		`{"state":"failed","message":"カメラが\n止まりました\u0000"}`:                          {State: "failed", Message: "カメラが 止まりました"},
		`{"state":"sent","message":"` + strings.Repeat("長", 260) + `"}`:              {State: "sent", Message: strings.Repeat("長", maxStatusMessage)},
	} {
		ask[signal](d, "PUT", publicRoot+"/device/status", body, phone.Token, 200)
		if got := d.show(s.ID).Devices[0]; got.deviceStatus != want || got.Age != 0 {
			t.Errorf("%s is shown as %+v", body, got)
		}
	}
	d.clock.advance(1500 * time.Millisecond)
	if got := d.show(s.ID).Devices[0].Age; got != 1.5 {
		t.Error("age", got)
	}
}

// The phones take half of the round trip as the moment our clock was read. Time
// spent here must therefore not shift the answer to one side.
func TestAnswersCarryTheMiddleOfTheVisit(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	phone := d.join(s.Code)
	d.clock.advance(10 * time.Second)
	d.active = func(context.Context, publisher.ID) (bool, error) {
		d.clock.advance(80 * time.Millisecond)
		return true, nil
	}
	if got := ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200); got.Now != 10.04 {
		t.Errorf("GET answers %v for a visit from 10.00 to 10.08", got.Now)
	}
	if got := ask[signal](d, "PUT", publicRoot+"/device/status", `{"state":"ready"}`, phone.Token, 200); got.Now != 10.12 {
		t.Errorf("PUT answers %v for a visit from 10.08 to 10.16", got.Now)
	}
}

type fakeSolver struct {
	calls   int
	options motion.Options
	answer  func() (*motion.Motion, *motion.Report, error)
}

func (f *fakeSolver) solve(_ []*motion.Track, options motion.Options) (*motion.Motion, *motion.Report, error) {
	f.calls, f.options = f.calls+1, options
	return f.answer()
}

func TestSolverAnswers(t *testing.T) {
	good := func() (*motion.Motion, *motion.Report, error) { return solveSample(nil, motion.Options{}) }
	solver := &fakeSolver{answer: good}
	d := newDesk(t, NewMemoryStore(), solver.solve)
	session, _ := d.recorded()
	path := staffRoot + "/sessions/" + session + "/records/1/solve"
	for name, c := range map[string]struct {
		answer        func() (*motion.Motion, *motion.Report, error)
		code, message string
		logged        string
	}{
		"refusal": {func() (*motion.Motion, *motion.Report, error) {
			return nil, nil, &motion.Problem{Code: motion.CodeParallax, Message: "1台を真横の位置へ動かしてください"}
		}, "cameras_too_close", "1台を真横の位置へ動かしてください", `"level":"INFO","msg":"motion refused"`},
		"failure": {func() (*motion.Motion, *motion.Report, error) { return nil, nil, errors.New("no motion") },
			"solve_failed", "動きを計算できませんでした。もう一度撮り直してください", `"level":"ERROR","msg":"motion solver failed"`},
		"panic": {func() (*motion.Motion, *motion.Report, error) { panic("index out of range") },
			"solve_failed", "動きを計算できませんでした。もう一度撮り直してください", "motion solver stopped: index out of range"},
		"motion that cannot be kept": {func() (*motion.Motion, *motion.Report, error) {
			return &motion.Motion{FrameRate: 30}, &motion.Report{}, nil
		},
			"solve_failed", "動きを計算できませんでした。もう一度撮り直してください", "compact motion"},
	} {
		solver.answer = c.answer
		got := ask[struct{ Error, Message string }](d, "POST", path, `{"stature_cm":152}`, "", 422)
		if got.Error != c.code || got.Message != c.message || !strings.Contains(d.logs.String(), c.logged) {
			t.Errorf("%s: %+v, log %s", name, got, d.logs)
		}
	}
	if d.show(session).Records[0].Result != nil {
		t.Fatal("a refused recording has a result")
	}

	solver.answer, solver.calls = good, 0
	d.solve(session)
	d.solve(session) // the answer is known
	if solver.calls != 1 || !solver.options.Standard || solver.options.Stature != 1.52 {
		t.Fatalf("%d calls, last with %+v", solver.calls, solver.options)
	}
	ask[none](d, "POST", path, `{"stature_cm":160.5}`, "", 200)
	if solver.calls != 2 || solver.options.Stature != 1.605 {
		t.Fatalf("a corrected stature was ignored: %d calls, %+v", solver.calls, solver.options)
	}
	ask[none](d, "POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 201)
	ask[none](d, "POST", path, `{"stature_cm":160.5}`, "", 200)
	d.refused("POST", path, `{"stature_cm":152}`, "", 409, "already_stored")
	d.refused("POST", strings.Replace(path, "/1/", "/01/", 1), `{"stature_cm":152}`, "", 404, "not_found")
}

func TestOneSolverAtATime(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	solver := &fakeSolver{answer: func() (*motion.Motion, *motion.Report, error) {
		entered <- struct{}{}
		<-release
		return solveSample(nil, motion.Options{})
	}}
	d := newPatientDesk(t, NewMemoryStore(), solver.solve, 200*time.Millisecond)
	session, phones := d.recorded()
	path := staffRoot + "/sessions/" + session + "/records/1/solve"
	first := make(chan int, 1)
	go func() {
		answer, _ := d.send("POST", path, `{"stature_cm":152}`, call{})
		first <- answer.StatusCode
	}()
	<-entered
	// Everything else goes on while the only solver is busy.
	answer, data := d.send("POST", path, `{"stature_cm":152}`, call{})
	if answer.StatusCode != 503 || answer.Header.Get("Retry-After") != "2" || !strings.Contains(string(data), `"busy"`) {
		t.Fatal(answer.StatusCode, string(data))
	}
	ask[signal](d, "GET", publicRoot+"/device", "", phones[0].Token, 200)
	// A solver that takes too long answers busy, keeps its slot, and leaves its
	// result for the next request.
	if status := <-first; status != 503 {
		t.Fatal("slow solver answered", status)
	}
	d.refused("POST", path, `{"stature_cm":152}`, "", 503, "busy")
	close(release)
	d.h.solving <- struct{}{} // free again only after the result was kept
	<-d.h.solving
	if d.show(session).Records[0].Result == nil {
		t.Fatal("the result of a slow solver was lost")
	}
	d.solve(session)
	if solver.calls != 1 {
		t.Fatal("the solver ran again", solver.calls)
	}
}
