package motion

import (
	"context"
	"math"
	"slices"
)

// Whoever follows two bodies in one picture may mix them up where they meet, or
// after one of them was hidden. The tracks then show each other's body for a
// while. That fits just as well as before, because the reflection of a
// reflection is the person again, so no residual tells. But in those pictures
// the person seems to stand behind the mirror, and gets there and back within
// one picture.
//
// So every picture is judged by itself: how far before the mirror the body
// stands, and whether it came from where it was before. Pictures that belong to
// the other track are given back, and everything is solved again.

const (
	sameMoment    = 2.5e-6 // seconds; two files round the time of one picture against first pictures of their own
	mirrorSpread  = 0.06   // metres; how far one picture alone may misjudge the distance to the mirror
	crossedCap    = 9.0    // what one picture can say at most, in squared standard errors
	crossedPrice  = 4.0    // for each change between "as it came" and "exchanged"
	crossedSure   = 4.0    // the least by which the other answer has to cost more
	unsureShare   = 0.1    // of the pictures may be doubtful
	fastestMiddle = 5.0    // metres per second, of the whole body
	crossedRounds = 3
)

// middles are points that stay where they are when a detector exchanges left and
// right, by the joints that lie on both sides.
var middles = [...][2]int{{Head, Head}, {Nose, Nose}, {LeftShoulder, RightShoulder}, {LeftElbow, RightElbow}, {LeftWrist, RightWrist},
	{LeftHand, RightHand}, {LeftHip, RightHip}, {LeftKnee, RightKnee}, {LeftAnkle, RightAnkle}, {LeftHeel, RightHeel}, {LeftToe, RightToe}}

// moment is what one picture says about where the person is.
type moment struct {
	at    float64 // seconds
	frame [2]int  // in both tracks, or -1
	known bool
	// before is the distance to the mirror, negative behind it.
	before float64
	place  [len(middles)]vec3 // from the phone, in its own axes
	seen   [len(middles)]bool
}

// together pairs the frames of two tracks that are from the same picture.
func together(a, b []float64, visit func(i, j int)) {
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case j == len(b) || i < len(a) && a[i] < b[j]-sameMoment:
			visit(i, -1)
			i++
		case i == len(a) || b[j] < a[i]-sameMoment:
			visit(-1, j)
			j++
		default:
			visit(i, j)
			i, j = i+1, j+1
		}
	}
}

// samePictures tells whether two tracks were made from the pictures of one phone:
// most frames of the shorter one are from the moment of a frame of the other.
// Two phones never agree in the microseconds of their pictures.
func samePictures(a, b *Track) bool {
	if a.Width != b.Width || a.Height != b.Height || a.Up != b.Up {
		return false
	}
	shared := 0
	together(a.times(), b.times(), func(i, j int) {
		if i >= 0 && j >= 0 {
			shared++
		}
	})
	return 2*shared > min(len(a.Frames), len(b.Frames))
}

// onePhone refuses the recording of a phone and a mirror that is given as that of
// two phones. Solved like that it often gives a movement, and a wrong one.
func onePhone(ctx context.Context, tracks []*Track, options Options) error {
	for i, a := range tracks {
		for _, b := range tracks[:i] {
			if a.validate() != nil || b.validate() != nil || !samePictures(a, b) {
				continue
			}
			if a.Up == [3]float64{} {
				// Cameras in a laboratory may share one shutter. Only what they saw
				// tells them from a mirror, and only where nobody else is involved.
				if len(tracks) > 2 {
					continue
				}
				options.Mirror = true
				if _, _, err := solveMirror(ctx, []*Track{b, a}, options); err != nil {
					continue
				}
			}
			return trackError("two tracks are from the pictures of one phone; a person and the reflection in a mirror need the option for it")
		}
	}
	return nil
}

func (t *Track) times() []float64 {
	out := make([]float64, len(t.Frames))
	for i := range out {
		out[i] = t.Frames[i].Time
	}
	return out
}

