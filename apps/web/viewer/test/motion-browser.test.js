import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import test, { after, before } from 'node:test';
import { usableUntil } from '../src/motion-link.js';

// What only a browser can answer: where things are on the screen, what a click does and
// what remains when a link ends. The page and the element run from their sources, against
// a server that is played here. Without Playwright and Chromium these tests are skipped.

function findChromium() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try {
      const { chromium } = createRequire(place())('playwright');
      if (existsSync(chromium.executablePath())) return chromium;
    } catch { /* the next place */ }
  }
}
const chromium = findChromium(), options = { skip: chromium ? false : 'needs Playwright with Chromium', timeout: 60_000 };
const DAY = 86_400_000, ELBOW = 5, WEB = new URL('../../web/', import.meta.url), DATA = new URL('../../../../testdata/motion/', import.meta.url);

let browser, server, base, takes, pages, sent, answer;
before(async () => {
  if (!chromium) return;
  server = createServer(async (request, response) => {
    const { pathname } = new URL(request.url, 'http://x'), name = pathname.split('/').at(-1);
    const reply = (status, type, body) => response.writeHead(status, { 'Content-Type': type, 'Cache-Control': 'no-store' }).end(body);
    try {
      if (pathname.startsWith('/api/')) {
        const parts = [];
        for await (const part of request) parts.push(part);
        const token = (request.headers.authorization ?? '').slice(7), body = Buffer.concat(parts).toString();
        const [status, value] = await answer(request.method, pathname.slice('/api/v1/motion/view'.length), token, body && JSON.parse(body));
        return Buffer.isBuffer(value) ? reply(status, 'application/octet-stream', value) : reply(status, 'application/json', JSON.stringify(value));
      }
      if (pages[pathname]) return reply(200, 'text/html; charset=utf-8', pages[pathname]);
      if (name.endsWith('.html')) return reply(200, 'text/html; charset=utf-8', await readFile(new URL(name, WEB)));
      if (name.endsWith('.js')) return reply(200, 'text/javascript', await readFile(new URL(`../src/${name}`, import.meta.url)));
      reply(200, 'application/octet-stream', await readFile(new URL(name, DATA)));
    } catch { if (!response.headersSent) reply(404, 'text/plain', 'not found'); }
  });
  await new Promise(done => server.listen(0, '127.0.0.1', done));
  base = `http://127.0.0.1:${server.address().port}`;
  browser = await chromium.launch({ args: ['--enable-unsafe-swiftshader', '--use-angle=swiftshader'] });
});
after(async () => {
  await browser?.close();
  server?.closeAllConnections();
  server?.close();
});

const file = await readFile(new URL('throw-standard.rgm', DATA));
/** Two people with a link each; nobody has written yet. The last frame of the movement is 94. */
function start(notes = []) {
  sent = [];
  pages = {};
  takes = Object.fromEntries(['A', 'B'].map(name => [name.repeat(43), { stopped: false, view: {
    take: { label: `記録${name}`, created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 30 * DAY).toISOString(), report: { warnings: [] } },
    viewer: { expires_at: new Date(Date.now() + 14 * DAY).toISOString() }, audience: [{ name: '保護者B', role: 'guardian' }], notes: name === 'A' ? notes : [] } }]));
  answer = (method, path, token, body) => {
    const take = takes[token];
    if (!take || take.stopped) return [404, { error: 'not_found' }];
    if (method === 'GET') return path === '/file' ? [200, file] : [200, take.view];
    sent.push({ token, ...body });
    const written = noteAt(body.frame, body.text, body.joint);
    take.view.notes.push(written);
    return [201, { note: written }];
  };
  return takes['A'.repeat(43)];
}
/** For questions that are not about the figure. Drawing it takes most of the time where no graphics card helps. */
const flat = () => { HTMLCanvasElement.prototype.getContext = () => null; };
let count = 0;
const noteAt = (frame, text, joint = ELBOW) => ({ id: `n${++count}`, author: '保護者B', role: 'guardian', frame, joint, text });
const some = n => Array.from({ length: n }, (_, i) => noteAt(5 + i * 4, `助言その${i + 1}。肘が下がっています。もう少し高く保ってください。`));

