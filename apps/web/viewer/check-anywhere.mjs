import { execFileSync } from 'node:child_process';
import { readdir, readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createServer as createSocket } from 'node:net';
import { createRequire } from 'node:module';
import { extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseArgs } from 'node:util';
import { fragmentOf } from './src/any-pack.js';

/**
 * Does anywhere.html do with the real solver and the real pose model what it promises?
 *
 *   npm run build:static && node check-anywhere.mjs [--pictures=folder] [--minutes=15]
 *
 * Serves dist-motion in a sub-folder without any special header and opens a link with
 * two movements without a network, first with the pages alone on the device and then with
 * the programs. After that it records in front of a camera, still without a network. pictures is a folder of numbered JPEG files, 30 for
 * each second, of a person before a mirror. Without it nothing is recorded. Whether a
 * movement comes out depends on the pictures; that an answer comes does not.
 *
 * Exit status: 0 all is well, 1 something is wrong. Needs Playwright with Chromium.
 */
const { values: options } = parseArgs({ options: { pictures: { type: 'string' }, minutes: { type: 'string', default: '15' }, shots: { type: 'string' } } });
const folder = fileURLToPath(new URL('dist-motion', import.meta.url)), PLACE = '/any/place/', test = name => readFile(new URL(`test/any/${name}`, import.meta.url));
const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.wasm': 'application/wasm' };

function playwright() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try { return createRequire(place())('playwright'); } catch { /* the next place */ }
  }
  throw new Error('Playwright was not found. Install it, or run this where it is installed globally.');
}
const start = Date.now();
let failures = 0;
function expect(what, right, detail = '') {
  if (!right) failures++;
  console.log(`${right ? 'ok   ' : 'WRONG'} ${what}${detail === '' ? '' : `: ${detail}`} (${Math.round((Date.now() - start) / 1000)} s)`);
}

const served = [], reached = [];
let on = true;
const server = createServer(async (request, response) => {
  if (!on) return void request.socket.destroy();
  const { pathname } = new URL(request.url, 'http://x'), name = pathname.startsWith(PLACE) ? pathname.slice(PLACE.length) || 'index.html' : '..';
  served.push(request.url);
  const data = name.includes('..') ? null : await readFile(join(folder, name)).catch(() => null);
  if (!data) return void response.writeHead(404).end();
  response.writeHead(200, { ...TYPES[extname(name)] ? { 'Content-Type': TYPES[extname(name)] } : {}, 'Content-Length': data.length }).end(data);
});
await new Promise(done => server.listen(0, '127.0.0.1', done));
/** The end of the road for whatever would leave for another origin. */
const witness = createSocket(socket => {
  socket.on('error', () => {});
  socket.once('data', data => { reached.push(data.toString('latin1').split('\r\n')[0]); socket.end('HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n'); });
});
await new Promise(done => witness.listen(0, '127.0.0.1', done));
const root = `http://127.0.0.1:${server.address().port}${PLACE}`;
const pictures = options.pictures ? await Promise.all((await readdir(options.pictures)).filter(name => /\.jpe?g$/.test(name)).sort().map(name => readFile(join(options.pictures, name), 'base64'))) : [];

const browser = await playwright().chromium.launch({ proxy: { server: `http://127.0.0.1:${witness.address().port}`, bypass: '127.0.0.1' }, args: ['--enable-unsafe-swiftshader', '--use-angle=swiftshader'] });
const context = await browser.newContext({ viewport: { width: 844, height: 390 }, deviceScaleFactor: 2, locale: 'en-GB', reducedMotion: 'reduce' });
await context.addInitScript(pictures => {
  // A camera that shows the pictures forwards and backwards, and a phone that stands upright.
  navigator.mediaDevices.getUserMedia = async () => {
    const images = await Promise.all(pictures.map(async text => createImageBitmap(new Blob([Uint8Array.from(atob(text), c => c.charCodeAt(0))], { type: 'image/jpeg' }))));
    const canvas = Object.assign(document.createElement('canvas'), { width: images[0].width, height: images[0].height }), pen = canvas.getContext('2d');
    const draw = () => { const at = Math.floor(performance.now() / 1000 * 30) % (2 * images.length - 2); pen.drawImage(images[at < images.length ? at : 2 * images.length - 2 - at], 0, 0); requestAnimationFrame(draw); };
    draw();
    const stream = canvas.captureStream(30), [track] = stream.getVideoTracks(), settings = track.getSettings.bind(track);
    track.getSettings = () => ({ ...settings(), facingMode: 'environment' });
    return stream;
  };
  setInterval(() => { const event = new Event('devicemotion'); event.accelerationIncludingGravity = { x: 0.01, y: 9.81, z: 0.05 }; dispatchEvent(event); }, 20);
}, pictures);
const trouble = async page => await page.isVisible('#sorry') ? page.textContent('#sorry-text') : '';
const shot = async (page, name) => { if (options.shots) await page.screenshot({ path: join(options.shots, `${name}.png`) }); };
async function visit(fragment = '') {
  const page = await context.newPage();
  page.setDefaultTimeout(options.minutes * 60_000);
  page.on('request', request => { if (/^(https?|wss?):/.test(request.url()) && !request.url().startsWith(root)) reached.push(request.url()); });
  page.on('pageerror', error => expect('the page runs without errors', false, error.message));
  await page.goto(`${root}anywhere.html${fragment}`);
  await page.waitForSelector('#start h1:not(:empty)', { state: 'attached' });
  return page;
}

