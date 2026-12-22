package takes

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/Hosi121/rangle/internal/motion"
	"github.com/Hosi121/rangle/internal/publisher"
)

const (
	sessionLifetime = time.Hour
	maxSessions     = 32
	// One organisation can only fill a part of the places. When they are taken,
	// a session makes room that neither a phone nor its owner has used for a
	// while: pages do not say goodbye when somebody closes them.
	maxPerAccount = 8
	forgotten     = 5 * time.Minute
	maxDevices    = 4
	maxRecords    = 5
	// A phone whose page was reloaded joins as a new one. It may take the place
	// of a phone that has been silent for this long.
	silence = 30 * time.Second

	countdown  = 4.0 // seconds from the announcement of a recording to its start
	minSeconds = 3.0
	maxSeconds = 12.0
	// After a recording slow phones calculate for up to three minutes. Then it is
	// solved, looked at and stored. A recording that ends later than this before
	// the end of its session would be lost with it.
	wrapUp = 5 * time.Minute
	// Phones record a little more than announced, because their clocks are still
	// corrected later. Anything beyond this was not announced and is not kept.
	margin = 0.5
)

// captures holds the running capture sessions. Nothing a phone sends is written
// anywhere until a staff member stores a take.
type captures struct {
	now func() time.Time

	mu       sync.Mutex
	sessions map[string]*session
}

type owner struct {
	account publisher.ID
	staff   publisher.StaffID
}

type session struct {
	id, code string
	owner    owner
	started  time.Time
	used     time.Time // when a phone or the owner last asked for it
	devices  []*device
	records  []*record
	number   int // of the latest recording
}

type device struct {
	index int
	key   string
	heard time.Time
	deviceStatus
}

// deviceStatus is what a phone says about itself, for the person in charge.
type deviceStatus struct {
	State   string  `json:"state"`
	Seen    int     `json:"seen"`
	Gravity bool    `json:"gravity"`
	ClockMS float64 `json:"clock_ms"`
	Message string  `json:"message"`
}

type record struct {
	number    int
	from, to  float64
	tracks    map[int][]byte // by device; a nil track was delivered and dropped
	delivered int            // tracks so far, replaced ones included
	result    *solution
	refusal   *refused
	stored    bool
}

// question is what the solver is asked about a recording. The same question
// always has the same answer, so it is worked out only once, however long that
// took and whether or not somebody was still waiting.
type question struct {
	stature   float64 // centimetres
	delivered int     // tracks the recording had received when it was asked
}

// refused is a question that led to no result, and what to say about it.
type refused struct {
	question
	reason error
}

type sessionView struct {
	ID        string       `json:"id"`
	Code      string       `json:"code"`
	ExpiresAt time.Time    `json:"expires_at"`
	Now       float64      `json:"now"`
	Devices   []deviceView `json:"devices"`
	Records   []recordView `json:"records"`
}

type deviceView struct {
	Index int `json:"index"`
	deviceStatus
	Age float64 `json:"age"`
}

type recordView struct {
	Number   int         `json:"number"`
	From     float64     `json:"from"`
	To       float64     `json:"to"`
	Received []int       `json:"received"`
	Result   *resultView `json:"result"`
}

// resultView is empty for a page that only wants to know that there is a result.
type resultView struct {
	Report json.RawMessage `json:"report,omitempty"`
	Motion []byte          `json:"motion,omitempty"`
}

// joined is the answer to a phone that entered a valid code.
type joined struct {
	Token     string    `json:"token"`
	Index     int       `json:"index"`
	ExpiresAt time.Time `json:"expires_at"`
}

// signal is all a phone has to know between two recordings.
type signal struct {
	Now    float64       `json:"now"`
	Record *announcement `json:"record"`
}

type announcement struct {
	Number int     `json:"number"`
	From   float64 `json:"from"`
	To     float64 `json:"to"`
}

func newCaptures(now func() time.Time) *captures {
	return &captures{now: now, sessions: map[string]*session{}}
}

// lock also drops every session whose hour is over, together with its tracks.
func (c *captures) lock() {
	c.mu.Lock()
	now := c.now()
	for id, s := range c.sessions {
		if !now.Before(s.expires()) {
			delete(c.sessions, id)
		}
	}
}

func (c *captures) sweep() { c.lock(); c.mu.Unlock() }