async function visit(path, { width = 1280, height = 720, prepare } = {}) {
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: width < 900, isMobile: width < 900, reducedMotion: 'reduce', locale: 'ja-JP' });
  page.setDefaultTimeout(20_000);
  page.on('pageerror', error => { page.broken = error; });
  if (prepare) await page.addInitScript(prepare);
  await page.goto(base + path);
  return page;
}
async function openLink(name, look) {
  const page = await visit(`/motion.html#v=${name.repeat(43)}`, look);
  await page.waitForSelector('#text');
  return page;
}
async function leave(page) {
  assert.equal(page.broken, undefined);
  await page.close();
}
const textOf = (page, id) => page.evaluate(id => document.getElementById(id).textContent, id);
/** What happens when somebody comes back to the tab, until the answer has been shown. */
async function lookAgain(page, shown) {
  await page.evaluate(() => { document.dispatchEvent(new Event('visibilitychange')); });
  if (shown) await page.waitForFunction(text => document.getElementById('list').textContent.includes(text), shown);
  await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
}
/** Where a part of the page is, and whether all of it can be seen beside or below the figure. */
const placeOf = (page, selector) => page.evaluate(selector => {
  const { top, bottom, height, width } = document.querySelector(selector).getBoundingClientRect(), player = document.getElementById('player');
  const edge = getComputedStyle(player).position === 'sticky' ? player.getBoundingClientRect().bottom : 0;
  return { top, height, width, seen: height > 0 && top >= edge - 1 && bottom <= innerHeight + 1 };
}, selector);
const write = async (page, text) => { await page.fill('#text', text); await page.click('#send'); await page.waitForFunction(() => document.getElementById('sent').textContent); };

test('another link in the same tab shows its own take, and notes go there', options, async () => {
  start([noteAt(30, 'Aさんへの助言')]);
  const page = await openLink('A', { prepare: flat });
  assert.equal(await textOf(page, 'title'), '記録A');
  await page.fill('#text', 'Aさんの書きかけ');
  await page.evaluate(hash => { location.hash = hash; }, `v=${'B'.repeat(43)}`);
  await page.waitForFunction(() => document.getElementById('title').textContent === '記録B');
  await page.waitForSelector('#text');
  assert.equal(await textOf(page, 'list'), '');
  assert.equal(await page.inputValue('#text'), '');
  await write(page, 'Bさん、ひじを高く');
  assert.deepEqual(sent.map(note => [note.token[0], note.text]), [['B', 'Bさん、ひじを高く']]);
  await leave(page);
});

test('the page names the end of the link and not of the take', options, async () => {
  const { view } = start(), page = await openLink('A', { prepare: flat });
  assert.ok((await textOf(page, 'about')).includes(usableUntil(view.viewer.expires_at)));
  view.viewer.expires_at = new Date(Date.now() + 5 * DAY).toISOString();
  await lookAgain(page);
  await page.waitForFunction(day => document.getElementById('about').textContent.includes(day), usableUntil(view.viewer.expires_at));
  await leave(page);
});

test('a link that has ended takes everything with it, and no late answer brings anything back', options, async () => {
  const take = start(some(3)), page = await openLink('A', { prepare: flat }), normal = answer;
  let release;
  const refused = async () => {
    await page.waitForFunction(() => !document.getElementById('problem').hidden);
    await page.evaluate(() => new Promise(done => setTimeout(done, 100)));
    assert.equal(await textOf(page, 'problem-title'), 'このリンクは使えません');
    assert.deepEqual(await page.evaluate(() => [document.getElementById('about').textContent, document.getElementById('list').childElementCount, document.getElementById('main').hidden, document.getElementById('player').shadowRoot.childElementCount]), ['', 0, true, 0]);
  };
  // An unreachable server is no reason to take anything away.
  answer = () => [503, {}];
  await lookAgain(page);
  assert.equal(await page.isVisible('#main'), true);
  // This answer left the server before the link was stopped. Sending a note finds out first.
  answer = async (...request) => {
    if (request[0] === 'POST') return normal(...request);
    const early = structuredClone(take.view);
    await new Promise(done => { release = done; });
    return [200, early];
  };
  await lookAgain(page);
  take.stopped = true;
  await page.fill('#text', '間に合わない');
  await page.click('#send');
  await refused();
  release();
  await refused();
  await leave(page);
});

test('an answer that never comes does not end the watch over the link', options, async () => {
  const take = start(), normal = answer;
  // The limit of 15 seconds and the minute between two questions, made short. Safari before 16 has no AbortSignal.timeout.
  const page = await openLink('A', { prepare: () => { const wait = setTimeout; window.setTimeout = (run, time, ...rest) => wait(run, time >= 15000 ? time / 100 : time, ...rest); delete AbortSignal.timeout; } });
  answer = () => new Promise(() => {});
  await lookAgain(page);
  answer = normal;
  take.stopped = true;
  await page.waitForFunction(() => !document.getElementById('problem').hidden);
  await leave(page);
});

