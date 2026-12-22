import { execFileSync } from 'node:child_process';
import { createServer } from 'node:net';
import { createRequire } from 'node:module';
import { join, resolve } from 'node:path';
import { parseArgs } from 'node:util';

/**
 * Does anything leave the capture page except to its own server?
 *
 *   node check-capture.mjs http://127.0.0.1:8080 [--seconds=75] [--video=person.mjpeg]
 *
 * Opens the page of one camera in a real browser, answers its API here in the
 * browser, lets the pose library run longer than the minute after which it first
 * reports its use, and watches in three places: the browser's request log, the
 * violations of the security policy (page and workers), and a proxy through
 * which every other origin would have to be reached and where the way ends.
 *
 * Exit status: 0 nothing left, 1 something was not stopped by the policy, 2 the
 * check could not be made, not even at a second try. Needs Playwright with
 * Chromium. A video that shows one whole person also exercises recording and
 * sending.
 */
const { values: options, positionals } = parseArgs({ allowPositionals: true, options: { seconds: { type: 'string', default: '75' }, video: { type: 'string' } } });
const origin = new URL(positionals[0] ?? 'http://127.0.0.1:8080').origin, home = new URL(origin).hostname;
const CONTROL = 'control.invalid', HEADER = 40, FRAME = 104;

class Unchecked extends Error {}

function playwright() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try { return createRequire(place())('playwright'); } catch { /* the next place */ }
  }
  throw new Unchecked('Playwright was not found. Install it, or run this where it is installed globally.');
}

/** The end of the road: notes who was to be reached and refuses. */
async function openWitness() {
  const reached = [];
  const server = createServer(socket => {
    socket.on('error', () => {});
    socket.once('data', data => {
      reached.push(data.toString('latin1').split('\r\n')[0]);
      socket.end('HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n');
    });
  });
  await new Promise((done, failed) => server.once('error', failed).listen(0, '127.0.0.1', done));
  return { reached, address: `http://127.0.0.1:${server.address().port}`, close: () => server.close() };
}

/** Plays the server for one device: a session, one recording, one upload. */
function actServer() {
  const start = performance.now(), sent = [];
  let record = null, ready = 0;
  const now = () => (performance.now() - start) / 1000;
  return { sent, async answer(route) {
    const request = route.request(), path = new URL(request.url()).pathname, body = request.postDataBuffer() ?? Buffer.alloc(0);
    sent.push({ method: request.method(), path, body });
    const reply = (status, json) => route.fulfill({ status, headers: { 'Cache-Control': 'no-store' }, ...json ? { json } : {} });
    if (path.endsWith('/join')) return reply(201, { token: 'check', index: 0, expires_at: new Date(Date.now() + 3600e3).toISOString() });
    if (/\/records\/\d+$/.test(path) || request.method() === 'DELETE') return reply(204);
    if (path.endsWith('/status') && JSON.parse(body).state === 'ready' && ++ready === 8 && !record) record = { number: 1, from: now() + 4, to: now() + 8 };
    return reply(200, { now: now(), record: record && now() < record.to ? record : null });
  } };
}

/** Only small JSON and tracks of the exact size may go to the own server. */
function oddBody({ method, path, body }) {
  if (!body.length) return false;
  if (body.subarray(0, 8).toString('latin1') === 'RANGLEK1') return body.length !== HEADER + FRAME * body.readUInt16LE(12);
  if (body.length > 1024) return true;
  try { JSON.parse(body); return false; } catch { return `${method} ${path}`.length > 0; }
}

const collect = scope => {
  scope.rangleBlocked = [];
  scope.addEventListener('securitypolicyviolation', event => scope.rangleBlocked.push(event.blockedURI));
};
/** The page replaces workers while it is watched, and one that is gone answers nothing. */
const ask = (place, ...question) => place.evaluate(...question).catch(error => {
  if (/closed|destroyed|terminated/i.test(error.message) && !('context' in place)) return undefined;
  throw error;
});
const probe = async address => { try { await fetch(address, { mode: 'no-cors' }); return 'sent'; } catch { return 'refused'; } };

