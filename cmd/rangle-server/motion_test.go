package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/appserver"
	"github.com/Hosi121/rangle/internal/community"
	"github.com/Hosi121/rangle/internal/generation"
	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/motion/motiontest"
	"github.com/Hosi121/rangle/internal/publisher"
	"github.com/Hosi121/rangle/internal/serverlimit"
	"github.com/Hosi121/rangle/internal/takes"
)

const clubMotion = "/api/v1/publishers/club/motion"

func quiet() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

func webFixture(t *testing.T) appserver.Config {
	t.Helper()
	ui := t.TempDir()
	for name, text := range map[string]string{"landing.html": "Product entry", "index.html": "Web app", "capture.html": "Capture", "motion.html": "Replay"} {
		writeFile(t, filepath.Join(ui, name), []byte(text))
	}
	return appserver.Config{UIRoot: ui}
}

func motionApplication(t *testing.T, cfg config) *application {
	t.Helper()
	app, err := newApplication(cfg, quiet())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	return app
}

func requireAnswer(t *testing.T, w *httptest.ResponseRecorder, status int, part string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), part) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s %v, want %d %s", w.Code, w.Body, w.Header(), status, part)
	}
}

func TestMotionRoutesAreUnavailableWithoutTheFlag(t *testing.T) {
	published, _, _ := publishedFixture(t)
	accounts := published
	accounts.CommunityStore = community.NewMemoryStore()
	for name, cfg := range map[string]config{"web only": {Web: webFixture(t)}, "catalog only": published, "with accounts": accounts} {
		app := motionApplication(t, cfg)
		for _, route := range [][2]string{{"GET", clubMotion + "/takes"}, {"POST", clubMotion + "/sessions"}, {"POST", "/api/v1/motion/join"}, {"GET", "/api/v1/motion/device"}, {"GET", "/api/v1/motion/view"}, {"GET", "/api/v1/motion/view/file"}} {
			t.Run(name+" "+route[1], func(t *testing.T) {
				requireAnswer(t, cheerRequest(app, route[0], route[1], "", nil, nil), 503, `{"error":"service_unavailable"}`)
			})
		}
	}
}

func TestMotionFlagsRefuseUnsafeCombinations(t *testing.T) {
	published, _, _ := publishedFixture(t)
	for name, change := range map[string]func(*config){
		"motion without accounts":    func(c *config) { c.Motion = true },
		"demo and motion":            func(c *config) { c.Motion, c.MotionDemo, c.CommunityMemory = true, true, true },
		"demo and memory accounts":   func(c *config) { c.MotionDemo, c.CommunityMemory = true, true },
		"demo and other accounts":    func(c *config) { c.MotionDemo, c.CommunityStore = true, community.NewMemoryStore() },
		"demo and the real database": func(c *config) { c.MotionDemo, c.FirestoreProject, c.SecureCookies = true, "example", true },
		"demo and a store of takes":  func(c *config) { c.MotionDemo, c.TakeStore = true, takes.NewMemoryStore() },
		"demo and generation":        func(c *config) { c.MotionDemo, c.GenerationService = true, &generation.Service{} },
		"motion in the manager": func(c *config) {
			*c = config{GenerationManager: true, GenerationFile: "x", CatalogFile: "x", Motion: true}
		},
		"demo in the manager": func(c *config) {
			*c = config{GenerationManager: true, GenerationFile: "x", CatalogFile: "x", MotionDemo: true}
		},
		"accounts with no directory": func(c *config) { c.Motion, c.CommunityStore = true, struct{ community.Store }{} },
	} {
		cfg := published
		change(&cfg)
		if app, err := newApplication(cfg, quiet()); err == nil || app != nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Measuring with real phones needs what they sent. Nobody else's recordings are
// kept that way.
func TestTrialsAreKeptOnlyByTheDemo(t *testing.T) {
	if err := checkMotion(config{Motion: true, CommunityMemory: true, MotionDemoDir: t.TempDir()}); err == nil {
		t.Error("a server with accounts would keep the coordinates of recordings")
	}
	if _, err := newMotionDemo(http.NewServeMux(), filepath.Join(t.TempDir(), "missing"), nil); err == nil {
		t.Error("a missing directory was accepted")
	}
	dir, at := t.TempDir(), time.Date(2026, 5, 4, 9, 30, 0, 0, time.UTC)
	for _, trial := range []takes.Trial{
		{Record: 1, Stature: 171, Tracks: [][]byte{{1}, {2}}, Motion: []byte{3}, Report: []byte(`{"error_mm":27}`), Finished: at},
		{Record: 2, Stature: 171, Tracks: [][]byte{{1}, {2}}, Err: errors.New("views_disagree"), Finished: at},
	} {
		if err := keepTrial(dir, trial); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if path != dir {
			if info.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s can be read by others", path)
			}
			names = append(names, strings.TrimPrefix(path, dir+"/"))
		}
		return err
	})
	want := []string{"20260504-093000.000-1", "20260504-093000.000-1/phone1.rgk", "20260504-093000.000-1/phone2.rgk", "20260504-093000.000-1/standard-body.rgm", "20260504-093000.000-1/trial.json",
		"20260504-093000.000-2", "20260504-093000.000-2/phone1.rgk", "20260504-093000.000-2/phone2.rgk", "20260504-093000.000-2/trial.json"}
	if err != nil || !slices.Equal(names, want) {
		t.Errorf("kept %q, %v", names, err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, want[8]))
	if !strings.Contains(string(text), `"refused": "views_disagree"`) || !strings.Contains(string(text), `"stature_cm": 171`) {
		t.Errorf("notes of a refused trial: %s", text)
	}
}

