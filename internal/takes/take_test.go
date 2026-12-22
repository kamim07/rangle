package takes

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)

func plainTake(adult bool) *Take {
	return &Take{ID: strings.Repeat("a", 32), Account: "club", Adult: adult, CreatedAt: noon, ExpiresAt: noon.Add(30 * day), Frames: 90,
		Viewers: map[string]Viewer{}, Notes: map[string]Note{}}
}

func linkFor(id string, role Role, from time.Time, days int) Viewer {
	return Viewer{ID: id, Name: id, Role: role, Key: "key-" + id, CreatedAt: from, ExpiresAt: from.Add(time.Duration(days) * day)}
}

func TestWhichLinksWork(t *testing.T) {
	guardian := linkFor("guardian", Guardian, noon, 10)
	revoked := guardian
	revoked.Revoked = true
	for _, c := range []struct {
		name  string
		adult bool
		link  Viewer
		with  []Viewer
		after time.Duration
		works bool
	}{
		{"adult's coach", true, linkFor("c", Coach, noon, 14), nil, 0, true},
		{"adult's coach on the last moment", true, linkFor("c", Coach, noon, 14), nil, 14*day - 1, true},
		{"adult's coach, expired", true, linkFor("c", Coach, noon, 14), nil, 14 * day, false},
		{"link of an expired take", true, linkFor("c", Coach, noon, 60), nil, 30 * day, false},
		{"revoked link", true, func() Viewer { v := linkFor("c", Coach, noon, 14); v.Revoked = true; return v }(), nil, 0, false},
		{"minor's guardian alone", false, linkFor("g", Guardian, noon, 14), nil, 0, true},
		{"minor's coach alone", false, linkFor("c", Coach, noon, 14), nil, 0, false},
		{"minor's manager alone", false, linkFor("m", Manager, noon, 14), nil, 0, false},
		{"minor alone with the staff", false, linkFor("a", Athlete, noon, 14), nil, 0, false},
		{"minor's coach with a guardian", false, linkFor("c", Coach, noon, 14), []Viewer{guardian}, 0, true},
		{"minor's manager with a guardian", false, linkFor("m", Manager, noon, 14), []Viewer{guardian}, 0, true},
		{"minor with a guardian", false, linkFor("a", Athlete, noon, 14), []Viewer{guardian}, 0, true},
		{"coach after the guardian expired", false, linkFor("c", Coach, noon, 14), []Viewer{guardian}, 10 * day, false},
		{"coach after the guardian was revoked", false, linkFor("c", Coach, noon, 14), []Viewer{revoked}, 0, false},
		{"coach with one of two guardians left", false, linkFor("c", Coach, noon, 14), []Viewer{revoked, linkFor("second", Guardian, noon, 3)}, 0, true},
		{"another coach does not count", false, linkFor("c", Coach, noon, 14), []Viewer{linkFor("other", Coach, noon, 14)}, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			take := plainTake(c.adult)
			for _, v := range append(c.with, c.link) {
				take.Viewers[v.ID] = v
			}
			now := noon.Add(c.after)
			if got := take.admits(c.link, now); got != c.works {
				t.Errorf("link works: %v, want %v", got, c.works)
			}
			_, err := take.viewer(c.link.ID, c.link.Key, now)
			if (err == nil) != c.works || err != nil && !errors.Is(err, ErrNotFound) {
				t.Errorf("lookup answers %v", err)
			}
			if err := take.addNote(Note{ID: "n", Viewer: c.link.ID}, now); (err == nil) != c.works {
				t.Errorf("note through this link: %v", err)
			}
			if _, err := take.viewer(c.link.ID, "key-of-another-link", now); !errors.Is(err, ErrNotFound) {
				t.Error("a link opened with a foreign key", err)
			}
		})
	}
}

