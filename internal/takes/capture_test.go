package takes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/motion/motiontest"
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
	for range 39 {
		d.refused("POST", publicRoot+"/join", `{"code":"AAAA-AAAA"}`, "", 404, "not_found")
	}
	d.join(strings.ToLower(s.Code[:4] + " " + s.Code[4:]))
	// The right code is refused as well; otherwise guessing would not be limited.
	answer, _ := d.send("POST", publicRoot+"/join", `{"code":"`+s.Code+`"}`, call{})
	if answer.StatusCode != 429 || answer.Header.Get("Retry-After") != "2" {
		t.Fatal(answer.StatusCode, answer.Header)
	}
	d.clock.advance(50 * time.Millisecond)
	d.join(s.Code)
	d.refused("POST", publicRoot+"/join", `{"code":"`+s.Code+`"}`, "", 429, "rate_limited")
}

// Somebody who sends rubbish must not keep a phone with the right code out.
func TestRubbishDoesNotKeepOthersFromJoining(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	s := d.openSession()
	for range 100 {
		for _, code := range []string{"", "x", "ABCD-234", "ABCD-23456", "ABCD-2340", "ABCD_2345", "ＡＢＣＤ－２３４０", strings.Repeat("A", 3000)} {
			d.refused("POST", publicRoot+"/join", `{"code":"`+code+`"}`, "", 404, "not_found")
		}
	}
	d.join(s.Code)
	// Four possible codes a second leave enough attempts for everybody else.
	for range 45 * 4 {
		d.clock.advance(250 * time.Millisecond)
		d.refused("POST", publicRoot+"/join", `{"code":"AAAA-AAAA"}`, "", 404, "not_found")
	}
	d.join(s.Code)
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

// openAs opens a session as a certain staff member, or expects to be refused.
func (d *desk) openAs(account, staff string, want int) sessionView {
	d.Helper()
	d.staff = staffOf(publisher.ID(account), "Club", publisher.StaffID(staff), publisher.Editor)
	answer, data := d.send("POST", "/api/v1/publishers/"+account+"/motion/sessions", "{}", call{})
	var opened struct {
		Session sessionView
		Error   string
	}
	if err := json.Unmarshal(data, &opened); err != nil || answer.StatusCode != want {
		d.Fatalf("%s of %s: %d %s, want %d", staff, account, answer.StatusCode, data, want)
	}
	if want == 503 && (opened.Error != "session_limit" || answer.Header.Get("Retry-After") != "60") {
		d.Fatalf("refused with %s %v", data, answer.Header)
	}
	return opened.Session
}

func TestSessionsPerProcess(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	codes := map[string]bool{}
	for i := range maxSessions {
		codes[d.openAs(fmt.Sprintf("club-%d", i/maxPerAccount), fmt.Sprintf("staff-%d", i), 201).Code] = true
	}
	if len(codes) != maxSessions {
		t.Fatal("two sessions share a code")
	}
	d.openAs("club-0", "staff-0", 201) // replaces the own one
	d.openAs("another", "staff-1", 503)
	d.clock.advance(sessionLifetime)
	d.openAs("another", "staff-1", 201)
}

// No organisation can take all places, however many staff members it has.
func TestSessionsPerOrganisation(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	for i := range maxPerAccount {
		d.openAs("large", fmt.Sprintf("staff-%d", i), 201)
	}
	d.openAs("large", "one-more", 503)
	d.openAs("small", "staff-0", 201)
	d.openAs("large", "staff-0", 201)
	d.openAs("large", "one-more", 503)
}

// Nobody ends a session by closing the page, so an unused one makes room when
// all places are taken. One that a phone or its owner uses never does.
func TestForgottenSessionsMakeRoom(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	var sessions []sessionView
	var phone joined
	for i := range maxSessions {
		sessions = append(sessions, d.openAs(fmt.Sprintf("club-%d", i/maxPerAccount), fmt.Sprintf("staff-%d", i), 201))
		if i == 0 {
			phone = d.join(sessions[0].Code)
		}
		d.clock.advance(time.Second)
	}
	exists := func(i int) bool {
		d.staff = staffOf(publisher.ID(fmt.Sprintf("club-%d", i/maxPerAccount)), "Club", publisher.StaffID(fmt.Sprintf("staff-%d", i)), publisher.Editor)
		answer, _ := d.send("GET", "/api/v1/publishers/"+string(d.staff.Account.ID)+"/motion/sessions/"+sessions[i].ID, "", call{})
		return answer.StatusCode == 200
	}
	for range 8 {
		d.clock.advance(30 * time.Second)
		ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200)
		if !exists(1) {
			t.Fatal("a session in use was ended")
		}
	}
	d.openAs("another", "staff-0", 503) // the others were left alone for less than five minutes
	d.clock.advance(31 * time.Second)
	d.openAs("another", "staff-0", 201)
	d.openAs("another", "staff-1", 201)
	for i, want := range []bool{true, true, false, false, true} {
		if exists(i) != want {
			t.Errorf("session %d exists: %v, want %v", i, !want, want)
		}
	}
	d.refused("POST", publicRoot+"/join", `{"code":"`+sessions[2].Code+`"}`, "", 404, "not_found")
	ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200)
	// The same inside one organisation that has used up its own part.
	d.openAs("club-1", "one-more", 503)
	d.clock.advance(5 * time.Second)
	d.openAs("club-1", "one-more", 201)
	if exists(8) || !exists(9) {
		t.Error("the wrong session of the organisation made room")
	}
}

