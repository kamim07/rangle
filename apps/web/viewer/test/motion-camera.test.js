import assert from 'node:assert/strict';
import test from 'node:test';
import { OrbitCamera } from '../src/motion-camera.js';

/** A camera on an element that only remembers its listeners. */
function camera(captive) {
  const listeners = {}, element = { clientHeight: 400, setPointerCapture() {}, addEventListener: (type, run) => { listeners[type] = run; } };
  const made = new OrbitCamera(element, () => {}, captive);
  const wheel = (deltaY, keys = {}) => { let prevented = false; listeners.wheel({ deltaY, preventDefault() { prevented = true; }, ...keys }); return prevented; };
  const pointer = (type, id, x, y, pointerType = 'touch') => listeners[type]({ pointerId: id, clientX: x, clientY: y, pointerType, buttons: 1 });
  return { made, wheel, pointer, look: () => [made.azimuth, made.height, made.zoomed] };
}

test('inside a page the plain wheel scrolls, Ctrl or Cmd and the wheel zoom', () => {
  const { made, wheel, look } = camera(false), before = look();
  assert.equal(wheel(120), false, 'left to the page');
  assert.deepEqual(look(), before);
  assert.equal(wheel(-120, { ctrlKey: true }), true);
  const closer = made.zoomed;
  assert.ok(closer < 1);
  assert.equal(wheel(-120, { metaKey: true }), true);
  assert.ok(made.zoomed < closer);
  // Where the figure has the page to itself, the wheel is enough.
  const alone = camera(true);
  assert.equal(alone.wheel(-120), true);
  assert.ok(alone.made.zoomed < 1);
});

test('a vertical swipe that the page takes over does not move the figure, a sideways one turns it, two fingers zoom it', () => {
  const { made, pointer, look } = camera(false), before = look();
  pointer('pointerdown', 1, 100, 300);
  pointer('pointermove', 1, 103, 285);
  pointer('pointermove', 1, 104, 262);
  pointer('pointercancel', 1, 104, 262);
  assert.deepEqual(look(), before);
  pointer('pointerdown', 2, 100, 300);
  for (let x = 104; x < 200; x += 8) pointer('pointermove', 2, x, 300);
  pointer('pointerup', 2, 200, 300);
  assert.notEqual(look()[0], before[0]);
  assert.equal(look()[1], before[1]);
  pointer('pointerdown', 1, 150, 300);
  pointer('pointerdown', 2, 250, 300);
  for (let i = 1; i <= 10; i++) { pointer('pointermove', 1, 150 - 5 * i, 300); pointer('pointermove', 2, 250 + 5 * i, 300); }
  assert.ok(made.zoomed < 0.6, `zoomed only to ${made.zoomed}`);
  // A mouse has nothing to decide, and neither has a finger where nothing scrolls.
  for (const [captive, kind] of [[false, 'mouse'], [true, 'touch']]) {
    const other = camera(captive), start = other.look();
    other.pointer('pointerdown', 1, 100, 300, kind);
    other.pointer('pointermove', 1, 100, 290, kind);
    assert.notEqual(other.look()[1], start[1]);
  }
});

test('a view that is wanted at once is there before the next picture, any other one glides', () => {
  const { made } = camera(false), at = azimuth => Math.abs(made.azimuth - azimuth) < 1e-9;
  made.goTo({ azimuth: 1, height: 0.3 }, true);
  assert.ok(at(1));
  assert.equal(made.step(0), false, 'nothing is left to be done');
  made.goTo({ azimuth: 2, height: 0.3 }, false);
  assert.ok(at(1));
  assert.equal(made.step(0), true);
  made.step(9999);
  assert.ok(at(2));
});
