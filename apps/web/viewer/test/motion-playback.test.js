import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { parseCompact } from '../src/motion-codec.js';
import { Playback } from '../src/motion-playback.js';

const motion = parseCompact(await readFile(new URL('../../../../testdata/motion/throw-standard.rgm', import.meta.url)));
const last = motion.frames - 1;
function opened() {
  const playback = new Playback();
  playback.open(motion);
  return playback;
}
/** Plays for some milliseconds with a picture every few and lists the times shown. */
function run(playback, milliseconds, every, from = 0) {
  const shown = [];
  for (let now = from; now <= from + milliseconds; now += every) { playback.advance(now); shown.push(playback.time); }
  return shown;
}

test('while the last pose is held, a note still belongs to the last frame', () => {
  const playback = opened();
  playback.play();
  // Three pictures after the end the figure stands still, but time goes on.
  run(playback, motion.duration * 1000 + 300, 20);
  assert.ok(playback.time > motion.duration);
  assert.equal(playback.frame, last);
  playback.step(-1);
  assert.equal(playback.frame, last - 1);
});

test('stopping stops on a recorded frame, so that picture, clock and note agree', () => {
  for (let stop = 7; stop < 3600; stop += 61) {
    const playback = opened();
    playback.play();
    run(playback, stop, 16);
    playback.pause();
    assert.ok(Math.abs(playback.time * motion.frameRate - playback.frame) < 1e-9 && playback.frame <= last, `stopped at ${playback.time}`);
  }
});

test('a slow device shows fewer pictures, but not a slower movement', () => {
  for (const every of [16, 100, 400, 900]) {
    const playback = opened();
    playback.play();
    const shown = run(playback, 2700, every), passed = Math.floor(2700 / every) * every / 1000;
    assert.ok(Math.abs(shown.at(-1) - passed) < 1e-9, `${every} ms per picture: ${shown.at(-1)} s instead of ${passed} s`);
  }
  // A tab that was away for a minute goes on where it was.
  const playback = opened();
  playback.play();
  run(playback, 500, 100);
  assert.ok(playback.time < 0.6);
  playback.advance(60000);
  assert.ok(playback.time <= 1.6);
});

test('the last pose is shown even when pictures are rare, and then the movement starts over', () => {
  const playback = opened();
  playback.play();
  const shown = run(playback, 9000, 900);
  assert.ok(shown.includes(motion.duration), `never the end: ${shown.map(t => t.toFixed(2))}`);
  assert.ok(shown.lastIndexOf(0) > shown.indexOf(motion.duration));
  playback.pause();
  playback.seek(last);
  playback.play();
  assert.equal(playback.time, 0, 'playing from the end starts over at once');
});

test('impossible frames do no harm', () => {
  const playback = opened();
  for (const [frame, want] of [[-5, 0], [1e9, last], [12.4, 12], [Infinity, last]]) { playback.seek(frame); assert.equal(playback.frame, want); }
  playback.seek(20);
  for (const frame of [undefined, NaN, 'x', {}]) { playback.seek(frame); assert.equal(playback.frame, 20); }
  playback.open(null);
  playback.play();
  playback.seek(3);
  assert.deepEqual([playback.frame, playback.playing, playback.motion], [0, false, undefined]);
});
