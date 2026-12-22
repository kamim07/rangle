import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import { entry, GROUPS, listFiles, offlineWorker, writeOffline } from '../build-offline.mjs';
import { Store } from '../src/offline-store.js';
import { Offline, OFFLINE_REASONS } from '../src/offline.js';

const ROOT = 'https://example.org/some/place/', bytes = text => new TextEncoder().encode(text);

/** The storage of one browser: enough of the Cache API for the code under test. */
function storage() {
  const all = new Map();
  const cache = name => ({
    async match(key) { const data = all.get(name)?.get(String(key)); return data && new Response(data); },
    async put(key, response) { const data = new Uint8Array(await response.arrayBuffer()); if (!all.has(name)) all.set(name, new Map()); all.get(name).set(String(key), data); },
    async keys() { return [...all.get(name)?.keys() ?? []].map(url => ({ url })); },
    async delete(key) { return all.get(name).delete(key); },
  });
  return { all, async open(name) { if (!all.has(name)) all.set(name, new Map()); return cache(name); }, async match(key, { cacheName }) { return cache(cacheName).match(key); }, async delete(name) { return all.delete(name); }, async keys() { return [...all.keys()]; } };
}

/** A service worker of one version, in the browser that owns the storage. */
async function worker(files, caches, server) {
  const list = Object.fromEntries(Object.entries(files).map(([name, [group, text]]) => [name, entry(group, bytes(text))]));
  const heard = {}, claimed = [], pages = [];
  const self = { location: { href: `${ROOT}motion-offline.js` }, addEventListener: (type, act) => { heard[type] = act; },
    clients: { claim: async () => { claimed.push(1); }, matchAll: async () => pages }, skipWaiting: async () => { self.skipped = true; } };
  const scope = { self, caches, crypto, URL, Response, Uint8Array, AbortSignal, AbortController, Promise, Object, clearTimeout, fetch: async (request, options) => {
    const { pathname, search } = new URL(request.url ?? request), name = pathname.slice(new URL(ROOT).pathname.length);
    server.asked.push(name + search);
    const text = server.files[name];
    if (text === undefined) return new Response('', { status: 404 });
    const from = Number(/^bytes=(\d+)-$/.exec(options?.headers.Range)?.[1] ?? 0);
    return new Response(text.slice(from, server.cut === name ? -1 : undefined), { status: from ? 206 : 200, headers: { 'Content-Type': 'text/plain', 'X-Server': '1' } });
  }, setTimeout: (act, ms) => ms >= 20000 ? 0 : setTimeout(act) };
  vm.runInNewContext(await offlineWorker(list), scope);
  const run = async (type, more = {}) => { let work; heard[type]({ waitUntil: promise => { work = promise; }, respondWith: promise => { work = promise; }, ...more }); return work; };
  return { list, self, pages, claimed, install: () => run('install'), activate: () => run('activate'),
    get: (url, method = 'GET') => run('fetch', { request: { url: new URL(url, ROOT).href, method } }),
    ask: question => new Promise(done => { void run('message', { data: question, ports: [{ postMessage: done }] }); }) };
}
const POLICY = /(?:^|; )connect-src 'self';/;
const version = (n, more = {}) => ({ 'page.html': ['pages', `page ${n}`], 'viewer/a-worker.js': ['pages', `worker ${n}`], 'viewer/same.js': ['pages', 'same'], 'big.task': ['pose', 'a large model'], ...more });
const serve = files => Object.fromEntries(Object.entries(files).map(([name, [, text]]) => [name, text]));

test('stores the pages, answers for them without a server, and adds the policy to workers', async () => {
  const caches = storage(), server = { files: serve(version(1)), asked: [] }, it = await worker(version(1), caches, server);
  await it.install();
  assert.deepEqual(server.asked, ['page.html?store', 'viewer/a-worker.js?store', 'viewer/same.js?store'], 'the model is not loaded for somebody who may never need it');
  await it.activate();
  assert.equal(it.claimed.length, 1);
  server.asked.length = 0;
  const page = await it.get('page.html?x=1#v=secret'), script = await it.get('viewer/a-worker.js'), other = await it.get('viewer/same.js');
  assert.equal(await page.text(), 'page 1');
  assert.equal(await (await it.get('page')).text(), 'page 1', 'an address without .html');
  assert.equal(page.headers.get('Content-Type'), 'text/html; charset=utf-8');
  assert.equal(page.headers.get('Referrer-Policy'), 'no-referrer');
  assert.match(script.headers.get('Content-Security-Policy'), POLICY);
  assert.equal(script.headers.get('Content-Type'), 'text/javascript; charset=utf-8');
  assert.equal(other.headers.get('Content-Security-Policy'), null);
  assert.deepEqual(server.asked, []);
  assert.ok(![...caches.all.values()].some(cache => [...cache.keys()].some(key => key.includes('secret'))));
});