// What is recorded at the very end would vanish with the session, before anybody
// could store it.
func TestRecordingNeedsTimeBeforeTheSessionEnds(t *testing.T) {
	for late, status := range map[time.Duration]int{0: 201, time.Microsecond: 409} {
		d := newDesk(t, NewMemoryStore(), solveSample)
		s := d.openSession()
		phone := d.join(s.Code)
		d.clock.advance(sessionLifetime - wrapUp - 12*time.Second + late) // 4 s to get ready, 8 s to record
		answer, data := d.send("POST", staffRoot+"/sessions/"+s.ID+"/records", `{"seconds":8}`, call{})
		if answer.StatusCode != status || status == 409 && !strings.Contains(string(data), `"session_ending"`) {
			t.Errorf("%v too late: %d %s, want %d", late, answer.StatusCode, data, status)
		}
		if heard := ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200); (heard.Record != nil) != (status == 201) {
			t.Errorf("%v too late: the phone hears of %+v", late, heard.Record)
		}
	}
}

// The page of the staff asks every second. It has the results already, and they
// are almost all of the answer.
func TestSessionWithoutResults(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	session, _ := d.recorded()
	path := staffRoot + "/sessions/" + session
	if _, data := d.send("GET", path+"?results=0", "", call{}); !strings.Contains(string(data), `"received":[0,1],"result":null}`) {
		t.Fatalf("a recording without a result: %s", data)
	}
	d.solve(session)
	_, full := d.send("GET", path, "", call{})
	_, light := d.send("GET", path+"?results=0", "", call{})
	if !strings.Contains(string(light), `"received":[0,1],"result":{}}`) || len(light) > len(full)/4 {
		t.Fatalf("%d of %d bytes: %s", len(light), len(full), light)
	}
	var got, want struct{ Session sessionView }
	if json.Unmarshal(light, &got) != nil || json.Unmarshal(full, &want) != nil || len(want.Session.Records[0].Result.Motion) == 0 {
		t.Fatalf("%s\n%s", light, full)
	}
	want.Session.Records[0].Result = &resultView{}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("something else is missing: %+v, want %+v", got, want)
	}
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
	kept, _, _, err := d.h.captures.solvable(o, s.ID, 1, 152)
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
	session, phones := d.recorded()
	path := staffRoot + "/sessions/" + session + "/records/1/solve"
	tracks, uploads := film(t, []float64{20, 105}, 4, 7), 0
	another := func() { // than the last time, which makes it a new question
		uploads++
		d.upload(phones[0].Token, 1, tracks[uploads%2], 204)
	}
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
		another()
		solver.answer, solver.calls = c.answer, 0
		for range 2 {
			got := ask[struct{ Error, Message string }](d, "POST", path, `{"stature_cm":152}`, "", 422)
			if got.Error != c.code || got.Message != c.message || solver.calls != 1 || !strings.Contains(d.logs.String(), c.logged) {
				t.Errorf("%s: %+v after %d calls, log %s", name, got, solver.calls, d.logs)
			}
		}
	}
	if d.show(session).Records[0].Result != nil {
		t.Fatal("a refused recording has a result")
	}

	another()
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