func TestNewLinks(t *testing.T) {
	for _, role := range []Role{Athlete, Coach, Manager} {
		minor := plainTake(false)
		if _, _, err := minor.addViewer(linkFor("x", role, noon, 1), noon); !errors.Is(err, errGuardianLink) || len(minor.Viewers) != 0 {
			t.Errorf("minor's %s without a guardian: %v", role, err)
		}
		if _, _, err := minor.addViewer(linkFor("g", Guardian, noon, 1), noon); err != nil {
			t.Fatal(err)
		}
		if _, _, err := minor.addViewer(linkFor("x", role, noon, 1), noon.Add(day)); !errors.Is(err, errGuardianLink) {
			t.Errorf("minor's %s after the guardian's link expired: %v", role, err)
		}
		if _, _, err := minor.addViewer(linkFor("x", role, noon, 1), noon); err != nil {
			t.Errorf("minor's %s with a guardian: %v", role, err)
		}
		if _, _, err := plainTake(true).addViewer(linkFor("x", role, noon, 1), noon); err != nil {
			t.Errorf("adult's %s: %v", role, err)
		}
	}
	take := plainTake(true)
	for i := range maxViewers {
		v, dropped, err := take.addViewer(linkFor(newID(), Coach, noon, 100+i), noon)
		if err != nil || len(dropped) != 0 || !v.ExpiresAt.Equal(take.ExpiresAt) || !take.Viewers[v.ID].ExpiresAt.Equal(take.ExpiresAt) {
			t.Fatal("a link outlives its take", v, err)
		}
	}
	if _, _, err := take.addViewer(linkFor("one-more", Coach, noon, 1), noon); !errors.Is(err, errViewerLimit) || len(take.Viewers) != maxViewers {
		t.Fatal("unlimited links", err)
	}
}

// Links end after days, but a take can be shared for months.
func TestLinksThatEndedMakeRoom(t *testing.T) {
	take := plainTake(true)
	add := func(id string, from time.Time, days int) []string {
		t.Helper()
		v, dropped, err := take.addViewer(linkFor(id, Coach, from, days), from)
		if err != nil || take.Viewers[id] != v {
			t.Fatal(id, err)
		}
		names := []string{}
		for _, old := range dropped {
			if _, ok := take.Viewers[old.ID]; ok {
				t.Fatal("a dropped link is still there", old)
			}
			names = append(names, old.Name)
		}
		return names
	}
	for i := range maxViewers {
		add(fmt.Sprintf("link-%02d", i), noon.Add(time.Duration(i)*time.Second), 1+i/3)
	}
	revoked := take.Viewers["link-20"]
	revoked.Revoked = true
	take.Viewers["link-20"] = revoked
	// Only as many as needed go, the oldest first: they are what the staff can
	// still see of the past.
	for i, want := range []string{"link-20", "link-00", "link-01", "link-02"} {
		if got := add(fmt.Sprintf("new-%d", i), noon.Add(time.Duration(min(i, 1))*25*time.Hour), 10); len(got) != 1 || got[0] != want || len(take.Viewers) != maxViewers {
			t.Fatalf("link %d made %v go, want %s", i, got, want)
		}
	}
	if _, _, err := take.addViewer(linkFor("one-more", Coach, noon, 1), noon.Add(25*time.Hour)); !errors.Is(err, errViewerLimit) {
		t.Fatal("a link that works was dropped", err)
	}
}

