package takes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/publisher"
)

// staffRoutes needs a session, a take and a link that exist.
func staffRoutes(session, take, viewer string) [][3]string {
	return [][3]string{
		{"POST", "/sessions", `{}`},
		{"GET", "/sessions/" + session, ""},
		{"POST", "/sessions/" + session + "/records", `{"seconds":8}`},
		{"POST", "/sessions/" + session + "/records/1/solve", `{"stature_cm":152}`},
		{"DELETE", "/sessions/" + session, ""},
		{"POST", "/takes", takeBody(session, "練習1", true, 30)},
		{"GET", "/takes", ""},
		{"GET", "/takes/" + take, ""},
		{"GET", "/takes/" + take + "/file", ""},
		{"POST", "/takes/" + take + "/viewers", `{"name":"x","role":"guardian","days":14}`},
		{"DELETE", "/takes/" + take + "/viewers/" + viewer, ""},
		{"POST", "/takes/" + take + "/notes", `{"frame":0,"joint":-1,"text":"x"}`},
		{"DELETE", "/takes/" + take, ""},
	}
}

func TestOnlyCurrentStaffOfTheOrganisationMayAct(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	session, _ := d.recorded()
	d.solve(session)
	take := ask[struct{ Take takeView }](d, "POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 201).Take
	link := d.invite(take.ID, Coach, 14)
	before := *d.staff

	disabled, suspended, stranger := before, before, before
	disabled.Member.Disabled = true
	suspended.Account.Status = publisher.Suspended
	stranger.Member.Role = "viewer"
	for name, c := range map[string]struct {
		staff  *Staff
		status int
		code   string
	}{
		"nobody signed in":         {nil, 401, "not_authenticated"},
		"another organisation":     {staffOf("other", "Other", "staff-1", publisher.Administrator), 404, "not_found"},
		"disabled staff member":    {&disabled, 403, "publisher_access_denied"},
		"suspended organisation":   {&suspended, 403, "publisher_access_denied"},
		"role without permissions": {&stranger, 403, "publisher_access_denied"},
	} {
		d.staff = c.staff
		for _, route := range staffRoutes(session, take.ID, link.Viewer.ID) {
			t.Run(name+" "+route[0]+" "+route[1][:6], func(t *testing.T) {
				d.T = t
				d.refused(route[0], staffRoot+route[1], route[2], "", c.status, c.code)
			})
		}
	}
	d.T = t
	d.staff = &before
	if got := d.look(link.Token); got.Take.Label != "練習1" {
		t.Fatal("a refused request changed something", got)
	}
	// Neither a colleague nor another organisation reaches a running session.
	for _, other := range []*Staff{staffOf("club", "みどりクラブ", "staff-2", publisher.Administrator)} {
		d.staff = other
		for _, route := range staffRoutes(session, take.ID, link.Viewer.ID)[1:6] {
			d.refused(route[0], staffRoot+route[1], route[2], "", 404, "not_found")
		}
		// Takes, however, belong to the organisation.
		ask[none](d, "GET", staffRoot+"/takes/"+take.ID, "", "", 200)
	}
	d.staff = staffOf("other", "Other", "staff-1", publisher.Administrator)
	root := "/api/v1/publishers/other/motion/takes/" + take.ID
	d.refused("GET", root, "", "", 404, "not_found")
	d.refused("GET", root+"/file", "", "", 404, "not_found")
	d.refused("POST", root+"/notes", `{"frame":0,"joint":-1,"text":"x"}`, "", 404, "not_found")
	ask[none](d, "DELETE", root, "", "", 204) // repeatable, and without effect
	d.look(link.Token)
}

func TestEveryDeadLinkGetsTheSameAnswer(t *testing.T) {
	type answer struct {
		status int
		body   string
		header http.Header
	}
	answers := map[string]answer{}
	for name, kill := range map[string]func(d *desk, take takeView, link invitation) string{
		"no token":        func(*desk, takeView, invitation) string { return "" },
		"malformed token": func(*desk, takeView, invitation) string { return "x" },
		"unknown token":   func(*desk, takeView, invitation) string { token, _ := newToken(); return token },
		"revoked link": func(d *desk, take takeView, link invitation) string {
			ask[none](d, "DELETE", staffRoot+"/takes/"+take.ID+"/viewers/"+link.Viewer.ID, "", "", 204)
			return link.Token
		},
		"expired link": func(d *desk, _ takeView, link invitation) string { d.clock.advance(14 * day); return link.Token },
		"expired take": func(d *desk, _ takeView, link invitation) string { d.clock.advance(30 * day); return link.Token },
		"deleted take": func(d *desk, take takeView, link invitation) string {
			ask[none](d, "DELETE", staffRoot+"/takes/"+take.ID, "", "", 204)
			return link.Token
		},
		"closed organisation": func(d *desk, _ takeView, link invitation) string {
			d.active = func(context.Context, publisher.ID) (bool, error) { return false, nil }
			return link.Token
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t, NewMemoryStore(), solveSample)
			take := d.stored(true, 30)
			link := d.invite(take.ID, Coach, 14)
			d.look(link.Token)
			token := kill(d, take, link)
			for _, route := range [][3]string{{"GET", "", ""}, {"GET", "/file", ""}, {"POST", "/notes", `{"frame":0,"joint":-1,"text":"x"}`}} {
				got, body := d.send(route[0], publicRoot+"/view"+route[1], route[2], call{token: token})
				answers[name+" "+route[1]] = answer{got.StatusCode, string(body), got.Header}
			}
		})
	}
	want := answers["unknown token "]
	if want.status != 404 || want.body != "{\"error\":\"not_found\"}\n" || len(answers) != 24 {
		t.Fatalf("unknown token: %+v", want)
	}
	for name, got := range answers {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s can be told apart: %+v", name, got)
		}
	}
}

