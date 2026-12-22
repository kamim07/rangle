import assert from 'node:assert/strict';
import test from 'node:test';
import { MAX_WAITING } from '../src/capture-frames.js';
import { readTrack, Take, TakeError } from '../src/capture-take.js';
import { JOINTS } from '../src/motion-codec.js';

const body = (x = 300) => Array.from({ length: JOINTS }, (_, j) => [x + j, 40 + 14 * j, 0.9]);

/**
 * A device in fast motion: pictures arrive at the rate of the camera, and every
 * member of the pool needs a fixed time per picture. Time is counted, not waited.
 */
class Device {
  constructor({ pace = 80, members = 1, parallel = true, people = () => [body()] } = {}) {
    this.now = 0;
    this.sleeping = [];
    this.open = this.most = this.made = this.repairs = 0;
    const member = () => ({ closed: false, close() { this.closed = true; } });
    this.pool = { parallel, pace: pace / members, members: Array.from({ length: members }, member),
      repair: async () => {
        const living = this.pool.members.filter(one => !one.closed);
        this.repairs += living.length < members;
        this.pool.members = [...living, ...Array.from({ length: members - living.length }, member)];
      },
      detect: async (image, one, searching) => {
        assert.ok(image.alive, 'looked at after it was closed');
        await new Promise(resolve => this.sleeping.push({ at: this.now + pace, resolve }));
        image.close();
        return people(image.time, searching);
      } };
  }
  /** Every worker dies at these moments, in seconds, and takes its picture with it. */
  dying(...moments) {
    const look = this.pool.detect;
    this.pool.detect = async (image, one, searching) => {
      if (this.now / 1000 < (moments[0] ?? Infinity)) return look(image, one, searching);
      image.close();
      one.close();
      if (this.pool.members.every(other => other.closed)) moments.shift();
      throw new Error('gone');
    };
    return this;
  }
  picture(time, width = 640, height = 360) {
    this.made++;
    this.most = Math.max(this.most, ++this.open);
    return { width, height, time, alive: true, close: () => { assert.ok(this.open > 0); this.open--; } };
  }
  async advance(until) {
    for (;;) {
      await new Promise(resolve => setImmediate(resolve));
      const next = this.sleeping.sort((a, b) => a.at - b.at)[0];
      if (!next || next.at > until) break;
      this.now = next.at;
      this.sleeping.shift().resolve();
    }
    this.now = Math.max(this.now, until);
  }
  /** rate is frames per second, or a function that returns the next step in milliseconds. */
  async record(seconds, rate = 30, size = []) {
    const take = new Take(this.pool, seconds), step = typeof rate === 'function' ? rate : () => 1000 / rate;
    for (let at = 0; at <= seconds * 1000 + 0.001; at += step()) {
      await this.advance(at);
      take.offer(at, () => this.picture(at / 1000, ...size));
    }
    let over = false;
    const finished = take.finish().then(() => { over = true; });
    while (!over) await this.advance(this.now + 50);
    await finished;
    this.waited = this.now / 1000 - seconds;
    return take;
  }
}
const facts = { offset: 100, clockSigma: 0.03, plumb: [0, -1, 0], sign: 0 };

test('a fast device keeps every frame and hardly any picture', async () => {
  const device = new Device({ pace: 20 }), take = await device.record(4);
  const { bytes, frames, rate, note } = take.track(facts);
  assert.equal(frames, 121);
  assert.equal(bytes.length, 40 + 121 * 104);
  assert.ok(Math.abs(rate - 30) < 0.01);
  assert.equal(note, '');
  assert.equal(device.open, 0, 'every picture is closed');
  assert.ok(device.most <= 3, `${device.most} pictures at once`);
});

test('a slow device gives up detail and time, not the recording', async () => {
  for (const [options, seconds, atLeast, patience] of [[{ pace: 140 }, 8, 22, 30], [{ pace: 260 }, 10, 14.5, 40], [{ pace: 500, members: 2 }, 10, 14.5, 45], [{ pace: 90, parallel: false }, 10, 14.5, 16]]) {
    const device = new Device(options), take = await device.record(seconds), { rate } = take.track(facts);
    const name = JSON.stringify(options);
    assert.ok(rate >= atLeast, `${name}: ${rate} per second`);
    assert.ok(device.waited <= patience, `${name}: ${device.waited} s of waiting`);
    assert.ok(device.most <= MAX_WAITING + (options.members ?? 1) + 1, `${name}: ${device.most} pictures at once`);
    assert.equal(device.open, 0);
  }
});