// A refusal explains what to do better. When it took longer than one request
// may, it has to reach the next one, and nobody else may wait while the same
// tracks are refused again and again.
func TestSlowRefusalReachesTheNextRequest(t *testing.T) {
	for code, reason := range map[string]error{
		motion.CodeGeometry: &motion.Problem{Code: motion.CodeGeometry, Message: "カメラの位置を決められません"},
		"solve_failed":      errors.New("no motion"),
	} {
		t.Run(code, func(t *testing.T) {
			release := make(chan struct{})
			solver := &fakeSolver{answer: func() (*motion.Motion, *motion.Report, error) { <-release; return nil, nil, reason }}
			d := newPatientDesk(t, NewMemoryStore(), solver.solve, 50*time.Millisecond)
			session, phones := d.recorded()
			path := staffRoot + "/sessions/" + session + "/records/1/solve"
			for range 2 {
				d.refused("POST", path, `{"stature_cm":152}`, "", 503, "busy")
			}
			close(release)
			d.h.solving <- struct{}{} // free again only after the refusal was kept
			<-d.h.solving
			for range 5 {
				d.refused("POST", path, `{"stature_cm":152}`, "", 422, code)
			}
			if solver.calls != 1 {
				t.Fatal("the same tracks were solved again", solver.calls)
			}
			// Another stature and another track are new questions.
			d.refused("POST", path, `{"stature_cm":153}`, "", 422, code)
			d.upload(phones[0].Token, 1, film(t, []float64{20, 105}, 4, 7)[1], 204)
			d.refused("POST", path, `{"stature_cm":153}`, "", 422, code)
			if solver.calls != 3 {
				t.Fatal("a new question got an old answer", solver.calls)
			}
		})
	}
}

