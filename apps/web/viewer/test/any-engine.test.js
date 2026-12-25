import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { AnyEngine, comparisonOf } from '../src/any-engine.js';
import { differenceKey, differenceWords, onlyWords, paceWords, tempoWords, timeWords, unseenJoints } from '../src/any-findings.js';
import { learn } from '../src/any-languages.js';
import { Speech } from '../src/any-speech.js';
import { EngineError } from '../src/engine.js';
import { jointNumber } from '../src/motion-words.js';

// Recorded from motion/compare: the right elbow is 20 cm lower for a while, the left knee
// straighter, and a part of the movement slower.
const recorded = JSON.parse(await readFile(new URL('any/comparison.json', import.meta.url)));
await learn('ja');
const ja = new Speech('ja'), en = new Speech('en');

test('a comparison is counted in steps of the player', () => {
  const { matched, turns, findings, tempo } = comparisonOf(recorded);
  assert.equal(matched.length, turns.length);
  assert.deepEqual(findings.map(({ joint }) => joint), [5, 18]);
  findings.forEach((finding, i) => {
    const { teacher, learner, at } = recorded.findings[i];
    assert.deepEqual([matched[finding.from], matched[finding.to]], [[teacher[0], learner[0]], [teacher[1], learner[1]]]);
    assert.deepEqual(matched[finding.at], at);
    assert.ok(finding.from <= finding.at && finding.at <= finding.to);
  });
  assert.deepEqual([tempo.length, tempo[0].percent, tempo[0].wait], [1, -15, 0]);
  assert.deepEqual([jointNumber('left_shoulder'), jointNumber('hips'), jointNumber('tail')], [2, 20, -1]);
});

test('findings become sentences with the smallest difference that could be told', () => {
  const { matched, findings, tempo } = comparisonOf(recorded), [elbow, leg] = findings;
  assert.equal(timeWords(ja, elbow, matched, 30), '1.5秒〜2.3秒');
  assert.deepEqual(differenceWords(ja, elbow.differences[0]), { text: '右ひじ: 20cm低い', limit: 'ここで見分けられる最小の違い: 9cm' });
  assert.deepEqual(differenceWords(en, leg.differences[1]).text, 'Left heel: 30\u00a0cm away, mostly to the front');
  assert.equal(tempoWords(en, tempo[0]).replace(/\s/g, ' '), '15% slower');
  assert.equal(tempoWords(ja, { percent: 0, wait: 800 }), '0.8秒長く止まっている');
  assert.equal(tempoWords(ja, { percent: 0, wait: -800 }), '止まる時間が0.8秒短い');
});

test('every direction of every measure has its own words', () => {
  const cases = [
    [{ joint: 'left_elbow', measure: 'height', size: 60 }, 'diff.higher'], [{ joint: 'left_elbow', measure: 'height', size: -60 }, 'diff.lower'],
    [{ joint: 'left_knee', measure: 'bend', size: 20 }, 'diff.bent'], [{ joint: 'left_knee', measure: 'bend', size: -20 }, 'diff.straight'],
    [{ joint: 'hips', measure: 'turn', size: 20 }, 'diff.turnedLeft'], [{ joint: 'hips', measure: 'turn', size: -20 }, 'diff.turnedRight'],
    [{ joint: 'left_hand', measure: 'place', size: 200, forward: 190, out: -60 }, 'diff.forward'], [{ joint: 'left_hand', measure: 'place', size: 200, forward: -200 }, 'diff.back'],
    [{ joint: 'right_hand', measure: 'place', size: 200, out: 200 }, 'diff.outward'], [{ joint: 'right_hand', measure: 'place', size: 200, out: -200 }, 'diff.inward'],
    [{ joint: 'head', measure: 'place', size: 200, out: 200 }, 'diff.left'], [{ joint: 'hips', measure: 'place', size: 200, out: -200 }, 'diff.right'],
  ];
  for (const [difference, key] of cases) {
    assert.equal(differenceKey(difference), key);
    // The size is never negative: the words say which way.
    assert.doesNotMatch(differenceWords(en, { limit: 50, ...difference }).text, /-\d/);
  }
});

