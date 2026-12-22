import assert from 'node:assert/strict';
import test from 'node:test';
import { choosePerson, countSeen, coverage, ENOUGH, followPerson, framing, jointsOf, LINES, useful } from '../src/capture-joints.js';
import { JOINT as J, JOINTS } from '../src/motion-codec.js';

// The 33 points of the pose model, in its published order.
const NAMES = ['nose', 'left eye inner', 'left eye', 'left eye outer', 'right eye inner', 'right eye', 'right eye outer', 'left ear', 'right ear',
  'mouth left', 'mouth right', 'left shoulder', 'right shoulder', 'left elbow', 'right elbow', 'left wrist', 'right wrist', 'left pinky', 'right pinky',
  'left index', 'right index', 'left thumb', 'right thumb', 'left hip', 'right hip', 'left knee', 'right knee', 'left ankle', 'right ankle',
  'left heel', 'right heel', 'left foot index', 'right foot index'];
// Every point has a place of its own, so a mix-up cannot go unnoticed.
const landmarks = change => NAMES.map((name, i) => ({ x: 0.1 + i / 50, y: 0.9 - i / 50, z: 9, visibility: 0.9, presence: 0.8, ...change?.(name, i) }));
const at = name => { const i = NAMES.indexOf(name); return [(0.1 + i / 50) * 640, (0.9 - i / 50) * 360]; };
const near = (got, want) => assert.ok(Math.hypot(got[0] - want[0], got[1] - want[1]) < 1e-9, `${got} instead of ${want}`);

test('takes 20 joints from the 33 points of the model', () => {
  const joints = jointsOf(landmarks(), 640, 360);
  assert.equal(joints.length, JOINTS);
  const expected = { nose: 'nose', leftShoulder: 'left shoulder', rightShoulder: 'right shoulder', leftElbow: 'left elbow', rightElbow: 'right elbow',
    leftWrist: 'left wrist', rightWrist: 'right wrist', leftHand: 'left index', rightHand: 'right index', leftHip: 'left hip', rightHip: 'right hip',
    leftKnee: 'left knee', rightKnee: 'right knee', leftAnkle: 'left ankle', rightAnkle: 'right ankle', leftHeel: 'left heel', rightHeel: 'right heel',
    leftToe: 'left foot index', rightToe: 'right foot index' };
  assert.equal(Object.keys(expected).length, JOINTS - 1);
  for (const [joint, name] of Object.entries(expected)) near(joints[J[joint]], at(name));
  const [a, b] = [at('left ear'), at('right ear')];
  near(joints[J.head], [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2]);
  for (const joint of joints) assert.ok(Math.abs(joint[2] - 0.72) < 1e-9, 'confidence is visibility times presence');
});

test('no point of the face except the nose has any influence', () => {
  const plain = jointsOf(landmarks(), 640, 360);
  const other = jointsOf(landmarks(name => /eye|mouth/.test(name) ? { x: 0.5, y: 0.5, visibility: 0.1 } : {}), 640, 360);
  assert.deepEqual(other, plain);
  // A single ear cannot be read back: only the middle of both leaves the phone.
  const turned = jointsOf(landmarks((name, i) => name === 'left ear' ? { x: 0.1 + i / 50 + 0.05 } : name === 'right ear' ? { x: 0.1 + i / 50 - 0.05 } : {}), 640, 360);
  near(turned[J.head], plain[J.head]);
});

test('drops what is outside the picture and works without presence', () => {
  const joints = jointsOf(landmarks(name => ({ 'left wrist': { x: -0.01 }, 'right ankle': { y: 1.001 }, nose: { visibility: 0 }, 'left knee': { presence: undefined } })[name]), 640, 360);
  assert.equal(joints[J.leftWrist], null);
  assert.equal(joints[J.rightAnkle], null);
  assert.equal(joints[J.nose], null);
  assert.equal(joints[J.leftKnee][2], 0.9);
  assert.equal(countSeen(joints), JOINTS - 3);
  const hidden = jointsOf(landmarks(name => name === 'right ear' ? { visibility: 0.2 } : {}), 640, 360);
  assert.ok(Math.abs(hidden[J.head][2] - 0.16) < 1e-9, 'the less certain ear decides about the head');
});

