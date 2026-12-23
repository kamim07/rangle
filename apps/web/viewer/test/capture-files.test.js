import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { MEGABYTES, PoseFiles } from '../src/capture-files.js';
import { Patience } from '../src/capture-patience.js';
import { GROUPS } from '../build-offline.mjs';
import { fileOf, MODELS } from '../fetch-pose.mjs';

const EMPTY = new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0]); // the smallest WebAssembly module
/** Answers requests from a plan and notes them. */
function server(t, answer) {
  const asked = [], real = globalThis.fetch;
  globalThis.fetch = async (address, options) => { asked.push(address.split('/').at(-1)); return answer(asked.length, address, options); };
  t.after(() => { globalThis.fetch = real; });
  return asked;
}
const file = (bytes, status = 200) => new Response(bytes, { status, headers: { 'Content-Length': String(bytes?.length ?? 0) } });

test('the page loads each large file once, however many workers need it', async t => {
  const asked = server(t, (_, address) => file(address.endsWith('.wasm') ? EMPTY : new Uint8Array(5000))), files = new PoseFiles(), heard = [];
  files.onProgress = (got, all) => heard.push([got, all]);
  const workers = await Promise.all([1, 2, 3].map(() => Promise.all([files.model('heavy'), files.runtime('module_')])));
  assert.deepEqual(asked, ['pose_landmarker_heavy.task', 'vision_wasm_module_internal.wasm']);
  assert.ok(workers.every(([model, runtime]) => model === workers[0][0] && runtime === workers[0][1]));
  assert.equal(workers[0][0].size, 5000);
  assert.ok(workers[0][1] instanceof WebAssembly.Module);
  assert.deepEqual(heard.at(-1), [5008, 5008]);
  // What people are told before they load it.
  assert.ok(Math.abs(MODELS[0].bytes + 13.8e6 - MEGABYTES * 1e6) < 1e6);
  assert.ok((await readFile(new URL('../../web/capture.html', import.meta.url), 'utf8')).includes(`約${MEGABYTES}MBを読み込む`));
  // The other model that a DetectorPool asks for, by the name under which it is fetched and stored.
  await files.model('full');
  assert.deepEqual([asked[0], asked[2]], MODELS.map(fileOf));
  for (const name of asked) assert.ok(GROUPS.pose.includes(`viewer/pose/${name}`), name);
});

test('tries again when the connection breaks, and says in words what went wrong', async t => {
  t.mock.method(console, 'error', () => {});
  const cut = () => new Response(new ReadableStream({ start(control) { control.enqueue(new Uint8Array(10)); control.error(new TypeError('network error')); } }));
  const once = server(t, n => n === 1 ? cut() : file(new Uint8Array(20)));
  assert.equal((await new PoseFiles().model('heavy')).size, 20);
  assert.equal(once.length, 2);
  const gone = server(t, () => file(null, 404));
  await assert.rejects(new PoseFiles().model('heavy'), error => error.code === 'model_missing' && /管理者に連絡/.test(error.message));
  assert.equal(gone.length, 1, 'a file that is not there does not come by asking again');
});

test('a server that is busy is not a server without the file', async t => {
  t.mock.method(console, 'error', () => {});
  t.mock.method(globalThis, 'setTimeout', act => { queueMicrotask(act); });
  const asked = server(t, () => file(null, 503)), files = new PoseFiles();
  await assert.rejects(files.model('heavy'), error => error.code === 'not_loaded' && /通信を確認して、もう一度押してください/.test(error.message) && !/[A-Za-z]/.test(error.message));
  assert.equal(asked.length, 3);
  await assert.rejects(files.model('heavy'));
  assert.equal(asked.length, 6, 'the next attempt asks again');
});

test('leaving stops what is still being loaded', async t => {
  let signal;
  const asked = server(t, (_, address, options) => { signal = options.signal; return new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason))); });
  const files = new PoseFiles(), loading = files.model('heavy');
  await new Promise(resolve => setTimeout(resolve, 20));
  files.stop();
  await assert.rejects(loading, error => error.code === 'closed');
  assert.ok(signal.aborted);
  assert.equal(asked.length, 1);
});

test('patience counts only time in which the page was running', t => {
  t.mock.timers.enable({ apis: ['setInterval'] });
  let ended = 0;
  const patience = new Patience(20000, () => ended++);
  t.mock.timers.tick(19000);
  assert.equal(ended, 0);
  patience.heard();
  t.mock.timers.tick(19000);
  assert.equal(ended, 0);
  t.mock.timers.tick(5000);
  assert.equal(ended, 1, 'once');
});

test('a page that was stopped for long does not blame a worker', () => {
  // After a pause browsers run a timer that is due once and not once per tick.
  const real = globalThis.setInterval, act = [];
  globalThis.setInterval = callback => { act.push(callback); };
  let ended = false;
  try { new Patience(20000, () => { ended = true; }); } finally { globalThis.setInterval = real; }
  act[0](); // 25 seconds later, by the clock
  assert.equal(ended, false);
});