test('what is silent is named: arms and legs with their share of the time, hands and feet apart', () => {
  const limits = [{ joint: 'left_hand', percent: 0 }, { joint: 'head', percent: 90 }, { joint: 'left_elbow', percent: 23 }, { joint: 'right_elbow', percent: 50 }, { joint: 'right_toe', percent: 0 }];
  const { hardly, ends } = unseenJoints(en, limits);
  assert.deepEqual([hardly.map(text => text.replace(/\s/g, ' ')), ends], [['Left elbow (23%)'], ['Left hand', 'Right toes']]);
  assert.deepEqual(unseenJoints(ja, []), { hardly: [], ends: [] });
});

test('what only one of the two does is found among the steps, and so is the pace', () => {
  // The learner leaves out ten frames after the third, and does ten of its own at the end.
  const matches = [...Array.from({ length: 13 }, (_, i) => [i, Math.min(i, 2)]), ...Array.from({ length: 13 }, (_, i) => [Math.min(13 + i, 15), 3 + i])];
  const { only, pace } = comparisonOf({ matches, turns: matches.map(() => 0), findings: [], tempo: [], limits: [], notes: [], pace: { percent: -60, limit: 5 },
    only: [{ teacher: [2, 12], learner: [2, 2] }, { teacher: [15, 15], learner: [5, 15] }] });
  assert.deepEqual(only, [{ from: 2, to: 12, example: true, frames: 10 }, { from: 15, to: 25, example: false, frames: 10 }]);
  assert.deepEqual(only.map(part => onlyWords(en, part, [10, 20]).replace(/\s/g, ' ')), ['Only in the example, for 1.0 s', 'Only in the movement to compare, for 0.5 s']);
  assert.equal(timeWords(en, only[0], matches, 20).replace(/\s/g, ' '), 'At 0.1 s');
  // Where steps repeat both go on, and the longer stretch need not be that of the one who goes on for longer.
  const { only: stretches } = comparisonOf({ matches, turns: matches.map(() => 0), findings: [], tempo: [], limits: [], notes: [], only: [{ teacher: [0, 13], learner: [0, 3], about: 1740 }, { teacher: [13, 15], learner: [3, 15], about: -700 }] });
  assert.deepEqual(stretches, [{ from: 0, to: 13, at: 0, example: false, about: 1740 }, { from: 13, to: 25, at: 13, example: true, about: 700 }]);
  assert.deepEqual(stretches.map(part => onlyWords(en, part, [10, 20]).replace(/\s/g, ' ')), ['the movement to compare goes on for about 1.5 s', 'the example goes on for about 0.5 s'].map(what => `Somewhere in this stretch, ${what} longer. The steps are too much alike to tell where.`));
  assert.equal(paceWords(en, pace).replace(/\s/g, ' '), 'The whole movement is 60% slower');
  assert.equal(paceWords(ja, { percent: 25 }), '動き全体が25%速い');
  // A solver of an older version tells neither.
  const { only: none, pace: unknown } = comparisonOf({ matches: [[0, 0]], turns: [0], findings: [], tempo: [], limits: [], notes: [] });
  assert.deepEqual([none, unknown], [[], null]);
});

test('the solver is asked for the standard body, and for a mirror or free clocks', async () => {
  const asked = [], engine = new AnyEngine({ solve: async (files, options) => { asked.push(options); return {}; } });
  await engine.solve([1, 2], { mirror: true, stature: 1.7 });
  await engine.solve([1, 2, 3], { stature: 1.7 });
  assert.deepEqual(asked.map(({ signal, ...rest }) => rest), [{ stature: 1.7, standard: true, mirror: true, freeClocks: false }, { stature: 1.7, standard: true, mirror: false, freeClocks: true }]);
});

test('an older solver is told apart from a recording that does not work', async () => {
  const failing = error => new AnyEngine({ solve: async () => { throw error; } }).solve([], {});
  await assert.rejects(failing(new EngineError({ code: 'invalid_request', reason: 'invalid_request', message: 'options: json: unknown field "mirror"' })), { reason: 'not_available' });
  await assert.rejects(failing(new EngineError({ code: 'geometry_not_found', reason: 'no_places', message: 'x' })), { reason: 'no_places' });
  const stop = new AbortController(), waiting = new AnyEngine({ solve: (_, { signal }) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason))) }).solve([], { signal: stop.signal });
  stop.abort(new Error('enough'));
  await assert.rejects(waiting, /enough/);
});