/** A standing figure of the given height with its middle at x, y. */
function figure(x, y, height, change = {}) {
  const up = { head: 1, nose: 0.98, Shoulder: 0.85, Elbow: 0.68, Wrist: 0.53, Hand: 0.48, Hip: 0.55, Knee: 0.3, Ankle: 0.06, Heel: 0.01, Toe: 0 };
  return Object.keys(J).map(name => {
    if (name in change && change[name] === null) return null;
    const side = name.startsWith('left') ? 1 : name.startsWith('right') ? -1 : 0, part = name.replace(/^left|^right/, '');
    return [x + side * height * (part === 'Shoulder' ? 0.1 : 0.06), y + height / 2 - up[part] * height, change[name] ?? 0.9];
  });
}

test('shows the large person in the middle', () => {
  const near = figure(320, 180, 300), aside = figure(60, 180, 280), far = figure(330, 150, 90);
  assert.equal(choosePerson([aside, far, near], 640, 360), near);
  assert.equal(choosePerson([far, aside], 640, 360), aside);
  assert.equal(choosePerson([], 640, 360), null);
  assert.equal(choosePerson([new Array(JOINTS).fill(null)], 640, 360), null);
});

test('stays with one person while somebody else walks past', () => {
  const frames = Array.from({ length: 90 }, (_, i) => {
    const time = i / 30, athlete = figure(320 + 60 * Math.sin(time * 4), 190, 220), passer = figure(-40 + 720 * (i - 30) / 25, 185, 330);
    const people = [];
    if (i % 17) people.push(athlete); // now and then the athlete is missed
    if (i > 32 && i < 53) people.unshift(passer);
    return { time, people, athlete };
  });
  const chosen = followPerson(frames, 640, 360);
  frames.forEach((frame, i) => assert.equal(chosen[i], i % 17 ? frame.athlete : null, `frame ${i}`));
});

test('finds the person again after a gap and never invents one', () => {
  const frames = [0, 0.1, 0.2, 2, 2.1].map((time, i) => ({ time, people: [figure(i < 3 ? 100 : 500, 180, 200)] }));
  assert.ok(followPerson(frames, 640, 360).every(Boolean));
  assert.deepEqual(followPerson([{ time: 0, people: [] }, { time: 0.1, people: [] }], 640, 360), [null, null]);
});

test('counts frames that show the whole body', () => {
  const whole = figure(320, 180, 300), noFeet = figure(320, 180, 300, { leftAnkle: null, leftHeel: 0.1 }), heels = figure(320, 180, 300, { leftAnkle: 0.2, rightAnkle: null });
  const few = figure(320, 180, 300, Object.fromEntries(['head', 'nose', 'leftElbow', 'rightElbow', 'leftWrist', 'rightWrist', 'leftHand'].map(name => [name, null])));
  assert.ok(useful(whole) && useful(heels));
  assert.ok(!useful(noFeet), 'one foot is not enough');
  assert.equal(countSeen(few), ENOUGH - 1);
  assert.equal(coverage([whole, heels, noFeet, few, null]), 0.4);
  assert.equal(coverage([]), 0);
});

test('tells what to change', () => {
  const say = (...figureArguments) => framing(figure(...figureArguments), 640, 360).text;
  assert.deepEqual(framing(figure(320, 180, 300), 640, 360), { good: true, text: '全身が入っています' });
  assert.equal(framing(null, 640, 360).text, '人が映っていません');
  assert.equal(say(320, 180, 300, { leftAnkle: null, leftHeel: null }), '足が切れています');
  assert.equal(say(320, 220, 280), '足が切れています');
  assert.equal(say(320, 130, 260, { head: null, nose: null }), '頭が切れています');
  assert.equal(say(320, 180, 120), 'もっと近づけてください');
  assert.equal(say(14, 180, 300), '体が横にはみ出しています');
});

test('lines connect existing joints once', () => {
  assert.ok(LINES.flat().every(j => Number.isInteger(j) && j >= 0 && j < JOINTS));
  assert.equal(new Set(LINES.map(row => [...row].sort((a, b) => a - b).join())).size, LINES.length);
  assert.equal(new Set(LINES.flat()).size, JOINTS);
});