// middle is the moment half way between the arrival of a request and now. The
// phones compare clocks by assuming that the time in an answer belongs to the
// middle of the round trip; this keeps our own work, such as reading the
// organisation, from looking like an error of their clock.
func (c *captures) middle(arrived time.Time) time.Time {
	return arrived.Add(c.now().Sub(arrived) / 2)
}

func (s *session) expires() time.Time { return s.started.Add(sessionLifetime) }

// clock turns a time into session seconds.
func (s *session) clock(t time.Time) float64 { return round6(t.Sub(s.started).Seconds()) }

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

func (c *captures) view(s *session, arrived time.Time, results bool) sessionView {
	v := sessionView{ID: s.id, Code: s.code, ExpiresAt: stamp(s.expires()), Devices: []deviceView{}, Records: []recordView{}}
	now := c.now()
	for _, d := range s.devices {
		v.Devices = append(v.Devices, deviceView{Index: d.index, deviceStatus: d.deviceStatus, Age: round6(max(now.Sub(d.heard), 0).Seconds())})
	}
	for _, r := range s.records {
		row := r.view()
		if row.Result != nil && !results {
			row.Result = &resultView{}
		}
		v.Records = append(v.Records, row)
	}
	v.Now = s.clock(c.middle(arrived))
	return v
}

func (r *record) view() recordView {
	v := recordView{Number: r.number, From: r.from, To: r.to, Received: r.received()}
	if r.result != nil {
		v.Result = &resultView{Report: r.result.report, Motion: r.result.motion}
	}
	return v
}

func (r *record) received() []int {
	out := make([]int, 0, len(r.tracks))
	for index := range r.tracks {
		out = append(out, index)
	}
	slices.Sort(out)
	return out
}

func (r *record) dropTracks() {
	for index := range r.tracks {
		r.tracks[index] = nil
	}
}

// answer returns what is known about a question: a result, a reason why there
// is none, or neither when the solver was not asked.
func (r *record) answer(q question) (*recordView, error) {
	hopeless := r.refusal != nil && r.refusal.question == q
	// When a later track spoils the calculation, the result that the others led
	// to is still the best there is. Of a stored recording nothing else is left.
	if s := r.result; s != nil && s.stature == q.stature && (s.delivered == q.delivered || hopeless || r.stored) {
		v := r.view()
		return &v, nil
	}
	if r.stored {
		return nil, ErrExists
	}
	if hopeless {
		return nil, r.refusal.reason
	}
	return nil, nil
}

// ---- the staff member in charge ---------------------------------------------

// open starts a session and ends the previous one of the same staff member.
func (c *captures) open(o owner, arrived time.Time) (sessionView, error) {
	c.lock()
	defer c.mu.Unlock()
	for id, s := range c.sessions {
		if s.owner == o {
			delete(c.sessions, id)
		}
	}
	ours := func(s *session) bool { return s.owner.account == o.account }
	if !c.room(maxPerAccount, ours) || !c.room(maxSessions, func(*session) bool { return true }) {
		return sessionView{}, errSessionLimit
	}
	s := &session{id: newID(), code: newCode(), owner: o, started: arrived, used: arrived}
	for c.byCode(s.code) != nil {
		s.code = newCode()
	}
	c.sessions[s.id] = s
	return c.view(s, arrived, true), nil
}

// room reports whether some of the sessions leave a place free. If not, it ends
// the one that was left alone for the longest time, provided it is forgotten.
func (c *captures) room(places int, among func(*session) bool) bool {
	taken, idle := 0, (*session)(nil)
	for _, s := range c.sessions {
		if !among(s) {
			continue
		}
		taken++
		if idle == nil || s.used.Before(idle.used) {
			idle = s
		}
	}
	if taken < places {
		return true
	}
	if c.now().Sub(idle.used) < forgotten {
		return false
	}
	delete(c.sessions, idle.id)
	return true
}

func (c *captures) byCode(code string) *session {
	for _, s := range c.sessions {
		if s.code == code {
			return s
		}
	}
	return nil
}

func (c *captures) owned(o owner, id string) (*session, error) {
	s := c.sessions[id]
	if s == nil || s.owner != o {
		return nil, ErrNotFound
	}
	s.used = c.now()
	return s, nil
}

func (c *captures) ownedRecord(o owner, id string, number int) (*record, error) {
	s, err := c.owned(o, id)
	if err != nil {
		return nil, err
	}
	return s.record(number)
}

