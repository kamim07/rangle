import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { Engine, ENGINE_REASONS, EngineError } from '../src/engine.js';

/** An engine whose workers do what a test tells them. */
function engine() {
  const made = [];
  const make = () => {
    const worker = Object.assign(new EventTarget(), {
      asked: [], ended: false,
      postMessage(request) { worker.asked.push(request); },
      terminate() { worker.ended = true; },
      answer(data) { worker.dispatchEvent(new MessageEvent('message', { data })); },
      break(message = '') { worker.dispatchEvent(Object.assign(new Event('error'), { message })); },
    });
    made.push(worker);
    return worker;
  };
  return { it: new Engine({ make }), made };
}
const track = new Uint8Array([1, 2, 3]), file = new Uint8Array([9]);
const code = expected => error => error instanceof EngineError && error.code === expected;
const settled = promise => Promise.race([promise.then(() => 'done', () => 'failed'), new Promise(resolve => setTimeout(() => resolve('open'), 5))]);

test('starts a worker for the first job and passes options on under the names of the solver', async () => {
  const { it, made } = engine();
  assert.equal(made.length, 0, 'nothing is loaded before it is needed');
  const result = it.solve([track, track], { stature: 1.7, partial: true, mirror: false, rate: 25, signal: new AbortController().signal });
  assert.equal(made.length, 1);
  assert.deepEqual(made[0].asked, [{ type: 'solve', files: [track, track], text: '{"stature":1.7,"partial":true,"frameRate":25}' }]);
  made[0].answer({ file, json: '{"error_mm":30}' });
  assert.deepEqual(await result, { motion: file, report: { error_mm: 30 } });
  const plain = it.solve([track, track]);
  assert.equal(made[0].asked[1].text, '{}');
  made[0].answer({ file, json: '{}' });
  await plain;
  assert.equal(made.length, 1, 'one worker for all');
});

test('one job at a time, in order', async () => {
  const { it, made } = engine();
  const first = it.solve([track]), second = it.export(file, 'bvh'), third = it.inspect(file);
  assert.equal(made[0].asked.length, 1);
  made[0].answer({ file, json: '{}' });
  await first;
  assert.deepEqual(made[0].asked[1], { type: 'export', files: [file], text: 'bvh' });
  assert.equal(await settled(third), 'open');
  made[0].answer({ file: track });
  assert.equal(await second, track);
  made[0].answer({ json: '{"kind":"motion"}' });
  assert.deepEqual(await third, { kind: 'motion' });
});

test('a refusal of the solver keeps its reason, and the worker', async () => {
  const { it, made } = engine(), result = it.solve([track]);
  made[0].answer({ failure: { code: 'cameras_too_close', reason: 'same_view', message: 'words', report: { seconds: 2 } } });
  await assert.rejects(result, error => code('cameras_too_close')(error) && error.reason === 'same_view' && error.message === 'words' && error.report.seconds === 2);
  void it.solve([track]);
  assert.equal(made.length, 1);
});

test('a signal ends the running job together with its worker, and the next one goes on', async () => {
  const { it, made } = engine(), stop = new AbortController(), result = it.solve([track], { signal: stop.signal }), next = it.export(file, 'csv');
  stop.abort();
  await assert.rejects(result, { name: 'AbortError' });
  assert.equal(made[0].ended, true);
  assert.equal(made.length, 2);
  made[0].answer({ file: track }); // too late, and not for this job
  assert.equal(await settled(next), 'open');
  made[1].answer({ file });
  assert.equal(await next, file);
  stop.abort();
  assert.equal(made[1].ended, false);
});

test('a waiting job can be given up without disturbing the running one', async () => {
  const { it, made } = engine(), stop = new AbortController(), running = it.export(file, 'csv'), waiting = it.export(file, 'trc', { signal: stop.signal });
  stop.abort(new Error('changed my mind'));
  await assert.rejects(waiting, /changed my mind/);
  await assert.rejects(it.export(file, 'glb', { signal: stop.signal }), /changed my mind/);
  assert.equal(made[0].ended, false);
  made[0].answer({ file });
  await running;
  assert.equal(made[0].asked.length, 1);
});

test('after a crash the caller hears of it and the next job gets a new worker', async () => {
  const { it, made } = engine(), first = it.solve([track]), second = it.export(file, 'csv'), third = it.export(file, 'trc');
  made[0].answer({ failure: { code: 'engine_failed', reason: 'engine_failed', message: 'the solver stopped' } });
  await assert.rejects(first, code('engine_failed'));
  assert.equal(made[0].ended, true);
  made[1].answer({ file });
  assert.equal(await second, file);
  made[1].break('out of memory');
  await assert.rejects(third, code('engine_failed'));
  assert.equal(made[1].ended, true);
});

test('says when the program does not arrive or WebAssembly is missing', async t => {
  const { it, made } = engine(), result = it.solve([track]);
  made[0].break();
  await assert.rejects(result, code('engine_missing'));
  const broken = new Engine({ make() { throw new Error('blocked'); } });
  await assert.rejects(broken.solve([track]), code('engine_failed'));
  const { WebAssembly } = globalThis;
  t.after(() => { globalThis.WebAssembly = WebAssembly; });
  globalThis.WebAssembly = undefined;
  const old = engine();
  await assert.rejects(old.it.solve([track]), code('not_supported'));
  assert.equal(old.made.length, 0);
});

test('stop ends everything, and the engine can be used again', async () => {
  const { it, made } = engine(), jobs = [it.solve([track]), it.inspect(file)];
  it.stop();
  for (const job of jobs) await assert.rejects(job, code('engine_stopped'));
  assert.equal(made[0].ended, true);
  const again = it.inspect(file);
  made[1].answer({ json: '{}' });
  await again;
  it.stop();
  it.stop();
});

test('everything the engine says by itself has words in both languages, and no other origin is named', async () => {
  const sources = await Promise.all(['engine.js', 'engine-worker.js'].map(name => readFile(new URL(`../src/${name}`, import.meta.url), 'utf8')));
  const said = new Set(sources.flatMap(text => [...text.matchAll(/fail(?:ure)?\((?:heard \? )?'([a-z_]+)'(?: : '([a-z_]+)')?/g)].flatMap(m => m.slice(1).filter(Boolean))));
  assert.ok(said.size >= 5, [...said].join());
  for (const reason of [...said, 'invalid_request']) assert.ok(ENGINE_REASONS[reason]?.ja && ENGINE_REASONS[reason].en, reason);
  for (const text of sources) assert.doesNotMatch(text, /https?:\/\//);
  assert.deepEqual([...sources.join('').matchAll(/fetch\(([^,]*),/g)].map(m => m[1]), ["at('engine.wasm')"]);
});
