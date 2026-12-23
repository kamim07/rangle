import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { Eyes, partOf, Timed, TimedQueue } from '../src/any-eyes.js';
import { advice, flawOf, followTwo, LiveTwo, MIRROR, viewsApart } from '../src/any-two.js';
import { boxOf } from '../src/capture-joints.js';
import { readTrack } from '../src/capture-take.js';

// An artificial athlete one metre from a mirror, filmed as the page asks for it, with
// the errors and gaps of a detector (motion/motiontest/mirror.go).
const [person, reflection] = await Promise.all(['person', 'reflection'].map(async name => readTrack(new Uint8Array(await readFile(new URL(`any/${name}.rgk`, import.meta.url))))));
const WIDTH = person.width, HEIGHT = person.height;
const own = Array.from({ length: person.count }, (_, i) => person.frame(i).points), other = Array.from({ length: person.count }, (_, i) => reflection.frame(i).points);
const at = i => i / 30;
const shares = ({ person, reflection }) => [person.filter((p, i) => p && p !== own[i]).length, reflection.filter((p, i) => p && p !== other[i]).length, person.filter(Boolean).length / own.length, reflection.filter(Boolean).length / own.length];

test('person and reflection are never mixed up, whatever order they come in', () => {
  const [wrong, also, first, second] = shares(followTwo(own.map((body, i) => ({ time: at(i), people: i % 3 ? [body, other[i]] : [other[i], body] }))));
  assert.deepEqual([wrong, also], [0, 0]);
  assert.ok(first > 0.98 && second > 0.9, `${first} and ${second}`);
});

test('while one of them is not found, the other does not take its place', () => {
  for (const [gone, seen] of [[0, 1], [1, 0]]) {
    // For two seconds in the middle, and again and again for a moment.
    const frames = own.map((body, i) => ({ time: at(i), people: [body, other[i]].filter((_, k) => !(k === gone && (i > 60 && i < 120 || i % 7 === 0))) }));
    const answer = shares(followTwo(frames));
    assert.deepEqual(answer.slice(0, 2), [0, 0], ['the person', 'the reflection'][gone]);
    assert.ok(answer[2 + seen] > 0.9);
  }
});

test('halves of bodies and somebody who walks past are left out', () => {
  const frames = own.map((body, i) => ({ time: at(i), people: [body.map((p, j) => j < 6 ? p : null), body, other[i], ...i > 80 && i < 100 ? [body.map(p => p && [p[0] / 2 + (i - 80) * 30, p[1] / 2 + 300, p[2]])] : []] }));
  assert.deepEqual(shares(followTwo(frames)).slice(0, 2), [0, 0]);
});

test('without anybody there is nobody', () => {
  assert.deepEqual(followTwo([{ time: 0, people: [] }, { time: 1, people: [] }]), { person: [null, null], reflection: [null, null], sure: 1 });
  assert.deepEqual(followTwo([]), { person: [], reflection: [], sure: 1 });
});

test('the live picture tells them apart too, and calls somebody alone the person', () => {
  const live = new LiveTwo();
  assert.equal(live.look([own[0]], 0).person, own[0]);
  for (let i = 1; i < 60; i += 4) {
    const seen = live.look(i > 30 && i < 45 ? [other[i]] : [other[i], own[i]], at(i));
    assert.equal(seen.reflection, other[i]);
    assert.equal(seen.person, i > 30 && i < 45 ? null : own[i]);
  }
});

/** A body that stands upright as a phone sees it from the origin, looking along y. Metres. */
const HEIGHTS = [1.6, 1.55, 1.35, 1.35, 1.1, 1.1, 0.9, 0.9, 0.8, 0.8, 0.9, 0.9, 0.5, 0.5, 0.08, 0.08, 0.03, 0.03, 0.02, 0.02];
const SIDES = [0, 0, 0.16, -0.16, 0.2, -0.2, 0.22, -0.22, 0.22, -0.22, 0.1, -0.1, 0.1, -0.1, 0.1, -0.1, 0.1, -0.1, 0.12, -0.12];
function standing(x, y, focal = 1024, width = 1280, height = 720) {
  return HEIGHTS.map((z, j) => [width / 2 + focal * (x + SIDES[j]) / y, height / 2 - focal * (z - 0.9) / y, 0.9]);
}
/** Person and reflection from a phone that is apart metres from the wall, aside metres beside the person, and looks halfway between the two. */
function scene(near, apart, aside) {
  const places = [[-aside, apart - near], [-aside, apart + near]], middle = places.map(([x, y]) => Math.atan2(x, y)).reduce((a, b) => a + b) / 2;
  return places.map(([x, y]) => standing(x * Math.cos(middle) - y * Math.sin(middle), x * Math.sin(middle) + y * Math.cos(middle)));
}
const angle = (near, apart, aside) => (Math.atan2(apart - near, aside) + Math.atan2(apart + near, aside)) * 180 / Math.PI;