// A phone whose track was accepted shows that it was sent, so the track has to
// count, even when it arrives while the solver is already running.
func TestTrackDuringTheCalculationCounts(t *testing.T) {
	type upload struct{ phone, track, status int }
	for name, c := range map[string]struct {
		during  []upload // one in each run of the solver
		refused int      // number of tracks that do not fit together
		runs    []int    // number of tracks the solver gets each time
		cameras int      // in the answer
		later   []int    // runs when somebody asks again
	}{
		"nothing arrives":                      {nil, 0, []int{2}, 2, nil},
		"a third phone":                        {[]upload{{2, 2, 204}}, 0, []int{2, 3}, 3, nil},
		"a third phone where two were too few": {[]upload{{2, 2, 204}}, 2, []int{2, 3}, 3, nil},
		"a third phone that saw somebody else": {[]upload{{2, 2, 204}}, 3, []int{2, 3}, 2, nil},
		"another track of the same phone":      {[]upload{{0, 3, 204}}, 0, []int{2, 2}, 2, nil},
		"the same track once more":             {[]upload{{0, 0, 204}}, 0, []int{2}, 2, nil},
		// With a result there, the fourth phone is told that it came too late.
		// Without one its track is kept for whoever asks again.
		"a fourth phone after a result":  {[]upload{{2, 2, 204}, {3, 3, 409}}, 0, []int{2, 3}, 3, nil},
		"a fourth phone after a refusal": {[]upload{{2, 2, 204}, {3, 3, 204}}, 2, []int{2, 3}, 3, []int{4}},
	} {
		t.Run(name, func(t *testing.T) {
			var d *desk
			var phones []joined
			var tracks [][]byte
			var runs []int
			coming := c.during
			d = newDesk(t, NewMemoryStore(), func(got []*motion.Track, _ motion.Options) (*motion.Motion, *motion.Report, error) {
				runs = append(runs, len(got))
				if len(coming) > 0 {
					sent := coming[0]
					coming = coming[1:]
					answer, data := d.send("PUT", publicRoot+"/device/records/1", string(tracks[sent.track]), call{token: phones[sent.phone].Token, kind: "application/octet-stream"})
					if answer.StatusCode != sent.status {
						t.Error("upload while the solver runs:", answer.StatusCode, string(data))
					}
				}
				if len(got) == c.refused {
					return nil, nil, &motion.Problem{Code: motion.CodeFit, Message: "別の人を記録しています"}
				}
				return sample(), &motion.Report{Warnings: []string{}, Cameras: make([]motion.CameraReport, len(got))}, nil
			})
			s := d.openSession()
			for range 4 {
				phones = append(phones, d.join(s.Code))
			}
			r := d.announce(s.ID, 3)
			d.clock.advance(8 * time.Second)
			tracks = film(t, []float64{20, 105, 200, 290}, r.From, r.To)
			for i := range 2 {
				d.upload(phones[i].Token, 1, tracks[i], 204)
			}
			cameras := func(r recordView) int {
				var report motion.Report
				if json.Unmarshal(r.Result.Report, &report) != nil {
					t.Fatalf("%+v", r)
				}
				return len(report.Cameras)
			}
			if got := cameras(d.solve(s.ID)); got != c.cameras || !slices.Equal(runs, c.runs) {
				t.Fatalf("answer from %d cameras after runs with %v tracks, want %d after %v", got, runs, c.cameras, c.runs)
			}
			runs = nil
			for range 2 { // the second time the answer is known in any case
				d.solve(s.ID)
			}
			if !slices.Equal(runs, c.later) {
				t.Fatalf("asked again, the solver got %v tracks, want %v", runs, c.later)
			}
			d.upload(phones[1].Token, 1, tracks[0], 409)
			// A take is made from what was shown, and nothing changes it afterwards.
			ask[none](d, "POST", staffRoot+"/takes", takeBody(s.ID, "練習1", true, 30), "", 201)
			d.solve(s.ID)
			if !slices.Equal(runs, c.later) {
				t.Fatal("the solver ran for a stored recording", runs)
			}
		})
	}
}

func TestCalculationsEnd(t *testing.T) {
	athlete := motiontest.NewAthlete(motiontest.Throw, 1.7, 1)
	tracks := motiontest.Film(athlete, motiontest.Place([]float64{0, 90}, 4, 1), 3, motiontest.Typical, 1)
	_, _, err := solveWithin(time.Nanosecond)(tracks, motion.Options{Stature: 1.7})
	if !errors.Is(err, context.DeadlineExceeded) || solverRefusal(err) != errUnsolvable {
		t.Errorf("a calculation past its limit ended with %v", err)
	}
}

func TestTrialsAreHandedOver(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	var trials []Trial
	d.h.tried = func(trial Trial) { trials = append(trials, trial) }
	session, _ := d.recorded()
	for range 2 { // the second answer is remembered and no new trial
		d.send("POST", staffRoot+"/sessions/"+session+"/records/1/solve", `{"stature_cm":152}`, call{})
	}
	if len(trials) != 1 || trials[0].Session != session || trials[0].Record != 1 || trials[0].Stature != 152 || len(trials[0].Tracks) < 2 || trials[0].Err != nil {
		t.Fatalf("%d trials", len(trials))
	}
	if _, err := motion.ParseCompact(trials[0].Motion); err != nil || !json.Valid(trials[0].Report) {
		t.Error("the result was not handed over", err)
	}
}
