package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/serverlimit"
	"github.com/Hosi121/rangle/internal/takes"
)

// dial sends the beginning of a request and leaves the connection open.
func dial(t *testing.T, server *httptest.Server, beginning string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := io.WriteString(c, beginning); err != nil {
		t.Fatal(err)
	}
	return c
}

// echo answers with the body it got.
func echo(patience time.Duration, seen func(*http.Request, []byte, error)) http.Handler {
	return awaitBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		seen(r, data, err)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	}), func(*http.Request) (int64, time.Duration) { return 100, patience })
}

// Whoever announces a body and does not send it gets an answer in time, and does
// not keep the connection either, although they never close it.
func TestBodiesThatDoNotArrive(t *testing.T) {
	server := httptest.NewServer(echo(50*time.Millisecond, func(r *http.Request, _ []byte, _ error) { t.Error("half a request got through", r.Method) }))
	defer server.Close()
	for name, c := range map[string]struct {
		request, status, body string
	}{
		"nothing":               {"POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 20\r\n\r\n", "503", "body_timeout"},
		"a part":                {"POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 20\r\n\r\n0123456789", "503", "body_timeout"},
		"a body for a look":     {"GET / HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\n", "503", "body_timeout"},
		"a body of any length":  {"POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n5\r\n01234\r\n", "503", "body_timeout"},
		"a body that is broken": {"POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\n", "400", "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			connection := dial(t, server, c.request)
			_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
			answer, err := io.ReadAll(connection) // until the server closes
			if err != nil {
				t.Fatalf("the server keeps the connection: %v after %q", err, answer)
			}
			text := string(answer)
			if !strings.HasPrefix(text, "HTTP/1.1 "+c.status) || !strings.HasSuffix(text, "\r\n\r\n{\"error\":\""+c.body+"\"}\n") || !strings.Contains(text, "Cache-Control: no-store") ||
				!strings.Contains(text, "Connection: close") || strings.Contains(text, "Retry-After: 1") != (c.status == "503") {
				t.Errorf("%q", text)
			}
		})
	}
}

func TestBodiesArriveUnchanged(t *testing.T) {
	const patience = 300 * time.Millisecond
	type request struct {
		method, body string
		length       int64
		err          error
	}
	seen := make(chan request, 1)
	server := httptest.NewServer(echo(patience, func(r *http.Request, data []byte, err error) {
		seen <- request{r.Method, string(data), r.ContentLength, err}
	}))
	defer server.Close()
	connection := dial(t, server, "")
	_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
	answers := bufio.NewReader(connection)
	long := strings.Repeat("0123456789", 5000) // much more than is read in advance
	for i, c := range []struct {
		parts []string
		want  request
	}{
		{[]string{"GET / HTTP/1.1\r\nHost: x\r\n\r\n"}, request{"GET", "", 0, nil}},
		{[]string{"POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\n0123456789"}, request{"POST", "0123456789", 10, nil}},
		{[]string{"PUT / HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\n", "01234", "56789"}, request{"PUT", "0123456789", 10, nil}},
		{[]string{"POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n", "3\r\n012\r\n", "2\r\n34\r\n0\r\n\r\n"}, request{"POST", "01234", -1, nil}},
		{[]string{fmt.Sprintf("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", len(long), long)}, request{"POST", long, int64(len(long)), nil}},
		{[]string{fmt.Sprintf("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n%s", long[:100])}, request{"POST", long[:100], 100, nil}},
		{[]string{"DELETE / HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n{}"}, request{"DELETE", "{}", 2, nil}},
	} {
		for part, text := range c.parts {
			if part > 0 {
				time.Sleep(20 * time.Millisecond)
			}
			if _, err := io.WriteString(connection, text); err != nil {
				t.Fatal(i, err)
			}
		}
		// All requests use one connection, so nothing of one may be left for the next.
		answer, err := http.ReadResponse(answers, nil)
		if err != nil {
			t.Fatal(i, err)
		}
		data, err := io.ReadAll(answer.Body)
		if got := <-seen; err != nil || answer.StatusCode != 200 || string(data) != c.want.body || got != c.want {
			t.Fatalf("request %d: %d %v, handler saw %.60v", i, answer.StatusCode, err, got)
		}
	}
}

// The time limit is for the body only. Afterwards a handler may work for longer,
// and it still learns that its client has left.
func TestWorkAfterTheBodyIsNotCutOff(t *testing.T) {
	arrived, left := make(chan struct{}), make(chan error, 1)
	server := httptest.NewServer(awaitBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
			left <- fmt.Errorf("cancelled although the client is there")
			return
		case <-time.After(150 * time.Millisecond):
		}
		close(arrived)
		select {
		case <-r.Context().Done():
			left <- nil
		case <-time.After(5 * time.Second):
			left <- fmt.Errorf("the handler works for a client that left")
		}
	}), func(*http.Request) (int64, time.Duration) { return 100, 50 * time.Millisecond }))
	defer server.Close()
	connection := dial(t, server, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n{}")
	select {
	case <-arrived:
		_ = connection.Close()
	case err := <-left:
		t.Fatal(err)
	}
	if err := <-left; err != nil {
		t.Fatal(err)
	}
}