func TestClosedOrganisationStopsPhonesAndLinksAtOnce(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	session, phones := d.recorded()
	code := ask[struct{ Session sessionView }](d, "GET", staffRoot+"/sessions/"+session, "", "", 200).Session.Code

	d.active = func(context.Context, publisher.ID) (bool, error) { return false, errors.New("storage is down") }
	d.refused("GET", publicRoot+"/view", "", link.Token, 503, "service_unavailable")
	d.refused("GET", publicRoot+"/device", "", phones[0].Token, 503, "service_unavailable")
	d.refused("POST", publicRoot+"/join", `{"code":"`+code+`"}`, "", 503, "service_unavailable")
	if !strings.Contains(d.logs.String(), `"operation":"GET /api/v1/motion/view","error":"read organisation: storage is down"`) {
		t.Error("an outage was not logged", d.logs)
	}

	d.active = func(_ context.Context, id publisher.ID) (bool, error) { return id != "club", nil }
	d.refused("GET", publicRoot+"/view", "", link.Token, 404, "not_found")
	d.refused("GET", publicRoot+"/device", "", phones[0].Token, 404, "not_found")
	d.active = func(context.Context, publisher.ID) (bool, error) { return true, nil }
	d.refused("GET", publicRoot+"/device", "", phones[1].Token, 404, "not_found")
	d.refused("POST", publicRoot+"/join", `{"code":"`+code+`"}`, "", 404, "not_found")
	if len(d.h.captures.sessions) != 0 {
		t.Error("the recordings of a closed organisation are still in memory")
	}
}

// limited notes how long each part of an answer may take to leave.
type limited struct {
	*httptest.ResponseRecorder
	deadline time.Time
	allowed  []time.Duration
}

func (l *limited) SetWriteDeadline(t time.Time) error { l.deadline = t; return nil }
func (l *limited) Write(p []byte) (int, error) {
	l.allowed = append(l.allowed, time.Until(l.deadline))
	return l.ResponseRecorder.Write(p)
}