func TestMotionDemoIsLoopbackOnly(t *testing.T) {
	err := run(context.Background(), "0.0.0.0:0", config{Web: webFixture(t), MotionDemo: true}, quiet())
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatal("a service without login was opened to the network", err)
	}
}

func TestMotionDemoRunsAloneWithoutCatalogOrLogin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	output := make(logEvents, 32)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, "127.0.0.1:0", config{Web: webFixture(t), MotionDemo: true, SecureCookies: true}, slog.New(slog.NewJSONHandler(output, nil)))
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	var warning, started event
	for _, target := range []*event{&warning, &started} {
		select {
		case line := <-output:
			if err := json.Unmarshal(line, target); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no log")
		}
	}
	if warning.Level != "WARN" || !strings.Contains(warning.Message, "without login") || started.Message != "server started" {
		t.Fatal("the missing login is not announced", warning, started)
	}
	send := func(method, path, body, host string) (int, string, http.Header) {
		t.Helper()
		r, err := http.NewRequest(method, "http://"+started.Address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if host != "" {
			r.Host = host
		}
		answer, err := (&http.Client{Timeout: 5 * time.Second}).Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		data, err := io.ReadAll(answer.Body)
		if err != nil {
			t.Fatal(err)
		}
		return answer.StatusCode, string(data), answer.Header
	}
	const me = `{"available":true,"demo":true,"identity":{"account":{"id":"demo","name":"お試し","kind":"organization"},"staff":{"disabled":false,"id":"demo","role":"administrator","username":"demo"}}}` + "\n"
	if status, body, header := send("GET", "/api/v1/publisher-auth/me", "", ""); status != 200 || body != me || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("identity: %d %s", status, body)
	}
	const sessions = "/api/v1/publishers/demo/motion/sessions"
	status, body, _ := send("POST", sessions, "{}", "")
	var created struct{ Session struct{ Code string } }
	if status != 201 || json.Unmarshal([]byte(body), &created) != nil || len(created.Session.Code) != 8 {
		t.Fatalf("session: %d %s", status, body)
	}
	if status, body, _ := send("POST", "/api/v1/motion/join", `{"code":"`+created.Session.Code+`"}`, ""); status != 201 {
		t.Fatalf("join: %d %s", status, body)
	}
	// A page of another site can lead its own name to this computer.
	for _, host := range []string{"evil.example:80", "192.0.2.7", "demo.tunnel.example"} {
		if status, body, _ := send("POST", sessions, "{}", host); status != 401 {
			t.Fatalf("%s acts as the demo organisation: %d %s", host, status, body)
		}
		if status, body, _ := send("GET", "/api/v1/publisher-auth/me", "", host); status != 200 || !strings.Contains(body, `"identity":null`) {
			t.Fatalf("%s is signed in: %d %s", host, status, body)
		}
	}
	for _, host := range []string{"localhost:4174", "localhost", "[::1]:4174"} {
		if status, _, _ := send("GET", "/api/v1/publishers/demo/motion/takes", "", host); status != 200 {
			t.Fatal(host, status)
		}
	}
	if status, _, _ := send("GET", "/api/v1/publishers/club/motion/takes", "", ""); status != 404 {
		t.Fatal("the demo acts for another organisation", status)
	}
	for path, want := range map[string]string{"/": "Product entry", "/demo/capture.html": "Capture", "/demo/motion.html": "Replay", "/healthz": "ok\n"} {
		if status, body, _ := send("GET", path, "", ""); status != 200 || body != want {
			t.Fatal(path, status, body)
		}
	}
}

