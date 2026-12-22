import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { after, before } from 'node:test';

// A browser and a server for parts of the replay that are run from their sources. Without
// Playwright and Chromium the tests that need them are skipped.

const DATA = new URL('../../../../testdata/motion/', import.meta.url);

function findChromium() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try {
      const { chromium } = createRequire(place())('playwright');
      if (existsSync(chromium.executablePath())) return chromium;
    } catch { /* the next place */ }
  }
}
const chromium = findChromium();
export const options = { skip: chromium ? false : 'needs Playwright with Chromium', timeout: 60_000 };
/** Everything the browser asked for, to see that it asked nobody else. */
export const asked = [];

let browser, server;
const pages = {};
before(async () => {
  if (!chromium) return;
  server = createServer(async (request, response) => {
    const { pathname } = new URL(request.url, 'http://x'), name = pathname.split('/').at(-1);
    const reply = (status, type, body) => response.writeHead(status, { 'Content-Type': type, 'Cache-Control': 'no-store' }).end(body);
    try {
      if (pages[pathname]) return reply(200, 'text/html; charset=utf-8', pages[pathname]);
      if (name.endsWith('.js')) return reply(200, 'text/javascript', await readFile(new URL(name === 'pair-fixture.js' ? name : `../src/${name}`, import.meta.url)));
      reply(200, 'application/octet-stream', await readFile(new URL(name, DATA)));
    } catch { reply(404, 'text/plain', 'not found'); }
  });
  await new Promise(done => server.listen(0, '127.0.0.1', done));
  browser = await chromium.launch({ args: ['--enable-unsafe-swiftshader', '--use-angle=swiftshader'] });
});
after(async () => {
  await browser?.close();
  server?.closeAllConnections();
  server?.close();
});

/** Opens a page with this body and module script. The script says window.ready = true when it is done. */
export async function visit(body, script, { width = 390, height = 664, html = 'lang="ja"', prepare, ...look } = {}) {
  pages['/'] = `<!doctype html><html ${html}><meta charset="utf-8"><meta name="viewport" content="width=device-width"><link rel="icon" href="data:,">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src data:; style-src 'unsafe-inline'">
    <style>body{margin:0;background:#101010}</style>${body}<script type="module">${script};window.ready = true;</script>`;
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: width < 900, isMobile: width < 900, reducedMotion: 'reduce', ...look });
  page.setDefaultTimeout(20_000);
  page.on('pageerror', error => { page.broken = error; });
  page.on('request', request => { asked.push(request.url()); });
  if (prepare) await page.addInitScript(prepare);
  page.home = `http://127.0.0.1:${server.address().port}`;
  await page.goto(page.home);
  await page.waitForFunction(() => window.ready);
  return page;
}
export async function leave(page) {
  const { broken } = page;
  await page.close();
  if (broken) throw broken;
}
/** Waits until everything that was asked for is on the screen. */
export const settled = page => page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