// phone opens a session, joins it and returns the token of the phone.
func (c *club) phone() string {
	c.Helper()
	var opened struct{ Session struct{ Code string } }
	w := cheerRequest(c.app, "POST", clubMotion+"/sessions", "{}", c.staff, nil)
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &opened) != nil {
		c.Fatal("session", w.Code, w.Body)
	}
	var phone struct{ Token string }
	w = cheerRequest(c.app, "POST", "/api/v1/motion/join", `{"code":"`+opened.Session.Code+`"}`, nil, nil)
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &phone) != nil {
		c.Fatal("join", w.Code, w.Body)
	}
	return phone.Token
}

// Requests that announce a body and never send it must not use up the few places
// for work: not the ones of a link, not the ones of the sign-in, and not the
// ones of a phone.
func TestMissingBodiesHoldNoPlace(t *testing.T) {
	c := newClub(t, nil)
	link, phone := c.invite(), c.phone()
	server := httptest.NewServer(c.app)
	defer server.CloseClientConnections()
	authorized := func(token string) string { return "Authorization: Bearer " + token + "\r\n" }
	for _, c := range []struct{ request, header string }{
		{"GET /api/v1/motion/view", authorized(link)},
		{"GET /api/v1/motion/view/file", authorized(link)},
		{"POST /api/v1/motion/view/notes", authorized(link)},
		{"POST /api/v1/auth/login", ""},
		{"POST /api/v1/publisher-auth/login", ""},
		{"POST /api/v1/motion/join", ""},
		{"GET /api/v1/motion/device", authorized(phone)},
		{"PUT /api/v1/motion/device/status", authorized(phone)},
		{"PUT /api/v1/motion/device/records/1", "Content-Type: application/octet-stream\r\n" + authorized(phone)},
	} {
		for range serverlimit.MaxConcurrentAPIRequests {
			dial(t, server, c.request+" HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n"+c.header+"Content-Length: 20\r\n\r\n")
		}
	}
	for i := range 15 {
		for path, header := range map[string]map[string]string{
			"/api/v1/clips":         nil,
			"/api/v1/motion/view":   bearer(link),
			"/api/v1/motion/device": bearer(phone),
			clubMotion + "/takes":   {"Cookie": c.staff.String()},
		} {
			if answer, body := fetch(t, server.URL+path, header); answer.StatusCode != 200 {
				t.Fatalf("look %d, %s: %d %s", i, path, answer.StatusCode, body)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Only a phone that has joined may take long and send much.
func TestPatienceIsForPhones(t *testing.T) {
	c := newClub(t, nil)
	phone := c.phone()
	var phones *takes.Handler
	for _, closer := range c.app.closers {
		if h, ok := closer.(*takes.Handler); ok {
			phones = h
		}
	}
	for _, c := range []struct {
		method, path, token string
		phones              *takes.Handler
		long                bool
	}{
		{"PUT", "/api/v1/motion/device/records/1", phone, phones, true},
		{"PUT", "/api/v1/motion/device/records/1", phone, nil, false},
		{"PUT", "/api/v1/motion/device/records/1", strings.Repeat("A", 43), phones, false},
		{"PUT", "/api/v1/motion/device/records/1", "", phones, false},
		{"POST", "/api/v1/motion/device/records/1", phone, phones, false},
		{"PUT", "/api/v1/motion/device/status", phone, phones, false},
		{"POST", "/api/v1/auth/login", phone, phones, false},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		r.Header.Set("Authorization", "Bearer "+c.token)
		if size, patience := allowance(r, c.phones); (size > motion.MaxTrackBytes) != c.long || (patience > smallTime) != c.long {
			t.Errorf("%s %s with %.4q: %d bytes in %v", c.method, c.path, c.token, size, patience)
		}
	}
	// A track of the largest size and one that is a byte larger reach the handler
	// as they are, whatever was read in advance.
	for size, want := range map[int]int{motion.MaxTrackBytes: 400, motion.MaxTrackBytes + 1: 413} {
		r := httptest.NewRequest("PUT", "/api/v1/motion/device/records/1", bytes.NewReader(make([]byte, size)))
		r.Header.Set("Authorization", "Bearer "+phone)
		r.Header.Set("Content-Type", "application/octet-stream")
		w := httptest.NewRecorder()
		c.app.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("a track of %d bytes: %d %s, want %d", size, w.Code, w.Body, want)
		}
	}
}