try {
  const first = await visit();
  await first.waitForSelector('#keep:not([hidden])');
  expect('the page says what it would store', /\d+\sMB/.test(await first.textContent('#stored-text')), await first.textContent('#stored-text'));

  // Whoever has opened the page once has the pages, but not the solver.
  const movements = await Promise.all(['example.rgm', 'attempt.rgm'].map(test)), link = `#${fragmentOf(movements, [{ joint: 5, frame: 64, text: 'Up' }])}`;
  on = false;
  const bare = await visit(link);
  await bare.waitForSelector('#pair:not([hidden])');
  expect('without the solver the marks are there, and nobody says that the two cannot be compared', /Up/.test(await bare.textContent('#pair-marks')) && await bare.isVisible('#pair-retry'), (await bare.innerText('#pair-refused')).replace(/\s+/g, ' '));
  on = true;
  await bare.click('#pair-retry');
  await bare.waitForSelector('#working:not([hidden])');
  await bare.waitForSelector('#pair:not([hidden])');
  expect('with a network again it can be tried again', await bare.isVisible('#pair-list li'));
  await bare.close();

  await first.click('#keep');
  await first.waitForSelector('#drop:not([hidden])');
  await first.waitForSelector('#keep', { state: 'hidden' });
  expect('and stores it', true, await first.textContent('#stored-text'));
  await first.close();

  on = false;
  const asked = served.length, pair = await visit(link);
  await pair.waitForSelector('#pair:not([hidden]),#sorry:not([hidden])');
  await pair.waitForTimeout(500);
  expect('without a network a link with two movements opens and is compared', await pair.isVisible('#pair-list li'), (await pair.innerText(await pair.isVisible('#pair') ? '#pair-list' : '#sorry')).replace(/\s+/g, ' '));
  await pair.close();

  if (pictures.length) {
    const page = await visit();
    await page.click('#to-how');
    await page.click('#film-mirror');
    await page.fill('#height-field', '170');
    await page.click('#height .main');
    await page.waitForSelector('#controls:not([hidden]),#sorry:not([hidden])');
    expect('without a network the camera and the pose model start', await page.isVisible('#go'), await trouble(page));
    await page.waitForFunction(() => [...document.querySelectorAll('.chip')].every(chip => chip.dataset.state === 'yes'));
    expect('person and reflection are found', true, await page.textContent('#advice'));
    await shot(page, 'real-live');
    await page.selectOption('#length', '4');
    await page.click('#go');
    await page.waitForSelector('#working:not([hidden])');
    expect('it records and looks for joints', true);
    await page.waitForFunction(() => !document.querySelector('#one').hidden || !document.querySelector('#sorry').hidden || document.querySelector('#working-text').textContent === 'Calculating the movement');
    expect('joints of both were found for the solver', await page.isHidden('#sorry'), await trouble(page));
    await page.waitForSelector('#one:not([hidden]),#sorry:not([hidden])');
    expect('the solver answers', true, (await page.innerText(await page.isVisible('#one') ? '#one-notes' : '#sorry-text') || 'a movement').replace(/\s+/g, ' '));
    await shot(page, 'real-end');
    if (await page.isVisible('#one')) {
      await page.goto(`${root}anywhere.html`);
      await page.waitForSelector('#saved-list li');
      expect('it is on the device without anybody having saved it', true, (await page.innerText('#saved-list')).replace(/\s+/g, ' '));
    }
    await page.close();
  }
  expect('the server was not asked', served.length === asked);
  on = true;
  expect('no movement was in a request', !served.some(url => /[mp]=/.test(url)));

  const last = await visit();
  await last.waitForSelector('#drop:not([hidden])');
  await last.click('#drop-all');
  await last.click('#ask-yes');
  await last.waitForFunction(async () => !(await caches.keys()).length && !(await indexedDB.databases()).length && !localStorage.length);
  expect('everything can be deleted', true);
  expect('nothing left for another origin', reached.length === 0, reached.join(', '));
} catch (error) { expect('the check runs to its end', false, error.message); } finally {
  await browser.close();
  server.close();
  witness.close();
}
console.log(failures ? `\n${failures} WRONG` : '\nOK');
process.exitCode = failures ? 1 : 0;
