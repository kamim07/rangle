import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { ESTIMATED, JOINT as J, MEASURED, MISSING, parseCompact } from '../src/motion-codec.js';
import { facingOf, OrbitCamera } from '../src/motion-camera.js';
import { JOINT_LABELS } from '../src/motion-player.js';
import { prepare, sampleAt } from '../src/motion-pose.js';

const load = async name => parseCompact(await readFile(new URL(`../../../../testdata/motion/${name}`, import.meta.url)));

test('playback passes through every recorded frame and is smooth in between', async () => {
  const motion = await load('throw-standard.rgm'), ready = prepare(motion);
  let widest = 0, before;
  for (let f = 0; f < motion.frames; f++) {
    const at = sampleAt(ready, f / motion.frameRate);
    assert.equal(at.frame, f);
    for (let j = 0; j < 20; j++) {
      const p = motion.at(f, j);
      assert.ok(at.known[j] === motion.state[f * 20 + j]);
      if (at.known[j]) assert.ok(Math.hypot(...p.map((v, k) => v - at.joints[j][k])) < 1e-6);
    }
  }
  for (let t = 0; t < motion.duration; t += 1 / 240) {
    const hand = sampleAt(ready, t).joints[J.rightHand];
    if (before) widest = Math.max(widest, Math.hypot(...hand.map((v, k) => v - before[k])));
    before = hand;
  }
  assert.ok(widest < 0.08, `a hand jumps ${widest} m within 1/240 s`);
});

test('parts that were not seen never look measured', async () => {
  const motion = await load('throw-gaps.rgm'), ready = prepare(motion), states = new Set();
  for (let t = 0; t <= motion.duration; t += 0.01) {
    const { joints, known } = sampleAt(ready, t), f = t * motion.frameRate;
    assert.ok(joints.flat().every(Number.isFinite));
    for (let j = 0; j < 20; j++) {
      const near = Math.min(motion.state[Math.floor(f) * 20 + j], motion.state[Math.min(Math.ceil(f), motion.frames - 1) * 20 + j]);
      assert.ok(known[j] <= Math.max(near, motion.state[Math.round(f) * 20 + j]));
      states.add(known[j]);
    }
  }
  assert.deepEqual([...states].sort(), [MISSING, ESTIMATED, MEASURED]);
});

test('front means the side the figure faces', () => {
  assert.ok(Math.abs(facingOf([0, 0.1, 1], [0, -0.1, 1])) < 1e-9);
  assert.ok(Math.abs(facingOf([-0.1, 0, 1], [0.1, 0, 1]) - Math.PI / 2) < 1e-9);
});

test('the camera keeps the figure in view and never goes below the floor', () => {
  const element = { addEventListener() {}, clientHeight: 400 };
  let changes = 0;
  const camera = new OrbitCamera(element, () => changes++);
  camera.turn(0, -9);
  assert.ok(camera.matrices(1.5).eye[2] >= 0.05);
  camera.turn(0, 9);
  const { matrix } = camera.matrices(1.5);
  assert.ok([...matrix].every(Number.isFinite));
  camera.zoom(1e-6);
  assert.equal(camera.zoomed, 0.2);
  camera.goTo({ azimuth: 20, height: 0.1 }, false);
  assert.equal(camera.step(0), true);
  while (camera.step(9999)) { /* finishes */ }
  assert.ok(Math.abs(camera.height - 0.1) < 1e-9);
  assert.ok(Math.abs(Math.cos(camera.azimuth) - Math.cos(20)) < 1e-9);
  const c = camera.centre, m = camera.matrices(0.5).matrix, w = m[3] * c[0] + m[7] * c[1] + m[11] * c[2] + m[15];
  assert.ok(w > 0 && Math.abs((m[0] * c[0] + m[4] * c[1] + m[8] * c[2] + m[12]) / w) < 1e-3, 'centre of the figure is in the middle');
  assert.ok(changes >= 4);
});

test('nothing the movement reaches is hidden behind the controls', async () => {
  for (const name of ['throw-standard.rgm', 'throw-gaps.rgm']) {
    const motion = await load(name), ready = prepare(motion);
    for (const [width, height, top, bottom] of [[390, 420, 54, 30], [320, 340, 96, 30], [1280, 700, 54, 30]]) {
      const camera = new OrbitCamera({ addEventListener() {}, clientHeight: height }, () => {});
      Object.assign(camera, { room: ready.room, covered: { top: top / height, bottom: bottom / height } });
      for (let f = 0; f < motion.frames; f += 3) for (let azimuth = 0; azimuth < 6; azimuth++) {
        Object.assign(camera, { azimuth, height: 0.12, centre: ready.path[f] });
        const { matrix: m } = camera.matrices(width / height);
        for (let j = 0; j < 20; j++) {
          if (motion.state[f * 20 + j] === MISSING) continue;
          const [x, y, z] = motion.at(f, j), w = m[3] * x + m[7] * y + m[11] * z + m[15];
          const across = ((m[0] * x + m[4] * y + m[8] * z + m[12]) / w + 1) / 2 * width, down = (1 - (m[1] * x + m[5] * y + m[9] * z + m[13]) / w) / 2 * height;
          assert.ok(across > 0 && across < width && down > top && down < height - bottom, `${name} ${width}×${height}: joint ${j} in frame ${f} is at ${across.toFixed(0)}, ${down.toFixed(0)}`);
        }
      }
    }
  }
});

test('every joint has a name for notes', () => { assert.equal(new Set(JOINT_LABELS).size, 20); });