for (const [name, look] of [['a phone', { width: 390, height: 664 }], ['a phone held sideways', { width: 667, height: 331 }], ['a wide window', {}]]) test(`arriving notes move nothing that is written or read on ${name}`, options, async () => {
  const { view } = start(some(12)), page = await openLink('A', look);
  const scrolled = () => page.evaluate(() => [scrollY, document.getElementById('side').scrollTop, document.getElementById('player').clientHeight]);
  const arrive = async (frame, text) => { view.notes.push(noteAt(frame, `${text}。少し長い文章なので、行が増えます。もう少し書きます。`)); await lookAgain(page, text); };
  // Nobody has touched anything: the figure keeps its place and its size.
  const top = await scrolled();
  await arrive(0, '最初の瞬間への助言');
  assert.deepEqual(await scrolled(), top);
  // Reading the seventh note, while the focus is still where somebody tapped before.
  await page.click('#list li:nth-child(1) button');
  const seventh = '#list li:has(+ li + li + li + li + li + li:last-child)';
  await page.evaluate(selector => { const row = document.querySelector(selector); row.id = 'seventh'; row.scrollIntoView({ block: 'center' }); }, seventh);
  await lookAgain(page);
  let place = await placeOf(page, '#seventh');
  await arrive(1, '読んでいる所より前');
  await arrive(94, '読んでいる所より後');
  assert.ok(Math.abs((await placeOf(page, '#seventh')).top - place.top) <= 1);
  // Reading what stands below the list, with the focus still up there.
  for (const part of ['form', 'facts']) {
    await page.evaluate(part => document.getElementById(part).scrollIntoView(), part);
    await lookAgain(page);
    place = await placeOf(page, `#${part}`);
    await arrive(2, `${part}を読んでいる間`);
    assert.ok(Math.abs((await placeOf(page, `#${part}`)).top - place.top) <= 1, part);
  }
  // Writing, with the caret in the middle.
  await page.click('#text');
  await page.keyboard.type('abcdef');
  await page.keyboard.press('ArrowLeft');
  await lookAgain(page);
  place = await placeOf(page, '#text');
  await arrive(3, '書いている間');
  assert.ok(Math.abs((await placeOf(page, '#text')).top - place.top) <= 1);
  assert.deepEqual(await page.evaluate(() => { const { id, value, selectionStart } = document.activeElement; return [id, value, selectionStart]; }), ['text', 'abcdef', 5]);
  await leave(page);
});

for (const [name, look] of [['a phone held sideways', { width: 667, height: 331 }], ['a window that the form just fits into', { width: 1280, height: 720 }]]) test(`what became of a note that was sent can be seen and is true on ${name}`, options, async () => {
  const { view } = start(some(5)), page = await openLink('A', { ...look, prepare: flat }), normal = answer;
  await page.click('#list li:nth-child(3) button');
  await write(page, '踏み込みがよいです');
  assert.match(await textOf(page, 'sent'), /^書き込みました。/);
  assert.equal((await placeOf(page, '#sent')).seen, true);
  assert.deepEqual([sent[0].frame, sent[0].joint], [13, ELBOW], 'an answer belongs to the place of the note before');
  // The server knows several limits and does not say which one was met, so the page names no number.
  answer = (method, ...rest) => method === 'POST' ? [409, { error: 'note_limit' }] : normal(method, ...rest);
  await write(page, '多すぎる助言');
  assert.match(await textOf(page, 'sent'), /^書き込めませんでした。[^0-9]*上限/);
  assert.equal((await placeOf(page, '#sent')).seen, true);
  assert.equal(await page.inputValue('#text'), '多すぎる助言');
  // Somebody else's note must not hide that this one was not sent.
  view.notes.push(noteAt(60, '別の人の助言'));
  await lookAgain(page, '別の人の助言');
  assert.match(await textOf(page, 'sent'), /^書き込めませんでした。/);
  await leave(page);
});

test('without 3D the notes can be read and written', options, async () => {
  start(some(2));
  const page = await openLink('A', { prepare: flat });
  await write(page, '図は見えません');
  assert.match(await textOf(page, 'sent'), /^書き込みました。/);
  assert.equal(await page.evaluate(() => document.getElementById('list').childElementCount), 3);
  assert.match(await page.evaluate(() => document.getElementById('player').shadowRoot.textContent), /立体表示を使えません/);
  await leave(page);
});