// Somebody who asks and then does not read must not hold a place without end.
func TestAnswersHaveToBeRead(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	for _, path := range []string{publicRoot + "/view", publicRoot + "/view/file", staffRoot + "/takes", staffRoot + "/takes/" + take.ID + "/file", publicRoot + "/nothing"} {
		r := httptest.NewRequest("GET", "https://rangle.test"+path, nil)
		r.Header.Set("Authorization", "Bearer "+link.Token)
		w := &limited{ResponseRecorder: httptest.NewRecorder()}
		d.h.ServeHTTP(w, r)
		if len(w.allowed) == 0 || slices.Min(w.allowed) < quick || slices.Max(w.allowed) > 30*time.Second {
			t.Errorf("%s: %d, parts of the answer may take %v", path, w.Code, w.allowed)
		}
		if !w.deadline.IsZero() {
			t.Errorf("%s: the limit stays for the next request on the connection", path)
		}
	}
}

// Database clients answer a cancelled request with errors of their own.
func TestClientsThatLeaveAreNotLoggedAsFailures(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	ctx, cancel := context.WithCancel(context.Background())
	d.active = func(context.Context, publisher.ID) (bool, error) {
		cancel()
		return false, errors.New("rpc error: code = Canceled")
	}
	r := httptest.NewRequestWithContext(ctx, "GET", "https://rangle.test"+publicRoot+"/view", nil)
	r.Header.Set("Authorization", "Bearer "+link.Token)
	d.h.ServeHTTP(httptest.NewRecorder(), r)
	if strings.Contains(d.logs.String(), `"level":"ERROR"`) {
		t.Error(d.logs)
	}
}

