import assert from 'node:assert/strict';
import test from 'node:test';
import { DetectorPool } from '../src/capture-detector.js';
import { confined, explained, Pose, PoseError, sameJoints } from '../src/capture-pose.js';
import { JOINTS } from '../src/motion-codec.js';

/** Builds detectors from a plan: one entry per detector that gets created. */
function pool(plan, options = {}) {
  const made = [];
  const it = new DetectorPool({ cores: 8, memory: 8, files: { stop() {} }, ...options, make: parallel => {
    const step = plan[made.length] ?? {}, detector = { parallel, closed: false, step,
      async open(model) { detector.model = model; if (step.open) throw new PoseError(step.open, step.open); },
      async detect() { return { people: [step.name], each: step.each ?? 100 }; },
      async tune() { if (step.tune === 'crash') { detector.close(); throw new Error('lost'); } return { chip: step.tune ?? 'CPU', each: step.each ?? 90 }; },
      close() { detector.closed = true; } };
    made.push(detector);
    return detector;
  } });
  return { it, made };
}

test('works in a worker, and on the page where the worker is not confined', async () => {
  const good = pool([{}]);
  await good.it.open();
  assert.equal(good.it.parallel, true);
  const bare = pool([{ open: 'not_confined' }, {}]);
  await bare.it.open();
  assert.equal(bare.it.parallel, false);
  assert.equal(bare.made[0].closed, true, 'the unconfined worker is gone');
  assert.equal(bare.it.reason, 'not_confined');
});

test('refuses to work at all when nothing is confined, or without the model', async () => {
  const nowhere = pool([{ open: 'not_confined' }, { open: 'not_confined' }]);
  await assert.rejects(nowhere.it.open(), error => error.code === 'not_confined');
  assert.ok(nowhere.made.every(detector => detector.closed));
  const missing = pool([{ open: 'model_missing' }]);
  await assert.rejects(missing.it.open(), error => error.code === 'model_missing');
  assert.equal(missing.made.length, 1, 'a second try would not find it either');
  const cut = pool([{ open: 'not_loaded' }]);
  await assert.rejects(cut.it.open(), error => error.code === 'not_loaded');
  assert.equal(cut.made.length, 1, 'and the page has the same connection');
});

test('uses a second worker when the processor calculates, and only then', async () => {
  const members = async (step, options) => {
    const { it } = pool([step, step, step], options);
    await it.open();
    await it.tune([]);
    return it.members.length;
  };
  assert.equal(await members({ each: 120 }), 2);
  assert.equal(await members({ each: 120, tune: 'GPU' }), 1);
  assert.equal(await members({ each: 120 }, { cores: 2 }), 1);
  const { it } = pool([{ each: 120 }, { each: 120 }, { each: 120 }]);
  await it.open();
  await it.tune([]);
  await it.detect({}, it.members[1]);
  assert.equal(it.pace, it.each / 2);
  it.members[0].close();
  assert.equal(it.pace, it.each, 'dead workers do not calculate');
  assert.equal(it.alive, true);
  it.members[1].close();
  assert.equal(it.alive, false);
});

test('a second worker needs memory, and more of it when it only saves time', async () => {
  const members = async (memory, each) => {
    const { it } = pool([{ each }, { each }, { each }], { memory });
    await it.open();
    await it.tune([]);
    return [it.members.length, it.model];
  };
  assert.deepEqual(await members(4, 120), [1, 'heavy']);
  assert.deepEqual(await members(4, 500), [2, 'heavy'], 'one worker alone would have to take the smaller model');
  assert.deepEqual(await members(2, 500), [1, 'full']);
  assert.deepEqual(await members(undefined, 120), [1, 'heavy'], 'Safari does not say how much there is');
});

test('gives back the memory that trying the graphics chip took', async () => {
  const { it, made } = pool([{}, {}, {}]);
  await it.open();
  await it.tune([]);
  assert.deepEqual(made.map(detector => detector.closed), [true, false, false]);
  const chip = pool([{ tune: 'GPU' }]);
  await chip.it.open();
  await chip.it.tune([]);
  assert.equal(chip.made[0].closed, false, 'it goes on where it is fast');
});