test('a slow phone with an irregular camera is still good enough', async () => {
  let seed = 11;
  const step = () => { seed = Math.imul(seed, 1103515245) + 12345 >>> 0; return [17, 33, 33, 50, 67, 100][(seed >>> 8) % 6]; };
  for (const pace of [150, 400, 900]) {
    const device = new Device({ pace }), take = await device.record(6, step), { rate } = take.track(facts);
    assert.ok(rate >= 13.2, `${pace} ms per picture: ${rate} per second`);
    assert.ok(device.waited < 95, `${pace} ms per picture: ${device.waited} s of waiting`);
    assert.equal(device.open, 0);
  }
});

test('where looking would hold up the camera, it waits until the end', async () => {
  const device = new Device({ parallel: false }), take = new Take(device.pool, 1);
  take.offer(0, () => device.picture(0));
  await device.advance(500);
  assert.equal(device.sleeping.length, 0);
  assert.equal(device.open, 1);
  take.cancel();
  assert.equal(device.open, 0);
});

test('the bytes say what was seen, and when', async () => {
  const device = new Device({ pace: 10, people: time => time > 1 && time < 1.1 ? [] : [body(200 + 50 * time)] }), take = await device.record(3);
  const { bytes, frames } = take.track(facts), track = readTrack(bytes);
  assert.deepEqual([track.width, track.height, track.count], [640, 360, frames]);
  assert.ok(Math.abs(track.start - 100) < 1e-9 && Math.abs(track.clockSigma - 0.03) < 1e-6);
  assert.deepEqual(track.up, [0, -1, 0]);
  const { time, points } = track.frame(60);
  assert.ok(Math.abs(time - 2) < 1e-6);
  assert.ok(Math.abs(points[3][0] - 303) < 0.01 && Math.abs(points[3][1] - 82) < 0.01 && Math.abs(points[3][2] - 0.9) < 0.003);
  assert.deepEqual(track.frame(31).points, new Array(JOINTS).fill(null), 'a frame without a person stays empty');
  assert.equal(readTrack(take.track({ ...facts, plumb: null }).bytes).up, null);
});

test('says what went wrong while people can still repeat it', async () => {
  const refused = async (device, seconds, rate, size, words) => {
    const take = await device.record(seconds, rate, size);
    assert.throws(() => take.track(facts), error => error instanceof TakeError && words.test(error.message));
    assert.equal(device.open, 0);
  };
  await refused(new Device({ people: () => [] }), 4, 30, [], /全身が映ったコマが0%/);
  await refused(new Device({ people: time => time < 0.6 ? [body()] : [] }), 4, 30, [], /全身が映ったコマが1[0-9]%/);
  await refused(new Device(), 4, 9, [], /1秒に9コマしかありません。明るい場所/);
  const jerky = await new Device({ pace: 10 }).record(4);
  jerky.filmed = jerky.filmed.filter(t => t % 1 < 0.6);
  assert.throws(() => jerky.track(facts), /途切れました/);
  const partly = await new Device({ people: time => time < 2 ? [body()] : [] }).record(4);
  assert.match(partly.track(facts).note, /全身が映ったコマは(49|50)%/);

  const turned = new Device(), take = new Take(turned.pool, 1);
  for (let i = 0; i < 31; i++) take.offer(i * 33.4, () => turned.picture(i / 30, ...i < 15 ? [640, 360] : [360, 640]));
  const finished = take.finish();
  for (let i = 0; i < 80; i++) await turned.advance(turned.now + 100);
  await finished;
  assert.throws(() => take.track(facts), /向きが変わりました/);

  const early = new Device(), short = new Take(early.pool, 8);
  for (let i = 0; i < 60; i++) short.offer(i * 33.4, () => early.picture(i / 30));
  const ended = short.finish();
  for (let i = 0; i < 120; i++) await early.advance(early.now + 100);
  await ended;
  assert.throws(() => short.track(facts), /途中で映像が止まりました/);
});