func TestDeletingAnOrganisationDeletesItsTakes(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	d.recorded()
	for i := range takesPerRequest {
		if err := d.h.store.Create(context.Background(), fullTake("club", i, d.clock.now(), 30)); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []bool{false, true, true} {
		done, err := d.h.DeleteAccount(context.Background(), "club", "admin")
		if err != nil || done != want {
			t.Fatal("round", i, done, err)
		}
		if len(d.h.captures.sessions) != 0 {
			t.Fatal("a recording goes on")
		}
	}
	d.refused("GET", publicRoot+"/view", "", link.Token, 404, "not_found")
	account := d.h.store.(*MemoryStore).accounts["club"]
	if len(account.takes) != 0 || len(account.tombstones) != takesPerRequest+1 || account.tombstones[take.ID].DeletedBy != "operator:admin" {
		t.Fatalf("%d takes and %d tombstones left", len(account.takes), len(account.tombstones))
	}
	session, _ := d.recorded()
	d.solve(session)
	d.refused("POST", staffRoot+"/takes", takeBody(session, "練習", true, 30), "", 404, "not_found")
}

// brokenCounter answers nobody until it is released, and then with an error.
type brokenCounter struct {
	*MemoryStore
	entered, release chan struct{}
}

func (s brokenCounter) CountOpen(context.Context, publisher.ID, string, string, time.Time) error {
	s.entered <- struct{}{}
	<-s.release
	return errors.New("counter is down")
}

func TestReadingDoesNotDependOnTheCounter(t *testing.T) {
	store := brokenCounter{NewMemoryStore(), make(chan struct{}, 500), make(chan struct{})}
	d := newDesk(t, store, solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	// Many more looks than can wait for the counter, which does not move at all.
	looked := make(chan bool)
	go func() {
		defer close(looked)
		for range 200 {
			if answer, _ := d.send("GET", publicRoot+"/view", "", call{token: link.Token}); answer.StatusCode != 200 {
				t.Error(answer.StatusCode)
			}
		}
	}()
	select {
	case <-looked:
	case <-time.After(10 * time.Second):
		t.Error("looks wait for the counter")
	}
	<-store.entered
	close(store.release)
	if got := d.viewer(take.ID, link.Viewer.ID); got.Opens != 0 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(d.logs.String(), `"motion open not counted"`) || strings.Contains(d.logs.String(), "coach-san") || strings.Contains(d.logs.String(), link.Token) {
		t.Error("the failure is not logged, or the log names the viewer", d.logs)
	}
}

func TestOpensAreCounted(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	get := func(path string) { d.Helper(); ask[none](d, "GET", publicRoot+path, "", link.Token, 200) }
	download := func() { d.send("GET", publicRoot+"/view/file", "", call{token: link.Token}) }
	d.send("HEAD", publicRoot+"/view", "", call{token: link.Token})
	for i, c := range []struct {
		later time.Duration
		look  func()
		opens int64
	}{
		{0, func() {}, 0}, // the address was checked, but nothing was read
		{0, func() { get("/view"); download() }, 1},
		{0, func() { // the page asks every minute for new notes while somebody looks
			for range 30 {
				d.clock.advance(time.Minute)
				get("/view")
			}
		}, 1},
		{time.Minute, func() { download(); get("/view") }, 2}, // the page was loaded again
		{time.Hour, func() { get("/view"); download() }, 3},
		// Somebody who takes only the movement has opened the link as well, and one
		// who takes it again and again shows up in the number.
		{time.Hour, func() {
			for range 5 {
				download()
				d.clock.advance(time.Minute)
			}
		}, 8},
		// So has somebody who reads only the notes.
		{time.Hour, func() { get("/view") }, 9},
		{onePause, func() { get("/view") }, 10},
	} {
		d.clock.advance(c.later)
		c.look()
		got := d.viewer(take.ID, link.Viewer.ID)
		if got.Opens != c.opens || (got.OpenedAt == nil) != (c.opens == 0) {
			t.Fatalf("step %d: %+v, want %d opens", i, got, c.opens)
		}
	}
	if got := d.viewer(take.ID, link.Viewer.ID); !got.OpenedAt.Equal(d.clock.now()) {
		t.Fatalf("opened at %v, want %v", got.OpenedAt, d.clock.now())
	}
}

// Nothing that was seen shortly before the server stops is forgotten.
func TestOpensAreCountedBeforeTheEnd(t *testing.T) {
	store := NewMemoryStore()
	h, err := New(Config{Store: store, Staff: func(*http.Request) (*Staff, error) { return nil, nil }, Active: func(context.Context, publisher.ID) (bool, error) { return true, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, now := context.Background(), time.Now()
	take := fullTake("club", 1, now, 30)
	if err := store.Create(ctx, take); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		token, key := newToken()
		v := linkFor(fmt.Sprint(i), Coach, now, 5)
		v.Key = key
		if _, err := (changing{store}).AddViewer(ctx, "club", take.ID, v, now); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "https://rangle.test"+publicRoot+"/view", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := store.Take(ctx, "club", take.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got.Viewers {
		if v.Opens != 1 {
			t.Errorf("link %s: %d opens", v.ID, v.Opens)
		}
	}
}

// The page says until when somebody can look. That is the end of their own
// access, which may come weeks before the end of the take.
func TestViewersLearnWhenTheirOwnAccessEnds(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(false, 30)
	guardian, coach := d.invite(take.ID, Guardian, 7), d.invite(take.ID, Coach, 14)
	for _, link := range []invitation{guardian, coach} { // the coach may only look while the guardian may
		if got := d.look(link.Token).Viewer.ExpiresAt; !got.Equal(guardian.Viewer.ExpiresAt) {
			t.Errorf("%s is told %v, but the access ends %v", link.Viewer.Role, got, guardian.Viewer.ExpiresAt)
		}
	}
	longer := d.invite(take.ID, Guardian, 90)
	if got := d.look(coach.Token).Viewer.ExpiresAt; !got.Equal(coach.Viewer.ExpiresAt) {
		t.Errorf("the coach is told %v, but the link ends %v", got, coach.Viewer.ExpiresAt)
	}
	if got := d.look(longer.Token); !got.Viewer.ExpiresAt.Equal(take.ExpiresAt) || !got.Take.ExpiresAt.Equal(take.ExpiresAt) {
		t.Errorf("a link for longer than the take is said to work until %v", got.Viewer.ExpiresAt)
	}
}

// One link must not be able to end the written answers of everybody else.
func TestOneLinkCannotUseUpAllNotes(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	greedy, coach := d.invite(take.ID, Athlete, 14), d.invite(take.ID, Coach, 14)
	const note = `{"frame":0,"joint":-1,"text":"x"}`
	for range maxLinkNotes {
		ask[none](d, "POST", publicRoot+"/view/notes", note, greedy.Token, 201)
	}
	d.refused("POST", publicRoot+"/view/notes", note, greedy.Token, 409, "note_limit")
	ask[none](d, "POST", publicRoot+"/view/notes", note, coach.Token, 201)
	ask[none](d, "POST", staffRoot+"/takes/"+take.ID+"/notes", note, "", 201)
}

// A long take is shared again and again. Links that ended must not count, and
// the names of their owners are not kept longer than there is space.
func TestLinksCanBeReplacedForAsLongAsTheTakeLasts(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 180)
	path := staffRoot + "/takes/" + take.ID + "/viewers"
	var first invitation
	for i := range maxViewers {
		link := ask[invitation](d, "POST", path, fmt.Sprintf(`{"name":"person %02d","role":"coach","days":14}`, i), "", 201)
		if i == 0 {
			first = link
		}
		if i%2 == 1 {
			ask[none](d, "DELETE", path+"/"+link.Viewer.ID, "", "", 204)
		}
		d.clock.advance(time.Second)
	}
	d.clock.advance(15 * day)
	link := ask[invitation](d, "POST", path, `{"name":"new person","role":"coach","days":14}`, "", 201)
	d.look(link.Token)
	d.refused("GET", publicRoot+"/view", "", first.Token, 404, "not_found")
	if d.remembers("person 00") || d.remembers(tokenKey(first.Token)) || !d.remembers("person 01") {
		t.Error("the oldest link should be gone, and only that one")
	}
	if got := d.viewer(take.ID, link.Viewer.ID); got.Opens != 1 {
		t.Errorf("%+v", got)
	}
}

func TestStrictRequests(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	take := d.stored(true, 30)
	link := d.invite(take.ID, Coach, 14)
	session, phones := d.recorded()
	d.solve(session)
	routes := map[string]struct{ method, path, token, good string }{
		"open session":  {"POST", staffRoot + "/sessions", "", `{}`},
		"announce":      {"POST", staffRoot + "/sessions/" + session + "/records", "", `{"seconds":8}`},
		"solve":         {"POST", staffRoot + "/sessions/" + session + "/records/1/solve", "", `{"stature_cm":152}`},
		"store":         {"POST", staffRoot + "/takes", "", takeBody(session, "練習1", true, 30)},
		"invite":        {"POST", staffRoot + "/takes/" + take.ID + "/viewers", "", `{"name":"保護者","role":"guardian","days":14}`},
		"staff note":    {"POST", staffRoot + "/takes/" + take.ID + "/notes", "", `{"frame":0,"joint":-1,"text":"x"}`},
		"join":          {"POST", publicRoot + "/join", "", `{"code":"ABCD-2345"}`},
		"device status": {"PUT", publicRoot + "/device/status", phones[0].Token, `{"state":"ready","seen":20,"gravity":true,"clock_ms":4,"message":""}`},
		"viewer note":   {"POST", publicRoot + "/view/notes", link.Token, `{"frame":0,"joint":-1,"text":"x"}`},
	}
	for name, route := range routes {
		t.Run(name, func(t *testing.T) {
			d.T = t
			separator := ","
			if route.good == "{}" {
				separator = ""
			}
			unknown := strings.TrimSuffix(route.good, "}") + separator + `"admin":true}`
			for why, c := range map[string]struct {
				body   string
				call   call
				status int
				code   string
			}{
				"unknown field":     {unknown, call{}, 400, "invalid_request"},
				"two objects":       {route.good + route.good, call{}, 400, "invalid_request"},
				"cut short":         {route.good[:len(route.good)-1], call{}, 400, "invalid_request"},
				"no object":         {`[]`, call{}, 400, "invalid_request"},
				"oversized":         {route.good + strings.Repeat(" ", maxJSON), call{}, 413, "too_large"},
				"form content type": {route.good, call{kind: "application/x-www-form-urlencoded"}, 415, "json_required"},
				"text content type": {route.good, call{kind: "text/plain"}, 415, "json_required"},
				"other site":        {route.good, call{header: map[string]string{"Sec-Fetch-Site": "cross-site"}}, 403, "cross_origin_request"},
				"other origin":      {route.good, call{header: map[string]string{"Origin": "https://other.test"}}, 403, "cross_origin_request"},
			} {
				c.call.token = route.token
				answer, data := d.send(route.method, route.path, c.body, c.call)
				if answer.StatusCode != c.status || !strings.Contains(string(data), `"`+c.code+`"`) {
					t.Errorf("%s: %d %s, want %d %s", why, answer.StatusCode, data, c.status, c.code)
				}
			}
		})
	}
	d.T = t
	for _, c := range []struct{ route, body string }{
		{"announce", `{}`}, {"announce", `{"seconds":null}`}, {"announce", `{"seconds":2.9}`}, {"announce", `{"seconds":12.1}`}, {"announce", `{"seconds":"8"}`},
		{"solve", `{}`}, {"solve", `{"stature_cm":69.9}`}, {"solve", `{"stature_cm":230.1}`},
		{"store", `{}`}, {"store", strings.Replace(routes["store"].good, `"label":"練習1",`, "", 1)}, {"store", strings.Replace(routes["store"].good, `"adult":true,`, "", 1)},
		{"store", strings.Replace(routes["store"].good, `"consent_confirmed":true,`, "", 1)}, {"store", strings.Replace(routes["store"].good, `"days":30`, `"days":0`, 1)},
		{"store", strings.Replace(routes["store"].good, `"days":30`, `"days":181`, 1)}, {"store", strings.Replace(routes["store"].good, `"days":30`, `"days":1.5`, 1)},
		{"invite", `{"name":"x","role":"guardian"}`}, {"invite", `{"name":"x","role":"staff","days":14}`}, {"invite", `{"name":"x","role":"","days":14}`},
		{"invite", `{"name":" ","role":"coach","days":14}`}, {"invite", `{"name":"a\nb","role":"coach","days":14}`}, {"invite", `{"name":"` + strings.Repeat("名", 41) + `","role":"coach","days":14}`},
		{"invite", `{"name":"x","role":"coach","days":0}`}, {"invite", `{"name":"x","role":"coach","days":181}`},
		{"staff note", `{"joint":-1,"text":"x"}`}, {"staff note", `{"frame":0,"text":"x"}`}, {"staff note", `{"frame":0,"joint":-2,"text":"x"}`}, {"staff note", `{"frame":0,"joint":20,"text":"x"}`},
		{"viewer note", `{"frame":0,"joint":-1}`}, {"viewer note", `{"frame":-1,"joint":-1,"text":"x"}`}, {"viewer note", `{"frame":100000,"joint":-1,"text":"x"}`},
		{"viewer note", `{"frame":0,"joint":-1,"text":""}`}, {"viewer note", `{"frame":0,"joint":-1,"text":"` + strings.Repeat("字", 301) + `"}`}, {"viewer note", `{"frame":0,"joint":-1,"text":"a\u0007b"}`},
		{"join", `{}`}, {"device status", `{"seen":20}`}, {"device status", `{"state":"dancing"}`}, {"device status", `{"state":"ready","seen":21}`},
		{"device status", `{"state":"ready","seen":-1}`}, {"device status", `{"state":"ready","clock_ms":-1}`}, {"device status", `{"state":"ready","clock_ms":1e9}`},
	} {
		route := routes[c.route]
		d.refused(route.method, route.path, c.body, route.token, 400, "invalid_request")
	}
	d.refused("POST", staffRoot+"/takes", strings.Replace(routes["store"].good, `"consent_confirmed":true`, `"consent_confirmed":false`, 1), "", 400, "consent_required")
	d.refused("POST", staffRoot+"/takes", strings.Replace(routes["store"].good, `"adult":true`, `"adult":false`, 1), "", 400, "guardian_consent_required")
	if got := d.look(link.Token); len(got.Notes) != 0 || len(got.Audience) != 1 {
		t.Fatal("a refused request left something behind", got)
	}
	// The same routes work when they are used properly; 300 characters are fine.
	// A new session comes last, because it replaces the one the others need.
	for _, name := range []string{"announce", "solve", "store", "invite", "staff note", "device status", "viewer note", "open session"} {
		route := routes[name]
		body := strings.Replace(route.good, `"text":"x"`, `"text":"`+strings.Repeat("字", 300)+`"`, 1)
		if answer, data := d.send(route.method, route.path, body, call{token: route.token, kind: "application/json; charset=utf-8", header: map[string]string{"Sec-Fetch-Site": "same-origin"}}); answer.StatusCode > 201 {
			t.Errorf("%s: %d %s", name, answer.StatusCode, data)
		}
	}
}

func TestServiceNeedsAStoreAnAuthorityAndAnOrganisationCheck(t *testing.T) {
	staff := func(*http.Request) (*Staff, error) { return nil, nil }
	active := func(context.Context, publisher.ID) (bool, error) { return true, nil }
	for name, cfg := range map[string]Config{"nothing": {}, "no store": {Staff: staff, Active: active}, "no authority": {Store: NewMemoryStore(), Active: active}, "no organisations": {Store: NewMemoryStore(), Staff: staff}} {
		if h, err := New(cfg); err == nil || h != nil {
			t.Errorf("%s: started", name)
		}
	}
}

func TestUnknownPathsAndMethods(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	for _, path := range []string{staffRoot, staffRoot + "/", staffRoot + "/unknown", staffRoot + "/takes/", publicRoot + "/", publicRoot + "/view/", publicRoot + "/takes", publicRoot + "/device/records"} {
		d.refused("GET", path, "", "", 404, "not_found")
	}
	for path, allowed := range map[string]string{staffRoot + "/sessions": "POST", staffRoot + "/takes": "POST, GET", staffRoot + "/takes/x": "GET, DELETE",
		publicRoot + "/device": "GET, DELETE", publicRoot + "/view/file": "GET"} {
		answer, data := d.send("PATCH", path, "", call{})
		if answer.StatusCode != 405 || answer.Header.Get("Allow") != allowed || !strings.Contains(string(data), "method_not_allowed") {
			t.Errorf("%s: %d %q %s", path, answer.StatusCode, answer.Header.Get("Allow"), data)
		}
	}
	for _, id := range []string{"x", strings.Repeat("A", 32), strings.Repeat("g", 32), "..%2f..%2fclub"} {
		d.refused("GET", staffRoot+"/takes/"+id, "", "", 404, "not_found")
		d.refused("DELETE", staffRoot+"/takes/"+id, "", "", 404, "not_found")
	}
}

func TestStoringTwiceKeepsOneTake(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	session, _ := d.recorded()
	d.refused("POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 409, "not_solved")
	d.solve(session)
	first := ask[struct{ Take takeView }](d, "POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 201).Take
	d.clock.advance(time.Minute)
	again := ask[struct{ Take takeView }](d, "POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 201).Take
	if !reflect.DeepEqual(again, first) {
		t.Fatal("a repeated request stored another take")
	}
	d.refused("POST", staffRoot+"/takes", takeBody(session, "別の名前", true, 30), "", 409, "already_stored")
	d.refused("POST", staffRoot+"/takes", takeBody(session, "練習1", true, 7), "", 409, "already_stored") // it is kept for 30 days
	d.refused("POST", staffRoot+"/takes", strings.Replace(takeBody(session, "練習1", true, 30), `"record":1`, `"record":2`, 1), "", 404, "not_found")
	page := ask[struct {
		Takes []map[string]any
		Next  *string `json:"next_cursor"`
	}](d, "GET", staffRoot+"/takes", "", "", 200)
	if len(page.Takes) != 1 || page.Next == nil || *page.Next != "" {
		t.Fatal(page)
	}
	for _, absent := range []string{"viewers", "notes", "motion"} {
		if _, ok := page.Takes[0][absent]; ok {
			t.Errorf("the list carries %s", absent)
		}
	}
}

func TestListPages(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	for i := range 45 {
		if err := d.h.store.Create(context.Background(), fullTake("club", i, d.clock.now().Add(time.Duration(i)*time.Second), 30)); err != nil {
			t.Fatal(err)
		}
	}
	type page struct {
		Takes []takeView
		Next  string `json:"next_cursor"`
	}
	var labels []string
	cursor := ""
	for _, want := range []int{20, 20, 5} {
		p := ask[page](d, "GET", staffRoot+"/takes?cursor="+cursor, "", "", 200)
		if len(p.Takes) != want || (p.Next == "") != (want == 5) {
			t.Fatal(len(p.Takes), p.Next)
		}
		for _, take := range p.Takes {
			labels = append(labels, take.Label)
		}
		cursor = p.Next
	}
	for i, label := range labels {
		if label != fmt.Sprintf("label %d", 44-i) {
			t.Fatal("not newest first", labels)
		}
	}
	d.refused("GET", staffRoot+"/takes?cursor=x", "", "", 400, "invalid_cursor")
	foreign := (&Cursor{"other", takeID("session", 1), d.clock.now()}).String()
	d.refused("GET", staffRoot+"/takes?cursor="+foreign, "", "", 400, "invalid_cursor")
}

// The exact names are the contract with two web pages.
func TestShapeOfAnswers(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), solveSample)
	names := func(value any) string {
		keys := []string{}
		for key := range value.(map[string]any) {
			keys = append(keys, key)
		}
		data, _ := json.Marshal(sorted(keys))
		return string(data)
	}
	session, phones := d.recorded()
	d.solve(session)
	s := ask[map[string]any](d, "GET", staffRoot+"/sessions/"+session, "", "", 200)["session"].(map[string]any)
	take := ask[map[string]any](d, "POST", staffRoot+"/takes", takeBody(session, "練習1", true, 30), "", 201)["take"].(map[string]any)
	link := ask[map[string]any](d, "POST", staffRoot+"/takes/"+take["id"].(string)+"/viewers", `{"name":"x","role":"coach","days":14}`, "", 201)
	note := ask[map[string]any](d, "POST", publicRoot+"/view/notes", `{"frame":0,"joint":-1,"text":"x"}`, link["token"].(string), 201)["note"]
	view := ask[map[string]any](d, "GET", publicRoot+"/view", "", link["token"].(string), 200)
	record := s["records"].([]any)[0].(map[string]any)
	for _, c := range []struct {
		what  string
		value any
		want  string
	}{
		{"session", s, `["code","devices","expires_at","id","now","records"]`},
		{"device", s["devices"].([]any)[0], `["age","clock_ms","gravity","index","message","seen","state"]`},
		{"record", record, `["from","number","received","result","to"]`},
		{"result", record["result"], `["motion","report"]`},
		{"take", take, `["adult","bytes","consent_by","created_at","expires_at","id","label","notes","report","seconds","viewers"]`},
		{"viewer", link["viewer"], `["created_at","expires_at","id","name","opened_at","opens","revoked","role"]`},
		{"note", note, `["at","author","frame","id","joint","role","text"]`},
		{"view", view, `["audience","notes","take","viewer"]`},
		{"shared take", view["take"], `["created_at","expires_at","label","report","seconds"]`},
		{"person", view["viewer"], `["expires_at","name","role"]`},
		{"audience", view["audience"].([]any)[0], `["name","role"]`},
		{"signal", ask[map[string]any](d, "GET", publicRoot+"/device", "", phones[0].Token, 200), `["now","record"]`},
	} {
		if got := names(c.value); got != c.want {
			t.Errorf("%s has %s, want %s", c.what, got, c.want)
		}
	}
	if link["viewer"].(map[string]any)["opened_at"] != nil {
		t.Error("a new link was opened already")
	}
}
