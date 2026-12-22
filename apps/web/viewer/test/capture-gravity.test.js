import assert from 'node:assert/strict';
import test from 'node:test';
import { angleBetween, GravitySensor, turning, upInImage } from '../src/capture-gravity.js';

const G = 9.81;
// The direction of "up" in the axes of a device that is held upright, x right
// and y up along its screen in the natural orientation, after turning it
// counterclockwise by the angle that browsers report.
const HELD = { 0: [0, 1, 0], 90: [1, 0, 0], 180: [0, -1, 0], 270: [-1, 0, 0] };
const tremble = (up, amount = 0.02) => Array.from({ length: 60 }, (_, i) => up.map((v, k) => v * G + amount * Math.sin(i * 1.7 + k)));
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

test('the result is a unit vector', () => {
  const up = upInImage(tremble([0.1, 0.9, 0.2].map(v => v / Math.hypot(0.1, 0.9, 0.2))), 0);
  assert.ok(Math.abs(Math.hypot(...up) - 1) < 1e-9);
});

test('uses only the last second', () => {
  const sensor = new GravitySensor({}, () => 0);
  for (let t = 0; t < 1000; t += 20) sensor.add([G, 0, 0], t);
  for (let t = 1000; t < 2100; t += 20) sensor.add([0, G, 0], t);
  assert.ok(sensor.samples.length <= 52);
  close(sensor.read(2090), [0, -1, 0]);
  assert.equal(sensor.read(2090 + 600), null, 'the sensor went silent');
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
    assert.equal(sensor.read(), null, 'nothing before the first reading');
    for (let i = 0; i < 20; i++) target.dispatchEvent(reading(0, -G, 0));
    close(sensor.read(), [0, -1, 0]);
    target.dispatchEvent(reading(null, null, null)); // desktop browsers send this
    assert.equal(sensor.samples.length, 20);
    sensor.stop();
    for (let i = 0; i < 20; i++) target.dispatchEvent(reading(0, G, 0));
    assert.equal(sensor.read(), null, 'a stopped sensor keeps nothing');
  }
  assert.equal(questions, 1);
  for (const requestPermission of [async () => 'denied', async () => { throw new Error('not a tap'); }]) assert.equal((await begin({ requestPermission })).sensor.read(), null);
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

test('says nothing about turning without continuous readings', () => {
  const rows = Array.from({ length: 100 }, (_, i) => [0, 0, 0, i * 20]);
  assert.equal(turning(rows), 0);
  assert.equal(turning(rows.slice(0, 5)), null);
  assert.equal(turning([...rows.slice(0, 40), ...rows.slice(80)]), null);
  const sensor = new GravitySensor(new EventTarget());
  rows.forEach(([x, y, z, time]) => sensor.turn([x, y + (time >= 1000 && time < 1500 ? 10 : 0), z], time));
  assert.ok(sensor.turned(0, 2000) > 4 && sensor.turned(0, 900) < 0.1 && sensor.turned(5000, 9000) === null);
});