test('figure, controls and what is written fit on a phone', options, async () => {
  const take = start(some(8));
  take.view.take.label = '全国大会にむけた投てき練習の記録（右投げ・助走つき・三回目）'.repeat(3).slice(0, 80);
  take.view.audience.push({ name: 'W'.repeat(40), role: 'coach' });
  // The second height is what an open keyboard leaves.
  for (const [width, height, left] of [[390, 664, 330], [844, 390, 160], [667, 375, 170]]) {
    const page = await openLink('A', { width, height }), where = `${width}×${height}`;
    const controls = () => page.evaluate(() => { const root = document.getElementById('player').shadowRoot, rows = [...root.querySelectorAll('.bar, .row button, input')].map(e => e.getBoundingClientRect()).filter(r => r.width); return { bottom: Math.max(...rows.map(r => r.bottom)), figure: root.querySelector('.pane').getBoundingClientRect(), sideways: document.documentElement.scrollWidth - innerWidth }; });
    for (const part of ['#title', '#list li:nth-child(5)', '#facts']) {
      await page.evaluate(part => document.querySelector(part).scrollIntoView({ block: 'center' }), part);
      await lookAgain(page);
      const { bottom, figure, sideways } = await controls();
      assert.ok(bottom <= height && figure.top >= 0 && figure.height > 130, `${where} at ${part}: figure from ${figure.top}, ${figure.height} px high, controls to ${bottom}`);
      assert.equal(sideways, 0, `${where} scrolls sideways`);
    }
    await page.click('#text');
    await page.setViewportSize({ width, height: left });
    await page.waitForFunction(left => innerHeight === left, left);
    await lookAgain(page);
    await page.keyboard.type('ひじを高く');
    assert.equal((await placeOf(page, '#text')).seen, true, `${where} with a keyboard`);
    await leave(page);
  }
});

test('a note shows the joint it is about', options, async () => {
  start([noteAt(30, '右ひじをみて')]);
  const page = await openLink('A');
  await page.click('#list button');
  await lookAgain(page);
  const { ring, pane, name } = await page.evaluate(() => { const root = document.getElementById('player').shadowRoot, at = e => { const r = e.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2, ...r.toJSON() }; }, ring = root.querySelector('.spot'); return { ring: at(ring), pane: at(root.querySelector('.pane')), name: ring.textContent }; });
  assert.equal(name, '右ひじ');
  assert.ok(ring.width > 0 && ring.x > pane.left && ring.x < pane.right && ring.y > pane.top && ring.y < pane.bottom);
  await leave(page);
});

// ---- the element -----------------------------------------------------------------

const LINE = '<rangle-motion paused src="/throw-standard.rgm"></rangle-motion>', LONG = 'この場面では、踏み込んだ足が投げる方向へ向いています。'.repeat(20);
const host = body => `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">${body}<script type="module" src="/motion-embed.js"></script>`;
/** A host page to be filled later, for questions about sizes. */
async function emptyHost() {
  pages['/host.html'] = host('');
  const page = await visit('/host.html', { prepare: flat });
  await page.waitForFunction(() => customElements.get('rangle-motion'));
  return page;
}
const loaded = page => page.waitForFunction(() => [...document.querySelectorAll('rangle-motion')].every(e => e.player?.motion));

test('the documented line can be seen in every ordinary container and is never wider than it', options, async () => {
  start();
  const boxes = {
    block: `<main>${LINE}</main>`, 'flex row': `<main style="display:flex;justify-content:center">${LINE}</main>`, 'flex column': `<main style="display:flex;flex-direction:column;align-items:center">${LINE}</main>`,
    'beside a long text': `<main style="display:flex;gap:16px">${LINE}<p>${LONG}</p></main>`, table: `<table><tr><td>${LINE}<td>本文</table>`, 'table with a long text': `<table><tr><td>${LINE}<td>${LONG}</table>`,
    float: `${LINE.replace('paused', 'paused style="float:left"')}<p>${LONG}</p>`, 'inline-block': LINE.replace('paused', 'paused style="display:inline-block"'), dialog: `<dialog open>${LINE}</dialog>`,
    'centred in a grid': `<main style="display:grid;place-items:center">${LINE}</main>`, 'two cards': `<main style="display:grid;grid-template-columns:1fr 1fr">${`<div>${LINE}</div>`.repeat(2)}</main>`, 'three columns': `<main style="display:flex">${LINE.replace('paused', 'paused style="flex:1"').repeat(3)}</main>`,
    'starter template': `<style>body{margin:0;display:flex;place-items:center;min-height:100vh}#app{max-width:1280px;margin:0 auto;padding:2rem;text-align:center}</style><div id="app">${LINE}</div>`,
  };
  const wide = new Set(['block', 'flex row', 'flex column', 'table', 'float', 'inline-block', 'dialog', 'centred in a grid', 'two cards', 'starter template']);
  const page = await emptyHost();
  for (const width of [1000, 360]) {
    await page.setViewportSize({ width, height: 800 });
    for (const [name, body] of Object.entries(boxes)) {
      const { least, sideways } = await page.evaluate(body => { document.body.innerHTML = body; return { least: Math.min(...[...document.querySelectorAll('rangle-motion')].map(e => e.shadowRoot.querySelector('.pane').getBoundingClientRect().width)), sideways: document.documentElement.scrollWidth - innerWidth }; }, body);
      assert.ok(least >= (width < 1000 || !wide.has(name) ? 90 : 480), `${name}, ${width} px: ${least} px wide`);
      assert.ok(sideways <= 0, `${name}, ${width} px: scrolls sideways by ${sideways} px`);
    }
  }
  await leave(page);
});