test('adds the policy also to a worker that comes from the server, and leaves everything else alone', async () => {
  const server = { files: serve(version(1)), asked: [] }, it = await worker(version(1), storage(), server);
  const script = await it.get('viewer/a-worker.js');
  assert.match(script.headers.get('Content-Security-Policy'), POLICY);
  assert.equal(await script.text(), 'worker 1');
  assert.equal((await it.get('big.task')).headers.get('Content-Type'), 'application/octet-stream');
  assert.equal((await it.get('viewer/same.js')).headers.get('Content-Type'), 'text/javascript; charset=utf-8', 'the server said text/plain');
  for (const [url, method] of [['api/v1/motion/view'], ['other.html'], ['constructor'], ['https://example.org/some/'], ['https://example.com/some/place/page.html'], ['page.html', 'POST'], ['page.html?store']]) {
    assert.equal(await it.get(url, method), undefined, url);
  }
  server.files = {};
  assert.equal((await it.get('viewer/a-worker.js')).status, 404);
});

test('takes a new version only when it is complete, and fetches only what changed', async () => {
  const caches = storage(), server = { files: serve(version(1)), asked: [] }, first = await worker(version(1), caches, server);
  await first.install();
  await first.activate();
  const store = new Store(new URL(ROOT));
  Object.assign(globalThis, { caches });
  await store.want(['pose']);
  server.files = serve(version(2, { 'big.task': ['pose', 'another model'] }));
  const second = await worker(version(2, { 'big.task': ['pose', 'another model'] }), caches, server);
  for (const cut of ['viewer/a-worker.js', 'big.task']) {
    server.cut = cut;
    await assert.rejects(second.install(), error => error.code === 'no_network');
    assert.equal(await (await first.get('page.html')).text(), 'page 1');
    assert.equal(await (await first.get('viewer/a-worker.js')).text(), 'worker 1');
  }
  server.cut = null;
  server.asked.length = 0;
  await second.install();
  assert.deepEqual(server.asked, ['big.task?store'], 'goes on where it stopped');
  await second.activate();
  server.files = {};
  assert.equal(await (await second.get('big.task')).text(), 'another model', 'what was wanted on this device is there in the new version');
  assert.equal([...caches.all.values()][0].size, 5, 'four files and the note of what is wanted; nothing of the old version');
});

test('replaces the old version at once only when no other page is open', async () => {
  const it = await worker(version(1), storage(), { files: {}, asked: [] });
  assert.equal(JSON.stringify(await it.ask('list')), JSON.stringify(it.list));
  it.pages.push({ url: `${ROOT}page.html` }, { url: `${ROOT}page.html#2` }, { url: 'https://example.org/else/' });
  assert.equal(await it.ask('replace'), false);
  assert.equal(it.self.skipped, undefined);
  it.pages.splice(1, 1);
  assert.equal(await it.ask('replace'), true);
  assert.equal(it.self.skipped, true);
});