func TestUntilWhenALinkWorks(t *testing.T) {
	revoked := linkFor("revoked", Guardian, noon, 20)
	revoked.Revoked = true
	for _, c := range []struct {
		name  string
		adult bool
		link  Viewer
		with  []Viewer
		days  int
	}{
		{"adult's coach", true, linkFor("c", Coach, noon, 14), nil, 14},
		{"adult's coach with a guardian for a shorter time", true, linkFor("c", Coach, noon, 14), []Viewer{linkFor("g", Guardian, noon, 5)}, 14},
		{"minor's guardian", false, linkFor("g", Guardian, noon, 9), []Viewer{linkFor("second", Guardian, noon, 20)}, 9},
		{"minor's coach, guardian stays longer", false, linkFor("c", Coach, noon, 14), []Viewer{linkFor("g", Guardian, noon, 20)}, 14},
		{"minor's coach, guardian leaves earlier", false, linkFor("c", Coach, noon, 14), []Viewer{linkFor("g", Guardian, noon, 5)}, 5},
		{"minor's coach, the last of two guardians counts", false, linkFor("c", Coach, noon, 14), []Viewer{linkFor("g", Guardian, noon, 5), linkFor("second", Guardian, noon, 8), revoked}, 8},
	} {
		take := plainTake(c.adult)
		for _, v := range append(c.with, c.link) {
			take.Viewers[v.ID] = v
		}
		until := take.until(c.link, noon)
		if !until.Equal(noon.Add(time.Duration(c.days) * day)) {
			t.Errorf("%s: until %v, want %d days", c.name, until, c.days)
		}
		if !take.admits(c.link, until.Add(-1)) || take.admits(c.link, until) {
			t.Errorf("%s: the link does not end when it is said to", c.name)
		}
	}
}

func TestNewNotes(t *testing.T) {
	take := plainTake(true)
	for _, frame := range []int{-1, 90, 1 << 40} {
		if err := take.addNote(Note{ID: "n", Frame: frame}, noon); !errors.Is(err, errInvalid) {
			t.Errorf("frame %d of 90: %v", frame, err)
		}
	}
	for range maxNotes {
		if err := take.addNote(Note{ID: newID(), Frame: 89}, noon); err != nil {
			t.Fatal(err)
		}
	}
	if err := take.addNote(Note{ID: "one-more"}, noon); !errors.Is(err, errNoteLimit) || len(take.Notes) != maxNotes {
		t.Fatal("unlimited notes", err)
	}
}

// Nobody can delete a note. One link must therefore never be able to end the
// written answers of the others.
func TestNotesAreShared(t *testing.T) {
	take := plainTake(true)
	write := func(link string) (n int) {
		t.Helper()
		for ; ; n++ {
			if err := take.addNote(Note{ID: newID(), Viewer: link}, noon); errors.Is(err, errNoteLimit) {
				return n
			} else if err != nil {
				t.Fatal(link, err)
			}
		}
	}
	for i := range 5 {
		take.Viewers[fmt.Sprint(i)] = linkFor(fmt.Sprint(i), Coach, noon, 14)
	}
	left := maxNotes - staffNotes
	for i := range 5 {
		want := min(maxLinkNotes, left)
		if got := write(fmt.Sprint(i)); got != want {
			t.Fatalf("link %d wrote %d notes, want %d", i, got, want)
		}
		left -= want
	}
	if left != 0 {
		t.Fatal("five links should fill what links may fill", left)
	}
	if got := write(""); got != staffNotes || len(take.Notes) != maxNotes {
		t.Fatalf("the organisation wrote %d notes after the links, want %d", got, staffNotes)
	}
}