// sightedTwice places the body in every picture that shows it twice. The tracks are
// taken as they came, because a view forgets a body that seems to jump.
func sightedTwice(phone, mirrored *view, cameras []camera) []moment {
	normal, distance := mirrorOf(cameras)
	centres := []vec3{cameras[0].centre(), cameras[1].centre()}
	var out []moment
	together(phone.times, mirrored.times, func(i, j int) {
		m := moment{frame: [2]int{i, j}}
		if i < 0 {
			m.at = mirrored.times[j]
		} else if m.at = phone.times[i]; j >= 0 {
			var distances []float64
			for k, pair := range middles {
				p, ok := middle2(phone, i, pair)
				q, also := middle2(mirrored, j, pair)
				if !ok || !also {
					continue
				}
				point, ok := nearestPoint(centres, []vec3{cameras[0].ray(p), cameras[1].ray(q)}, []float64{1, 1})
				if !ok {
					continue
				}
				m.place[k], m.seen[k] = cameras[0].r.apply(point), true
				distances = append(distances, distance-normal.dot(m.place[k]))
			}
			if m.known = len(distances) >= 3; m.known {
				m.before = median(distances)
			}
		}
		out = append(out, m)
	})
	return out
}

func middle2(v *view, frame int, pair [2]int) ([2]float64, bool) {
	p, q := v.xy[frame][pair[0]], v.xy[frame][pair[1]]
	return [2]float64{(p[0] + q[0]) / 2, (p[1] + q[1]) / 2}, v.conf[frame][pair[0]] > 0 && v.conf[frame][pair[1]] > 0
}

// crossed names the pictures in which person and reflection are exchanged. Of
// all explanations it takes the best over the whole take, and it counts the
// pictures in which another one is nearly as good.
func crossed(rows []moment, normal vec3, distance float64) (exchanged []bool, unsure int) {
	n := len(rows)
	exchanged = make([]bool, n)
	// stands is what it costs to believe that somebody stands so far before the
	// mirror; nobody comes closer than nearMirror.
	stands := func(before float64) float64 {
		short := max(nearMirror-before, 0) / mirrorSpread
		return min(short*short, crossedCap)
	}
	own, step := make([][2]float64, n), make([][2]float64, n) // step: labels stay, labels change
	last := -1
	for i := range rows {
		r := &rows[i]
		if i > 0 {
			step[i][1] = crossedPrice
		}
		if !r.known {
			continue
		}
		own[i] = [2]float64{stands(r.before), stands(-r.before)}
		if last >= 0 && r.at-rows[last].at <= maxFrameHole {
			var stay, cross []float64
			for k := range middles {
				if r.seen[k] && rows[last].seen[k] {
					was, is := rows[last].place[k], r.place[k]
					stay = append(stay, is.distance(was))
					cross = append(cross, reflect(is, normal).add(normal.mul(2*distance)).distance(was))
				}
			}
			if len(stay) > 0 {
				far := 0.1 + fastestMiddle*(r.at-rows[last].at)
				for k, d := range [2]float64{median(stay), median(cross)} {
					step[i][k] += min(d*d/(far*far), crossedCap)
				}
			}
		}
		last = i
	}
	ahead, behind := make([][2]float64, n), make([][2]float64, n)
	for i := range rows {
		for s := range 2 {
			ahead[i][s] = own[i][s]
			if i > 0 {
				ahead[i][s] += min(ahead[i-1][s]+step[i][0], ahead[i-1][1-s]+step[i][1])
			}
		}
	}
	for i := n - 2; i >= 0; i-- {
		for s := range 2 {
			behind[i][s] = min(behind[i+1][s]+own[i+1][s]+step[i+1][0], behind[i+1][1-s]+own[i+1][1-s]+step[i+1][1])
		}
	}
	doubtful := make([]bool, n)
	for i := range rows {
		as, turned := ahead[i][0]+behind[i][0], ahead[i][1]+behind[i][1]
		exchanged[i], doubtful[i] = turned < as, math.Abs(turned-as) < crossedSure
	}
	// Two bodies that are exchanged seem to jump through the mirror. Somebody who
	// walks there was not exchanged: the mirror is not quite where it was found.
	for from := 0; from < n; {
		to := from + 1
		for to < n && exchanged[to] == exchanged[from] {
			to++
		}
		if exchanged[from] && !(leaps(rows, from) && leaps(rows, to)) {
			for i := from; i < to; i++ {
				exchanged[i], doubtful[i] = false, true
			}
		}
		from = to
	}
	for i := range rows {
		if doubtful[i] && rows[i].known {
			unsure++
		}
	}
	return exchanged, unsure
}

