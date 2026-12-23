import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createServer as createSocket } from 'node:net';
import { createRequire } from 'node:module';
import { extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseArgs } from 'node:util';
import { entry, GROUPS, listFiles, offlineWorker } from './build-offline.mjs';
import { encodeTrack, JOINTS, parseCompact } from './src/motion-codec.js';

/**
 * Does dist-motion do in a browser what it promises?
 *
 *   npm run build:static && node check-static.mjs [--seconds=75]
 *
 * Serves the folder in a sub-folder, without any special header, and goes the
 * way of a visitor: solve, store everything, lose the network, meet an update
 * that breaks off, delete. Meanwhile it watches, as check-capture.mjs does, that
 * nothing leaves for another origin. With the pose files there, it lets the pose
 * library run longer than the minute after which it first reports its use.
 *
 * Exit status: 0 all is well, 1 something is wrong. Needs Playwright with Chromium.
 */
const { values: options } = parseArgs({ options: { seconds: { type: 'string', default: '75' } } });
const folder = fileURLToPath(new URL('dist-motion', import.meta.url)), PLACE = '/any/place/', CONTROL = 'control.invalid';
const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.wasm': 'application/wasm' };

function playwright() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try { return createRequire(place())('playwright'); } catch { /* the next place */ }
  }
  throw new Error('Playwright was not found. Install it, or run this where it is installed globally.');
}
let failures = 0;
function expect(what, right, detail = '') {
  if (!right) failures++;
  console.log(`${right ? 'ok   ' : 'WRONG'} ${what}${detail === '' ? '' : `: ${detail}`}`);
}

// ---- a file server that can be changed, cut and switched off ------------------

const page = (await readFile(join(folder, 'motion.html'), 'utf8')).match(/<meta http-equiv="Content-Security-Policy"[^>]*>/)[0];
const changed = new Map(), served = [], ranges = [], state = { on: true, hidden: null, cut: null, once: null };
const change = (name, text) => changed.set(name, Buffer.from(text));
const read = name => changed.has(name) ? changed.get(name) : readFile(join(folder, name));
/** Publishes the folder with the changed files, as a new build would. */
async function publish() {
  // check.html stands for a page of somebody's own, which adds the parts that it uses.
  const list = await listFiles(folder, { ...GROUPS, pages: ['index.html', ...GROUPS.pages, 'viewer/engine.js', 'viewer/offline.js'] });
  for (const [name, data] of changed) if (name !== 'motion-offline.js') list[name] = entry(list[name]?.[0] ?? 'pages', data);
  change('motion-offline.js', await offlineWorker(list));
  return list;
}
const server = createServer(async (request, response) => {
  if (!state.on) return void request.socket.destroy();
  const { pathname } = new URL(request.url, 'http://x'), name = pathname.startsWith(PLACE) ? pathname.slice(PLACE.length) || 'index.html' : null;
  const data = name && name !== state.hidden && !name.includes('..') ? await Promise.resolve(read(name)).catch(() => null) : null;
  served.push(name ?? pathname);
  if (!data) { response.statusCode = 404; return void response.end(); }
  if (TYPES[extname(name)]) response.setHeader('Content-Type', TYPES[extname(name)]);
  // Two ways to lose the connection half way: every time, or only the first time.
  const from = Number(/^bytes=(\d+)-$/.exec(request.headers.range)?.[1] ?? 0), cut = [state.cut, state.once].includes(name);
  if (from) { response.statusCode = 206; response.setHeader('Content-Range', `bytes ${from}-${data.length - 1}/${data.length}`); ranges.push(`${name} from ${from}`); }
  response.setHeader('Content-Length', data.length - from);
  if (!cut) return void response.end(data.subarray(from));
  if (state.once === name) state.once = null;
  response.write(data.subarray(from, Math.max(from, data.length >> 1)), () => setTimeout(() => request.socket.destroy(), 200));
});
await new Promise(done => server.listen(0, '127.0.0.1', done));
const root = `http://127.0.0.1:${server.address().port}${PLACE}`;

// ---- what three phones would send ---------------------------------------------

