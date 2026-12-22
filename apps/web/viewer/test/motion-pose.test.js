import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { ESTIMATED, JOINT as J, MEASURED, MISSING, Motion, parseCompact } from '../src/motion-codec.js';
import { BONES, BONE_JOINTS, dot, poseBones, restingJoints, scale, sub, supportOf, swing, unit } from '../src/motion-body.js';
import { prepare, sampleAt } from '../src/motion-player.js';
import { pickJoint, trailAt } from '../src/motion-pose.js';

const load = async name => parseCompact(await readFile(new URL(`../../../../testdata/motion/${name}.rgm`, import.meta.url)));
/** The same movement with some joints in another state; change(frame) lists them. */
function edited(motion, state, change) {
  const copy = Object.assign(new Motion(motion.frames, motion.frameRate), { position: motion.position.slice(), state: motion.state.slice() });
  for (let f = 0; f < copy.frames; f++) for (const j of change(f)) {
    copy.state[f * 20 + j] = state;
    if (state === MISSING) copy.position.fill(0, (f * 20 + j) * 3, (f * 20 + j) * 3 + 3);
  }
  return copy;
}
const degrees = (a, b) => Math.acos(Math.min(Math.max(dot(unit(a), unit(b)), -1), 1)) * 180 / Math.PI;
const still = restingJoints();
/** Where a direction of the resting figure points after a part was posed. */
const turned = (matrices, bone, v) => { const i = BONES.indexOf(bone) * 12; return [0, 1, 2].map(r => matrices[i + r * 4] * v[0] + matrices[i + r * 4 + 1] * v[1] + matrices[i + r * 4 + 2] * v[2]); };
const HANDS_AND_FEET = [J.leftHand, J.rightHand, J.leftHeel, J.rightHeel, J.leftToe, J.rightToe];

test('a part is solid only when every joint that places or turns it was measured', () => {
  const part = (known, name) => supportOf(known)[BONES.indexOf(name)], all = () => new Uint8Array(20).fill(MEASURED);
  const but = (state, ...joints) => { const known = all(); for (const j of joints) known[j] = state; return known; };
  assert.deepEqual([...supportOf(all())], BONES.map(() => 1));
  for (const [i, joints] of BONE_JOINTS.entries()) for (const j of joints) assert.ok(supportOf(but(ESTIMATED, j))[i] < 1, `${BONES[i]} with joint ${j} only estimated`);
  for (const [name, ...joints] of [['head', J.nose], ['handL', J.leftHand], ['handR', J.rightHand], ['footL', J.leftHeel], ['footL', J.leftToe], ['footR', J.rightHeel, J.rightToe], ['pelvis', J.leftShoulder]]) {
    assert.equal(part(but(ESTIMATED, ...joints), name), 0.5, `${name} is hatched when its direction is estimated`);
    assert.equal(part(but(MISSING, ...joints), name), 0.5, `${name} is hatched when nobody saw its direction`);
  }
  // Without the joint it sits on, nobody knows where the part is.
  for (const [name, j] of [['handL', J.leftWrist], ['footR', J.rightAnkle], ['head', J.head], ['forearmL', J.leftWrist], ['elbowL', J.leftWrist], ['thighL', J.leftKnee]]) assert.equal(part(but(MISSING, j), name), 0, name);
  assert.equal(part(but(MISSING, J.leftWrist), 'upperArmL'), 1);
});

test('every part names exactly the joints that turn it', async () => {
  const motion = await load('throw-standard'), ready = prepare(motion), turns = BONES.map(() => new Set());
  for (const f of [5, 40, 60, 80]) {
    const { joints } = sampleAt(ready, f / motion.frameRate), before = poseBones(joints).slice();
    for (let j = 0; j < 20; j++) for (let k = 0; k < 3; k++) {
      const moved = joints.map(p => [...p]);
      moved[j][k] += 0.03;
      const after = poseBones(moved);
      BONES.forEach((_, i) => { for (let c = 0; c < 12; c++) if (c % 4 < 3 && Math.abs(after[i * 12 + c] - before[i * 12 + c]) > 1e-3) turns[i].add(j); });
    }
  }
  BONES.forEach((bone, i) => assert.deepEqual([...turns[i]].sort((a, b) => a - b), [...BONE_JOINTS[i]].sort((a, b) => a - b), bone));
});