// leaps tells whether the body jumps through the mirror between the pictures
// before and from this one. Where nothing was seen in between, nobody can say.
func leaps(rows []moment, at int) bool {
	before, after := at-1, at
	for before >= 0 && !rows[before].known {
		before--
	}
	for after < len(rows) && !rows[after].known {
		after++
	}
	if before < 0 || after == len(rows) || rows[after].at-rows[before].at > maxFrameHole {
		return true
	}
	p, q := rows[before].before, rows[after].before
	return math.Abs(p-q)-math.Abs(p+q) > 1.5*nearMirror
}

// mixedUp is returned when frames of the two tracks belong to each other.
// Nobody knows whom a frame shows that has only one of them, between pictures
// that are exchanged and others that are not.
type mixedUp struct{ frames, unknown [2][]bool }

func (*mixedUp) Error() string { return "person and reflection change places" }

// share is how much of both tracks is exchanged.
func (m *mixedUp) share() float64 {
	count, all := 0, 0
	for _, rows := range m.frames {
		for _, e := range rows {
			if all++; e {
				count++
			}
		}
	}
	return float64(count) / float64(all)
}

// giveBack hands the frames in question to the other track.
func (m *mixedUp) giveBack(person, reflection *Track) (Track, Track) {
	out := [2]Track{*person, *reflection}
	out[0].Frames, out[1].Frames = nil, nil
	for k, t := range []*Track{person, reflection} {
		for i, f := range t.Frames {
			to := k
			if m.frames[k][i] {
				to = 1 - k
			}
			if m.unknown[k][i] {
				f.Points = [Joints]Point{}
			}
			out[to].Frames = append(out[to].Frames, f)
		}
	}
	for k := range out {
		slices.SortStableFunc(out[k].Frames, func(a, b TrackFrame) int {
			switch {
			case a.Time < b.Time:
				return -1
			case a.Time > b.Time:
				return 1
			}
			return 0
		})
	}
	return out[0], out[1]
}

// inFront makes sure that the person is before the mirror in every picture. The
// tracks are the ones that were solved, with the reflection turned back.
func (a *adjustment) inFront(tracks []*Track, origin float64) error {
	normal, distance := mirrorOf(a.cameras)
	rows := sightedTwice(raw(tracks[0], origin), raw(tracks[1], origin), a.cameras)
	exchanged, unsure := crossed(rows, normal, distance)
	if float64(unsure) > unsureShare*float64(len(rows)) {
		return problem("mirror_order")
	}
	if !slices.Contains(exchanged, true) {
		return nil
	}
	m := &mixedUp{}
	for k, t := range tracks {
		m.frames[k], m.unknown[k] = make([]bool, len(t.Frames)), make([]bool, len(t.Frames))
	}
	last := -1
	for i, r := range rows {
		for k, frame := range r.frame {
			if frame >= 0 {
				m.frames[k][frame] = exchanged[i]
			}
		}
		if !r.known {
			continue
		}
		for between := last + 1; last >= 0 && exchanged[last] != exchanged[i] && between < i; between++ {
			for k, frame := range rows[between].frame {
				if frame >= 0 {
					m.unknown[k][frame] = true
				}
			}
		}
		last = i
	}
	return m
}