const cross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]], dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const unit = v => v.map(x => x / Math.hypot(...v));
function film(motion, bearing) {
  const angle = bearing * Math.PI / 180, place = [4.5 * Math.cos(angle), 4.5 * Math.sin(angle), 1.3];
  const forward = unit([-place[0], -place[1], -0.3]), right = unit(cross(forward, [0, 0, 1])), down = cross(forward, right);
  const frames = Array.from({ length: motion.frames }, (_, i) => ({ time: i / motion.frameRate, points: Array.from({ length: JOINTS }, (_, j) => {
    if (!motion.state[i * JOINTS + j]) return null;
    const p = motion.at(i, j).map((v, k) => v - place[k]), z = dot(p, forward);
    return [640 + 1000 * dot(p, right) / z, 360 + 1000 * dot(p, down) / z, 0.9];
  }) }));
  return [...encodeTrack({ width: 1280, height: 720, up: [right[2], down[2], forward[2]], clockSigma: 0.02, frames })];
}
const sample = parseCompact(await readFile(join(folder, 'motion-sample.rgm'))), tracks = [0, 80, 200].map(bearing => film(sample, bearing));

// ---- the browser ---------------------------------------------------------------

const reached = [];
const witness = createSocket(socket => {
  socket.on('error', () => {});
  socket.once('data', data => { reached.push(data.toString('latin1').split('\r\n')[0]); socket.end('HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n'); });
});
await new Promise(done => witness.listen(0, '127.0.0.1', done));
const browser = await playwright().chromium.launch({ proxy: { server: `http://127.0.0.1:${witness.address().port}`, bypass: '127.0.0.1' }, args: ['--enable-unsafe-swiftshader'] });

async function visit(context, name) {
  const page = await context.newPage();
  page.on('request', request => { if (/^(https?|wss?):/.test(request.url()) && !request.url().startsWith(root)) reached.push(request.url()); });
  page.on('pageerror', error => expect(`${name} runs without errors`, false, error.message));
  await page.goto(root + name);
  return page;
}
const load = page => page.evaluate(() => { globalThis.loading ??= Promise.all([import('./viewer/engine.js'), import('./viewer/offline.js')]).then(all => Object.assign(globalThis, ...all)); return loading.then(() => {}); });
const solve = (page, options = {}) => page.evaluate(async ([tracks, options]) => {
  globalThis.engine ??= new Engine();
  const start = performance.now(), signal = options.within && AbortSignal.timeout(options.within);
  delete options.within;
  try {
    const { motion, report } = await engine.solve(tracks.map(track => new Uint8Array(track)), { stature: 1.6, ...options, ...signal ? { signal } : {} });
    return { bytes: String(motion), size: motion.length, error: report.error_mm, ms: Math.round(performance.now() - start) };
  } catch ({ name, code, reason, message }) { return { name, code, reason, message, ms: Math.round(performance.now() - start) }; }
}, [tracks, options]);
const begin = page => page.evaluate(async () => { globalThis.offline = await Offline.start({ patience: 60000 }); return offline && offline.status(); });
/** Opens the pose model in a worker, exactly as the capture page does. */
const pose = page => page.evaluate(async () => {
  globalThis.poser?.terminate();
  const worker = globalThis.poser = new Worker(new URL('./viewer/capture-worker.js', location.href), { type: 'module' });
  globalThis.look = message => new Promise(resolve => { worker.onmessage = ({ data }) => resolve(data); worker.onerror = event => resolve({ failure: { code: event.message } }); worker.postMessage(message, message.images ?? []); });
  const failed = (await look({ id: 0, type: 'check' })).failure;
  if (failed) return failed.code;
  const load = async name => (await fetch(`viewer/pose/${name}`)).blob(), runtime = await load('vision_wasm_module_internal.wasm');
  const files = { model: await load('pose_landmarker_full.task'), runtime: await WebAssembly.compile(await runtime.arrayBuffer()) };
  return (await look({ id: 1, type: 'open', files })).failure?.code ?? 'open';
});

