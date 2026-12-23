import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { DeviceLine, send, SENTENCES, ServerError, StaffLine } from '../src/capture-api.js';
import { SessionClock } from '../src/capture-clock.js';
import { readCode } from '../src/capture-dom.js';
import { alive, daysLeft, onlyHere, pending, TOO_LATE, usable } from '../src/capture-host.js';
import { bytesOf } from '../src/motion-link.js';

/** Records requests and answers them in order. */
function server(t, ...answers) {
  const asked = [], real = globalThis.fetch;
  globalThis.fetch = async (path, options) => {
    asked.push({ path, ...options });
    const { status = 200, body, headers } = answers.shift() ?? {};
    if (status === 0) throw new TypeError('offline');
    return new Response(status === 204 ? null : typeof body === 'string' ? body : JSON.stringify(body ?? {}), { status, headers });
  };
  t.after(() => { globalThis.fetch = real; });
  return asked;
}

test('a device speaks the contract and nothing else', async t => {
  const asked = server(t, { status: 201, body: { token: 'secret', index: 2, expires_at: '' } }, { body: { now: 12.5, record: null } }, { body: { now: 12.6, record: null } }, { status: 204 }, { status: 204 });
  const clock = new SessionClock(), line = new DeviceLine(clock), track = new Uint8Array(1600);
  assert.equal((await line.join('ABCD-EFGH')).index, 2);
  await line.now();
  assert.ok(clock.ready && Math.abs(clock.seconds(performance.now()) - 12.5) < 0.2, 'every reply compares the clocks');
  await line.report({ state: 'ready', seen: 20, gravity: true, clock_ms: 27, message: '' });
  await line.upload(1, track);
  await line.leave();
  await line.leave();
  assert.deepEqual(asked.map(({ method, path }) => `${method} ${path}`), ['POST /api/v1/motion/join', 'GET /api/v1/motion/device', 'PUT /api/v1/motion/device/status',
    'PUT /api/v1/motion/device/records/1', 'DELETE /api/v1/motion/device']);
  assert.equal(asked[0].headers.Authorization, undefined);
  assert.equal(asked[0].body, '{"code":"ABCD-EFGH"}');
  for (const { headers, credentials } of asked.slice(1)) assert.deepEqual([headers.Authorization, credentials], ['Bearer secret', 'omit']);
  assert.equal(asked[3].body, track);
  assert.equal(asked[3].headers['Content-Type'], 'application/octet-stream');
  assert.equal(asked[4].keepalive, true, 'also while the page closes');
  for (const { cache, redirect, referrerPolicy } of asked) assert.deepEqual([cache, redirect, referrerPolicy], ['no-store', 'error', 'no-referrer']);
});

test('staff requests stay inside their organisation', async t => {
  const asked = server(t), line = new StaffLine('club/../x');
  await line.solve('s 1', 2, 152);
  await line.uninvite('t', 'v?');
  await line.takes('a&b');
  assert.deepEqual(asked.map(a => a.path), ['/api/v1/publishers/club%2F..%2Fx/motion/sessions/s%201/records/2/solve',
    '/api/v1/publishers/club%2F..%2Fx/motion/takes/t/viewers/v%3F', '/api/v1/publishers/club%2F..%2Fx/motion/takes?cursor=a%26b']);
  assert.equal(asked[0].body, '{"stature_cm":152}');
  assert.equal(asked[0].credentials, 'same-origin');
});

test('knows every code that the server gives without a sentence of its own', async () => {
  const source = await readFile(new URL('../../../../internal/takes/refusal.go', import.meta.url), 'utf8');
  const codes = [...source.matchAll(/status: (\d+), code: "(\w+)"(?!, message)/g)].filter(([, status]) => ['409', '503'].includes(status)).map(([, , code]) => code);
  assert.ok(codes.includes('session_ending') && codes.length > 8);
  assert.deepEqual(codes.filter(code => code !== 'note_limit' && !SENTENCES[code]), [], 'notes are written on another page');
  assert.match(SENTENCES.session_ending, /準備を終えて、もう一度始めてください/);
});

