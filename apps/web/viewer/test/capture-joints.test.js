import assert from 'node:assert/strict';
import test from 'node:test';
import { framing } from '../src/capture-device.js';
import { bodyDirection, choosePerson, companyOf, countSeen, coverage, distinct, ENOUGH, followPerson, jointsOf, LINES, othersThan, useful } from '../src/capture-joints.js';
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
function figure(x, y, height, change = {}, sure = 0.9) {
  const up = { head: 1, nose: 0.98, Shoulder: 0.85, Elbow: 0.68, Wrist: 0.53, Hand: 0.48, Hip: 0.55, Knee: 0.3, Ankle: 0.06, Heel: 0.01, Toe: 0 };
  return Object.keys(J).map(name => {
    if (name in change && change[name] === null) return null;
    const side = name.startsWith('left') ? 1 : name.startsWith('right') ? -1 : 0, part = name.replace(/^left|^right/, '');
    return [x + side * height * (part === 'Shoulder' ? 0.1 : 0.06), y + height / 2 - up[part] * height, change[name] ?? sure];
  });
}
const upsideDown = person => { const middle = (person[J.head][1] + person[J.leftToe][1]) / 2; return person.map(([x, y, c]) => [x, 2 * middle - y, c]); };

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

test('follows the athlete although the model finds somebody at the side more often', () => {
  // As measured with two photographed people: the one who moves is overlooked in
  // half of the pictures, the one who stands and watches never is.
  const athletes = [], frames = Array.from({ length: 75 }, (_, i) => {
    const time = i / 15, athlete = figure(269 + 128 * Math.sin(time * 2.6), 180, 250), watcher = figure(525, 180, 250);
    athletes.push(i % 9 < 4 ? athlete : null);
    return { time, people: i % 9 < 4 ? [watcher, athlete] : [watcher] };
  });
  assert.deepEqual(followPerson(frames, 640, 360), athletes);
});

test('one odd sighting does not end a chain', () => {
  // Now and then the model takes a foot for a person, or finds one body twice.
  const athletes = [], frames = Array.from({ length: 60 }, (_, i) => {
    const time = i / 15, x = 300 + 100 * Math.sin(time * 2.6), athlete = figure(x, 180, 236);
    athletes.push(athlete);
    return { time, people: i % 20 === 10 ? [figure(x - 9, 262, 70)] : distinct(i % 7 ? [athlete] : [upsideDown(figure(x, 180, 236, {}, 0.7)), athlete]) };
  });
  const followed = followPerson(frames, 640, 360);
  followed.forEach((person, i) => assert.equal(person, i % 20 === 10 ? null : athletes[i], `frame ${i}`));
});

test('one body that is found twice is one person', () => {
  const athlete = figure(320, 180, 300), ghost = upsideDown(figure(324, 184, 296, {}, 0.65)), other = figure(500, 180, 280);
  assert.deepEqual(distinct([ghost, athlete]), [athlete]);
  assert.equal(distinct([ghost, other, athlete]).length, 2);
  assert.deepEqual(distinct([new Array(JOINTS).fill(null)]), []);
});

test('notices other people, but not things and not a crowd far away', () => {
  const athlete = figure(320, 180, 300), beside = figure(520, 180, 280), sitting = figure(520, 200, 150), far = figure(520, 150, 90);
  const chair = figure(520, 180, 280, Object.fromEntries(['head', 'nose', 'leftHand', 'rightHand', 'leftWrist', 'rightWrist', 'leftToe'].map(name => [name, null])));
  assert.deepEqual(othersThan(athlete, [athlete, beside, far, chair]), [beside]);
  assert.deepEqual(othersThan(athlete, [athlete, sitting]), [sitting]);
  assert.deepEqual(othersThan(athlete, [upsideDown(athlete)]), [], 'the same body');
  assert.deepEqual(othersThan(null, [beside]), []);
});

test('measures how much somebody else was in the way', () => {
  const frames = Array.from({ length: 40 }, (_, i) => ({ time: i / 15, searched: i % 10 === 5, people: [figure(320, 180, 300), ...i % 20 === 5 ? [figure(500, 180, 300)] : []] }));
  const { times, share, likeness } = companyOf(frames, frames.map(frame => frame.people[0]), 640, 360);
  assert.deepEqual([times, share], [2, 0.5]);
  assert.ok(likeness > 0.7 && likeness < 0.8, `${likeness}`);
  // Where the athlete was not found, nobody knows who the others are.
  assert.equal(companyOf(frames, frames.map(() => null), 640, 360).times, 0);
  // Whoever is found where nobody searched says nothing about the share.
  assert.equal(companyOf(frames.map(frame => ({ ...frame, searched: false })), frames.map(frame => frame.people[0]), 640, 360).times, 0);
});

test('tells from several sightings where the head is', () => {
  const athlete = figure(320, 180, 300), near = (got, want) => assert.ok(Math.hypot(got[0] - want[0], got[1] - want[1]) < 0.1, `${got}`);
  near(bodyDirection([athlete, athlete, athlete]), [0, -1]);
  near(bodyDirection([athlete, upsideDown(athlete), athlete, null, athlete]), [0, -1]);
  near(bodyDirection(new Array(3).fill(upsideDown(athlete))), [0, 1]);
  near(bodyDirection(new Array(3).fill(athlete.map(([x, y, c]) => [360 - y, x, c]))), [1, 0]);
  near(bodyDirection(new Array(3).fill(figure(320, 180, 300, { leftAnkle: null, rightAnkle: null }))), [0, -1]);
  assert.equal(bodyDirection([athlete, athlete]), null, 'too few');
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

test('asks to come closer by the same rule however the phone is held', () => {
  // The long side of the picture covers about 67 degrees.
  const pixels = (stature, metres) => stature * 0.93 * 320 / (metres * Math.tan(33.5 * Math.PI / 180));
  for (const [stature, metres, near] of [[1.7, 3, true], [1.7, 4, true], [1.4, 4, true], [1.7, 6, false], [1.4, 5, false]]) {
    const texts = [[640, 360], [360, 640]].map(size => framing(figure(size[0] / 2, size[1] / 2, pixels(stature, metres)), ...size).text);
    assert.deepEqual(texts, new Array(2).fill(near ? '全身が入っています' : 'もっと近づけてください'), `${stature} m at ${metres} m`);
  }
});

test('lines connect existing joints once', () => {
  assert.ok(LINES.flat().every(j => Number.isInteger(j) && j >= 0 && j < JOINTS));
  assert.equal(new Set(LINES.map(row => [...row].sort((a, b) => a - b).join())).size, LINES.length);
  assert.equal(new Set(LINES.flat()).size, JOINTS);
});