// The whole way over real connections: two phones, the solver, a link, the end.
func TestMotionDemoFromRecordingToReplay(t *testing.T) {
	server := httptest.NewServer(motionApplication(t, config{Web: webFixture(t), MotionDemo: true}))
	defer server.Close()
	try := func(method, path, token, body string) (int, []byte) {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(body, "RANGLEK1") {
			r.Header.Set("Content-Type", "application/octet-stream")
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		answer, err := (&http.Client{Timeout: time.Minute}).Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		data, err := io.ReadAll(answer.Body)
		if err != nil {
			t.Fatal(err)
		}
		return answer.StatusCode, data
	}
	send := func(method, path, token, body string, want int, target any) []byte {
		t.Helper()
		status, data := try(method, path, token, body)
		if status != want {
			t.Fatalf("%s %s: %d %s", method, path, status, data)
		}
		if target != nil && json.Unmarshal(data, target) != nil {
			t.Fatalf("%s %s: %s", method, path, data)
		}
		return data
	}
	const root, phone, viewer = "/api/v1/publishers/demo/motion", "/api/v1/motion/device", "/api/v1/motion/view"
	var opened struct{ Session struct{ ID, Code string } }
	send("POST", root+"/sessions", "", "{}", 201, &opened)
	session := root + "/sessions/" + opened.Session.ID
	var announced struct{ Record struct{ From, To float64 } }
	phones := make([]struct{ Token string }, 2)
	for i := range phones {
		send("POST", "/api/v1/motion/join", "", `{"code":"`+opened.Session.Code+`"}`, 201, &phones[i])
		send("PUT", phone+"/status", phones[i].Token, `{"state":"ready","seen":20,"gravity":true,"clock_ms":15,"message":""}`, 200, nil)
	}
	send("POST", session+"/records", "", `{"seconds":3}`, 201, &announced)
	athlete := motiontest.NewAthlete(motiontest.Run, 1.6, 2)
	for i, track := range motiontest.Film(athlete, motiontest.Place([]float64{20, 105}, 3.8, 2), 3, motiontest.Typical, 2) {
		for f := range track.Frames {
			track.Frames[f].Time += announced.Record.From
		}
		data, err := track.AppendBinary(nil)
		if err != nil {
			t.Fatal(err)
		}
		send("PUT", phone+"/records/1", phones[i].Token, string(data), 204, nil)
		send("DELETE", phone, phones[i].Token, "", 204, nil)
	}
	var solved struct {
		Record struct{ Result struct{ Motion []byte } }
	}
	// On a slow machine the answer is "busy" at first, and pages ask again.
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if status, _ := try("POST", session+"/records/1/solve", "", `{"stature_cm":160}`); status != 503 {
			break
		}
	}
	send("POST", session+"/records/1/solve", "", `{"stature_cm":160}`, 200, &solved)
	var stored struct{ Take struct{ ID string } }
	send("POST", root+"/takes", "", `{"session":"`+opened.Session.ID+`","record":1,"label":"走る","adult":true,"consent_by":"self","consent_confirmed":true}`, 201, &stored)
	take := root + "/takes/" + stored.Take.ID
	var link struct{ Token string }
	send("POST", take+"/viewers", "", `{"name":"指導者","role":"coach","days":7}`, 201, &link)
	if seen := send("GET", viewer, link.Token, "", 200, nil); !bytes.Contains(seen, []byte(`"label":"走る"`)) {
		t.Fatalf("%s", seen)
	}
	file := send("GET", viewer+"/file", link.Token, "", 200, nil)
	if m, err := motion.ParseCompact(file); err != nil || !m.Standard || m.Cameras != 2 || !bytes.Equal(file, solved.Record.Result.Motion) {
		t.Fatal("the shared movement cannot be replayed", err)
	}
	send("DELETE", take, "", "", 204, nil)
	send("GET", viewer, link.Token, "", 404, nil)
	send("GET", viewer+"/file", link.Token, "", 404, nil)
}

// club is an application with one organisation, its administrator signed in, and
// one stored take.
type club struct {
	*testing.T
	app      *application
	accounts *publisherLifecycleStore
	takes    *takes.MemoryStore
	operator *http.Cookie
	staff    *http.Cookie
	take     string
}

func newClub(t *testing.T, service *generation.Service) *club {
	t.Helper()
	return newClubWith(t, func(_ *club, cfg *config) { cfg.GenerationService = service })
}

func newClubWith(t *testing.T, change func(*club, *config)) *club {
	t.Helper()
	ctx := context.Background()
	c := &club{T: t, accounts: &publisherLifecycleStore{MemoryStore: community.NewMemoryStore()}, takes: takes.NewMemoryStore(), take: strings.Repeat("a", 32)}
	operator, err := community.NewAdministrator("a long operator password 2026")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.accounts.CreateAccount(ctx, operator); err != nil {
		t.Fatal(err)
	}
	cfg, _, _ := publishedFixture(t)
	cfg.CommunityStore, cfg.TakeStore, cfg.Motion = c.accounts, c.takes, true
	change(c, &cfg)
	c.app = motionApplication(t, cfg)
	c.operator = c.login("/api/v1/auth/login", `{"username":"admin","password":"a long operator password 2026"}`)
	requireAnswer(t, cheerRequest(c.app, "POST", "/api/v1/operations/publishers", `{"id":"club","name":"Club","kind":"organization","staff_username":"manager","staff_password":"a long staff password 2026"}`, c.operator, nil), 201, `"club"`)
	c.staff = c.login("/api/v1/publisher-auth/login", `{"account_id":"club","username":"manager","password":"a long staff password 2026"}`)
	now := time.Now().UTC()
	if err := c.takes.Create(ctx, &takes.Take{ID: c.take, Account: "club", Label: "練習1", Adult: true, CreatedAt: now, ExpiresAt: now.Add(time.Hour), Frames: 90, Report: []byte(`{}`),
		Motion: []byte("movement"), Viewers: map[string]takes.Viewer{}, Notes: map[string]takes.Note{}}); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *club) login(path, body string) *http.Cookie {
	c.Helper()
	answer := cheerRequest(c.app, "POST", path, body, nil, nil).Result()
	defer answer.Body.Close()
	if answer.StatusCode != 200 || len(answer.Cookies()) != 1 {
		c.Fatal("login", answer.StatusCode)
	}
	return answer.Cookies()[0]
}

