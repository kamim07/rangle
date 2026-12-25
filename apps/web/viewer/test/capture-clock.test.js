import assert from 'node:assert/strict';
import test from 'node:test';
import { CAMERA_LATENCY, frameTime, SessionClock } from '../src/capture-clock.js';

/** A reply whose way there and back took different times, in milliseconds. */
function ask(clock, at, there, back, truth) { clock.add(at, at + there + back, truth(at + there)); }
let seed = 5;
const random = () => { seed = Math.imul(seed, 1103515245) + 12345 >>> 0; return seed / 2 ** 32; };

test('trusts the shortest round trip and states an honest limit', () => {
  const truth = ms => ms / 1000 + 123.456;
  for (let round = 0; round < 50; round++) {
    const clock = new SessionClock();
    let shortest = Infinity;
    for (let i = 0; i < 12; i++) {
      const there = 4 + random() * 80, back = 4 + random() * 80;
      ask(clock, 1000 + i * 150, there, back, truth);
      shortest = Math.min(shortest, there + back);
    }
    const now = 3000, error = Math.abs(clock.seconds(now) - truth(now)), half = shortest / 2000;
    assert.ok(error <= half + 1e-4, `${error} is worse than half of the shortest trip ${half}`);
    const sigma = clock.sigma(now);
    assert.ok(sigma >= Math.hypot(half, CAMERA_LATENCY) && sigma < Math.hypot(half + 2e-4, CAMERA_LATENCY));
  }
});

test('knows nothing before the first reply', () => {
  const clock = new SessionClock();
  assert.equal(clock.ready, false);
  assert.ok(Number.isNaN(clock.seconds(5)));
  assert.equal(clock.sigma(5), 1);
  clock.add(10, 5, 1);
  clock.add(0, 9000, 1);
  clock.add(0, 10, undefined);
  assert.equal(clock.ready, false, 'useless replies are not kept');
});

test('prefers a slightly slower fresh reply to an old one', () => {
  const clock = new SessionClock(), drift = 30e-6, truth = ms => ms / 1000 * (1 + drift) + 50;
  ask(clock, 0, 5, 5, truth);
  for (let t = 20000; t <= 1800000; t += 20000) ask(clock, t, 12, 9, truth);
  const now = 1800500;
  assert.ok(Math.abs(clock.seconds(now) - truth(now)) < 0.012, 'thirty minutes of drift would be 54 ms');
  assert.ok(clock.samples.length <= 40);
});

test('forgets everything when the device slept', () => {
  const clock = new SessionClock();
  for (let i = 0; i < 12; i++) ask(clock, i * 100, 3, 3, ms => ms / 1000 + 10);
  // performance.now() stood still for 30 seconds, the server's clock did not.
  ask(clock, 2000, 20, 20, ms => ms / 1000 + 40);
  assert.ok(Math.abs(clock.seconds(3000) - 43) < 0.021);
  assert.equal(clock.samples.length, 1);
});

test('uses the time of the sensor only when it makes sense', () => {
  assert.equal(frameTime(5000, { captureTime: 4960.5 }), 4960.5);
  assert.equal(frameTime(5000, {}), 5000);
  assert.equal(frameTime(5000, undefined), 5000);
  assert.equal(frameTime(5000, { captureTime: 0 }), 5000, 'another time scale');
  assert.equal(frameTime(5000, { captureTime: 5100 }), 5000, 'the future');
  assert.equal(frameTime(5000, { captureTime: NaN }), 5000);
});