func (s *session) record(number int) (*record, error) {
	for _, r := range s.records {
		if r.number == number {
			return r, nil
		}
	}
	return nil, ErrNotFound
}

// show leaves the results out on request: they are most of the answer, and a
// page that asks every second has them already.
func (c *captures) show(o owner, id string, arrived time.Time, results bool) (sessionView, error) {
	c.lock()
	defer c.mu.Unlock()
	s, err := c.owned(o, id)
	if err != nil {
		return sessionView{}, err
	}
	return c.view(s, arrived, results), nil
}

// end is repeatable: a session that is gone already is ended.
func (c *captures) end(o owner, id string) error {
	c.lock()
	defer c.mu.Unlock()
	if s := c.sessions[id]; s != nil && s.owner != o {
		return ErrNotFound
	}
	delete(c.sessions, id)
	return nil
}

func (c *captures) endAccount(account publisher.ID) {
	c.lock()
	defer c.mu.Unlock()
	for id, s := range c.sessions {
		if s.owner.account == account {
			delete(c.sessions, id)
		}
	}
}

func (c *captures) endAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.sessions)
}

// announce plans the next recording. All phones learn of it by asking.
func (c *captures) announce(o owner, id string, seconds float64) (recordView, error) {
	c.lock()
	defer c.mu.Unlock()
	s, err := c.owned(o, id)
	if err != nil {
		return recordView{}, err
	}
	now := s.clock(c.now())
	if n := len(s.records); n > 0 && now < s.records[n-1].to {
		return recordView{}, errRunning
	}
	from := round6(now + countdown)
	to := round6(from + seconds)
	if to > (sessionLifetime - wrapUp).Seconds() {
		return recordView{}, errSessionEnding
	}
	if len(s.records) >= maxRecords {
		i := s.leastMissed()
		s.records = slices.Delete(s.records, i, i+1)
	}
	s.number++
	r := &record{number: s.number, from: from, to: to, tracks: map[int][]byte{}}
	s.records = append(s.records, r)
	return r.view(), nil
}

// leastMissed picks the recording that makes room for another attempt: one that
// is stored as a take, else one that led to nothing, else the oldest.
func (s *session) leastMissed() int {
	for _, done := range []func(*record) bool{
		func(r *record) bool { return r.stored },
		func(r *record) bool { return r.result == nil },
	} {
		if i := slices.IndexFunc(s.records, done); i >= 0 {
			return i
		}
	}
	return 0
}

// solvable returns the delivered tracks and the question they raise, or what is
// known about it already.
func (c *captures) solvable(o owner, id string, number int, stature float64) (tracks [][]byte, q question, known *recordView, err error) {
	c.lock()
	defer c.mu.Unlock()
	r, err := c.ownedRecord(o, id, number)
	if err != nil {
		return nil, q, nil, err
	}
	q = question{stature, r.delivered}
	if known, err = r.answer(q); known != nil || err != nil {
		return nil, q, known, err
	}
	if len(r.tracks) < 2 {
		return nil, q, nil, errTracksMissing
	}
	for _, index := range r.received() {
		tracks = append(tracks, r.tracks[index])
	}
	return tracks, q, nil, nil
}

// solved keeps a result, or the reason why there is none, unless the recording
// was stored or ended meanwhile. It returns what to answer now.
func (c *captures) solved(o owner, id string, number int, q question, result *solution, reason error) (*recordView, error) {
	c.lock()
	defer c.mu.Unlock()
	r, err := c.ownedRecord(o, id, number)
	if err != nil {
		return nil, err
	}
	if r.stored {
		return nil, ErrExists
	}
	if reason != nil {
		r.refusal = &refused{q, reason}
	} else {
		r.result = result
	}
	return r.answer(q)
}

func (c *captures) result(o owner, id string, number int) (*solution, error) {
	c.lock()
	defer c.mu.Unlock()
	r, err := c.ownedRecord(o, id, number)
	if err != nil {
		return nil, err
	}
	if r.result == nil {
		return nil, errNotSolved
	}
	return r.result, nil
}

// stored drops the tracks of a recording that is a take now. The result stays
// for the preview until the session ends or the take is deleted.
func (c *captures) stored(o owner, id string, number int) {
	c.lock()
	defer c.mu.Unlock()
	if r, err := c.ownedRecord(o, id, number); err == nil {
		r.stored, r.refusal = true, nil
		r.dropTracks()
	}
}

