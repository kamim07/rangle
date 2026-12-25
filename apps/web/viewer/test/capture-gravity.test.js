import assert from 'node:assert/strict';
import test from 'node:test';
import { angleBetween, chooseUp, gravityLine, GravitySensor, pictureStands, STILL, stood, turning } from '../src/capture-gravity.js';

const G = 9.81;
// The direction of "up" in the axes of a device that is held upright, x right
// and y up along its screen in the natural orientation, after turning it
// counterclockwise by the angle that browsers report.
const HELD = { 0: [0, 1, 0], 90: [1, 0, 0], 180: [0, -1, 0], 270: [-1, 0, 0] };
const tremble = (up, amount = 0.02) => Array.from({ length: 60 }, (_, i) => up.map((v, k) => v * G + amount * Math.sin(i * 1.7 + k)));
const upInImage = (samples, angle, body, sign) => chooseUp(gravityLine(samples, angle), body, sign), read = (sensor, now) => chooseUp(sensor.line(now), null, sensor.sign);
const close = (got, want, limit = 0.5) => assert.ok(got && angleBetween(got, want) < limit, `${got} instead of ${want}`);

test('finds up in the picture for every orientation and both sign conventions', () => {
  for (const [angle, up] of Object.entries(HELD)) {
    for (const sign of [1, -1]) {
      close(upInImage(tremble(up.map(v => v * sign)), Number(angle)), [0, -1, 0]);
    }
  }
  close(upInImage(tremble(HELD[270]), -90), [0, -1, 0]); // the older way to say 270
});

test('keeps tilt and roll', () => {
  const tilt = 20 * Math.PI / 180, roll = 7 * Math.PI / 180;
  // The top of the phone leans away from the user, so the rear camera looks
  // down and "up" has a part that points from the scene back to the camera.
  const lean = { 0: [0, Math.cos(tilt), Math.sin(tilt)], 90: [Math.cos(tilt), 0, Math.sin(tilt)] };
  for (const [angle, up] of Object.entries(lean)) {
    for (const sign of [1, -1]) close(upInImage(tremble(up.map(v => v * sign)), Number(angle)), [0, -Math.cos(tilt), -Math.sin(tilt)]);
  }
  // Turned clockwise as the user sees it, "up" moves to the left of the picture.
  close(upInImage(tremble([-Math.sin(roll), Math.cos(roll), 0]), 0), [-Math.sin(roll), -Math.cos(roll), 0]);
  close(upInImage(tremble([Math.cos(roll), Math.sin(roll), 0]), 90), [-Math.sin(roll), -Math.cos(roll), 0]);
});

test('says nothing when it cannot know', () => {
  assert.equal(upInImage(tremble([0, 1, 0]).slice(0, 5), 0), null, 'too few readings');
  assert.equal(upInImage(tremble([0, 1, 0], 1.5), 0), null, 'a hand is moving the phone');
  assert.equal(upInImage(tremble([0, 0.5, 0]), 0), null, 'that is not gravity');
  assert.equal(upInImage(tremble([0, 0, 1]), 0), null, 'the phone lies on a table');
  assert.equal(upInImage(tremble([1, 0, 0]), 0), null, 'the picture is on its side');
  assert.equal(upInImage([], 0), null);
});

test('the athlete knows better which end is up than the upper half of the picture', () => {
  const HEAD_UP = [0, -1], HEAD_DOWN = [0, 1], HEAD_RIGHT = [1, 0];
  for (const sign of [1, -1]) {
    // A phone that hangs upside down and whose screen does not turn.
    const hanging = tremble([0, -sign, 0]);
    close(upInImage(hanging, 0, HEAD_DOWN), [0, 1, 0]);
    close(upInImage(hanging, 0, HEAD_UP), [0, -1, 0]);
    // One on its side with a locked screen; without the athlete nobody could tell.
    const lying = tremble([sign, 0, 0]);
    close(upInImage(lying, 0, HEAD_RIGHT), [1, 0, 0]);
    assert.equal(upInImage(lying, 0), null);
    // Somebody who lies on the floor says nothing about the phone.
    close(upInImage(tremble([0, sign, 0]), 0, HEAD_RIGHT), [0, -1, 0]);
  }
  assert.equal(chooseUp(null, HEAD_UP, 1), null);
});

