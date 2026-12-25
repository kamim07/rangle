import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { ESTIMATED, JOINT as J, JOINTS, MISSING, parseCompact } from '../src/motion-codec.js';
import { gapOf, HIPS, Match, placeOf, steadied, unwound } from '../src/motion-match.js';
import { pairOf } from './pair-fixture.js';

const load = async name => parseCompact(await readFile(new URL(`../../../../testdata/motion/${name}`, import.meta.url)));
const teacher = await load('throw-standard.rgm'), { learner, matched, stretch, when } = pairOf(teacher);
const far = (a, b) => Math.hypot(...a.map((v, k) => v - b[k]));

test('steadied values keep their ends and go on rising', () => {
  let seed = 7;
  const random = () => (seed = seed * 16807 % 2147483647) / 2147483647;
  for (let n = 1; n < 40; n++) for (const reach of [0, 1, 3, 50]) {
    let at = 0;
    const values = Array.from({ length: n }, () => at += Math.floor(random() * 3)), out = steadied(values, reach);
    assert.ok(Math.abs(out[0] - values[0]) + Math.abs(out.at(-1) - values.at(-1)) < 1e-9);
    out.forEach((v, i) => assert.ok(!i || v >= out[i - 1] - 1e-9));
  }
  assert.deepEqual(unwound([3, -3, -2]).map(v => v.toFixed(2)), ['3.00', '3.28', '4.28']);
});

test('both are at corresponding moments at any time, and neither moves in jerks', () => {
  const match = new Match(teacher, learner, matched);
  for (let step = 0; step < match.frames; step++) {
    const { frame, detail, seconds, teacher: { seconds: there } } = match.sample(match.timeOf(step));
    assert.deepEqual([frame, detail.step, detail.teacher, detail.learner], [step, step, ...matched[step]]);
    // Whole frames can be half a frame off; the steadied way is closer to the truth.
    assert.ok(Math.abs(when(there * 30) - seconds * 30) < 0.5, `step ${step}`);
  }
  let before, tempo;
  for (let t = 0; t <= match.duration; t += 1 / 60) {
    const { seconds, teacher: { seconds: there } } = match.sample(t);
    if (before) {
      assert.ok(Math.abs((seconds - before[0]) * 60 - 1) < 0.1, 'the clock is the learner\'s and runs evenly');
      const now = (there - before[1]) * 60;
      assert.ok(now > 0.7 && now < 1.1, `the teacher goes ${now} times as fast`);
      assert.ok(tempo === undefined || Math.abs(now - tempo) < 0.08, `at ${t.toFixed(2)} s from ${tempo} to ${now}`);
      tempo = now;
    }
    before = [seconds, there];
  }
});

test('laid on the learner, the same movement lies on itself wherever it was made', () => {
  const same = Array.from({ length: teacher.frames }, (_, f) => [f, f]);
  for (const angle of [0, 1.2, 3.1, -2.5]) {
    const match = new Match(teacher, pairOf(teacher, { angle, lower: 0, slower: [0, 0, 0] }).learner, same);
    for (let t = 0; t < match.duration; t += 0.05) {
      const { joints, laid, teacher: own } = match.sample(t);
      for (let j = 0; j < JOINTS; j++) assert.ok(far(joints[j], laid[j]) < 1e-6 && Math.abs(laid[j][2] - own.joints[j][2]) < 1e-12, `joint ${j} at ${t}`);
    }
  }
});

test('a difference stays where it is and keeps its size, and heights are never changed', () => {
  const match = new Match(teacher, learner, matched);
  for (let step = 0; step < match.frames; step++) {
    const shown = match.sample(match.timeOf(step)), { from, way } = gapOf(shown, J.rightElbow), inside = step > stretch[0] && step < stretch[1];
    assert.ok(Math.hypot(way[0], way[1]) < 0.03, `step ${step}: ${way}`);
    if (inside) assert.ok(Math.abs(way[2] - 0.12) < 0.02, `step ${step}: ${way}`);
    else if (step < stretch[0] - 5 || step > stretch[1] + 5) assert.ok(Math.abs(way[2]) < 0.03, `step ${step}: ${way}`);
    assert.deepEqual(from, placeOf(shown.joints, J.rightElbow));
    assert.ok(Math.hypot(...gapOf(shown, HIPS).way) < 0.02);
    assert.equal(shown.known.length, JOINTS + 1);
  }
  const at = match.clearest(J.rightElbow, 30, 70);
  assert.ok(at >= stretch[0] - 1 && at <= stretch[1] + 1, `clearest at ${at}`);
});