// forget drops everything a session still knows about a deleted take.
func (c *captures) forget(account publisher.ID, take string) {
	c.lock()
	defer c.mu.Unlock()
	for _, s := range c.sessions {
		if s.owner.account != account {
			continue
		}
		for _, r := range s.records {
			if takeID(s.id, r.number) == take {
				r.stored, r.result, r.refusal = true, nil, nil
				r.dropTracks()
			}
		}
	}
}

// ---- phones -----------------------------------------------------------------

// codeAccount and deviceAccount only name the organisation behind a secret. The
// caller has to check it before anything else is done for the phone.
func (c *captures) codeAccount(code string) (publisher.ID, error) {
	c.lock()
	defer c.mu.Unlock()
	s := c.byCode(code)
	if s == nil {
		return "", ErrNotFound
	}
	return s.owner.account, nil
}

func (c *captures) deviceAccount(key string) (publisher.ID, error) {
	c.lock()
	defer c.mu.Unlock()
	s, _, err := c.device(key)
	if err != nil {
		return "", err
	}
	return s.owner.account, nil
}

func (c *captures) device(key string) (*session, *device, error) {
	for _, s := range c.sessions {
		for _, d := range s.devices {
			if d.key == key {
				s.used = c.now()
				return s, d, nil
			}
		}
	}
	return nil, nil, ErrNotFound
}

func (c *captures) join(code string) (joined, error) {
	c.lock()
	defer c.mu.Unlock()
	s := c.byCode(code)
	if s == nil {
		return joined{}, ErrNotFound
	}
	now := c.now()
	if len(s.devices) >= maxDevices {
		quiet := slices.IndexFunc(s.devices, func(d *device) bool { return now.Sub(d.heard) >= silence })
		if quiet < 0 {
			return joined{}, errSessionFull
		}
		s.devices = slices.Delete(s.devices, quiet, quiet+1)
	}
	token, key := newToken()
	s.used = now
	d := &device{index: s.freeIndex(), key: key, heard: now, deviceStatus: deviceStatus{State: "waiting"}}
	s.devices = append(s.devices, d)
	slices.SortFunc(s.devices, func(a, b *device) int { return a.index - b.index })
	return joined{Token: token, Index: d.index, ExpiresAt: stamp(s.expires())}, nil
}

func (s *session) freeIndex() int {
	index := 0
	for slices.ContainsFunc(s.devices, func(d *device) bool { return d.index == index }) {
		index++
	}
	return index
}

// hear answers a phone. status is nil when it only asks for the time.
func (c *captures) hear(key string, status *deviceStatus, arrived time.Time) (signal, error) {
	c.lock()
	defer c.mu.Unlock()
	s, d, err := c.device(key)
	if err != nil {
		return signal{}, err
	}
	d.heard = c.now()
	if status != nil {
		d.deviceStatus = *status
	}
	out := signal{}
	if n := len(s.records); n > 0 && s.clock(d.heard) < s.records[n-1].to {
		r := s.records[n-1]
		out.Record = &announcement{Number: r.number, From: r.from, To: r.to}
	}
	out.Now = s.clock(c.middle(arrived))
	return out, nil
}

// deliver keeps the part of a track that was announced. Tracks outlive the
// phone's place in the session, since people put phones away after recording.
func (c *captures) deliver(key string, number int, track *motion.Track) error {
	c.lock()
	defer c.mu.Unlock()
	s, d, err := c.device(key)
	if err != nil {
		return err
	}
	d.heard = c.now()
	r, err := s.record(number)
	if err != nil {
		return err
	}
	if r.result != nil || r.stored {
		return errSolved
	}
	track.Frames = slices.DeleteFunc(track.Frames, func(f motion.TrackFrame) bool {
		return f.Time < r.from-margin || f.Time > r.to+margin
	})
	if len(track.Frames) < motion.MinTrackFrames {
		return errOutside
	}
	data, err := track.AppendBinary(nil)
	if err != nil {
		return errTrack
	}
	// A phone sends its track again when the answer to the first one was lost.
	if !bytes.Equal(r.tracks[d.index], data) {
		r.tracks[d.index] = data
		r.delivered++
	}
	return nil
}

func (c *captures) leave(key string) {
	c.lock()
	defer c.mu.Unlock()
	for _, s := range c.sessions {
		s.devices = slices.DeleteFunc(s.devices, func(d *device) bool { return d.key == key })
	}
}