func (c *club) invite() string {
	c.Helper()
	w := cheerRequest(c.app, "POST", clubMotion+"/takes/"+c.take+"/viewers", `{"name":"Coach","role":"coach","days":14}`, c.staff, nil)
	var link struct{ Token string }
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &link) != nil || link.Token == "" {
		c.Fatal("invite", w.Code, w.Body)
	}
	return link.Token
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func TestMotionFollowsCurrentStaffAndOrganisation(t *testing.T) {
	c := newClub(t, nil)
	list := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		return cheerRequest(c.app, "GET", clubMotion+"/takes", "", cookie, map[string]string{"X-Rangle-Owner": "admin", "X-Admin": "true"})
	}
	requireAnswer(t, list(nil), 401, "not_authenticated")
	requireAnswer(t, list(c.operator), 401, "not_authenticated")
	requireAnswer(t, list(cheerMember(t, c.app)), 401, "not_authenticated")
	requireAnswer(t, list(c.staff), 200, "練習1")
	requireAnswer(t, cheerRequest(c.app, "GET", "/api/v1/publishers/other/motion/takes", "", c.staff, nil), 404, "not_found")

	// An editor may do the same as an administrator, until the account is closed.
	requireAnswer(t, cheerRequest(c.app, "POST", "/api/v1/publishers/club/staff", `{"username":"editor","password":"a long staff password 2026","role":"editor"}`, c.staff, nil), 201, "editor")
	editor := c.login("/api/v1/publisher-auth/login", `{"account_id":"club","username":"editor","password":"a long staff password 2026"}`)
	requireAnswer(t, list(editor), 200, "練習1")
	requireAnswer(t, cheerRequest(c.app, "POST", clubMotion+"/sessions", "{}", editor, nil), 201, `"code"`)
	record, err := c.accounts.StaffByUsername(context.Background(), "club", "editor")
	if err != nil {
		t.Fatal(err)
	}
	requireAnswer(t, cheerRequest(c.app, "PUT", "/api/v1/publishers/club/staff/"+string(record.Staff.ID), `{"role":"editor","disabled":true}`, c.staff, nil), 200, "disabled")
	requireAnswer(t, list(editor), 401, "not_authenticated")

	token := c.invite()
	view := func() *httptest.ResponseRecorder {
		return cheerRequest(c.app, "GET", "/api/v1/motion/view", "", nil, bearer(token))
	}
	requireAnswer(t, view(), 200, "練習1")
	for _, status := range []publisher.Status{publisher.Suspended, publisher.Deleting, publisher.Deleted} {
		c.accounts.status = status
		requireAnswer(t, view(), 404, "not_found")
		requireAnswer(t, list(c.staff), 401, "not_authenticated")
	}
	c.accounts.status = ""
	requireAnswer(t, view(), 200, "練習1")
}

// interrupted loses the connection to the store of takes after some calls.
type interrupted struct {
	*takes.MemoryStore
	calls, failing int
}

func (s *interrupted) CloseAccount(ctx context.Context, account publisher.ID, actor string, now time.Time, limit int) (bool, error) {
	s.calls++
	if s.calls <= s.failing {
		_, _ = s.MemoryStore.CloseAccount(ctx, account, actor, now, 1)
		return false, errors.New("connection lost")
	}
	return s.MemoryStore.CloseAccount(ctx, account, actor, now, limit)
}

