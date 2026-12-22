import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { AnyEngine, comparisonOf, jointNumber } from '../src/any-engine.js';
import { differenceKey, differenceWords, tempoWords, timeWords, unseenJoints } from '../src/any-findings.js';
import { Speech } from '../src/any-words.js';
import { EngineError } from '../src/engine.js';

// Recorded from motion/compare: the right elbow is 20 cm lower for a while, the left knee
// straighter, and a part of the movement slower.
const recorded = JSON.parse(await readFile(new URL('any/comparison.json', import.meta.url)));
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
  assert.deepEqual(unseenJoints(en, [{ joint: 'left_hand', percent: 20 }, { joint: 'head', percent: 90 }]), ['Left hand']);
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
