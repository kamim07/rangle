import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { nextMinute, troubleOf } from '../src/any-record.js';
import { AnyTake } from '../src/any-take.js';
import { MARGIN, readTrack } from '../src/capture-take.js';

const tracks = await Promise.all(['person', 'reflection'].map(async name => readTrack(new Uint8Array(await readFile(new URL(`any/${name}.rgk`, import.meta.url))))));
const [own, other] = tracks.map(track => Array.from({ length: track.count }, (_, i) => track.frame(i).points)), size = { width: tracks[0].width, height: tracks[0].height };

/** Pictures that only know their number, and a canvas that hands it on. */
const pictures = new WeakMap();
class Canvas {
  constructor(width, height) { Object.assign(this, { width, height }); }
  getContext() { return { fillRect() {}, drawImage: (image, left = 0, top = 0) => { const from = pictures.get(image); this.from = { i: from.i, left: from.left + left, top: from.top + top }; } }; }
  transferToImageBitmap() { return picture(this.from, this); }
}
globalThis.OffscreenCanvas = Canvas;
let open = 0;
function picture(from, { width, height }) {
  const image = { width, height, close() { if (!this.closed) open--; this.closed = true; } };
  open++;
  pictures.set(image, from);
  return image;
}

/** Films a list of people per picture, 30 a second. */
async function film(bodies, { mirror = true, seconds = 5, rate = 30, tuned = false, ...pool } = {}) {
  let width;
  const log = [], detectors = { parallel: true, members: [{}], pace: 1, async repair() {}, async tune(images) { width = images[0].width; log.push(`tune ${images.length}`); for (const image of images) image.close(); return pool.small && log.filter(line => line === 'tune 3').length < 2; },
    async detect(image, member, searching) {
      const { i, left, top } = pictures.get(image), { width, height } = image;
      image.close();
      log.push(searching ? 'search' : 'look');
      const there = bodies(i).map(body => body.map(p => p && p[0] >= left && p[0] <= left + width && p[1] >= top && p[1] <= top + height ? [p[0] - left, p[1] - top, p[2]] : null)).filter(body => body.filter(Boolean).length > 5);
      return searching ? there : there.slice(0, 1);
    }, ...pool };
  const take = new AnyTake(detectors, seconds, { mirror, tuned }), frames = Math.round((seconds + 2 * MARGIN) * rate);
  for (let i = 0; i < frames; i++) {
    take.offer(1000 + i * 1000 / rate, () => picture({ i: Math.round(i * 30 / rate) % own.length, left: 0, top: 0 }, pool.turned && i > 60 ? { width: size.height, height: size.width } : size));
    if (tuned) await new Promise(done => setImmediate(done));
  }
  const during = log.length;
  await take.finish();
  return { take, log, during, width };
}
const files = ({ take }, clock = 0) => take.tracks({ plumb: [0, -1, 0], sign: 0, clock }), both = i => i % 2 ? [own[i], other[i]] : [other[i], own[i]];

test('one recording at a mirror gives two files: the person, then the reflection as it appears', async () => {
  const done = await film(both), { files: [person, reflection], notes } = files(done), [a, b] = [person, reflection].map(readTrack);
  assert.deepEqual(notes, []);
  assert.deepEqual([a.count, a.width, a.up, a.clockSigma], [b.count, b.width, b.up, b.clockSigma], 'the same pictures');
  assert.equal(a.clockSigma, 0);
  let right = 0;
  for (let i = 0; i < a.count; i++) {
    // The number of the picture follows from its time.
    const k = Math.round((a.frame(i).time + readTrack(person).start - MARGIN) * 30) % own.length;
    const near = (track, truth) => track.frame(i).points.every((p, j) => !p || truth[k][j] && Math.hypot(p[0] - truth[k][j][0], p[1] - truth[k][j][1]) < 0.1);
    right += near(a, own) && near(b, other);
  }
  assert.equal(right, a.count);
  assert.equal(open, 0, 'every picture is closed');
});

test('a recording in which the two often meet carries a remark', async () => {
  // In every fifth picture a detector finds only one of them, halfway between both.
  const between = i => [own[i].map((p, j) => p && other[i][j] && [(p[0] + other[i][j][0]) / 2, (p[1] + other[i][j][1]) / 2, p[2]])];
  assert.deepEqual(files(await film(i => i % 30 < 6 ? between(i) : both(i))).notes, ['mixed']);
});