try {
  const list = await publish(), withPose = Object.values(list).some(([group]) => group === 'pose'), groups = [...new Set(Object.values(list).map(([group]) => group))];
  change('check.html', `<!doctype html><meta charset="utf-8">${page}<title>one</title>`);
  await publish();

  console.log('\nWithout a service worker');
  state.hidden = 'motion-offline.js';
  const plain = await browser.newContext(), bare = await visit(plain, 'check.html');
  await load(bare);
  expect('no service worker, no offline copy', await begin(bare) === null);
  const first = await solve(bare);
  expect('solves', first.size > 100, `${first.size} bytes, ${first.error} mm, ${first.ms} ms with loading`);
  if (withPose) expect('the pose worker refuses to run unconfined, as before', await pose(bare) === 'not_confined');
  const replay = await visit(plain, 'motion.html');
  await replay.waitForSelector('canvas');
  expect('the replay page plays, and offers nothing to delete', await replay.isHidden('#stored'));
  await plain.close();
  state.hidden = null;

  console.log('\nFirst visit');
  const context = await browser.newContext(), one = await visit(context, 'check.html');
  await load(one);
  let status = await begin(one);
  expect('the pages are stored, the large files are not', status?.pages.complete && !status.engine.complete, JSON.stringify(status));
  const second = await solve(one), third = await solve(one);
  expect('solves', second.bytes === first.bytes, `${second.ms} ms with loading`);
  expect('the second movement in the same worker is the same', third.bytes === first.bytes, `${third.ms} ms`);
  const refused = await solve(one, { unheardOf: 1 }), stopped = await solve(one, { within: 40 });
  expect('an unknown option is refused', refused.code === 'invalid_request', refused.message);
  expect('a signal ends the work', stopped.name === 'TimeoutError' && stopped.ms < 1000, `after ${stopped.ms} ms`);
  const panic = await one.evaluate(() => engine.solve(null).then(() => 'solved', error => `${error.code}: ${error.message}`));
  expect('a panic is reported', panic.startsWith('engine_failed'), panic);
  expect('and the next movement is solved', (await solve(one)).bytes === first.bytes);
  if (withPose) expect('the pose model runs in a worker before it is stored: the policy came with its script', await pose(one) === 'open');
  if (withPose) state.once = 'viewer/pose/pose_landmarker_heavy.task';
  const kept = await one.evaluate(async groups => { const seen = []; await offline.keep(groups, { progress: (done, all) => seen.push(done / all) }); return [seen.at(-1), seen.every((v, i) => !i || v >= seen[i - 1])]; }, groups);
  status = await one.evaluate(() => offline.status());
  expect('everything is stored on request, with progress', kept[0] === 1 && kept[1] && Object.values(status).every(group => group.complete), Object.entries(status).map(([name, { stored }]) => `${name} ${(stored / 1e6).toFixed(1)} MB`).join(', '));

  if (withPose) {
    expect('a model that breaks off goes on where it stopped', ranges.length === 1, ranges.join(', '));
    expect('the pose model also runs from the store', await pose(one) === 'open');
    const worker = one.workers().find(worker => worker.url().includes('capture-worker'));
    await worker.evaluate(() => { self.blocked = []; self.addEventListener('securitypolicyviolation', event => blocked.push(event.blockedURI)); });
    console.log(`      watching the pose library for ${options.seconds} seconds`);
    const end = Date.now() + Number(options.seconds) * 1000;
    for (let id = 2; Date.now() < end; id++) {
      const answer = await one.evaluate(async id => {
        const canvas = new OffscreenCanvas(640, 480), draw = canvas.getContext('2d');
        draw.fillRect(id % 100, 50, 200, 300);
        return look({ id, type: 'detect', images: [canvas.transferToImageBitmap()] });
      }, id);
      if (answer.failure) { expect('the pose model answers', false, JSON.stringify(answer.failure)); break; }
      await one.waitForTimeout(500);
    }
    const blocked = await worker.evaluate(() => [...blocked]);
    expect('its reports are refused by the browser', blocked.some(url => /^https:/.test(url)), [...new Set(blocked)].join(', ') || 'it tried nothing, so this run proves nothing');
    const control = await worker.evaluate(address => fetch(address, { mode: 'no-cors' }).then(() => 'sent', () => 'refused'), `https://${CONTROL}/`);
    expect('a control request from the same worker is refused as well', control === 'refused' && !reached.some(line => line.includes(CONTROL)));
  }
  expect('nothing left for another origin', reached.length === 0, reached.join(', '));
  const other = await browser.newPage();
  await other.evaluate(address => fetch(address, { mode: 'no-cors' }).catch(() => {}), `http://${CONTROL}/`);
  expect('and the watch would have seen it', reached.some(line => line.includes(CONTROL)));
  await other.close();

  console.log('\nWithout a network');
  await one.close();
  state.on = false;
  const asked = served.length, two = await visit(context, 'check.html');
  await load(two);
  expect('the service worker is there', (await begin(two)) !== null);
  expect('solves', (await solve(two)).bytes === first.bytes);
  if (withPose) expect('the pose model runs', await pose(two) === 'open');
  const again = await visit(context, 'motion.html');
  await again.waitForSelector('canvas');
  await again.waitForSelector('#stored:not([hidden])');
  expect('the replay page plays and says what is stored', true, await again.textContent('#stored-text'));
  expect('the server was not asked', served.length === asked);
  await again.close();
  await two.close();

  state.on = true;
  const past = await visit(context, 'check.html'), direct = await context.newCDPSession(past);
  await Promise.all([past.waitForEvent('load'), direct.send('Page.reload', { ignoreCache: true })]);
  await load(past);
  expect('a page that was loaded past the worker gets hold of it', await past.evaluate(() => navigator.serviceWorker.controller) === null && await begin(past) !== null);
  await past.close();

  console.log('\nAn update that breaks off');
  change('check.html', `<!doctype html><meta charset="utf-8">${page}<title>two</title>`);
  change('viewer/engine/wasm_exec.js', `${await readFile(join(folder, 'viewer/engine/wasm_exec.js'), 'utf8')}\n// two`);
  await publish();
  state.cut = 'viewer/engine/wasm_exec.js';
  const old = await visit(context, 'check.html');
  await load(old);
  await begin(old);
  const failed = await old.evaluate(async () => { const registration = await navigator.serviceWorker.ready; await registration.update().catch(() => {}); const { installing } = registration; if (installing) await new Promise(done => installing.addEventListener('statechange', () => { if (installing.state !== 'installing') done(); })); return [installing?.state, !!registration.waiting]; });
  expect('the new version is not taken', failed[0] !== 'installed' && !failed[1], String(failed));
  await old.reload();
  await load(old);
  expect('the old one still works', await old.title() === 'one' && (await solve(old)).bytes === first.bytes);

  state.cut = null;
  const before = served.length;
  await old.evaluate(async () => { const registration = await navigator.serviceWorker.ready; await registration.update(); while (!registration.waiting) await new Promise(done => setTimeout(done, 100)); });
  const fetched = [...new Set(served.slice(before))];
  expect('the next attempt succeeds and fetches only what changed', !fetched.some(name => /\.task$|engine\.wasm$/.test(name)) && fetched.includes('viewer/engine/wasm_exec.js'), fetched.join(', '));
  expect('a page that is open keeps its version', await old.title() === 'one');
  await Promise.all([old.waitForNavigation(), old.reload().then(() => load(old)).then(() => old.evaluate(() => { void Offline.start({ patience: 60000 }); }))]).catch(() => {});
  await old.waitForFunction(() => document.title === 'two', null, { timeout: 20000 }).catch(() => {});
  expect('the next visit gets the new one', await old.title() === 'two');
  await load(old);
  status = await begin(old);
  expect('and everything is still stored', Object.values(status ?? { none: {} }).every(group => group.complete));
  expect('solves', (await solve(old)).bytes === first.bytes);

  console.log('\nDeleting');
  const left = await old.evaluate(async () => { await offline.forget(); return [(await caches.keys()).length, (await navigator.serviceWorker.getRegistrations()).length]; });
  expect('no file is left', left[0] === 0, `${left[0]} stores, ${left[1]} service workers`);
  await old.reload();
  expect('the page comes from the server again', await old.evaluate(() => navigator.serviceWorker.controller) === null);
  expect('nothing left for another origin', reached.every(line => line.includes(CONTROL)), reached.filter(line => !line.includes(CONTROL)).join(', '));
} finally {
  await browser.close();
  server.close();
  witness.close();
}
console.log(failures ? `\n${failures} WRONG` : '\nOK');
process.exitCode = failures ? 1 : 0;
