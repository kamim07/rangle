import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { join } from 'node:path';

/**
 * anywhere.html from its sources in a browser, with a camera that films an
 * artificial athlete at a mirror, a detector that knows where the joints are,
 * and a solver with prepared answers (test/any). Everything between them is real.
 */
const WEB = new URL('../../web/', import.meta.url), SOURCES = new URL('../src/', import.meta.url), PREPARED = new URL('any/', import.meta.url), SENTENCES = new URL('../../../../testdata/motion/', import.meta.url);
const INSTEAD = { 'capture-camera.js': 'fake-camera.js', 'capture-detector.js': 'fake-detector.js', 'engine-worker.js': 'fake-engine.js' };
const TYPES = { html: 'text/html; charset=utf-8', js: 'text/javascript', json: 'application/json' };

export function findChromium() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try {
      const { chromium } = createRequire(place())('playwright');
      if (existsSync(chromium.executablePath())) return chromium;
    } catch { /* the next place */ }
  }
}

export async function serve() {
  const asked = [], server = createServer(async (request, response) => {
    asked.push(request.url);
    const name = new URL(request.url, 'http://x').pathname.split('/').at(-1);
    const from = /\.(html|rgm)$/.test(name) && !/^(example|attempt)/.test(name) ? new URL(name, WEB) : INSTEAD[name] ? new URL(INSTEAD[name], PREPARED) : name.endsWith('reasons.json') ? new URL(name, SENTENCES) : /\.(rgk|rgm|json)$/.test(name) ? new URL(name, PREPARED) : new URL(name, SOURCES);
    try {
      const data = await readFile(from);
      response.writeHead(200, { 'Content-Type': TYPES[name.split('.').at(-1)] ?? 'application/octet-stream', 'Cache-Control': 'no-store' });
      response.end(name === 'anywhere.html' ? data.toString().replace('./viewer/any.js', './viewer/any-page.js') : data);
    } catch { response.writeHead(404).end(); }
  });
  await new Promise(done => server.listen(0, '127.0.0.1', done));
  return { asked, home: `http://127.0.0.1:${server.address().port}/any/place/anywhere.html`, close() { server.closeAllConnections(); server.close(); } };
}

/** What a motion sensor of a phone reports that stands upright. */
export const upright = () => setInterval(() => {
  const event = new Event('devicemotion');
  event.accelerationIncludingGravity = { x: -0.02, y: 9.81, z: 0.08 };
  dispatchEvent(event);
}, 20);
/** For questions that are not about the figure: drawing it takes most of the time where no graphics card helps. */
export const flat = () => { HTMLCanvasElement.prototype.getContext = new Proxy(HTMLCanvasElement.prototype.getContext, { apply: (get, canvas, [kind, ...rest]) => kind === '2d' ? Reflect.apply(get, canvas, [kind, ...rest]) : null }); };