test('a size given by the host page counts', options, async () => {
  start();
  const page = await emptyHost();
  await page.setViewportSize({ width: 1016, height: 800 });
  for (const [style, ...size] of [['', 1000, 480], ['width:400px;height:300px', 400, 300], ['height:auto;aspect-ratio:2/1', 1000, 500], ['height:100px', 1000, 220]]) {
    assert.deepEqual(await page.evaluate(body => { document.body.innerHTML = body; const { width, height } = document.querySelector('rangle-motion').getBoundingClientRect(); return [width, height]; }, LINE.replace('paused', `paused style="${style}"`)), size, style || 'nothing');
  }
  await leave(page);
});

test('the picture of the movement before is gone as soon as another one is shown, also outside the screen', options, async () => {
  start();
  pages['/host.html'] = host(`<style>body{margin:0}rangle-motion{width:500px;height:400px}</style>${LINE}${LINE.replace('standard', 'gaps')}<div style="height:3000px"></div>`);
  const page = await visit('/host.html', { width: 1000, height: 900 });
  await loaded(page);
  for (const down of [0, 850]) {
    await page.evaluate(async down => { scrollTo(0, down); await document.querySelector('rangle-motion').load(new Uint8Array(await (await fetch('/throw-standard.rgm')).arrayBuffer())); }, down);
    await page.waitForFunction(seen => document.querySelector('rangle-motion').player.visible === seen, down === 0);
    await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
    // Within one step, so that no frame can be painted in between.
    const [other, same] = await page.evaluate(async () => {
      const [e, model] = document.querySelectorAll('rangle-motion'), next = new Uint8Array(await (await fetch('/throw-gaps.rgm')).arrayBuffer());
      const look = e => { const from = e.shadowRoot.querySelector('.pane canvas'), to = Object.assign(document.createElement('canvas'), { width: 500, height: 300 }).getContext('2d'); to.drawImage(from, 0, 0, 500, 300); return to.getImageData(0, 0, 500, 300).data; };
      const differ = (a, b) => { let n = 0; for (let i = 0; i < a.length; i += 4) if (Math.abs(a[i] - b[i]) + Math.abs(a[i + 1] - b[i + 1]) > 40) n++; return n; };
      const old = new Uint8Array(await (await fetch('/throw-standard.rgm')).arrayBuffer());
      e.load(old);
      const before = look(e);
      e.load(next);
      const after = look(e);
      model.load(next);
      const wanted = look(model);
      return [differ(before, wanted), differ(after, wanted)];
    });
    assert.ok(other > 500, `the two movements look different (${other} pixels)`);
    assert.equal(same, 0);
  }
  await leave(page);
});

test('an element outside the screen costs nothing', options, async () => {
  start();
  pages['/host.html'] = host(`<style>rangle-motion{height:400px}</style>${LINE.replace('paused ', '')}<div style="height:3000px"></div>`);
  const page = await visit('/host.html', { prepare: () => { window.steps = 0; const next = window.requestAnimationFrame; window.requestAnimationFrame = run => { window.steps++; return next(run); }; } });
  await loaded(page);
  await page.evaluate(() => document.querySelector('rangle-motion').play());
  await page.waitForFunction(() => window.steps > 6);
  await page.evaluate(() => scrollTo(0, 700));
  await page.waitForFunction(() => !document.querySelector('rangle-motion').player.visible);
  assert.deepEqual(await page.evaluate(async () => { const pause = () => new Promise(done => setTimeout(done, 250)); await pause(); const { steps } = window; await pause(); return window.steps - steps; }), 0);
  await leave(page);
});