/**
 * Somebody who goes from one place to another and back while a phone, 3 m from the
 * wall and 3 m to the side, films it: [person, reflection] for each picture. Arms
 * are stretched towards the phone and knees bent now and then, so that the phone
 * sees a narrow person and a wide reflection. Where the two are nearly on top of
 * each other a detector finds only one of them.
 */
function walk(from, to, pictures = 240) {
  const middle = [2, 4].map(y => Math.atan2(-3, y)).reduce((a, b) => a + b) / 2, sin = Math.sin(middle), cos = Math.cos(middle);
  let seed = 7;
  const chance = () => (seed = seed * 48271 % 2147483647) / 2147483647, off = () => (chance() + chance() + chance() - 1.5) * 4;
  return Array.from({ length: pictures }, (_, i) => {
    const near = to + (from - to) * (0.5 + 0.5 * Math.cos(2 * Math.PI * i / pictures)), low = Math.max(0, Math.sin(i / 15)), wide = 0.75 * low, tall = 1 - 0.45 * low;
    const pair = [-1, 1].map(side => HEIGHTS.map((z, j) => {
      const arm = j > 3 && j < 10 ? wide * (j > 5 ? 1 : 0.5) * (j % 2 ? 1 : -1) : 0, height = arm ? 1.35 * tall : z * tall;
      const x = -3 + SIDES[j] + 0.3 * Math.sin(i / 20) - 0.83 * arm, y = 3 + side * (near - 0.55 * arm);
      const across = x * cos - y * sin, deep = x * sin + y * cos;
      return [640 + 1024 * across / deep + off(), 360 - 1024 * (height - 0.9) / deep + off(), 0.9];
    }));
    return { time: at(i), pair, people: together(...pair) ? [pair[i % 2]] : i % 2 ? pair : [pair[1], pair[0]] };
  });
}
const together = (a, b) => { const [p, q] = [a, b].map(boxOf); return Math.hypot(p.x - q.x, p.y - q.y) < 0.3 * p.size; };
const mixed = (frames, answer) => frames.filter(({ pair }, i) => answer.person[i] === pair[1] || answer.reflection[i] === pair[0]).length;

test('somebody who goes up to the mirror and away again does not come back as the reflection', () => {
  for (const lost of [false, true]) {
    // In a third of the pictures one of the two is not found, sometimes nobody.
    const frames = walk(1.2, 0.3).map((frame, i) => lost ? { ...frame, people: i % 9 < 3 ? frame.pair.filter((_, k) => k === (i / 9 & 1)) : i % 31 < 2 ? [] : frame.people } : frame), answer = followTwo(frames);
    assert.equal(mixed(frames, answer), 0);
    assert.ok(answer.person.filter(Boolean).length > (lost ? 0.75 : 0.95) * frames.length);
    assert.ok(answer.sure > 0.95, `${answer.sure}`);
  }
});

test('whoever is seen where both could be is nobody, and that is said', () => {
  const frames = walk(1, 0.15), answer = followTwo(frames), met = frames.filter(({ people }) => people.length < 2).length;
  assert.ok(met > 50, `they meet in ${met} pictures`);
  assert.equal(mixed(frames, answer), 0);
  assert.ok(answer.sure < 0.9, `${answer.sure}`);
});

test('the angle between the two views follows from the picture', () => {
  for (const place of [[1, 3, 3], [0.8, 3, 2], [1.5, 3, 4.5], [1.5, 4.5, 1], [0.7, 1.2, 4]]) {
    const [a, b] = scene(...place);
    assert.ok(Math.abs(viewsApart(a, b, 1280, 720) - angle(...place)) < 3, `${place}: ${viewsApart(a, b, 1280, 720)} for ${angle(...place)}`);
  }
  const usual = own.map((body, i) => viewsApart(body, other[i], WIDTH, HEIGHT)).filter(v => v !== null).sort((a, b) => a - b);
  // The report of the solver says 93 degrees for this recording.
  assert.ok(Math.abs(usual[usual.length >> 1] - 93) < 12, `${usual[usual.length >> 1]}`);
  assert.equal(viewsApart(own[0], null, WIDTH, HEIGHT), null);
});