func TestDraftNeedsConsent(t *testing.T) {
	good := draft{label: " 練習1 ", adult: true, consentBy: "self", confirmed: true, days: 30}
	if err := good.check(); err != nil || good.label != "練習1" {
		t.Fatal(good, err)
	}
	for name, c := range map[string]struct {
		change func(*draft)
		want   error
	}{
		"not confirmed":        {func(d *draft) { d.confirmed = false }, errConsent},
		"minor for themselves": {func(d *draft) { d.adult = false }, errGuardianConsent},
		"minor, unconfirmed":   {func(d *draft) { d.adult, d.confirmed = false, false }, errConsent},
		"minor by a guardian":  {func(d *draft) { d.adult, d.consentBy = false, "guardian" }, nil},
		"adult by a guardian":  {func(d *draft) { d.consentBy = "guardian" }, nil},
		"consent by the coach": {func(d *draft) { d.consentBy = "coach" }, errInvalid},
		"consent by nobody":    {func(d *draft) { d.consentBy = "" }, errInvalid},
		"no days":              {func(d *draft) { d.days = 0 }, errInvalid},
		"one day":              {func(d *draft) { d.days = 1 }, nil},
		"180 days":             {func(d *draft) { d.days = 180 }, nil},
		"181 days":             {func(d *draft) { d.days = 181 }, errInvalid},
		"empty label":          {func(d *draft) { d.label = " \n" }, errInvalid},
		"long label":           {func(d *draft) { d.label = strings.Repeat("あ", 81) }, errInvalid},
		"label of two lines":   {func(d *draft) { d.label = "a\nb" }, errInvalid},
	} {
		d := good
		c.change(&d)
		if err := d.check(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestPlainText(t *testing.T) {
	for _, c := range []struct {
		in    string
		lines bool
		ok    bool
	}{
		{"ひざを前へ", true, true}, {"一行目\n二行目", true, true}, {"一行目\n二行目", false, false},
		{strings.Repeat("字", 300), true, true}, {strings.Repeat("字", 301), true, false},
		{"", true, false}, {" \u3000\n ", true, false}, {"a\x00b", true, false}, {"a\tb", true, false}, {"a\r\nb", true, false},
		{"a\u0085b", true, false}, {"a\x7fb", true, false}, {"\xff", true, false}, {"👨‍👩‍👧", true, true},
	} {
		if text, ok := plainText(c.in, maxNote, c.lines); ok != c.ok || ok && text != strings.TrimSpace(c.in) {
			t.Errorf("%.20q: %q %v, want %v", c.in, text, ok, c.ok)
		}
	}
}

func TestTakeRefusesTheAthletesOwnBody(t *testing.T) {
	own := *sample()
	own.Standard = false
	data, err := own.Compact(0.002)
	if err != nil {
		t.Fatal(err)
	}
	if take, err := newTake(newID(), staffOf("club", "Club", "staff-1", "editor"), draft{days: 1}, &solution{motion: data}, noon); err == nil {
		t.Fatal("stored a movement with the athlete's proportions", take.ID)
	}
}

func TestSecrets(t *testing.T) {
	token, key := newToken()
	if len(token) != 43 || len(key) != 64 || strings.Contains(key, token) || tokenKey(token) != key {
		t.Fatal("token or key has the wrong form")
	}
	last := token[:42] + string("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"[63-strings.IndexByte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", token[42])])
	for _, bad := range []string{"", token[:42], token + "A", token + "=", token[:42] + "!", token[:21] + "\n" + token[21:], last} {
		if tokenKey(bad) != "" && tokenKey(bad) == key {
			t.Errorf("%q is taken for the token", bad)
		}
	}
	for typed, want := range map[string]string{
		"ABCD-2345": "ABCD2345", "abcd2345": "ABCD2345", " abcd 2345 ": "ABCD2345", "ＡＢＣＤ－２３４５": "ABCD2345", "ａｂｃｄー２３４５": "ABCD2345", "ABCD–2345": "ABCD2345", "ABCD_2345": "ABCD_2345",
	} {
		if got := readCode(typed); got != want {
			t.Errorf("%q is read as %q", typed, got)
		}
	}
	counts := map[rune]int{}
	for range 2000 {
		code := newCode()
		if len(code) != codeLength {
			t.Fatal(code)
		}
		for _, r := range code {
			counts[r]++
		}
	}
	for _, r := range codeAlphabet {
		// 516 are expected; six standard deviations are about 134.
		if n := counts[r]; n < 380 || n > 655 {
			t.Errorf("%q appears %d times in 16000 letters", r, n)
		}
	}
	if len(counts) != len(codeAlphabet) {
		t.Error("a code uses a letter outside its alphabet")
	}
	id := takeID("a", 1)
	if id == takeID("a", 11) || id == takeID("a\n1", 1) || takeID("a", 1) != id || !validID(id) || validID(strings.Repeat("A", 32)) || validID("../"+strings.Repeat("a", 29)) {
		t.Error("take IDs are ambiguous or unsafe")
	}
}