test('hips that were measured with noise do not shake the teacher', () => {
  const { learner } = pairOf(teacher, { lower: 0, slower: [0, 0, 0] }), same = Array.from({ length: teacher.frames }, (_, f) => [f, f]), calm = new Match(teacher, learner, same);
  let seed = 3;
  const noise = () => ((seed = seed * 16807 % 2147483647) / 2147483647 - 0.5) * 0.04;
  for (let f = 0; f < learner.frames; f++) for (const j of [J.leftHip, J.rightHip]) for (let k = 0; k < 2; k++) learner.position[(f * JOINTS + j) * 3 + k] += noise();
  const shaken = new Match(teacher, learner, same), shifts = [], hips = [];
  for (let step = 1; step < teacher.frames; step++) {
    const [now, before, still, was] = [shaken, shaken, calm, calm].map((m, i) => m.sample(m.timeOf(step - i % 2)));
    shifts.push(far(now.laid[J.head].map((v, k) => v - before.laid[J.head][k]), still.laid[J.head].map((v, k) => v - was.laid[J.head][k])));
    hips.push(far(now.joints[J.leftHip].map((v, k) => v - before.joints[J.leftHip][k]), still.joints[J.leftHip].map((v, k) => v - was.joints[J.leftHip][k])));
  }
  const mean = list => list.reduce((a, b) => a + b) / list.length;
  assert.ok(mean(shifts) < mean(hips) / 4, `the head moves by ${mean(shifts)} m, the hips by ${mean(hips)} m`);
});

test('the turns of a comparison are used when they are given', () => {
  const match = new Match(teacher, learner, matched, matched.map(() => -90));
  assert.ok(Math.abs(match.sample(1).turn - Math.PI / 2) < 1e-9, 'the learner was turned back by 90 degrees, so the teacher goes there');
  assert.throws(() => new Match(teacher, learner, matched, [1, 2]), RangeError);
});

test('nobody points at a joint that was not seen, and a guess is called one', () => {
  const { learner, matched } = pairOf(teacher), only = [[...matched[50]]], base = matched[50][1] * JOINTS;
  const gap = () => gapOf(new Match(teacher, learner, only).sample(0), J.leftWrist);
  assert.equal(gap().guessed, false);
  learner.state[base + J.leftWrist] = ESTIMATED;
  assert.equal(gap().guessed, true);
  learner.state[base + J.leftWrist] = MISSING;
  assert.equal(gap(), null);
});

test('what only the teacher does is played at its own speed', () => {
  // Forty frames that the learner leaves out, and five of a short wait.
  const list = [...Array.from({ length: 11 }, (_, i) => [i, i]), ...Array.from({ length: 40 }, (_, i) => [11 + i, 10]), ...Array.from({ length: 11 }, (_, i) => [51 + i, 11 + i]), ...Array.from({ length: 5 }, (_, i) => [62 + i, 21])];
  const { at } = new Match(teacher, learner, list);
  assert.ok(Math.abs(at[45] - at[15] - 1) < 0.01, `a second of the teacher took ${at[45] - at[15]} s`);
  assert.ok(at.at(-1) - at.at(-4) < 0.1, 'nobody waits for a moment that is over soon');
});

test('a list that is no list of moments is refused, and odd ones that are can be played', () => {
  for (const list of [[], [[0, 0], [2, 1], [1, 2]], [[0, 0], [1, 5], [2, 4]], [[0, 0], [teacher.frames, 3]], [[0, -1]], [[0.5, 1]], [[0, NaN]]]) assert.throws(() => new Match(teacher, learner, list), RangeError, JSON.stringify(list));
  // The learner stands still while the teacher goes on; then both pause; then only one moment.
  const waiting = new Match(teacher, learner, Array.from({ length: 40 }, (_, i) => [i, Math.max(i - 20, 0)]));
  assert.ok(waiting.at.every((t, i) => !i || t > waiting.at[i - 1]), 'every step has its own time');
  for (const list of [[[3, 3], [3, 3], [4, 4]], [[7, 8]]]) {
    const match = new Match(teacher, learner, list);
    for (let step = 0; step < list.length; step++) assert.ok(match.sample(match.timeOf(step)).joints.flat().every(Number.isFinite));
  }
});