test('a reflection whose feet are cut off for a while carries a remark', async () => {
  const cut = other.map(body => body.map((p, j) => j < 14 ? p : null));
  assert.deepEqual(files(await film(i => i % 30 < 12 ? [own[i], cut[i]] : both(i))).notes, ['cut']);
});

test('the first recording waits for its own pictures to choose the chip, the next one does not', async () => {
  const first = await film(both);
  assert.equal(first.during, 0);
  // At a mirror the three pictures show one body, so that both chips look at the same one.
  assert.deepEqual(first.log.slice(0, 2), ['search', 'tune 3']);
  assert.ok(first.width < size.width);
  assert.equal(first.log.filter(line => line.startsWith('tune')).length, 1);
  assert.equal((await film(both, { small: true })).log.filter(line => line.startsWith('tune')).length, 2, 'the smaller model is tuned as well');
  const next = await film(both, { tuned: true });
  assert.ok(next.during > 50);
  assert.ok(!next.log.some(line => line.startsWith('tune')));
  const nobody = await film(() => []);
  assert.ok(!nobody.take.chosen, 'the next recording tries again');
});

test('several phones: one file, and somebody who stands beside is noticed', async () => {
  const alone = files(await film(i => [own[i]], { mirror: false }));
  assert.equal(alone.files.length, 1);
  assert.throws(() => files({ take: crowded.take }), { key: 'take.crowd' });
});

test('the file of one of several phones tells minute and second of its clock, and neither day nor hour', async () => {
  // The first picture is one second after the zero of the times of pictures.
  const done = await film(i => [own[i]], { mirror: false }), at = (...time) => files(done, Date.UTC(...time) - 1000).files[0], track = readTrack(at(2026, 0, 31, 14, 59, 58, 730));
  assert.equal(track.clockSigma, 2, 'above 1: the own clock of this phone, which may be off by some seconds');
  assert.ok(Math.abs(track.start - 3598.7) < 1e-6, `${track.start}`);
  assert.deepEqual(at(2026, 0, 31, 14, 59, 58, 730), at(2027, 5, 1, 3, 59, 58, 730));
  assert.equal(readTrack(at(2026, 0, 31, 15, 0, 0, 0)).start, 0, 'a new hour begins at zero');
  for (let i = 0; i < 200; i++) {
    const { start } = readTrack(at(2026, 0, 31, 14, 59, 59, 900 + i));
    assert.ok(start >= 0 && start < 3600, 'the solver refuses other times');
  }
});
const crowded = await film(i => [own[i], own[i].map(p => p && [p[0] + 500, p[1], p[2]])], { mirror: false });

test('what is wrong with a recording is said with a key', async () => {
  const fails = async (bodies, options, key) => { const done = await film(bodies, options); assert.throws(() => files(done), { key }, key); };
  await fails(i => [own[i]], {}, 'take.reflection');
  await fails(() => [], {}, 'take.person');
  await fails(both, { turned: true }, 'take.turned');
  await fails(both, { rate: 5 }, 'take.stopped');
  const dark = await film(both, { rate: 10 });
  assert.throws(() => files(dark), { key: 'take.dark', values: { rate: 10 } });
  const part = await film(i => i % 5 ? [own[i], other[i]] : both(i), {});
  part.take.rows.splice(40);
  assert.throws(() => files(part), { key: 'take.part' });
});

test('all phones choose the same minute, with time to walk between them', () => {
  const minute = 60_000, noon = 12 * 60 * minute;
  assert.equal(nextMinute(noon), noon + minute);
  assert.equal(nextMinute(noon + 40_000), noon + minute);
  assert.equal(nextMinute(noon + 41_000), noon + 2 * minute);
  assert.equal(nextMinute(noon + 41_000) - nextMinute(noon + 99_000), 0, 'whoever presses within that minute gets the same time');
});

test('codes of the pose library become keys, everything else stays what it is', () => {
  assert.equal(troubleOf(Object.assign(new Error(), { code: 'model_missing' })).key, 'pose.missing');
  assert.equal(troubleOf(Object.assign(new Error(), { code: 'context_lost' })).key, 'pose.failed');
  const plain = new Error('x'), offline = Object.assign(new Error(), { name: 'OfflineError', code: 'no_network' });
  assert.equal(troubleOf(plain), plain);
  assert.equal(troubleOf(offline), offline);
});
