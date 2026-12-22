import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { JOINT as J, parseCompact } from '../src/motion-codec.js';
import { BONES, BONE_JOINTS, bodyMesh, poseBones, restingJoints } from '../src/motion-body.js';

const apply = (m, i, p) => [0, 1, 2].map(row => m[i * 12 + row * 4] * p[0] + m[i * 12 + row * 4 + 1] * p[1] + m[i * 12 + row * 4 + 2] * p[2] + m[i * 12 + row * 4 + 3]);
const near = (a, b, limit, text) => assert.ok(Math.hypot(a[0] - b[0], a[1] - b[1], a[2] - b[2]) <= limit, `${text}: ${a} is not ${b}`);
const ends = { upperArm: [J.leftShoulder, J.leftElbow], forearm: [J.leftElbow, J.leftWrist], thigh: [J.leftHip, J.leftKnee], shank: [J.leftKnee, J.leftAnkle] };

test('the surface is closed, faces outwards and has complete weights', () => {
  const mesh = bodyMesh(), started = performance.now();
  assert.equal(bodyMesh(), mesh, 'the surface is built once');
  assert.ok(performance.now() - started < 5);
  const edges = new Map();
  let volume = 0;
  const at = i => [mesh.position[i * 3], mesh.position[i * 3 + 1], mesh.position[i * 3 + 2]];
  for (let t = 0; t < mesh.index.length; t += 3) {
    const [a, b, c] = [mesh.index[t], mesh.index[t + 1], mesh.index[t + 2]], [p, q, r] = [at(a), at(b), at(c)];
    for (const [x, y] of [[a, b], [b, c], [c, a]]) edges.set(`${x},${y}`, (edges.get(`${x},${y}`) ?? 0) + 1);
    volume += (p[0] * (q[1] * r[2] - q[2] * r[1]) - p[1] * (q[0] * r[2] - q[2] * r[0]) + p[2] * (q[0] * r[1] - q[1] * r[0])) / 6;
  }
  for (const key of edges.keys()) assert.ok(edges.has(key.split(',').reverse().join(',')), 'open edge');
  assert.ok(volume > 0.03 && volume < 0.08, `volume ${volume} m³`);
  for (let i = 0; i < mesh.side.length; i++) {
    assert.equal(mesh.weights[i * 4] + mesh.weights[i * 4 + 1] + mesh.weights[i * 4 + 2] + mesh.weights[i * 4 + 3], 255);
    assert.ok(Math.abs(Math.hypot(mesh.normal[i * 3], mesh.normal[i * 3 + 1], mesh.normal[i * 3 + 2]) - 1) < 1e-3);
  }
});

test('resting joints leave the surface where it is', () => {
  const matrices = poseBones(restingJoints());
  for (let i = 0; i < BONES.length; i++) near(apply(matrices, i, [0.1, 0.2, 0.9]), [0.1, 0.2, 0.9], 1e-6, BONES[i]);
});

test('every limb follows its joints through a real take', async () => {
  const motion = parseCompact(await readFile(new URL('../../../../testdata/motion/throw-standard.rgm', import.meta.url)));
  const resting = restingJoints();
  for (let f = 0; f < motion.frames; f += 5) {
    const joints = Array.from({ length: 20 }, (_, j) => motion.at(f, j)), matrices = poseBones(joints);
    assert.ok(matrices.every(Number.isFinite));
    for (const [name, [from, to]] of Object.entries(ends)) {
      for (const [side, k] of [['L', 0], ['R', 1]]) {
        const bone = BONES.indexOf(name + side);
        near(apply(matrices, bone, resting[from + k]), joints[from + k], 1e-4, `${name}${side} start`);
        near(apply(matrices, bone, resting[to + k]), joints[to + k], 1e-4, `${name}${side} end`);
      }
    }
    near(apply(matrices, BONES.indexOf('head'), resting[J.nose]), joints[J.nose], 0.004, 'nose');
    // Rotations must not mirror the surface.
    for (let i = 0; i < BONES.length; i++) {
      const m = matrices.subarray(i * 12, i * 12 + 12);
      const d = m[0] * (m[5] * m[10] - m[6] * m[9]) - m[1] * (m[4] * m[10] - m[6] * m[8]) + m[2] * (m[4] * m[9] - m[5] * m[8]);
      assert.ok(d > 0.5 && d < 2, `${BONES[i]} determinant ${d}`);
    }
  }
});

test('each bone names the joints that support it', () => {
  assert.equal(BONE_JOINTS.length, BONES.length);
  for (const row of BONE_JOINTS) assert.ok(row.length >= 2 && row.every(j => j >= 0 && j < 20));
});