func TestDeletingAnOrganisationResumesWithItsTakes(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	store := &interrupted{MemoryStore: takes.NewMemoryStore(), failing: 1}
	for _, account := range []publisher.ID{"club", "other"} {
		for i := range 45 {
			if err := store.Create(ctx, &takes.Take{ID: fmt.Sprintf("%032x", i), Account: account, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	service, err := takes.New(takes.Config{Store: store, Staff: demoStaff, Active: demoActive, Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	accounts := community.NewMemoryStore()
	operator, err := community.NewAdministrator("a long operator password 2026")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.CreateAccount(ctx, operator); err != nil {
		t.Fatal(err)
	}
	app := cheerApplication(t, accounts, nil)
	login := cheerRequest(app, "POST", "/api/v1/auth/login", `{"username":"admin","password":"a long operator password 2026"}`, nil, nil).Result()
	defer login.Body.Close()
	requireAnswer(t, cheerRequest(app, "POST", "/api/v1/operations/publishers", `{"id":"club","name":"Club","kind":"organization","staff_username":"manager","staff_password":"a long staff password 2026"}`, login.Cookies()[0], nil), 201, "club")

	manager := &cleanupManagerStub{complete: true}
	h := publisherDeletionHandler(accounts, withTakesCleanup(manager, service), func(*http.Request) (string, error) { return "admin", nil }, nil)
	const path = "/api/v1/operations/publishers/club/deletion"
	left := func(account publisher.ID) int {
		page, next, err := store.Takes(ctx, account, nil, 100, now)
		if err != nil || next != nil {
			t.Fatal(err)
		}
		return len(page)
	}
	requireStatus := func(want publisher.Status) {
		t.Helper()
		if a, err := accounts.Publisher(ctx, "club"); err != nil || a.Status != want {
			t.Fatal("organisation is", a.Status, err)
		}
	}
	// The connection is lost in the middle: links are dead, nothing is finished.
	requireAnswer(t, cheerRequest(h, "DELETE", path, `{"confirmation":"club"}`, nil, nil), 503, "deletion_pending")
	requireStatus(publisher.Deleting)
	if left("club") != 44 || manager.calls != 0 {
		t.Fatal("takes left", left("club"), "media calls", manager.calls)
	}
	// The next look at the progress continues, in parts and with a stage that the
	// management page knows.
	requireAnswer(t, cheerRequest(h, "GET", path, "", nil, nil), 200, `{"prefix":0,"prefix_total":0,"stage":"objects","state":"deleting"}`)
	requireStatus(publisher.Deleting)
	if left("club") != 4 || manager.calls != 0 {
		t.Fatal("takes left", left("club"), "media calls", manager.calls)
	}
	requireAnswer(t, cheerRequest(h, "GET", path, "", nil, nil), 200, `"state":"deleted"`)
	requireStatus(publisher.Deleted)
	if left("club") != 0 || left("other") != 45 || manager.calls != 1 {
		t.Fatal("takes left", left("club"), left("other"), "media calls", manager.calls)
	}
	requireAnswer(t, cheerRequest(h, "GET", path, "", nil, nil), 200, `"stage":"complete"`)
}

// idleGeneration is a generation service for an organisation without any jobs.
func idleGeneration() *generation.Service {
	settings := generation.Config{
		Project: "comin-up", ProjectNumber: "113704194486", Database: "rangle-stg-generation",
		Image:          "asia-northeast1-docker.pkg.dev/comin-up/rangle-stg/trainer@sha256:" + strings.Repeat("a", 64),
		ServiceAccount: "rangle-stg-trainer@comin-up.iam.gserviceaccount.com", OutputBucket: "rangle-stg-media", MediaOrigin: "https://media.rangle.test",
		Deadline: time.Date(2026, 11, 14, 15, 0, 0, 0, time.UTC), Attempts: 10,
		Presets: []generation.Preset{{ID: "reviewed", Title: "Reviewed sample", Sport: "basketball", Description: "Reviewed input", InputURI: "gs://inputs/datasets/sample.npz", InputSHA256: strings.Repeat("b", 64), PreviewURL: "https://media.rangle.test/preview.webm", Source: "https://source.rangle.test/sample", License: "CC BY 4.0"}},
	}
	return &generation.Service{Config: settings, Provider: struct{ generation.Provider }{}, Cleanup: struct{ generation.AssetCleanup }{},
		Store: &emptyLedger{state: generation.PublisherLifecycle{Account: "club", State: publisher.Active}}}
}

func TestOrganisationDeletionReachesTakesThroughTheRoutes(t *testing.T) {
	c := newClub(t, idleGeneration())
	token := c.invite()
	const path = "/api/v1/operations/publishers/club/deletion"
	requireAnswer(t, cheerRequest(c.app, "DELETE", path, `{"confirmation":"club"}`, c.staff, nil), 401, "not_authenticated")
	requireAnswer(t, cheerRequest(c.app, "GET", "/api/v1/motion/view", "", nil, bearer(token)), 200, "練習1")
	requireAnswer(t, cheerRequest(c.app, "DELETE", path, `{"confirmation":"club"}`, c.operator, nil), 200, `"state":"deleting"`)
	requireAnswer(t, cheerRequest(c.app, "GET", "/api/v1/motion/view", "", nil, bearer(token)), 404, "not_found")
	if _, err := c.takes.Take(context.Background(), "club", c.take, time.Now()); !errors.Is(err, takes.ErrNotFound) {
		t.Fatal("the take outlived its organisation", err)
	}
}

// withoutClips is how the pilot runs: accounts and motion, nothing else.
func withoutClips(t *testing.T) func(*club, *config) {
	return func(_ *club, cfg *config) { cfg.CatalogFile, cfg.AssetRoot, cfg.Web = "", "", webFixture(t) }
}

// A server that generates nothing still has takes, and an organisation that is
// deleted there must not leave them behind.
func TestOrganisationDeletionWithoutGeneration(t *testing.T) {
	const path = "/api/v1/operations/publishers/club/deletion"
	ctx := context.Background()
	for name, change := range map[string]func(*club, *config){"with clips": func(*club, *config) {}, "without clips": withoutClips(t)} {
		t.Run(name, func(t *testing.T) {
			c := newClubWith(t, change)
			token, now := c.invite(), time.Now().UTC()
			for i := range 45 { // more than one request deletes
				if err := c.takes.Create(ctx, &takes.Take{ID: fmt.Sprintf("%032x", i), Account: "club", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
					t.Fatal(err)
				}
			}
			view := func() *httptest.ResponseRecorder {
				return cheerRequest(c.app, "GET", "/api/v1/motion/view", "", nil, bearer(token))
			}
			requireAnswer(t, cheerRequest(c.app, "GET", path, "", c.operator, nil), 200, `{"requested":false,"state":"active"}`)
			requireAnswer(t, cheerRequest(c.app, "DELETE", path, `{"confirmation":"club"}`, c.staff, nil), 401, "not_authenticated")
			requireAnswer(t, cheerRequest(c.app, "DELETE", path, `{"confirmation":"other"}`, c.operator, nil), 400, "confirmation_required")
			requireAnswer(t, cheerRequest(c.app, "DELETE", path, `{"confirmation":"club"}`, c.operator, map[string]string{"Origin": "https://other.test"}), 403, "")
			requireAnswer(t, view(), 200, "練習1")

			requireAnswer(t, cheerRequest(c.app, "DELETE", path, `{"confirmation":"club"}`, c.operator, nil), 200, `{"prefix":0,"prefix_total":0,"stage":"objects","state":"deleting"}`)
			requireAnswer(t, view(), 404, "not_found")
			requireAnswer(t, cheerRequest(c.app, "GET", clubMotion+"/takes", "", c.staff, nil), 401, "not_authenticated")
			for range 2 {
				requireAnswer(t, cheerRequest(c.app, "GET", path, "", c.operator, nil), 200, `{"prefix":0,"prefix_total":0,"stage":"complete","state":"deleted"}`)
			}
			if page, _, err := c.takes.Takes(ctx, "club", nil, 100, now); err != nil || len(page) != 0 {
				t.Fatal("takes left", len(page), err)
			}
			if a, err := c.accounts.Publisher(ctx, "club"); err != nil || a.Status != publisher.Deleted {
				t.Fatal("organisation is", a.Status, err)
			}
		})
	}
	// A server that has neither cannot know what an organisation left elsewhere.
	accounts, _, _ := publishedFixture(t)
	accounts.CommunityStore = community.NewMemoryStore()
	if w := cheerRequest(motionApplication(t, accounts), "GET", path, "", nil, nil); w.Code != 404 {
		t.Fatal("deletion without motion and generation", w.Code, w.Body)
	}
}

// pilotArguments are what the Terraform module of the pilot starts the server
// with. Its own tests can only compare them with other text.
func pilotArguments(t *testing.T) []string {
	t.Helper()
	module, err := os.ReadFile("../../infra/gcp/modules/motion/main.tf")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(module), "args = [")
	list, _, found := strings.Cut(rest, "]")
	if !found {
		t.Fatal("the module names no arguments")
	}
	list = strings.NewReplacer("${var.project_id}", "demo-pilot", "${google_firestore_database.motion.name}", "rangle-motion").Replace(list)
	var args []string
	for _, word := range strings.Split(list, ",") {
		if word = strings.TrimSpace(word); word == "" {
			continue
		}
		value, err := strconv.Unquote(word)
		if err != nil || strings.Contains(value, "${") {
			t.Fatalf("argument %s: %v", word, err)
		}
		args = append(args, value)
	}
	return args
}

func TestServerStartsWithTheArgumentsOfThePilot(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Setenv("FIRESTORE_EMULATOR_HOST", "127.0.0.1:1") // nothing below asks the database
	}
	address, cfg, err := readFlags(flag.NewFlagSet("rangle-server", flag.ContinueOnError), pilotArguments(t))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Web.UIRoot != "/app/web" || cfg.PrivateSceneRoot != "" || cfg.FirestoreProject != "demo-pilot" || cfg.FirestoreDatabase != "rangle-motion" || !cfg.SecureCookies || !cfg.Motion {
		t.Fatalf("%+v", cfg)
	}
	cfg.Web = webFixture(t)
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	output, done := make(logEvents, 32), make(chan error, 1)
	go func() {
		done <- run(ctx, net.JoinHostPort(host, "0"), cfg, slog.New(slog.NewJSONHandler(output, nil)))
	}()
	var started event
	select {
	case line := <-output:
		if err := json.Unmarshal(line, &started); err != nil || started.Message != "server started" {
			t.Fatal(string(line), err)
		}
	case err := <-done:
		t.Fatal("the server ended", err)
	}
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	_, port, err := net.SplitHostPort(started.Address)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/healthz": "ok\n", "/demo/capture.html": "Capture", "/demo/motion.html": "Replay",
		"/api/v1/publisher-auth/me": `{"available":true,"identity":null}` + "\n",
	} {
		if answer, body := fetch(t, "http://127.0.0.1:"+port+path, nil); answer.StatusCode != 200 || string(body) != want {
			t.Errorf("%s: %d %s", path, answer.StatusCode, body)
		}
	}
	if answer, body := fetch(t, "http://127.0.0.1:"+port+"/api/v1/motion/device", nil); answer.StatusCode != 404 || string(body) != "{\"error\":\"not_found\"}\n" {
		t.Errorf("the feature is off: %d %s", answer.StatusCode, body)
	}
}

// stuckCounter never finishes counting until it is released.
type stuckCounter struct {
	*takes.MemoryStore
	release chan struct{}
}

func (s stuckCounter) CountOpen(context.Context, publisher.ID, string, string, time.Time) error {
	<-s.release
	return errors.New("counter is down")
}

// People who look at a take are gone after a moment. Counting them must not keep
// their places or their connections from others.
func TestCountingLooksHoldsNoPlace(t *testing.T) {
	release := make(chan struct{})
	c := newClubWith(t, func(c *club, cfg *config) { cfg.TakeStore = stuckCounter{c.takes, release} })
	t.Cleanup(func() { close(release) })
	token := c.invite()
	server := httptest.NewServer(c.app)
	defer server.Close()
	began := time.Now()
	for i := range 3 * serverlimit.MaxConcurrentAPIRequests {
		for path, header := range map[string]map[string]string{"/api/v1/motion/view": bearer(token), "/api/v1/clips": nil} {
			if answer, body := fetch(t, server.URL+path, header); answer.StatusCode != 200 {
				t.Fatalf("look %d, %s: %d %s", i, path, answer.StatusCode, body)
			}
		}
	}
	if spent := time.Since(began); spent > 5*time.Second { // it takes a few milliseconds
		t.Fatal("looks wait for the counter", spent)
	}
}

// emptyLedger is a generation store of an organisation without any jobs.
type emptyLedger struct {
	generation.Store
	state generation.PublisherLifecycle
}

func (l *emptyLedger) PublisherLifecycle(context.Context, publisher.ID) (generation.PublisherLifecycle, error) {
	return l.state, nil
}
func (l *emptyLedger) BeginPublisherCleanup(_ context.Context, account publisher.ID, request, actor string, now time.Time) (generation.PublisherLifecycle, error) {
	l.state = generation.PublisherLifecycle{Account: account, State: publisher.Deleting, RequestID: request, Stage: "jobs", StartedBy: actor, UpdatedAt: now, Revision: 1}
	return l.state, nil
}
func (l *emptyLedger) AdvancePublisherCleanup(_ context.Context, _, next generation.PublisherLifecycle) error {
	l.state = next
	return nil
}

// Accounts and takes share one database. Takes that were stored while the
// feature was on must go with their organisation while it is off.
func TestMotionAndAccountsInOneDatabase(t *testing.T) {
	endpoint := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if endpoint == "" {
		t.Skip("set FIRESTORE_EMULATOR_HOST to a loopback emulator")
	}
	if !strings.HasPrefix(endpoint, "127.0.0.1:") {
		t.Fatal("integration tests require a loopback emulator")
	}
	ctx := context.Background()
	project := fmt.Sprintf("demo-motion-app-%x", time.Now().UnixNano())
	accounts, err := community.NewFirestoreStore(ctx, project, "community")
	if err != nil {
		t.Fatal(err)
	}
	defer accounts.Close()
	operator, err := community.NewAdministrator("a long operator password 2026")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.CreateAccount(ctx, operator); err != nil {
		t.Fatal(err)
	}
	store, err := takes.NewFirestoreStore(ctx, project, "community")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg, _, _ := publishedFixture(t)
	cfg.FirestoreProject, cfg.FirestoreDatabase, cfg.SecureCookies, cfg.Motion, cfg.GenerationService = project, "community", true, true, idleGeneration()
	c := &club{T: t, app: motionApplication(t, cfg), take: strings.Repeat("a", 32)}
	c.operator = c.login("/api/v1/auth/login", `{"username":"admin","password":"a long operator password 2026"}`)
	requireAnswer(t, cheerRequest(c.app, "POST", "/api/v1/operations/publishers", `{"id":"club","name":"Club","kind":"organization","staff_username":"manager","staff_password":"a long staff password 2026"}`, c.operator, nil), 201, "club")
	c.staff = c.login("/api/v1/publisher-auth/login", `{"account_id":"club","username":"manager","password":"a long staff password 2026"}`)
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := store.Create(ctx, &takes.Take{ID: c.take, Account: "club", Label: "練習1", Adult: true, CreatedAt: now, ExpiresAt: now.Add(time.Hour), Frames: 90, Report: []byte(`{}`),
		Motion: []byte("movement"), Viewers: map[string]takes.Viewer{}, Notes: map[string]takes.Note{}}); err != nil {
		t.Fatal(err)
	}
	token := c.invite()
	requireAnswer(t, cheerRequest(c.app, "POST", "/api/v1/motion/view/notes", `{"frame":3,"joint":4,"text":"肘を高く"}`, nil, bearer(token)), 201, "肘を高く")
	requireAnswer(t, cheerRequest(c.app, "GET", "/api/v1/motion/view", "", nil, bearer(token)), 200, "肘を高く")
	requireAnswer(t, cheerRequest(c.app, "GET", clubMotion+"/takes/"+c.take, "", c.staff, nil), 200, `"opens":1`)

	cfg.Motion = false
	off := motionApplication(t, cfg)
	requireAnswer(t, cheerRequest(off, "GET", "/api/v1/motion/view", "", nil, bearer(token)), 503, "service_unavailable")
	requireAnswer(t, cheerRequest(off, "DELETE", "/api/v1/operations/publishers/club/deletion", `{"confirmation":"club"}`, c.operator, nil), 200, `"state":"deleting"`)
	requireAnswer(t, cheerRequest(c.app, "GET", "/api/v1/motion/view", "", nil, bearer(token)), 404, "not_found")
	if _, err := store.Take(ctx, "club", c.take, now); !errors.Is(err, takes.ErrNotFound) {
		t.Fatal("a take outlived its organisation", err)
	}
}

// slowDirectory lets a test hold requests that look up an organisation.
type slowDirectory struct {
	*community.MemoryStore
	mu      sync.Mutex
	entered chan struct{}
}

func (s *slowDirectory) hold(entered chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entered = entered
}
func (s *slowDirectory) Publisher(ctx context.Context, id publisher.ID) (publisher.Account, error) {
	s.mu.Lock()
	entered := s.entered
	s.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
		<-ctx.Done()
		return publisher.Account{}, ctx.Err()
	}
	return s.MemoryStore.Publisher(ctx, id)
}

func TestPhonesAndPeopleCannotStarveEachOther(t *testing.T) {
	directory := &slowDirectory{MemoryStore: community.NewMemoryStore()}
	cfg, _, _ := publishedFixture(t)
	cfg.CommunityStore, cfg.Motion = directory, true
	app := motionApplication(t, cfg)
	account, record := publisher.Account{ID: "club", Name: "Club", Kind: "organization", Status: publisher.Active}, community.StaffRecord{
		Staff: publisher.StaffAccount{ID: "staff-1", PublisherAccountID: "club", Username: "manager", Role: publisher.Administrator}, Salt: make([]byte, 16), Hash: make([]byte, 32), HashVersion: 1, Version: 1}
	if err := directory.ProvisionPublisher(context.Background(), account, record); err != nil {
		t.Fatal(err)
	}
	cookie := strings.Repeat("A", 43)
	key := sha256.Sum256([]byte(cookie))
	if err := directory.PutStaffSession(context.Background(), hex.EncodeToString(key[:]), community.StaffSession{Principal: publisher.StaffPrincipal{PublisherAccountID: "club", StaffAccountID: "staff-1"}, Version: 1, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	staff := &http.Cookie{Name: "rangle_staff_session", Value: cookie}
	var created struct{ Session struct{ Code string } }
	w := cheerRequest(app, "POST", clubMotion+"/sessions", "{}", staff, nil)
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &created) != nil {
		t.Fatal(w.Code, w.Body)
	}
	var phone struct{ Token string }
	w = cheerRequest(app, "POST", "/api/v1/motion/join", `{"code":"`+created.Session.Code+`"}`, nil, nil)
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &phone) != nil {
		t.Fatal(w.Code, w.Body)
	}
	fill := func(path string, cookie *http.Cookie, header map[string]string) (release func()) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		entered := make(chan struct{}, serverlimit.MaxConcurrentAPIRequests)
		directory.hold(entered)
		var held sync.WaitGroup
		for range serverlimit.MaxConcurrentAPIRequests {
			r := httptest.NewRequestWithContext(ctx, "GET", "https://rangle.test"+path, nil)
			for name, value := range header {
				r.Header.Set(name, value)
			}
			if cookie != nil {
				r.AddCookie(cookie)
			}
			held.Go(func() { app.ServeHTTP(httptest.NewRecorder(), r) })
		}
		for range serverlimit.MaxConcurrentAPIRequests {
			<-entered
		}
		directory.hold(nil)
		requireAnswer(t, cheerRequest(app, "GET", path, "", cookie, header), 503, "api_overloaded")
		return func() { cancel(); held.Wait() }
	}
	release := fill("/api/v1/motion/device", nil, bearer(phone.Token))
	if w := cheerRequest(app, "GET", "/api/v1/clips", "", nil, nil); w.Code != 200 {
		t.Fatal("phones block the feed", w.Code)
	}
	requireAnswer(t, cheerRequest(app, "GET", clubMotion+"/takes", "", staff, nil), 200, `"takes":[]`)
	release()
	release = fill(clubMotion+"/takes", staff, nil)
	requireAnswer(t, cheerRequest(app, "GET", "/api/v1/motion/device", "", nil, bearer(phone.Token)), 200, `"record":null`)
	requireAnswer(t, cheerRequest(app, "PUT", "/api/v1/motion/device/status", `{"state":"ready"}`, nil, bearer(phone.Token)), 200, `"record":null`)
	release()
	requireAnswer(t, cheerRequest(app, "GET", clubMotion+"/takes", "", staff, nil), 200, `"takes":[]`)
}

func TestMotionLogsNoSecrets(t *testing.T) {
	var output bytes.Buffer
	cfg := config{Web: webFixture(t), MotionDemo: true}
	app, err := newApplication(cfg, slog.New(slog.NewJSONHandler(&output, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if strings.Count(output.String(), `"level":"WARN"`) != 1 || strings.Contains(output.String(), "お試し") {
		t.Fatal(output.String())
	}
}