test('hands, feet and a face that nobody saw rest instead of pointing somewhere', async () => {
  const motion = edited(await load('throw-standard'), MISSING, () => [...HANDS_AND_FEET, J.nose]), ready = prepare(motion);
  for (let t = 0; t <= motion.duration; t += 1 / 60) {
    const { joints, known } = sampleAt(ready, t), pose = poseBones(joints), p = j => joints[j];
    for (const [s, k] of [['L', 0], ['R', 1]]) {
      const fold = degrees(turned(pose, 'hand' + s, sub(still[J.leftHand + k], still[J.leftWrist + k])), sub(p(J.leftWrist + k), p(J.leftElbow + k)));
      assert.ok(fold < 3, `hand ${s} is ${fold.toFixed(0)}° off the forearm at ${t.toFixed(2)} s`);
      const square = degrees(turned(pose, 'foot' + s, sub(still[J.leftToe + k], still[J.leftHeel + k])), sub(p(J.leftKnee + k), p(J.leftAnkle + k)));
      assert.ok(square > 60 && square < 120, `foot ${s} is at ${square.toFixed(0)}° to the shank at ${t.toFixed(2)} s`);
      assert.ok(p(J.leftToe + k)[2] >= Math.min(p(J.leftAnkle + k)[2], 0.01), 'a resting foot does not dip into the floor');
    }
    const ahead = degrees(turned(pose, 'head', sub(still[J.nose], still[J.head])), turned(pose, 'chest', [1, 0, 0]));
    assert.ok(ahead < 3, `the face is ${ahead.toFixed(0)}° off the chest at ${t.toFixed(2)} s`);
    const support = supportOf(known);
    for (const name of ['handL', 'handR', 'footL', 'footR', 'head']) assert.ok(support[BONES.indexOf(name)] <= 0.5, `${name} is never solid`);
  }
});

test('half a trunk stands upright instead of leaning to some place in the room', async () => {
  const motion = edited(await load('throw-standard'), MISSING, () => [0, 1, 2, 3, 4, 5, 6, 7, 8, 9]), ready = prepare(motion);
  for (let f = 0; f < motion.frames; f += 5) {
    const { joints, known } = sampleAt(ready, f / motion.frameRate);
    assert.ok(degrees(turned(poseBones(joints), 'pelvis', [0, 0, 1]), [0, 0, 1]) < 1);
    assert.equal(supportOf(known)[BONES.indexOf('pelvis')], 0.5);
    assert.equal(supportOf(known)[BONES.indexOf('chest')], 0);
  }
});

test('after a gap a limb goes on from where it was seen, not from where it was before', async () => {
  const motion = await load('throw-standard');
  // Somebody who crosses the room at 4 metres per second while a leg is hidden.
  for (let i = 0; i < motion.position.length; i += 3) motion.position[i] += Math.floor(i / 60) / motion.frameRate * 4;
  const leg = [J.leftKnee, J.leftAnkle, J.leftHeel, J.leftToe], hidden = edited(motion, MISSING, f => f >= 30 && f < 60 ? leg : []), ready = prepare(hidden);
  for (const j of leg) for (const [from, to] of [[60, 61], [28, 29]]) for (let u = 0; u <= 1; u += 0.1) {
    const p = sampleAt(ready, (from + u) / motion.frameRate).joints[j], a = motion.at(from, j), b = motion.at(to, j);
    const off = Math.hypot(...p.map((v, k) => v - a[k] * (1 - u) - b[k] * u));
    assert.ok(off < 0.04, `joint ${j} is ${(off * 100).toFixed(1)} cm off between frames ${from} and ${to}`);
  }
});