test('the policy is the one of the server and of the pages', async () => {
  const read = name => readFile(new URL(name, import.meta.url), 'utf8');
  const joined = text => [.../(?:POLICY|motionPolicy) = ((?:"[^"]*"[\s+]*)+)/.exec(text)[1].matchAll(/"([^"]*)"/g)].map(m => m[1]).join('');
  const policy = joined(await read('../src/offline-worker.js'));
  assert.equal(policy, joined(await read('../../../../internal/appserver/motion.go')));
  assert.equal(policy, `${/http-equiv="Content-Security-Policy" content="([^"]+)"/.exec(await read('../../web/motion.html'))[1]}; frame-ancestors 'self'`);
});

test('Flutter leaves the service worker alone', async () => {
  // Its default loader replaces ours, and then reloads every open page, also one that is recording.
  const script = await readFile(new URL('../../web/flutter_bootstrap.js', import.meta.url), 'utf8');
  assert.match(script, /\{\{flutter_js\}\}\s+\{\{flutter_build_config\}\}[^]*_flutter\.loader\.load\(\);/);
  assert.doesNotMatch(script, /serviceWorkerSettings|service_worker_version/);
});

test('a page keeps files with progress, checks them, and deletes them', async t => {
  const caches = storage(), files = { a: ['engine', 'aaaa'], b: ['engine', 'bb'], c: ['pose', 'cccccc'] }, served = { a: 'aaaa', b: 'bb', c: 'cccccX' };
  const list = Object.fromEntries(Object.entries(files).map(([name, [group, text]]) => [name, entry(group, bytes(text))]));
  const { fetch } = globalThis;
  t.after(() => { globalThis.fetch = fetch; });
  Object.assign(globalThis, { caches, fetch: async url => { const text = served[new URL(url).pathname.split('/').at(-1)]; if (text === undefined) throw new TypeError('no way'); return new Response(text); } });
  let gone = 0;
  const it = new Offline({ unregister: async () => { gone++; } }, list, new Store(new URL(ROOT))), seen = [];
  await it.keep(['engine'], { progress: (...now) => seen.push(now) });
  assert.deepEqual(seen, [[0, 6], [2, 6], [6, 6]], 'small files first');
  assert.deepEqual(await it.status(), { engine: { bytes: 6, stored: 6, complete: true }, pose: { bytes: 6, stored: 0, complete: false } });
  assert.deepEqual(await it.store.wanted(), ['engine']);
  const fails = async (code, groups = ['pose']) => { await assert.rejects(it.keep(groups), error => error.code === code && !!OFFLINE_REASONS[code].ja && !!OFFLINE_REASONS[code].en); assert.equal((await it.status()).pose.stored, 0); };
  await fails('files_differ');
  served.c = 'cccccccc';
  await fails('files_differ');
  delete served.c;
  await fails('no_network');
  await fails('not_listed', ['unheard-of']);
  served.c = 'cccccc';
  caches.open = async () => ({ put: async () => { throw new Error('QuotaExceededError'); } });
  await fails('no_space');
  assert.deepEqual(await it.store.wanted(), ['engine']);
  await it.forget();
  assert.deepEqual([caches.all.size, gone], [0, 1]);
});

test('an interrupted file goes on where it stopped, also when the server can only send all of it', async t => {
  const { fetch, setTimeout: wait } = globalThis;
  t.after(() => Object.assign(globalThis, { fetch, setTimeout: wait }));
  const text = 'abcdefghij', file = entry('pose', bytes(text));
  /** Sends as many letters as the plan says; the connection breaks after them. */
  const fetchBy = async (plan, ranges, visits = 1) => {
    const caches = storage(), asked = [], seen = [];
    Object.assign(globalThis, { caches, setTimeout: (act, ms) => ms >= 20000 ? 0 : wait(act), fetch: async (url, { headers }) => {
      const from = ranges ? Number(headers.Range?.slice(6, -1) ?? 0) : 0, letters = plan[asked.length] ?? 0;
      asked.push(headers.Range ?? 'all');
      if (letters < 0) throw new TypeError('no way');
      return new Response(text.slice(from, from + letters), { status: from ? 206 : 200 });
    } });
    // Every visit begins with what the one before has left on the device.
    const store = new Store(new URL(ROOT)), ends = [];
    for (let visit = 0; visit < visits; visit++) {
      seen.length = 0;
      ends.push(await store.fetch('model', file, { told: n => seen.push(n) }).then(() => 'stored', error => error.code));
    }
    const left = [...caches.all.values()].flatMap(cache => [...cache.keys()]).filter(key => /-\d+$/.test(key)).length;
    return { end: ends.join(), asked, sum: seen.reduce((a, b) => a + b, 0), there: !!await store.get(file[2]), left };
  };
  assert.deepEqual(await fetchBy([4, -1, 2, 9], true), { end: 'stored', asked: ['all', 'bytes=4-', 'bytes=4-', 'bytes=6-'], sum: 10, there: true, left: 0 });
  assert.deepEqual(await fetchBy([4, 10], false), { end: 'stored', asked: ['all', 'bytes=4-'], sum: 10, there: true, left: 0 });
  assert.deepEqual(await fetchBy([-1], true), { end: 'no_network', asked: ['all'], sum: 0, there: false, left: 0 }, 'without a network it says so at once');
  assert.deepEqual(await fetchBy([4], true), { end: 'no_network', asked: ['all', 'bytes=4-', 'bytes=4-', 'bytes=4-'], sum: 4, there: false, left: 1 });
  assert.deepEqual(await fetchBy([4, -1, -1, -1, 6], true, 2), { end: 'no_network,stored', asked: ['all', 'bytes=4-', 'bytes=4-', 'bytes=4-', 'bytes=4-'], sum: 10, there: true, left: 0 }, 'on the next visit, too');
});

test('a connection that delivers nothing more is given up', async t => {
  const { fetch } = globalThis;
  t.after(() => { globalThis.fetch = fetch; });
  let asked = 0;
  Object.assign(globalThis, { caches: storage(), fetch: async (url, { signal }) => {
    if (asked++) return new Response('cd', { status: 206 });
    return new Response(new ReadableStream({ start(stream) { stream.enqueue(bytes('ab')); signal.addEventListener('abort', () => stream.error(signal.reason)); } }));
  } });
  await new Store(new URL(ROOT)).fetch('model', entry('pose', bytes('abcd')), { quiet: 30 });
  assert.equal(asked, 2);
});

test('half of a group is not mixed with files from the server', async () => {
  const files = version(1, { 'more.task': ['pose', 'more'] }), caches = storage(), server = { files: serve(files), asked: [] }, it = await worker(files, caches, server);
  await it.install();
  Object.assign(globalThis, { caches });
  const store = new Store(new URL(ROOT));
  await (await store.open()).put(store.key(it.list['big.task'][2]), new Response('a large model'));
  server.files['big.task'] = 'the next model';
  assert.equal(await (await it.get('big.task')).text(), 'the next model');
  await store.want(['pose']);
  assert.equal(await (await it.get('big.task')).text(), 'a large model');
});

test('when another tab deletes everything meanwhile, nothing stays and nobody is told otherwise', async t => {
  const { fetch } = globalThis, caches = storage(), list = { p: entry('pages', bytes('page')), a: entry('engine', bytes('aa')), b: entry('engine', bytes('bbb')) };
  t.after(() => { globalThis.fetch = fetch; });
  const store = new Store(new URL(ROOT)), it = new Offline({ unregister: async () => {} }, list, store);
  Object.assign(globalThis, { caches, fetch: async url => { const name = new URL(url).pathname.at(-1); if (name === 'b') await caches.delete(store.name); return new Response(name === 'b' ? 'bbb' : 'aa'); } });
  await (await store.open()).put(store.key(list.p[2]), new Response('page'));
  await assert.rejects(it.keep(['engine']), error => error.code === 'files_differ');
  assert.equal(caches.all.size, 0);
});

test('an installation that fails does not keep the page waiting', async t => {
  const awake = setTimeout(() => {}, 5000), start = performance.now();
  t.after(() => clearTimeout(awake));
  const installing = Object.assign(new EventTarget(), { state: 'installing' });
  const workers = Object.assign(new EventTarget(), { controller: null, ready: new Promise(() => {}), register: async () => ({ installing, active: null }) });
  setTimeout(() => { installing.state = 'redundant'; installing.dispatchEvent(new Event('statechange')); }, 20);
  assert.equal(await Offline.start({ workers }), null);
  assert.ok(performance.now() - start < 3000);
});

test('a slow first visit is waited for as long as its files are on their way', async t => {
  const awake = setTimeout(() => {}, 5000);
  t.after(() => clearTimeout(awake));
  // A worker that answers every question with the list of its files.
  const active = { state: 'activating', postMessage: (question, [port]) => port.postMessage({ p: entry('pages', bytes('page')) }) };
  const visit = (time, options) => {
    const installing = Object.assign(new EventTarget(), { state: 'installing' });
    let ready;
    const workers = Object.assign(new EventTarget(), { controller: null, ready: new Promise(done => { ready = done; }), register: async () => ({ installing, active: null }) });
    setTimeout(() => { ready({ active }); setTimeout(() => { workers.controller = active; workers.dispatchEvent(new Event('controllerchange')); }, 5); }, time);
    return Offline.start({ workers, ...options });
  };
  const store = await visit(150, { patience: 30, loading: 3000 });
  assert.deepEqual(Object.keys(store.files), ['p'], 'longer than a browser may take that does nothing');
  assert.equal(await visit(300, { patience: 30, loading: 100 }), null, 'but not for ever');
});

test('without service workers, or when one does not come, the page goes on without', async t => {
  const awake = setTimeout(() => {}, 5000); // the time limit alone does not keep Node running
  t.after(() => clearTimeout(awake));
  assert.equal(await Offline.start({ workers: null }), null);
  const workers = Object.assign(new EventTarget(), { controller: null, ready: new Promise(() => {}) });
  assert.equal(await Offline.start({ workers: Object.assign(workers, { register: async () => { throw new TypeError('404'); } }) }), null);
  assert.equal(await Offline.start({ workers: Object.assign(workers, { register: async () => ({}) }), patience: 20 }), null);
});

test('the list names what is there, and a group with a missing file is not offered', async t => {
  const folder = await mkdtemp(path.join(os.tmpdir(), 'rangle-offline-'));
  t.after(() => rm(folder, { recursive: true, force: true }));
  for (const name of [...GROUPS.pages, ...GROUPS.engine, ...GROUPS.pose.slice(1)]) {
    await mkdir(path.dirname(path.join(folder, name)), { recursive: true });
    await writeFile(path.join(folder, name), name);
  }
  const list = await writeOffline(folder);
  assert.deepEqual(Object.keys(list).sort(), [...GROUPS.pages, ...GROUPS.engine].sort());
  assert.deepEqual(list['motion.html'], ['pages', 11, entry('pages', bytes('motion.html'))[2]]);
  assert.ok((await readFile(path.join(folder, 'motion-offline.js'), 'utf8')).includes(list['motion.html'][2]));
  await rm(path.join(folder, 'motion.html'));
  await assert.rejects(listFiles(folder), /has no motion\.html/);
});