test('says how the picture stands', () => {
  const upright = [0.1, 0.98, -0.1], aside = [0.98, 0.1, 0.1], flat = [0.1, 0.2, 0.97], other = line => line.map(v => -v);
  for (const line of [upright, other(upright)]) {
    assert.equal(pictureStands(line), 'upright');
    assert.equal(pictureStands(line, [0, -1]), 'upright');
    assert.equal(pictureStands(line, [0.1, 0.99]), 'upside down');
    assert.equal(pictureStands(line, [1, 0]), 'upright', 'somebody lies on the floor');
  }
  for (const line of [aside, other(aside)]) {
    assert.equal(pictureStands(line), 'sideways', 'the sensor alone is enough');
    assert.equal(pictureStands(line, [-1, 0]), 'sideways');
    assert.equal(pictureStands(line, [0, -1]), 'upright', 'a browser that turned the picture by itself');
  }
  assert.equal(pictureStands(null), 'upright');
  assert.equal(pictureStands(null, [1, 0.1]), 'sideways', 'without a sensor the athlete has to do');
  assert.equal(pictureStands(null, [0, 1]), 'upside down');
  assert.equal(pictureStands(flat), 'upright', 'it lies on a table and is not set up yet');
  // A phone that knows its sensor sees through a handstand.
  assert.equal(pictureStands(upright, [0, 1], -1), 'upright');
  assert.equal(pictureStands(upright, [0, 1], 1), 'upside down');
});

test('learns from athletes who stand which end its sensor reports', () => {
  for (const sign of [1, -1]) {
    const sensor = new GravitySensor({}, () => 0), line = [0, -sign, 0];
    assert.equal(sensor.sign, 0);
    for (let i = 0; i < 5; i++) sensor.learn([0, -1], line);
    assert.equal(sensor.sign, 0, 'not yet');
    for (let i = 0; i < 10; i++) sensor.learn([0, -1], line);
    for (let i = 0; i < 5; i++) sensor.learn([0, 1], line); // a handstand
    sensor.learn(null, line);
    sensor.learn([0, -1], null);
    sensor.learn([1, 0], line);
    assert.equal(sensor.sign, sign);
  }
});

test('the result is a unit vector', () => {
  const up = upInImage(tremble([0.1, 0.9, 0.2].map(v => v / Math.hypot(0.1, 0.9, 0.2))), 0);
  assert.ok(Math.abs(Math.hypot(...up) - 1) < 1e-9);
});

test('uses only the last second', () => {
  const sensor = new GravitySensor({}, () => 0);
  for (let t = 0; t < 1000; t += 20) sensor.add([G, 0, 0], t);
  for (let t = 1000; t < 2100; t += 20) sensor.add([0, G, 0], t);
  assert.ok(sensor.samples.length <= 52);
  close(read(sensor, 2090), [0, -1, 0]);
  assert.equal(read(sensor, 2090 + 600), null, 'the sensor went silent');
});

test('asks inside the tap and relies on readings, not on the answer', async t => {
  t.after(() => { delete globalThis.DeviceMotionEvent; });
  const begin = async kind => {
    globalThis.DeviceMotionEvent = kind;
    const target = new EventTarget(), sensor = new GravitySensor(target, () => 0), asked = sensor.start();
    await asked;
    return { target, sensor };
  };
  const reading = (x, y, z) => Object.assign(new Event('devicemotion'), { accelerationIncludingGravity: { x, y, z } });
  let questions = 0;
  for (const kind of [undefined, class {}, { requestPermission: async () => { questions++; return 'granted'; } }, { requestPermission: async () => 'prompt' }]) {
    const { target, sensor } = await begin(kind);
    assert.equal(read(sensor), null, 'nothing before the first reading');
    for (let i = 0; i < 20; i++) target.dispatchEvent(reading(0, -G, 0));
    close(read(sensor), [0, -1, 0]);
    target.dispatchEvent(reading(null, null, null)); // desktop browsers send this
    assert.equal(sensor.samples.length, 20);
    sensor.stop();
    for (let i = 0; i < 20; i++) target.dispatchEvent(reading(0, G, 0));
    assert.equal(read(sensor), null, 'a stopped sensor keeps nothing');
  }
  assert.equal(questions, 1);
  for (const requestPermission of [async () => 'denied', async () => { throw new Error('not a tap'); }]) assert.equal(read((await begin({ requestPermission })).sensor), null);
});