async function check(witness) {
  const video = options.video ? [`--use-file-for-fake-video-capture=${resolve(options.video)}`] : [];
  const browser = await playwright().chromium.launch({ proxy: { server: witness.address, bypass: home },
    args: ['--enable-unsafe-swiftshader', '--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream', ...video] });
  try {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 } }), page = await context.newPage();
    const foreign = [], own = new Map(), born = new Map(), told = new Map(), server = actServer();
    const outside = url => /^(https?|wss?):/.test(url) && new URL(url).origin !== origin;
    context.on('request', request => {
      if (outside(request.url())) foreign.push(request);
      else if (request.url().startsWith(origin)) { const path = new URL(request.url()).pathname; own.set(path, (own.get(path) ?? 0) + 1); }
    });
    page.on('worker', worker => { born.set(worker, Date.now()); void ask(worker, `(${collect})(self)`).catch(() => {}); });
    await context.addInitScript(`(${collect})(window)`);
    await page.route(`${origin}/api/v1/motion/**`, route => server.answer(route));

    const answer = await page.goto(`${origin}/demo/capture.html#join=CHEC-KKKK`);
    if (!answer?.ok()) throw new Unchecked(`${answer?.url()} answered ${answer?.status()}`);
    const header = answer.headers()['content-security-policy'] ?? '';
    if (!header.split(';').some(rule => rule.trim() === "connect-src 'self'")) throw new Unchecked('capture.html is served without connect-src \'self\' in its policy header');
    await page.click('#join-form button');
    const status = () => page.textContent('#status');
    await page.waitForFunction(() => /準備ができました|安全設定|ありません|使えません|読み取れません|読み込めませんでした/.test(document.querySelector('#status').textContent), null, { timeout: 120000 });
    if (!/準備ができました/.test(await status())) throw new Unchecked(`the page did not start: ${await status()}`);
    console.log(`watching for ${options.seconds} seconds after the pose library was loaded ${page.workers().length ? 'in a worker' : 'on the page'}`);
    // The page may replace a worker or add one. Each has a minute of its own.
    // What a worker has seen is collected while it lives.
    const listen = async () => { for (const worker of page.workers()) told.set(worker, await ask(worker, () => self.rangleBlocked ?? []) ?? told.get(worker) ?? []); };
    const begun = Date.now(), long = Number(options.seconds) * 1000, young = () => page.workers().some(worker => Date.now() - (born.get(worker) ?? begun) < long);
    while (Date.now() - begun < long || young() && Date.now() - begun < 4 * long) { await listen(); await page.waitForTimeout(500); }
    const numbers = (await page.innerText('#numbers')).replace(/\s*\n\s*/g, ' ');

    const inWorker = born.size > 0, blocked = [...await page.evaluate(() => window.rangleBlocked)];
    await listen();
    for (const list of told.values()) blocked.push(...list);
    // Controls: the policy has to stop a request in every place where the
    // library can run, and the proxy has to see one that nothing stops.
    const seen = witness.reached.length, asked = foreign.length;
    let tested = 0;
    for (const place of [page, ...page.workers()]) {
      const answer = await ask(place, probe, `https://${CONTROL}/`);
      const last = answer && await ask(place, () => new Promise(done => setTimeout(() => done((globalThis.rangleBlocked ?? []).at(-1) ?? ''), 300)));
      if (last === undefined) continue; // replaced this very moment
      if (answer !== 'refused') throw new Unchecked('a control request was not refused');
      if (!last.includes(CONTROL)) foreign.push({ url: () => `https://${CONTROL}/`, failure: () => null });
      tested++;
    }
    if (tested < (inWorker && page.workers().length ? 2 : 1)) throw new Unchecked('no worker lived long enough for the control');
    const uncovered = witness.reached.slice(seen);
    const blank = await browser.newPage();
    await blank.evaluate(probe, `http://${CONTROL}/`);
    if (!witness.reached.slice(seen).some(line => line.includes(CONTROL))) throw new Unchecked('the proxy does not see requests');

    const stopped = request => /csp/i.test(request.failure()?.errorText ?? '');
    const leaks = [...foreign.slice(0, asked).filter(request => !stopped(request)).map(request => request.url()), ...foreign.slice(asked).filter(request => !stopped(request)).map(request => request.url()),
      ...witness.reached.slice(0, seen), ...uncovered];
    const outsideBlocked = blocked.filter(outside);
    console.log(`camera page: ${numbers}`);
    console.log(`last message: ${await status()}`);
    console.log(`own server: ${[...own].map(([path, n]) => `${path} ×${n}`).join(', ')}`);
    const tracks = server.sent.filter(row => /\/records\//.test(row.path));
    console.log(`sent bodies: ${server.sent.filter(row => row.body.length).length}, largest JSON ${Math.max(0, ...server.sent.filter(row => !tracks.includes(row)).map(row => row.body.length))} bytes, tracks ${tracks.map(row => `${row.body.length} bytes`).join(', ') || 'none'}`);
    console.log(`stopped by the policy: ${outsideBlocked.length ? [...new Set(outsideBlocked)].map(url => `${url} ×${outsideBlocked.filter(other => other === url).length}`).join(', ') : 'no attempts'}`);
    const odd = server.sent.filter(oddBody);
    if (odd.length) leaks.push(...odd.map(row => `unexpected body of ${row.body.length} bytes: ${row.method} ${row.path}`));
    return [...new Set(leaks)];
  } finally { await browser.close(); }
}

const witness = await openWitness();
try {
  const leaks = await check(witness).catch(error => {
    // A busy machine can take the browser down. That says nothing about the page.
    // What had got out until then does, however.
    const out = witness.reached.splice(0).filter(line => !line.includes(CONTROL));
    if (out.length) return out;
    console.error(`trying once more: ${error.message.split('\n')[0]}`);
    return check(witness);
  });
  if (leaks.length) { console.error(`NOT STOPPED:\n  ${leaks.join('\n  ')}`); process.exitCode = 1; } else console.log('OK: nothing left for another origin.');
} catch (error) {
  console.error(`NOT CHECKED: ${error instanceof Unchecked ? error.message : error.stack}`);
  process.exitCode = 2;
} finally { witness.close(); }