test('no limb spins about its own axis from one picture to the next', async () => {
  const limbs = { upperArmL: [2, 4], upperArmR: [3, 5], forearmL: [4, 6], forearmR: [5, 7], handL: [6, 8], handR: [7, 9], thighL: [10, 12], thighR: [11, 13], shankL: [12, 14], shankR: [13, 15] };
  const helpers = ['shoulderL', 'shoulderR', 'elbowL', 'elbowR', 'hipL', 'hipR', 'kneeL', 'kneeR'], axes = [[1, 0, 0], [0, 1, 0], [0, 0, 1]];
  for (const name of ['throw-standard', 'throw-gaps', 'jump-gaps', 'cartwheel-gaps']) {
    const motion = await load(name), ready = prepare(motion);
    let before;
    for (let t = 0; t <= motion.duration; t += 1 / 60) {
      const { joints, known } = sampleAt(ready, t), now = { joints, known, pose: poseBones(joints).slice() };
      if (before) for (const [bone, [a, b]] of Object.entries(limbs)) {
        if (Math.min(known[a], known[b], before.known[a], before.known[b]) < MEASURED) continue;
        // The front of the limb, compared after the limb itself was turned to where it is now.
        const along = at => unit(sub(at.joints[b], at.joints[a])), front = at => { const x = turned(at.pose, bone, axes[0]); return sub(x, scale(along(at), dot(x, along(at)))); };
        const spin = degrees(swing(along(before), along(now), front(before)), front(now));
        assert.ok(spin < 25, `${name}: ${bone} spins ${spin.toFixed(0)}° within a 60th of a second at ${t.toFixed(2)} s`);
      }
      // Shoulders, elbows, hips and knees must not turn over either: less than a quarter turn.
      if (before) for (const bone of helpers) assert.ok(axes.reduce((sum, v) => sum + dot(unit(turned(now.pose, bone, v)), unit(turned(before.pose, bone, v))), 0) > 1, `${name}: ${bone} turns over at ${t.toFixed(2)} s`);
      before = now;
    }
  }
});

test('a trail tells measured from estimated stretches and leaves out the rest', async () => {
  const motion = await load('throw-standard'), hand = J.rightHand;
  const mixed = edited(edited(motion, ESTIMATED, f => f >= 50 && f <= 60 ? [hand] : []), MISSING, f => f >= 45 && f < 50 ? [hand] : []), ready = prepare(mixed), points = trailAt(ready, hand, 62 / motion.frameRate);
  assert.equal(points.length, 56);
  points.forEach((point, i) => {
    const at = 62 - 0.55 * motion.frameRate * (1 - i / 55), state = Math.min(mixed.state[Math.floor(at) * 20 + hand], mixed.state[Math.ceil(at) * 20 + hand]);
    if (Math.abs(at - Math.round(at)) < 1e-3) return;
    assert.equal(point === null ? MISSING : point[4] ? MEASURED : ESTIMATED, state, `frame ${at.toFixed(2)}`);
  });
  const seen = points.filter(Boolean);
  for (let i = 1; i < seen.length; i++) assert.ok(seen[i][3] >= seen[i - 1][3], 'dashes are laid along the way');
  assert.equal(trailAt(ready, hand, 0).filter(Boolean).length, 1, 'nothing before the start');
});

test('a tap means the joint in front, and the nearest one otherwise', () => {
  const spots = Array(20).fill(null);
  // The two hips from the side: nearly one place on the screen, 18 cm apart in depth.
  spots[J.leftHip] = [200, 300, 3.0]; spots[J.rightHip] = [205, 301, 3.18];
  assert.equal(pickJoint(spots, 206, 301), J.leftHip);
  assert.equal(pickJoint(spots, 192, 297), J.leftHip);
  // A joint that is clearly beside it can still be chosen, even when it is behind.
  spots[J.rightKnee] = [240, 380, 3.2]; spots[J.leftKnee] = [205, 380, 3.0];
  assert.equal(pickJoint(spots, 238, 381), J.rightKnee);
  assert.equal(pickJoint(spots, 100, 100), -1);
});
