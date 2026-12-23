import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { DeviceRole, hindrance } from '../src/capture-device.js';
import { HostRole, shortened } from '../src/capture-host.js';
import { facts } from '../src/dom.js';
import { JOINTS } from '../src/motion-codec.js';
import { openPage, until } from './capture-dom-fixture.js';

const page = await readFile(new URL('../../web/capture.html', import.meta.url), 'utf8');
const body = (x = 300) => Array.from({ length: JOINTS }, (_, j) => [x + j, 40 + 14 * j, 0.9]);

/** A phone without a browser: a camera, a worker and a server that the test controls. */
function phone(t) {
  const it = { ...openPage(t), people: [body()], filming: true, answer: null, reports: [], asked: [], workers: [] }, before = {};
  const video = it.$('video');
  let next;
  Object.assign(video, { videoWidth: 1280, videoHeight: 720, play: async () => {}, requestVideoFrameCallback: act => { next = act; } });
  const camera = setInterval(() => { const act = next; next = null; if (act && it.filming) act(performance.now(), {}); else next = act; }, 33);
  const track = Object.assign(new EventTarget(), { getSettings: () => ({ facingMode: 'environment' }), stop() { it.stopped = true; } });
  const globals = {
    navigator: { hardwareConcurrency: 2, mediaDevices: { getUserMedia: async () => ({ getTracks: () => [track], getVideoTracks: () => [track] }) } },
    OffscreenCanvas: class { constructor(width, height) { Object.assign(this, { width, height }); } getContext() { return { drawImage() {} }; } transferToImageBitmap() { return { width: this.width, height: this.height, close() {} }; } },
    Worker: class extends EventTarget {
      constructor() { super(); it.workers.push(this); }
      terminate() { this.gone = true; }
      postMessage({ id, type }) {
        const value = { detect: { people: it.people, each: 20 }, tune: { chip: 'CPU', each: 20 } }[type], failure = it.failure?.[type];
        setTimeout(() => { if (!this.gone) this.dispatchEvent(Object.assign(new Event('message'), { data: failure ? { id, failure } : { id, value } })); }, 1);
      }
    },
    fetch: async (address, { method, body: sent } = {}) => {
      if (/\/pose\//.test(address)) return it.answer?.(address) ?? new Response(address.endsWith('.wasm') ? new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0]) : new Uint8Array(100));
      it.asked.push(`${method} ${address}`);
      if (address.endsWith('/status')) it.reports.push(JSON.parse(sent));
      const special = await it.server?.(method, address);
      if (special) return special;
      return address.endsWith('/join') ? Response.json({ token: 'key', index: 0 }, { status: 201 }) : method === 'DELETE' ? new Response(null, { status: 204 }) : Response.json({ now: performance.now() / 1000, record: it.record ?? null });
    },
  };
  for (const [name, value] of Object.entries(globals)) { before[name] = Object.getOwnPropertyDescriptor(globalThis, name); Object.defineProperty(globalThis, name, { value, configurable: true, writable: true }); }
  it.closing.push(() => {
    it.role?.stop();
    clearInterval(camera);
    for (const [name, old] of Object.entries(before)) if (old) Object.defineProperty(globalThis, name, old); else delete globalThis[name];
  });
  it.join = async () => { it.$('join-form').dispatchEvent(new Event('submit')); await until(() => it.role.running); };
  it.role = new DeviceRole('ABCD-EFGH');
  it.ready = async () => { await it.join(); await until(() => it.role.tuned && it.reports.at(-1)?.state === 'ready'); };
  return it;
}
const status = it => it.$('status').textContent;

test('a phone is ready only as long as it could really record', async t => {
  const it = phone(t);
  await it.ready();
  assert.equal(it.document.activeElement.id, 'live-title', 'keyboard users are where the page went');
  await until(() => it.$('advice').textContent === '全身が入っています');

  it.document.hidden = true;
  const told = it.reports.length;
  it.document.dispatchEvent(new Event('visibilitychange'));
  await until(() => it.reports.length > told && it.reports.at(-1).state === 'waiting', 400);
  assert.match(it.reports.at(-1).message, /画面が隠れています/);
  it.document.hidden = false;
  it.document.dispatchEvent(new Event('visibilitychange'));
  await until(() => it.reports.at(-1).state === 'ready');

  it.filming = false;
  await until(() => it.reports.at(-1).state === 'waiting', 4000);
  assert.match(it.reports.at(-1).message, /映像が止まっています/);
  assert.match(status(it), /映像が止まっています/);
  await until(() => it.$('advice').textContent === '');
  await until(() => it.reports.at(-1).seen === 0);
  await until(() => /確認していません/.test(it.$('numbers').textContent)); // an old number is no number
  it.filming = true;
  await until(() => it.reports.at(-1).state === 'ready');
  assert.match(status(it), /準備ができました/);
});

test('names every reason why a phone cannot record', () => {
  const good = { hidden: false, still: false, alive: true, stands: 'upright' };
  assert.equal(hindrance(good), '');
  for (const [change, words] of [[{ hidden: true }, /隠れています/], [{ still: true }, /止まっています/], [{ alive: false }, /計算の準備/], [{ stands: 'sideways' }, /画面の回転ロック/], [{ stands: 'upside down' }, /上下逆さま/]]) assert.match(hindrance({ ...good, ...change }), words);
});

test('tells phone and staff that the picture stands wrong or that somebody else is there', async t => {
  const it = phone(t);
  await it.ready();
  it.people = [body().map(([x, y, c]) => [640 - x, 360 - y, c])];
  await until(() => it.reports.at(-1).state === 'waiting' && /上下逆さま/.test(it.reports.at(-1).message));
  await until(() => /上下逆さま/.test(it.$('advice').textContent));
  it.people = [body(200), body(460)];
  await until(() => it.reports.at(-1).state === 'ready' && /ほかの人が映っています/.test(it.reports.at(-1).message), 8000);
  await until(() => /ほかの人が映っています/.test(it.$('advice').textContent));
  it.people = [body()];
  await until(() => it.reports.at(-1).state === 'ready' && !it.reports.at(-1).message, 8000);
});

test('a phone that needs seconds for each look still notices how the picture stands', async t => {
  const it = phone(t), { role } = it, upsideDown = body().map(([x, y, c]) => [640 - x, 360 - y, c]);
  await it.ready();
  it.filming = false;
  await until(() => !role.looking);
  const judge = (each, gap) => {
    Object.assign(role, { looks: [], stands: 'upright' });
    role.pool.each = each;
    for (let i = 0; i < 5; i++) role.judge([upsideDown], [640, 360], 100000 + i * gap, false);
    return role.stands;
  };
  assert.equal(judge(2200, 8000), 'upside down');
  assert.equal(judge(100, 8000), 'upright', 'on a fast phone a look of long ago says nothing about now');
});

test('leaves at once, whether or not the server answers, and takes nothing along', async t => {
  const it = phone(t);
  await it.ready();
  it.role.parcel = { number: 1, bytes: new Uint8Array(40), note: '' };
  it.role.sent = new Uint8Array(40);
  it.$('resend').hidden = it.$('show-sent').disabled = false;
  it.server = () => new Promise(() => {});
  it.$('leave').dispatchEvent(new Event('click'));
  assert.equal(status(it), 'カメラを止めました。');
  assert.ok(it.stopped && it.$('live').hidden && !it.$('ready').hidden);
  assert.equal(it.document.activeElement.id, 'ready-title');
  assert.ok(it.asked.at(-1).startsWith('DELETE'), 'the server is told');
  it.server = null;
  await it.join();
  assert.ok(it.$('resend').hidden && it.$('show-sent').disabled, 'the recording of the last preparation is gone');
  assert.equal(it.role.parcel, null);
});

test('a failure to load is said in words, to the staff as well', async t => {
  t.mock.method(console, 'error', () => {});
  const it = phone(t);
  let more;
  // One file is missing while the other one is still arriving.
  it.answer = address => new Response(address.endsWith('.task') ? null : new ReadableStream({ start(control) { more = () => control.enqueue(new Uint8Array(9)); } }), { status: address.endsWith('.task') ? 404 : 200 });
  await it.join();
  await until(() => it.reports.at(-1)?.state === 'failed');
  try { more?.(); } catch { /* stopped, as it should be */ }
  it.role.enter('failed', it.role.words, it.role.message);
  await until(() => it.reports.length > 2);
  assert.match(it.reports.at(-1).message, /ファイルがサーバーにありません/, 'the reason stays until the phone leaves');
  for (const { message } of it.reports) assert.doesNotMatch(message, /[A-Za-z]{4}/);
});

test('a phone that was tilted or turned during a recording is noticed', () => {
  const tilted = degrees => [0, -Math.cos(degrees * Math.PI / 180), Math.sin(degrees * Math.PI / 180)];
  const moved = (after, turned) => DeviceRole.prototype.moved.call({ plumb: () => after, gravity: { turned: () => turned }, clock: { seconds: at => at / 1000 } }, { plumb: tilted(0), from: 1, to: 5 });
  assert.deepEqual([moved(tilted(2.5), 1.5), moved(null, null), moved(tilted(3.5), 0), moved(tilted(0), 2.5)], [false, false, true, true]);
});

test('during a recording only the present is shown, and a tilt that comes later counts', async t => {
  const it = phone(t);
  await it.ready();
  const now = () => it.role.clock.seconds(performance.now()), from = now() + 0.6;
  // Somebody touched the phone just before the start, so its sensor is not steady yet.
  it.role.plumb = () => now() > from + 0.7 ? [0, 1, 0] : null;
  it.role.tilts = true;
  it.record = { number: 1, from, to: from + 3 };
  await until(() => it.role.task?.take && it.role.person);
  it.people = [];
  await until(() => it.role.person === null, 1500);
  assert.equal(it.reports.at(-1).state, 'recording');
  it.people = [body()];
  await until(() => it.role.parcel || it.reports.at(-1).state === 'failed', 9000);
  assert.ok(it.role.parcel, status(it));
  assert.equal(it.role.parcel.bytes[15], 1, 'the track says where up is');
  it.record = null;
  await until(() => it.role.sent);
  it.$('show-sent').dispatchEvent(new Event('click'));
  assert.ok(it.$('sent').open);
  assert.match(it.$('sent-rows').textContent, /^頭[^鼻]+鼻/, 'a position is not a direction');
  assert.doesNotMatch(it.$('sent-rows').textContent, /顔の向き/);
});

/** The staff page after a reload, and a server that plays one session. */
async function staff(t, session, host = 'rangle.example') {
  const it = { ...openPage(t), session, asked: [] }, real = globalThis.fetch;
  location.hostname = host;
  globalThis.FormData = class { get() { return '8'; } };
  globalThis.fetch = async (address, { method, body: sent } = {}) => {
    it.asked.push({ method, address, body: sent && JSON.parse(sent) });
    if (/\/takes/.test(address)) return Response.json({ takes: [], next_cursor: '' });
    if (address.endsWith('/solve')) return Response.json(it.verdict ?? { error: 'busy' }, { status: 422 });
    return Response.json({ session: it.session });
  };
  it.role = new HostRole({ account: { id: 'club', name: 'Club' }, staff: { username: 'coach' } }, 's1');
  it.closing.push(() => { clearInterval(it.role.poll); clearInterval(it.role.ticker); globalThis.fetch = real; });
  await until(() => it.role.session);
  it.poll = async change => { Object.assign(it.session, change); it.session = structuredClone(it.session); await it.role.refresh(); };
  return it;
}
const device = (index, state, age = 0.4, message = '') => ({ index, state, seen: 18, gravity: true, clock_ms: 25, message, age });
const session = (now, devices, ...records) => ({ id: 's1', code: 'ABCD-EFGH', expires_at: '2026-12-22T10:00:00Z', now, devices, records });
const solves = it => it.asked.filter(({ address }) => address.endsWith('/solve'));

test('a reload during a recording goes on with it and only asks for the height again', async t => {
  const it = await staff(t, session(27, [device(0, 'recording'), device(1, 'recording')], { number: 1, from: 20, to: 28, received: [], result: null }));
  await until(() => it.role.current);
  assert.ok(!it.$('timer').hidden && it.$('record-form').hidden);
  await it.poll({ now: 32, devices: [device(0, 'sent'), device(1, 'processing')], records: [{ number: 1, from: 20, to: 28, received: [0], result: null }] });
  it.role.clock.samples = [{ at: 0, offset: 32 - performance.now() / 1000, half: 0.001 }];
  it.role.tick();
  assert.match(it.$('phase').textContent, /1 \/ 2台が届きました/);
  await it.poll({ now: 34, devices: [device(0, 'sent'), device(1, 'sent')], records: [{ number: 1, from: 20, to: 28, received: [0, 1], result: null }] });
  it.role.tick();
  assert.match(it.$('phase').textContent, /身長を入力して/);
  assert.ok(!it.$('solve-form').hidden && !it.$('height-again').hidden && !it.$('stature-again').disabled);
  assert.equal(it.$('solve-now').textContent, '届いた2台で計算する');
  assert.equal(solves(it).length, 0, 'not without the height');
  it.verdict = { error: 'views_disagree', message: 'カメラ同士の見え方が一致しません。' };
  it.$('stature-again').value = '152';
  it.$('solve-form').dispatchEvent(new Event('submit'));
  await until(() => !it.$('result').hidden);
  assert.deepEqual(solves(it).map(({ body }) => body), [{ stature_cm: 152 }]);
  assert.match(it.$('refusal').textContent, /一致しません/);
});

test('waits for a phone that lost its connection, and takes up what arrives after giving up', async t => {
  const record = { number: 1, from: 20, to: 24, received: [0], result: null };
  const it = await staff(t, session(26, [device(0, 'sent'), device(1, 'processing', 1)], record));
  await until(() => it.role.current);
  it.role.stature = 160;
  await it.poll({ now: 37, devices: [device(0, 'sent'), device(1, 'processing', 12)] });
  assert.ok(it.$('result').hidden, 'twelve seconds of silence are not the end');
  await it.poll({ now: 88, devices: [device(0, 'sent'), device(1, 'processing', 63)] });
  assert.match(it.$('refusal').textContent, /1台分しか届きませんでした/);
  assert.ok(!it.$('wait-more').hidden);
  it.$('wait-more').dispatchEvent(new Event('click'));
  await until(() => it.role.current);
  await it.poll({ now: 90 });
  assert.ok(it.role.current, 'somebody wants to wait');
  it.role.refuse('x');
  it.verdict = { error: 'x', message: '計算できません。' };
  await it.poll({ now: 95, devices: [device(0, 'sent'), device(1, 'sent')], records: [{ ...record, received: [0, 1] }] });
  assert.deepEqual(solves(it).map(({ body }) => body), [{ stature_cm: 160 }]);
});

test('says that phones are still at work before it gives up on them', async t => {
  const busy = [device(0, 'processing'), device(1, 'processing')];
  const it = await staff(t, session(26, busy, { number: 1, from: 20, to: 24, received: [], result: null }));
  await it.poll({ now: 180, devices: busy });
  assert.match(it.$('refusal').textContent, /0台分しか届いていません。2台はまだ計算しています。/);
  assert.equal(it.$('wait-more').hidden, false);
});

test('keeps the reason of a phone that had to leave', async t => {
  const it = await staff(t, session(10, [device(0, 'ready'), device(1, 'failed', 0.2, '通信を確認してください。')]));
  await it.poll({ now: 13, devices: [device(0, 'ready')] });
  assert.match(it.$('devices').textContent, /カメラ2抜けました通信を確認してください。/);
  await it.poll({ now: 20, devices: [device(0, 'ready'), device(1, 'waiting')] });
  assert.doesNotMatch(it.$('devices').textContent, /抜けました/);
});

test('says until when a recording can be started, and offers no other', async t => {
  const it = await staff(t, session(3200, [device(0, 'ready'), device(1, 'ready')]));
  assert.match(it.$('until').textContent, /まで使えます。記録を始められるのは.+までです。/);
  assert.equal(it.$('go').disabled, false);
  await it.poll({ now: 3300 });
  assert.equal(it.$('go').disabled, true);
  assert.match(it.$('go-why').textContent, /まもなく終わる/);
  it.role.end('終わり');
  assert.equal(it.document.activeElement.id, 'start-first', 'the focus goes where the page went');
});

test('says nothing about an address that other devices can open', async t => {
  assert.equal((await staff(t, session(5, []))).$('only-here').hidden, true);
});
test('says when only this computer can open the address', async t => {
  assert.equal((await staff(t, session(5, []), '127.0.0.1')).$('only-here').hidden, false);
});

test('says when a result is shorter than the recording', () => {
  const record = { from: 16.3, to: 22.3 };
  assert.equal(shortened(record, 6.4), '');
  assert.equal(shortened(record, 5.5), '');
  assert.match(shortened(record, 2.7), /^6秒のうち2\.7秒だけを計算できました。/);
});

test('a list changes only where its values differ', t => {
  const { document } = openPage(t), list = document.createElement('dl');
  facts(list, [['関節', '18'], ['誤差', '25']]);
  const before = [...list.children];
  facts(list, [['関節', '17'], ['誤差', '25']]);
  assert.ok(before.every((node, i) => node === list.children[i]));
  assert.equal(list.textContent, '関節17誤差25');
  facts(list, [['関節', '17'], ['誤差', '25'], ['通信', '切れています']]);
  assert.equal(list.querySelectorAll('dt').length, 3);
});

test('the page has every place the scripts fill, and its forms cannot be wider than the screen', async () => {
  const names = ['capture-device', 'capture-dom', 'capture-host', 'capture-page'], scripts = await Promise.all(names.map(name => readFile(new URL(`../src/${name}.js`, import.meta.url), 'utf8')));
  const used = new Set(scripts.flatMap(text => [...text.matchAll(/(?:\$|\bon)\('([a-z-]+)'/g)].map(match => match[1]))), there = new Set([...page.matchAll(/ id="([a-z-]+)"/g)].map(match => match[1]));
  assert.ok(used.size > 60);
  assert.deepEqual([...used].filter(id => !there.has(id)), []);
  // A grid column grows with its longest word or field unless it is told not to.
  assert.match(page, /[}\s]form\{display:grid;grid-template-columns:minmax\(0,1fr\)/);
  assert.match(page, /\.tick span\{min-width:0\}/);
  assert.match(page, /#status\[data-tall\]\{position:static\}/);
});

test('says exactly what is sent, what stays and who can open the address', () => {
  assert.doesNotMatch(page, /位置と時刻だけ/);
  assert.match(page, /集まるのは、関節20点の位置と確かさ、時刻、端末の傾きと時計の誤差などの数字です/);
  assert.doesNotMatch(page, /すぐに見られなくなります/);
  assert.match(page, /すでに開いている画面からは、約1分以内に消えます。通信が切れている端末では/);
  assert.match(page, /バックアップにも?残ります/);
  assert.match(page, /id="only-here"[^>]*hidden>いまのアドレスは、このコンピューターの中だけで開けます/);
  assert.match(page, /ほかの人や鏡が映らない場所/);
});