test('takes the smaller model where the better one would leave too few pictures', async () => {
  const slow = pool([{ each: 700 }, { each: 200 }, { each: 200 }, { each: 200 }]);
  await slow.it.open();
  assert.equal(await slow.it.tune([]), true, 'the smaller model still has to choose its chip');
  assert.deepEqual(slow.made.map(detector => [detector.model, detector.closed]), [['heavy', true], ['full', false]]);
  assert.equal(await slow.it.tune([]), false);
  assert.deepEqual([slow.it.model, slow.it.members.length], ['full', 2]);
  // Two workers at 500 ms each keep up, one does not.
  const pair = pool([{ each: 500 }, { each: 500 }, { each: 500 }]);
  await pair.it.open();
  assert.equal(await pair.it.tune([]), false);
  assert.equal(pair.it.model, 'heavy');
  const crawling = pool(Array.from({ length: 5 }, () => ({ each: 700 })));
  await crawling.it.open();
  await crawling.it.tune([]);
  assert.equal(await crawling.it.tune([]), false, 'there is nothing smaller to try');
});

test('starts again without the graphics chip after it took the worker down', async () => {
  const { it, made } = pool([{ tune: 'crash' }, {}, {}]);
  await it.open();
  await it.tune([]);
  assert.equal(made[0].closed, true);
  assert.equal(it.chip, 'CPU');
  assert.equal(it.members.length, 2);
  assert.ok(it.members.every(member => !member.closed));
});

test('replaces dead workers, keeps living ones, and ends for good', async () => {
  const { it, made } = pool([{}, {}, {}, {}, {}, {}]);
  await it.open();
  await it.repair();
  assert.deepEqual(it.members, [made[0]], 'nothing to repair');
  await it.tune([]);
  assert.deepEqual(it.members, [made[1], made[2]]);
  made[1].close();
  await it.repair();
  assert.deepEqual(it.members, [made[2], made[3]]);
  made[2].close();
  made[3].close();
  await it.repair();
  assert.deepEqual(it.members, [made[4], made[5]]);
  it.close();
  assert.ok(made.every(detector => detector.closed));
  await assert.rejects(it.repair());
  assert.ok(made.every(detector => detector.closed), 'nothing stays open behind a closed page');
});

test('a repair that failed does not prevent the next one', async () => {
  const { it, made } = pool([{}, { open: 'failed' }, { open: 'failed' }, {}]);
  await it.open();
  made[0].close();
  await assert.rejects(it.repair());
  assert.equal(it.alive, false);
  await it.repair();
  assert.deepEqual(it.members, [made[3]]);
});

const STRICT = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; worker-src 'self'";
/** A place where the library could run, with or without the policy. */
function place({ fetch, events = true, originalPolicy = STRICT, disposition = 'enforce' }) {
  const target = new EventTarget();
  target.fetch = async address => {
    assert.match(address, /^data:/, 'the test must not touch the network');
    if (events) target.dispatchEvent(Object.assign(new Event('securitypolicyviolation'), { effectiveDirective: 'connect-src', originalPolicy, disposition }));
    if (fetch === 'open') return {};
    throw new TypeError('refused');
  };
  return target;
}
test('believes in the policy only when the browser says so', async () => {
  assert.equal(await confined(place({ fetch: 'blocked' }), 20), true);
  assert.equal(await confined(place({ fetch: 'open', events: false }), 20), false);
  assert.equal(await confined(place({ fetch: 'open', disposition: 'report' }), 20), false);
  assert.equal(await confined(place({ fetch: 'blocked', events: false }), 20), false, 'some other failure proves nothing');
});

