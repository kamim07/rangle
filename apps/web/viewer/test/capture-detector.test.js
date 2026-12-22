import assert from 'node:assert/strict';
import test from 'node:test';
import { DetectorPool } from '../src/capture-detector.js';
import { confined, PoseError, sameJoints } from '../src/capture-pose.js';
import { JOINTS } from '../src/motion-codec.js';

/** Builds detectors from a plan: one entry per detector that gets created. */
function pool(plan, options = {}) {
  const made = [];
  const it = new DetectorPool({ cores: 8, ...options, make: parallel => {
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
});

test('uses a second worker when the processor calculates, and only then', async () => {
  const images = [];
  const cpu = pool([{ each: 120 }, { each: 120 }]);
  await cpu.it.open();
  await cpu.it.tune(images);
  assert.equal(cpu.it.members.length, 2);
  await cpu.it.detect({}, cpu.it.members[1]);
  assert.ok(cpu.it.pace < cpu.it.each);
  const gpu = pool([{ tune: 'GPU' }]);
  await gpu.it.open();
  await gpu.it.tune(images);
  assert.deepEqual([gpu.it.members.length, gpu.it.chip], [1, 'GPU']);
  const small = pool([{}], { cores: 2 });
  await small.it.open();
  await small.it.tune(images);
  assert.equal(small.it.members.length, 1);
});

test('takes the smaller model where the better one would leave too few pictures', async () => {
  const slow = pool([{ each: 700 }, { each: 700 }, { each: 200 }, { each: 200 }]);
  await slow.it.open();
  assert.equal(await slow.it.tune([]), true, 'the smaller model still has to choose its chip');
  assert.deepEqual(slow.made.map(detector => [detector.model, detector.closed]), [['heavy', true], ['heavy', true], ['full', false]]);
  assert.equal(await slow.it.tune([]), false);
  assert.deepEqual([slow.it.model, slow.it.members.length], ['full', 2]);
  // Two workers at 500 ms each keep up, one does not.
  const pair = pool([{ each: 500 }, { each: 500 }]);
  await pair.it.open();
  assert.equal(await pair.it.tune([]), false);
  assert.equal(pair.it.model, 'heavy');
  const crawling = pool([{ each: 700 }, { each: 700 }, { each: 700 }, { each: 700 }]);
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
  const { it, made } = pool([{}, {}, {}, {}, {}]);
  await it.open();
  await it.repair();
  assert.deepEqual(it.members, [made[0]], 'nothing to repair');
  await it.tune([]);
  made[0].close();
  await it.repair();
  assert.deepEqual(it.members, [made[1], made[2]]);
  made[1].close();
  made[2].close();
  await it.repair();
  assert.deepEqual(it.members, [made[3], made[4]]);
  it.close();
  assert.ok(made.every(detector => detector.closed));
  await assert.rejects(it.repair());
  assert.ok(made.every(detector => detector.closed), 'nothing stays open behind a closed page');
});

/** A place where the library could run, with or without the policy. */
function place({ fetch, events = true }) {
  const target = new EventTarget();
  target.fetch = async address => {
    assert.match(address, /^data:/, 'the test must not touch the network');
    if (fetch === 'open') return {};
    if (events) target.dispatchEvent(Object.assign(new Event('securitypolicyviolation'), { effectiveDirective: 'connect-src' }));
    throw new TypeError('refused');
  };
  return target;
}
test('believes in the policy only when the browser says so', async () => {
  assert.equal(await confined(place({ fetch: 'blocked' }), 20), true);
  assert.equal(await confined(place({ fetch: 'open' }), 20), false);
  assert.equal(await confined(place({ fetch: 'blocked', events: false }), 20), false, 'some other failure proves nothing');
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