test('notices that somebody turned the phone', () => {
  // Ten seconds at 60 readings a second from a gyroscope that drifts a little.
  const rows = rate => Array.from({ length: 600 }, (_, i) => [0.1 + 0.3 * Math.sin(i * 2.1), rate(i / 60) - 0.08 + 0.3 * Math.sin(i * 1.3), 0.3 * Math.cos(i * 1.9), i * 1000 / 60]);
  assert.ok(turning(rows(() => 0)) < 0.3, 'at rest');
  // 3 degrees within 0.3 seconds, for good and then back again: during that time
  // the picture was elsewhere, too.
  const push = (from, by) => t => t >= from && t < from + 0.3 ? by / 0.3 : 0;
  assert.ok(Math.abs(turning(rows(push(5, 3))) - 3) < 0.4);
  assert.ok(Math.abs(turning(rows(t => push(5, 3)(t) + push(6, -3)(t))) - 3) < 0.4);
  // A head that gives way slowly is no drift of the sensor.
  assert.ok(turning(rows(() => 0.6)) > 2.5);
  // Steps of an athlete make the floor tremble, but nothing turns.
  assert.ok(turning(rows(t => 8 * Math.sin(2 * Math.PI * 12 * t))) < 0.5);
});

test('at a mirror one degree for good is too much, and a jolt is not', () => {
  const rows = rate => Array.from({ length: 600 }, (_, i) => [0.1 + 0.3 * Math.sin(i * 2.1), rate(i / 60) - 0.08 + 0.3 * Math.sin(i * 1.3), 0.3 * Math.cos(i * 1.9), i * 1000 / 60]);
  const push = (from, by, during = 0.1) => t => t >= from && t < from + during ? by / during : 0, { mirror, phones } = STILL, up = [0, -1, 0];
  const says = (rate, limit) => stood(up, up, turning(rows(rate), limit.lasting), limit);
  assert.equal(says(push(5, 1.3), mirror), 'moved');
  assert.equal(says(push(9.6, 1.3), mirror), 'moved', 'just before the end');
  assert.equal(says(push(5, 1.3), phones), 'still', 'several phones may turn by two degrees');
  assert.equal(says(push(5, 0.7), mirror), 'still');
  // Somebody lands beside the stand: it swings by three degrees and is back at once.
  assert.equal(says(t => push(5, 3)(t) + push(5.1, -3)(t), mirror), 'still');
  assert.equal(says(t => push(5, 3)(t) + push(6, -3)(t), mirror), 'moved', 'back after a second');
});

test('nobody vouches for a phone that did not say whether it turned', () => {
  const up = [0, -1, 0], leant = degrees => [0, -Math.cos(degrees * Math.PI / 180), Math.sin(degrees * Math.PI / 180)];
  assert.equal(stood(up, leant(2), null, STILL.mirror), 'moved');
  assert.equal(stood(up, leant(2), null, STILL.phones), 'unknown');
  assert.equal(stood(up, up, null, STILL.mirror), 'unknown', 'a turn to the side does not change what is up');
  assert.equal(stood(null, null, null, STILL.mirror), 'unknown');
  assert.equal(stood(null, null, 0.1, STILL.mirror), 'still');
});

test('says nothing about turning without continuous readings', () => {
  const rows = Array.from({ length: 100 }, (_, i) => [0, 0, 0, i * 20]);
  assert.equal(turning(rows), 0);
  assert.equal(turning(rows.slice(0, 5)), null);
  assert.equal(turning([...rows.slice(0, 40), ...rows.slice(80)]), null);
  const sensor = new GravitySensor(new EventTarget());
  rows.forEach(([x, y, z, time]) => sensor.turn([x, y + (time >= 1000 && time < 1500 ? 10 : 0), z], time));
  assert.ok(sensor.turned(0, 2000) > 4 && sensor.turned(0, 900) < 0.1 && sensor.turned(5000, 9000) === null);
});