test('advice names one thing at a time, the person first', () => {
  const [a, b] = scene(MIRROR.person, MIRROR.phone, MIRROR.aside), all = (x, y) => advice(x, y, 1280, 720, true);
  assert.equal(all(a, b), null, 'the places that the page asks for are good');
  assert.equal(all(null, b), 'person.missing');
  assert.equal(all(a, null), 'mirror.missing');
  assert.equal(advice(a, null, 1280, 720, false), null);
  assert.equal(all(a.map((p, j) => j > 13 ? null : p), b), 'person.feet');
  assert.equal(all(a, b.map((p, j) => j < 2 ? null : p)), 'mirror.head');
  assert.equal(all(a.map(([x, y, c]) => [x / 5, y / 5 + 200, c]), b), 'person.small');
  assert.equal(all(...scene(1.5, 4.5, 1)), 'mirror.straight');
  assert.equal(all(...scene(0.7, 1.2, 4)), 'mirror.along');
  assert.equal(flawOf(a.map(([x, y, c]) => [x - a[3][0] + 5, y, c]), 1280, 720), 'side');
});

// ---- where to look ------------------------------------------------------------------

/** A detector of one body: the first in the part, or with searching everybody. */
function eyesOn(bodies, log) {
  const pool = { pace: 100, members: [1], detect: async (image, member, searching) => {
    log.push({ searching, width: image.width, hidden: image.hidden });
    const { left = 0, top = 0, width, height } = image, inside = bodies().map(body => body.map(p => p && p[0] >= left && p[0] <= left + width && p[1] >= top && p[1] <= top + height ? [p[0] - left, p[1] - top, p[2]] : null)).filter(body => body.filter(Boolean).length > 5);
    return searching ? inside : inside.slice(0, 1);
  } };
  return new Eyes(pool, (image, part = {}, hidden = null) => ({ width: image.width, height: image.height, ...part, hidden }));
}
const picture = time => { const image = { width: WIDTH, height: HEIGHT, close() { this.closed = (this.closed ?? 0) + 1; } }; return new Timed(image, time); };

test('each body is looked at in a part of its own, and the whole picture only when somebody is missing', async () => {
  let i = 0;
  const log = [], eyes = eyesOn(() => [own[i], other[i]], log);
  for (i = 0; i < 40; i++) {
    const timed = picture(at(i) * 1000), people = await eyes.detect(timed, 1);
    assert.equal(people.length, 2);
    // In the coordinates of the whole picture again.
    for (const body of people) assert.ok([own[i], other[i]].some(true_ => body.every((p, j) => !p || true_[j] && Math.abs(p[0] - true_[j][0]) < 1e-6 && Math.abs(p[1] - true_[j][1]) < 1e-6)));
    assert.equal(timed.image.closed, 1);
  }
  assert.ok(log[0].searching);
  assert.ok(log.filter(look => look.searching).length <= 4, `${log.filter(look => look.searching).length} searches`);
  assert.ok(log.some(look => look.hidden), 'where the two stand apart, the other one is painted over');
  assert.ok(eyes.pace >= 190 && eyes.pace < 240, 'the time per picture counts every look');
  // A picture long before the ones that are known is searched as a whole.
  await eyes.detect(picture(-5000), 1);
  assert.ok(log.at(-1).searching);
});

test('the part of a picture has room for a movement and ends at the border', () => {
  const box = boxOf(own[0]), near = partOf(box, 0, WIDTH, HEIGHT), later = partOf(box, 300, WIDTH, HEIGHT);
  assert.ok(near.width > box.right - box.left && later.width > near.width);
  for (const { left, top, width, height } of [near, later, partOf({ ...box, x: 0, y: HEIGHT }, 400, WIDTH, HEIGHT)]) assert.ok(left >= 0 && top >= 0 && left + width <= WIDTH && top + height <= HEIGHT);
});

test('pictures know their time on their way through the queue', async () => {
  const queue = new TimedQueue(2), image = { closed: 0, close() { this.closed++; } };
  queue.push({ time: 7, level: 0, image });
  const frame = await queue.take();
  assert.deepEqual([frame.image.time, frame.searched], [7, true]);
  frame.image.close();
  assert.equal(image.closed, 1);
});