test('a policy that lets requests out proves nothing, although it refuses data: as well', async () => {
  for (const connect of ["connect-src 'self' https:", 'connect-src https://example.org', "connect-src 'self' *.googleapis.com", "connect-src 'self' https:; connect-src 'self'"]) {
    assert.equal(await confined(place({ fetch: 'blocked', originalPolicy: `default-src 'none'; ${connect}` }), 20), false, connect);
  }
  assert.equal(await confined(place({ fetch: 'blocked', originalPolicy: "default-src 'self' https:" }), 20), false, 'no connect-src at all');
  assert.equal(await confined(place({ fetch: 'blocked', disposition: 'report' }), 20), false, 'one that is only reported');
  assert.equal(await confined(place({ fetch: 'blocked', originalPolicy: "Connect-Src  'SELF' ;script-src 'none'" }), 20), true);
});

test('people never see the words of the library', t => {
  const log = t.mock.method(console, 'error', () => {});
  const original = new TypeError('Failed to fetch dynamically imported module'), said = explained(original);
  assert.match(said.message, /^[^A-Za-z]+$/);
  assert.match(said.message, /読み込めませんでした。通信を確認して、もう一度押してください。/);
  assert.equal(log.mock.calls[0].arguments[0], original);
  const known = new PoseError('model_missing', '姿勢を読み取るためのファイルがサーバーにありません。');
  assert.equal(explained(known), known);
});

test('choosing the chip lets the page live in between', async () => {
  const pose = new Pose(), person = Array.from({ length: JOINTS }, (_, j) => [100 + 3 * j, 50 + 14 * j, 0.9]);
  let block = 0, longest = 0, moved = 0;
  pose.landmarker = { async setOptions() { moved++; } };
  pose.look = () => { longest = Math.max(longest, ++block); return [person]; };
  const living = setInterval(() => { block = 0; }, 0);
  try { assert.equal((await pose.tune([{}, {}, {}], true)).chip, 'CPU'); } finally { clearInterval(living); }
  assert.ok(longest <= 1, `${longest} pictures without a break`);
  assert.equal(moved, 0, 'the first picture on the graphics chip cannot be interrupted');
  await pose.tune([{}, {}, {}]);
  assert.ok(moved > 0, 'a worker may try it');
});

test('searching finds the person that the model overlooked, and nobody twice', t => {
  const person = (x, sure = 0.9) => Array.from({ length: JOINTS }, (_, j) => [x + j, 50 + 14 * j, sure]), painted = [];
  globalThis.OffscreenCanvas = class { constructor(width, height) { Object.assign(this, { width, height }); } getContext() { return { drawImage() {}, fillRect: (...box) => painted.push(box) }; } };
  t.after(() => { delete globalThis.OffscreenCanvas; });
  const pose = new Pose(), image = { width: 640, height: 360 };
  pose.look = picture => picture === image ? [person(300, 0.6), person(302)] : [person(500)];
  assert.deepEqual(pose.detect(image), [person(302)], 'one body that was found twice');
  assert.equal(painted.length, 0);
  assert.deepEqual(pose.detect(image, true), [person(302), person(500)]);
  const [[left, top, wide, high]] = painted;
  assert.ok(left < 302 && top < 50 && left + wide > 321 && top + high > 316, 'the whole body is covered');
});

test('the graphics chip has to give the same joints', () => {
  const person = (shift = 0, wild = 0) => Array.from({ length: JOINTS }, (_, j) => [100 + 3 * j + shift, 50 + 14 * j + (j < wild ? 40 : 0), 0.9]);
  assert.ok(sameJoints([person()], [person(1)]));
  assert.ok(sameJoints([person(), person(300)], [person(301), person(1)]), 'in any order');
  assert.ok(!sameJoints([person()], [person(8)]), 'everything is shifted');
  assert.ok(!sameJoints([person()], [person(0, 4)]), 'some joints are elsewhere');
  assert.ok(!sameJoints([person()], []));
  assert.ok(!sameJoints([], []), 'nobody in the picture proves nothing');
  assert.ok(!sameJoints([person()], [person().map((p, j) => j < 4 ? null : p)]), 'joints are missing');
});