test('every failure becomes a sentence', async t => {
  server(t, { status: 422, body: { error: 'views_disagree', message: 'カメラ同士の見え方が一致しません。' } }, { status: 409, body: { error: 'guardian_link_required' } },
    { status: 503, body: { error: 'busy' }, headers: { 'Retry-After': '2' } }, { status: 500, body: '<html>' }, { status: 0 }, { status: 200, body: 'cut' }, { status: 404, body: { error: 'x' } });
  const failure = () => send('GET', '/x').then(() => assert.fail('no error'), error => { assert.ok(error instanceof ServerError); return error; });
  const [solver, guardian, busy, broken, offline, cut, gone] = [await failure(), await failure(), await failure(), await failure(), await failure(), await failure(), await failure()];
  assert.equal(solver.message, 'カメラ同士の見え方が一致しません。');
  assert.match(guardian.message, /保護者のリンク/);
  assert.deepEqual([busy.code, busy.retryAfter], ['busy', 2]);
  assert.match(broken.message, /問題が起きました/);
  assert.deepEqual([offline.status, cut.status, gone.status], [0, 0, 404]);
  for (const error of [solver, guardian, busy, broken, offline, cut, gone]) assert.match(error.message, /。$/);
});

test('reads codes the way people type them', () => {
  for (const text of ['ABCD-EFGH', 'abcd efgh', ' abcdefgh ', 'ＡＢＣＤ－ＥＦＧＨ', 'ABCD‐EFGH']) assert.equal(readCode(text), 'ABCD-EFGH');
  for (const text of ['', null, undefined, 'ABCD-EFG', 'ABCD-EFGHJ', 'ABCD-EFG0', 'ABCD-EFGI', 'ABCD-EFGL', 'ABCD-EFGO', 'ABCD-EFG1']) assert.equal(readCode(text), null, String(text));
});

test('decides who records and whom to wait for', () => {
  const device = (index, state, age = 0.5) => ({ index, state, age });
  assert.ok(alive(device(0, 'ready')) && !alive(device(0, 'ready', 9)));
  assert.deepEqual(usable([device(0, 'ready'), device(1, 'waiting'), device(2, 'sent'), device(3, 'failed'), device(4, 'ready', 20), device(5, 'processing')]).map(d => d.index), [0, 2, 3]);
  // A recording from 20 to 26, asked about ten seconds after its end.
  const record = { from: 20, to: 26, received: [0] }, waiting = (state, age, now = 36) => pending([device(0, 'sent'), device(1, state, age)], record, now).length === 1;
  assert.deepEqual(pending([device(0, 'processing')], record, 36), [], 'it has arrived');
  assert.ok(waiting('processing', 0.5) && waiting('recording', 9));
  for (const state of ['failed', 'ready', 'waiting', 'sent']) assert.ok(!waiting(state, 0.5), `${state} afterwards means that nothing will come`);
  // The connection broke. The phone tries to send for longer than ten seconds.
  assert.ok(waiting('processing', 11, 40) && waiting('ready', 12, 36), 'silent since before the end');
  assert.ok(waiting('processing', 45, 80) && !waiting('processing', 61, 95), 'but not for ever');
  assert.ok(!waiting('ready', 25), 'silent since before the recording was announced');
});

test('small helpers of the staff page', () => {
  assert.deepEqual([...bytesOf('tgEA/w==')], [182, 1, 0, 255]);
  const now = Date.parse('2026-12-22T00:00:00Z');
  assert.equal(daysLeft('2027-01-21T00:00:00Z', now), 30);
  assert.equal(daysLeft('2026-12-22T05:00:00Z', now), 1);
  assert.equal(daysLeft('2029-01-01T00:00:00Z', now), 180);
  for (const host of ['localhost', '127.0.0.1', '127.8.0.1', '[::1]', 'x.localhost']) assert.ok(onlyHere(host), host);
  for (const host of ['rangle.example', '192.168.0.4', '127.example.org', 'localhost.example']) assert.ok(!onlyHere(host), host);
  assert.equal(TOO_LATE, 314, 'five minutes, the countdown and the longest recording');
});
