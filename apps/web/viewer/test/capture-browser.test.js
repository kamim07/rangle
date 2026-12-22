import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import test, { after, before } from 'node:test';

// What only a browser can answer: whether the staff page fits on a small screen with
// large text, and whether its status line covers what has the focus. The page runs from
// its sources. Without Playwright and Chromium these tests are skipped.

function findChromium() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try { return createRequire(place())('playwright').chromium; } catch { /* the next place */ }
  }
}
const chromium = findChromium(), options = { skip: chromium ? false : 'needs Playwright with Chromium', timeout: 60_000 };

let browser, server, base;
before(async () => {
  if (!chromium) return;
  server = createServer(async (request, response) => {
    const { pathname } = new URL(request.url, 'http://x'), name = pathname.split('/').at(-1);
    const reply = (type, body) => response.writeHead(200, { 'Content-Type': type, 'Cache-Control': 'no-store' }).end(body);
    try {
      if (name === 'me') return reply('application/json', '{"identity":{"account":{"id":"club","name":"Club"},"staff":{"username":"coach"}}}');
      if (name === 'takes') return reply('application/json', '{"takes":[],"next_cursor":""}');
      if (name.endsWith('.html')) return reply('text/html; charset=utf-8', (await readFile(new URL(`../../web/${name}`, import.meta.url), 'utf8')).replace('./viewer/capture.js', './viewer/capture-page.js'));
      reply('text/javascript', await readFile(new URL(`../src/${name}`, import.meta.url)));
    } catch { response.writeHead(404).end(); }
  });
  await new Promise(done => server.listen(0, '127.0.0.1', done));
  base = `http://127.0.0.1:${server.address().port}`;
  browser = await chromium.launch();
});
after(async () => {
  await browser?.close();
  server?.closeAllConnections();
  server?.close();
});

/** The staff page with every section open at once. */
async function open(width, height) {
  const page = await (await browser.newContext({ viewport: { width, height }, reducedMotion: 'reduce' })).newPage();
  await page.goto(`${base}/demo/capture.html`);
  await page.waitForSelector('#start:not([hidden])');
  await page.evaluate(() => {
    for (const id of ['session', 'timer', 'solve-form', 'height-again', 'result', 'save', 'share', 'new-link', 'stopping', 'only-here', 'wait-more']) document.getElementById(id).hidden = false;
    document.querySelector('#status').textContent = '計算が終わりました。動きを確かめてください。';
  });
  return page;
}

test('every form fits on a small screen, with large text as well', options, async () => {
  for (const width of [320, 390]) {
    const page = await open(width, 640);
    for (const size of [100, 130, 200]) {
      for (const adult of ['yes', 'no']) {
        const wide = await page.evaluate(([size, adult]) => {
          document.documentElement.style.fontSize = `${size}%`;
          document.querySelector(`input[name=adult][value=${adult}]`).click();
          return document.documentElement.scrollWidth;
        }, [size, adult]);
        assert.equal(wide, width, `${size}% text, adult ${adult}`);
      }
    }
    await page.context().close();
  }
});

test('the status line never covers what has the focus', options, async () => {
  for (const [width, height, size] of [[390, 844, 100], [320, 568, 100], [320, 568, 200]]) {
    const page = await open(width, height), covered = [];
    await page.evaluate(size => { document.documentElement.style.fontSize = `${size}%`; }, size);
    await page.waitForTimeout(100);
    await page.focus('#copy-link');
    for (let i = 0; i < 30; i++) {
      await page.keyboard.press('Shift+Tab');
      const [name, share] = await page.evaluate(() => {
        const node = document.activeElement, a = node.getBoundingClientRect(), bar = document.querySelector('#status').getBoundingClientRect();
        return [node.id || node.name, Math.max(0, Math.min(a.bottom, bar.bottom) - Math.max(a.top, bar.top)) / a.height];
      });
      if (share > 0.5) covered.push(name);
      if (name === 'open') break;
    }
    assert.deepEqual(covered, [], `${width}x${height}, ${size}% text`);
    await page.context().close();
  }
});