test('survives lost pictures and a worker that dies', async () => {
  const device = new Device({ pace: 20, members: 2 }), look = device.pool.detect;
  let n = 0;
  device.pool.detect = async (image, member) => {
    if (++n === 40) { member.closed = true; image.close(); throw new Error('gone'); }
    if (n % 25 === 0) { image.close(); throw new Error('one picture failed'); }
    return look(image, member);
  };
  const take = await device.record(4), { frames } = take.track(facts);
  assert.ok(frames >= 110 && frames < 121, `${frames} frames`);
  assert.equal(device.open, 0);
});

test('goes on with the waiting pictures after every worker has died', async () => {
  // On a phone all of this happens when the screen is locked while it calculates.
  for (const [options, moments] of [[{ pace: 90 }, [5]], [{ pace: 90 }, [2, 7, 12]], [{ pace: 120, members: 2 }, [3]], [{ pace: 60, parallel: false }, [10.5]]]) {
    const device = new Device(options).dying(...moments), take = await device.record(10), { bytes, rate } = take.track(facts);
    const track = readTrack(bytes), name = JSON.stringify([options, moments]);
    assert.ok(track.frame(track.count - 1).time > 9.8, `${name}: ends after ${track.frame(track.count - 1).time} s`);
    assert.ok(rate >= 14.5, `${name}: ${rate} per second`);
    assert.equal(device.repairs, moments.length, name);
    assert.equal(device.open, 0);
  }
});

test('never sends the beginning of a recording as if it were all of it', async () => {
  const device = new Device({ pace: 20 }), take = await device.record(10);
  take.rows = take.rows.filter(row => row.time < 6000);
  assert.throws(() => take.track(facts), error => error instanceof TakeError && /計算が途中で止まり/.test(error.message));
  take.rows = take.rows.filter(row => row.time < 300);
  assert.throws(() => take.track(facts), /計算が途中で止まり/);
});

test('blames the speed only when the speed was to blame', async () => {
  const device = new Device({ pace: 20 }), take = await device.record(6);
  take.rows = take.rows.filter(({ time }) => time < 2000 || time > 4500);
  assert.throws(() => take.track(facts), /計算が途中で止まり/);
  take.queue.lost = 30;
  assert.throws(() => take.track(facts), /計算が追いつきませんでした/);
});

test('a runtime that fails every time is replaced', async () => {
  const device = new Device({ pace: 20 }), look = device.pool.detect, broken = device.pool.members[0];
  device.pool.detect = async (image, one, searching) => {
    if (one !== broken || device.now < 1000) return look(image, one, searching);
    image.close();
    throw new Error('memory access out of bounds');
  };
  const take = await device.record(4), { frames } = take.track(facts);
  assert.equal(device.repairs, 1);
  assert.ok(frames >= 117, `${frames} frames`);
});

test('says so when somebody else was there, and does not guess between two', async () => {
  const other = size => Array.from({ length: JOINTS }, (_, j) => [480 + j, 180 + size * (7 * j - 67), 0.9]);
  // The model itself returns only one person. The other is found by searching.
  const make = (size, when = () => true) => new Device({ pace: 20, people: (time, searching) => searching && when(time) ? [body(), other(size)] : [body()] });
  const track = async device => (await device.record(6)).track(facts);
  assert.equal((await track(make(0.5, () => false))).note, '');
  assert.match((await track(make(1.1))).note, /ほかの人も映っていました/);
  assert.equal((await track(make(1.1, time => time < 1))).note, '', 'one sighting is no proof');
  const alike = await make(2).record(6);
  assert.throws(() => alike.track(facts), error => error instanceof TakeError && /どちらの動きか確かめられないため、送りませんでした/.test(error.message));
  assert.match((await track(make(2, time => time < 2))).note, /ほかの人も映っていました/, 'somebody who walked past');
});

test('the athlete tells which end of the line of gravity is up', async () => {
  const flipped = body().map(([x, y, c]) => [640 - x, 360 - y, c]), take = async people => new Device({ pace: 20, people: () => [people] }).record(3);
  const upright = await take(body()), hanging = await take(flipped);
  for (const plumb of [[0, 1, 0], [0, -1, 0]]) {
    assert.deepEqual(upright.track({ ...facts, plumb }).up, [0, -1, 0]);
    assert.deepEqual(hanging.track({ ...facts, plumb }).up, [0, 1, 0], 'the phone hangs upside down');
    // A handstand looks the same. A phone that knows its sensor is not fooled.
    assert.deepEqual(hanging.track({ ...facts, plumb, sign: -plumb[1] }).up, [0, -1, 0]);
  }
});
