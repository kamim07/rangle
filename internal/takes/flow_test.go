package takes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
)

// TestRecordShareAnswerDelete is the whole life of one recording with the real
// solver: three phones, a minor, a guardian, a coach, notes, and the end.
func TestRecordShareAnswerDelete(t *testing.T) {
	d := newDesk(t, NewMemoryStore(), motion.Solve)
	s := d.openSession()
	if len(s.Code) != codeLength || strings.Trim(s.Code, codeAlphabet) != "" || len(s.Devices) != 0 || len(s.Records) != 0 || s.Now != 0 || !s.ExpiresAt.Equal(d.clock.now().Add(time.Hour)) {
		t.Fatalf("new session %+v", s)
	}
	var phones []joined
	for i := range 3 {
		d.clock.advance(time.Second)
		phone := d.join(s.Code[:4] + "-" + s.Code[4:])
		if phone.Index != i || !phone.ExpiresAt.Equal(s.ExpiresAt) || len(phone.Token) != 43 {
			t.Fatalf("phone %+v", phone)
		}
		phones = append(phones, phone)
	}
	idle := ask[signal](d, "PUT", publicRoot+"/device/status", `{"state":"ready","seen":19,"gravity":true,"clock_ms":12.5,"message":""}`, phones[1].Token, 200)
	if idle.Now != 3 || idle.Record != nil {
		t.Fatalf("idle phone hears %+v", idle)
	}
	d.clock.advance(500 * time.Millisecond)
	record := d.announce(s.ID, 3)
	if record.Number != 1 || record.From != 7.5 || record.To != 10.5 || len(record.Received) != 0 || record.Result != nil {
		t.Fatalf("announcement %+v", record)
	}
	d.clock.advance(time.Second)
	for _, phone := range phones {
		heard := ask[signal](d, "GET", publicRoot+"/device", "", phone.Token, 200)
		if heard.Now != 4.5 || heard.Record == nil || *heard.Record != (announcement{1, 7.5, 10.5}) {
			t.Fatalf("phone hears %+v", heard)
		}
	}
	d.clock.advance(8 * time.Second)
	tracks := film(t, []float64{20, 95, 175}, record.From, record.To)
	d.upload(phones[0].Token, 1, tracks[1], 204)
	for i, phone := range phones {
		d.upload(phone.Token, 1, tracks[i], 204) // the first one replaces its wrong track
	}
	ask[none](d, "DELETE", publicRoot+"/device", "", phones[2].Token, 204)
	shown := ask[struct{ Session sessionView }](d, "GET", staffRoot+"/sessions/"+s.ID, "", "", 200).Session
	if len(shown.Devices) != 2 || shown.Devices[1].State != "ready" || shown.Devices[1].Seen != 19 || !shown.Devices[1].Gravity || shown.Devices[1].ClockMS != 12.5 ||
		!slices.Equal(shown.Records[0].Received, []int{0, 1, 2}) {
		t.Fatalf("session %+v", shown)
	}

	solved := d.solve(s.ID)
	var report motion.Report
	if solved.Result == nil || json.Unmarshal(solved.Result.Report, &report) != nil || len(report.Cameras) != 3 || report.Seconds < 2 || !report.SizeKnown {
		t.Fatalf("solved %+v", solved)
	}
	take := ask[struct{ Take takeView }](d, "POST", staffRoot+"/takes", takeBody(s.ID, "投げる練習", false, 30), "", 201).Take
	if take.Label != "投げる練習" || take.Adult || take.ConsentBy != "guardian" || take.Bytes != len(solved.Result.Motion) || take.Seconds != report.Seconds ||
		!take.ExpiresAt.Equal(d.clock.now().Add(30*day)) || take.Viewers == nil || take.Notes == nil {
		t.Fatalf("take %+v", take)
	}
	if d.remembers(string(tracks[1])) {
		t.Fatal("a track is still in memory after its take was stored")
	}
	path := staffRoot + "/takes/" + take.ID
	d.refused("POST", path+"/viewers", `{"name":"遠くの指導者","role":"coach","days":14}`, "", 409, "guardian_link_required")
	guardian := ask[invitation](d, "POST", path+"/viewers", `{"name":"保護者の名前","role":"guardian","days":90}`, "", 201)
	d.clock.advance(time.Second)
	coach := ask[invitation](d, "POST", path+"/viewers", `{"name":"遠くの指導者","role":"coach","days":14}`, "", 201)
	if !guardian.Viewer.ExpiresAt.Equal(take.ExpiresAt) || !coach.Viewer.ExpiresAt.Equal(d.clock.now().Add(14*day)) {
		t.Fatal("a link outlives its take or its days", guardian, coach)
	}

	for _, token := range []string{coach.Token, guardian.Token, phones[0].Token} {
		if d.remembers(token) || !d.remembers(tokenKey(token)) {
			t.Fatal("a token is kept as it is")
		}
	}
	seen := d.look(coach.Token)
	if seen.Take.Label != "投げる練習" || seen.Viewer != (reader{person{"遠くの指導者", Coach}, coach.Viewer.ExpiresAt}) || len(seen.Audience) != 2 || seen.Audience[0].Role != Guardian || len(seen.Notes) != 0 {
		t.Fatalf("coach sees %+v", seen)
	}
	answer, file := d.send("GET", publicRoot+"/view/file", "", call{token: coach.Token})
	m, err := motion.ParseCompact(file)
	if err != nil || answer.Header.Get("Content-Type") != "application/octet-stream" || !bytes.Equal(file, solved.Result.Motion) {
		t.Fatal("shared movement differs from the preview", err)
	}
	if !m.Standard || len(m.Frames) < 60 {
		t.Fatal("the stored movement keeps the athlete's own body")
	}
	if _, own := d.send("GET", path+"/file", "", call{}); !bytes.Equal(own, file) {
		t.Fatal("staff and coach see different movements")
	}

	d.clock.advance(time.Minute)
	first := ask[struct{ Note noteView }](d, "POST", publicRoot+"/view/notes", `{"frame":41,"joint":12,"text":"ひざを\nもう少し前へ"}`, coach.Token, 201).Note
	d.clock.advance(time.Minute)
	second := ask[struct{ Note noteView }](d, "POST", path+"/notes", `{"frame":0,"joint":-1,"text":"次も同じ場所で撮ります"}`, "", 201).Note
	if first.Author != "遠くの指導者" || first.Role != Coach || first.Joint != 12 || second.Author != "みどりクラブ" || second.Role != OwnStaff {
		t.Fatal("notes are signed wrongly", first, second)
	}
	if notes := d.look(guardian.Token).Notes; len(notes) != 2 || notes[0] != first || notes[1] != second {
		t.Fatalf("the guardian does not see every note: %+v", notes)
	}
	full := ask[struct{ Take takeView }](d, "GET", path, "", "", 200).Take
	if len(full.Notes) != 2 || len(full.Viewers) != 2 {
		t.Fatalf("staff sees %+v", full)
	}
	if opened := d.viewer(take.ID, coach.Viewer.ID); opened.Opens != 1 || opened.OpenedAt == nil || opened.Revoked {
		t.Fatalf("staff sees %+v", opened)
	}

	secrets := []string{"投げる練習", "保護者の名前", "遠くの指導者", "もう少し前へ", "同じ場所で", string(file)}
	for _, text := range secrets {
		if !d.remembers(text) {
			t.Fatalf("the search cannot find %.20q, so it proves nothing", text)
		}
	}
	for range 2 {
		ask[none](d, "DELETE", path, "", "", 204)
		for _, token := range []string{coach.Token, guardian.Token} {
			d.refused("GET", publicRoot+"/view", "", token, 404, "not_found")
			d.refused("GET", publicRoot+"/view/file", "", token, 404, "not_found")
			d.refused("POST", publicRoot+"/view/notes", `{"frame":0,"joint":-1,"text":"x"}`, token, 404, "not_found")
		}
		d.refused("GET", path, "", "", 404, "not_found")
		d.refused("GET", path+"/file", "", "", 404, "not_found")
		d.refused("POST", path+"/viewers", `{"name":"x","role":"guardian","days":1}`, "", 404, "not_found")
		d.refused("POST", path+"/notes", `{"frame":0,"joint":-1,"text":"x"}`, "", 404, "not_found")
		d.refused("DELETE", path+"/viewers/"+coach.Viewer.ID, "", "", 404, "not_found")
		d.refused("POST", staffRoot+"/takes", takeBody(s.ID, "投げる練習", false, 30), "", 409, "not_solved")
	}
	if page := ask[struct{ Takes []takeView }](d, "GET", staffRoot+"/takes", "", "", 200); len(page.Takes) != 0 {
		t.Fatal("a deleted take is still listed")
	}
	for _, text := range append(secrets, tokenKey(coach.Token), tokenKey(guardian.Token)) {
		if d.remembers(text) {
			t.Errorf("%.20q is still in memory after the deletion", text)
		}
	}
	remains := d.h.store.(*MemoryStore).accounts["club"].tombstones[take.ID]
	if want := (Tombstone{ID: take.ID, Account: "club", DeletedAt: stamp(d.clock.now()), DeletedBy: "staff-1"}); remains != want {
		t.Fatalf("tombstone %+v, want %+v", remains, want)
	}

	log := d.logs.String()
	for _, text := range append(secrets[:5], "みどりクラブ", "login-name", "stature", s.Code, coach.Token, guardian.Token, phones[0].Token) {
		if strings.Contains(log, text) {
			t.Errorf("the log contains %.20q", text)
		}
	}
	for _, event := range []string{"motion session opened", "motion solved", "motion take stored", "motion link created", "motion take deleted"} {
		if strings.Count(log, fmt.Sprintf("%q", event)) == 0 {
			t.Errorf("the log misses %q", event)
		}
	}
	if strings.Count(log, `"motion take deleted"`) != 1 {
		t.Error("deleting again was logged as another deletion")
	}
}
