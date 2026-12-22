import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test, { after, before } from 'node:test';
import { encodePack, fragmentOf, parsePack } from '../src/any-pack.js';
import { bytesOf } from '../src/motion-link.js';
import { findChromium, flat, serve, upright } from './any-fixture.js';

// The way of a movement between a teacher and a learner, in a browser, from the first
// recording to the mark that comes back; and what the page does with strange input and on
// small screens. Without Playwright and Chromium these tests are skipped.

const chromium = findChromium(), options = { skip: chromium ? false : 'needs Playwright with Chromium', timeout: 120_000 };
const read = async name => new Uint8Array(await readFile(new URL(`any/${name}`, import.meta.url)));
const example = await read('example.rgm'), attempt = await read('attempt.rgm'), person = await read('person.rgk'), reflection = await read('reflection.rgk');
const file = (name, bytes) => ({ name, mimeType: 'application/octet-stream', buffer: Buffer.from(bytes) });

let browser, site;
before(async () => {
  if (!chromium) return;
  site = await serve();
  browser = await chromium.launch({ args: ['--enable-unsafe-swiftshader', '--use-angle=swiftshader'] });
});
after(async () => {
  await browser?.close();
  site?.close();
});

/** The page on a device of its own. */
async function visit(fragment = '', { width = 390, height = 844, drawn = false, prepare, locale = 'en-GB', ...more } = {}) {
  const context = await browser.newContext({ viewport: { width, height }, isMobile: width < 900, hasTouch: true, locale, reducedMotion: 'reduce', permissions: ['clipboard-read', 'clipboard-write'], ...more });
  const page = await context.newPage();
  page.setDefaultTimeout(20_000);
  page.on('pageerror', error => { page.broken = error; });
  await page.addInitScript(upright);
  if (!drawn) await page.addInitScript(flat);
  if (prepare) await page.addInitScript(prepare);
  await page.goto(`${site.home}${fragment && `#${fragment}`}`);
  await page.waitForSelector('#main:not([hidden])');
  return page;
}
async function leave(page) {
  const { broken } = page;
  await page.context().close();
  if (broken) throw broken;
}
const shown = (page, screen) => page.waitForSelector(`#${screen}:not([hidden])`)
  .catch(async error => { throw new Error(`waited for ${screen}, saw "${await page.innerText('body')}"`, { cause: error }); });
/** Waits for a sentence about something that did not work. */
const sorry = (page, words) => page.waitForFunction(([source]) => !document.querySelector('#sorry').hidden && new RegExp(source).test(document.querySelector('#sorry-text').textContent), [words.source])
  .catch(async error => { throw new Error(`waited for ${words}, saw "${await page.innerText('body')}"`, { cause: error }); });
/** Records at the mirror. The waits are made shorter than anybody could choose. */
async function record(page) {
  await page.click('#film-mirror');
  if (await page.isVisible('#height')) { await page.fill('#height-field', '165'); await page.click('#height .main'); }
  await page.waitForSelector('#controls:not([hidden])');
  await page.evaluate(() => { document.querySelector('#delay').append(new Option('', 0.6, true, true)); document.querySelector('#length').append(new Option('', 2, true, true)); });
  await page.click('#go');
  await shown(page, 'one');
}
/** Sends what is shown and returns the part of the link behind "#". */
async function send(page, button) {
  await page.click(button);
  assert.ok(await page.isDisabled('#send-copy'), 'nothing is sent before somebody has agreed');
  await page.check('#consent');
  await page.click('#send-copy');
  await page.waitForFunction(() => document.querySelector('#send-said').textContent);
  await page.click('#send-close');
  return (await page.evaluate(() => navigator.clipboard.readText())).split('#')[1];
}

test('a movement goes from the teacher to the learner and comes back with a comparison and a mark', options, async () => {
  const teacher = await visit();
  await teacher.click('#to-how');
  await record(teacher);
  const first = await send(teacher, '#one-send');
  assert.match(first, /^m=/);
  assert.deepEqual(bytesOf(first.slice(2)), attempt, 'what the solver made is in the link');
  await leave(teacher);

  // The solver of this test always gives the same movement, so the learner gets another example.
  const learner = await visit(fragmentOf([example]));
  await shown(learner, 'one');
  assert.equal(await learner.textContent('#one-title'), 'A movement for you');
  await learner.click('#one-try');
  await shown(learner, 'how');
  await record(learner);
  await learner.click('#one-with');
  await shown(learner, 'pair');
  assert.deepEqual(await learner.$$eval('#pair-list b', rows => rows.map(row => row.textContent.replace(/\s/g, ' '))), ['Right elbow: 20 cm lower', 'Left toes: 16 cm higher', 'Left heel: 30 cm away, mostly to the front']);
  assert.match(await learner.textContent('#pair-list li'), /1\.5\ss to 2\.3\ss.*Smallest difference that can be told here: 9\scm/);
  assert.match(await learner.textContent('#tempo-list'), /15% slower/);
  const both = await send(learner, '#pair-send');
  assert.match(both, /^p=/);
  await leave(learner);

  const again = await visit(both);
  await shown(again, 'pair');
  await again.click('#pair-list button');
  // The moment at which the difference is clearest, as soon as the next picture is drawn.
  await again.waitForFunction(() => document.querySelector('#pair-player').shadowRoot.querySelector('input').getAttribute('aria-valuetext') === '2.15 seconds');
  await again.click('#pair-whole');
  await again.click('#pair-marks summary');
  await again.selectOption('#pair-marks select', '5');
  await again.fill('#pair-marks input', 'Up to the shoulder');
  assert.match(await again.textContent('#pair-marks .stack button'), /Set a mark at 2\.1\ss/);
  await again.click('#pair-marks .stack button');
  assert.equal(await again.textContent('#pair-send-text'), 'Send it back with the marks');
  const marked = await send(again, '#pair-send');
  await leave(again);
  const pack = parsePack(bytesOf(marked.slice(2)));
  assert.deepEqual(pack.movements.map(({ bytes }) => bytes), [example, attempt]);
  assert.deepEqual(pack.marks, [{ joint: 5, frame: 64, text: 'Up to the shoulder' }]);

  const last = await visit(marked, { locale: 'ja-JP' });
  await shown(last, 'pair');
  assert.match(await last.textContent('#pair-marks li'), /1.*右ひじ · 2\.1秒.*Up to the shoulder/);
  await last.click('#pair-marks li button');
  await last.waitForFunction(() => document.querySelector('#pair-player').shadowRoot.querySelector('input').getAttribute('aria-valuetext') === '2.15秒');
  await leave(last);

  // No server has seen a movement: neither in an address, nor in anything else that was asked for.
  assert.ok(site.asked.length > 50);
  assert.deepEqual(site.asked.filter(url => /[mp]=|\?/.test(url)), []);
});

test('the height can be entered in feet where people think in them', options, async () => {
  const page = await visit('', { locale: 'en-US' });
  await page.click('#to-how');
  await page.click('#film-mirror');
  await page.selectOption('#feet', '5');
  await page.selectOption('#inches', '10');
  assert.equal(await page.inputValue('#height-field'), '178');
  await page.fill('#height-field', '152');
  assert.deepEqual([await page.inputValue('#feet'), await page.inputValue('#inches'), await page.textContent('#feet option:checked')], ['5', '0', '5\u00a0ft']);
  await leave(page);
  const other = await visit('', { locale: 'en-GB' });
  await other.click('#to-how');
  await other.click('#film-mirror');
  assert.ok(await other.isHidden('#height-feet'));
  await leave(other);
});

test('recording says what it sees, and an error leaves the camera ready', options, async () => {
  const page = await visit('', { locale: 'ja-JP' });
  await page.click('#to-how');
  await page.click('#film-mirror');
  await page.fill('#height-field', '２0');
  await page.click('#height .main');
  assert.match(await page.textContent('#height-wrong'), /70から230/);
  await page.fill('#height-field', '２００');
  await page.click('#height .main');
  await page.waitForFunction(() => document.querySelector('#advice').textContent === '全身が見えています');
  assert.deepEqual(await page.$$eval('.chip', chips => chips.map(chip => chip.dataset.state)), ['yes', 'yes']);
  await page.evaluate(() => { globalThis.noMirror = true; });
  await page.waitForFunction(() => document.querySelector('#advice').textContent === '鏡の像が見えません');
  assert.deepEqual(await page.$$eval('.chip', chips => chips.map(chip => chip.dataset.state)), ['yes', 'none']);
  await page.evaluate(() => { document.querySelector('#delay').append(new Option('', 0.4, true, true)); document.querySelector('#length').append(new Option('', 1.5, true, true)); });
  await page.click('#go');
  await sorry(page, /鏡の像の全身/);
  assert.ok(await page.isVisible('#go'));
  // Whoever is 2 metres tall is refused by the solver of this test.
  await page.evaluate(() => { globalThis.noMirror = false; });
  await page.waitForFunction(() => document.querySelector('#advice').textContent === '全身が見えています');
  await page.click('#go');
  await sorry(page, /カメラの位置関係/);
  await shown(page, 'how');
  await page.selectOption('#language', 'en');
  await sorry(page, /where the cameras stand/);
  await leave(page);

  const refused = await visit('', { prepare: () => { globalThis.noCamera = true; localStorage.setItem('rangle-anywhere', '{"height":1.7}'); } });
  await refused.click('#to-how');
  await refused.click('#film-mirror');
  await sorry(refused, /The camera (did not open|is not allowed)/);
  await leave(refused);
});

test('several phones: each gives a file, and one puts them together', options, async () => {
  const page = await visit('', { prepare: () => { globalThis.noMirror = true; } });
  await page.click('#to-how');
  await page.click('#film-alone');
  await page.waitForSelector('#controls:not([hidden])');
  await page.click('#plan');
  assert.match(await page.textContent('#plan-time'), /^\d\d:\d\d:00$/);
  const before = await page.textContent('#plan-time');
  await page.click('#later');
  assert.notEqual(await page.textContent('#plan-time'), before);
  await page.click('#halt');
  // The next full minute comes at once.
  await page.evaluate(() => { const minute = 60_000 * 1e6; let asked = 0; Date.now = () => asked++ ? minute - 700 : minute - 30_000; document.querySelector('#length').append(new Option('', 2, true, true)); });
  await page.click('#plan');
  await shown(page, 'track');
  // Browsers hand on only kinds of files that they know, so the same content goes as text.
  await page.evaluate(() => { navigator.canShare = ({ files }) => files[0].type === 'text/plain'; navigator.share = async ({ files: [file] }) => { globalThis.given = [file.name, await file.text()]; }; });
  await page.click('#track-share');
  const [name, text] = await (await page.waitForFunction(() => globalThis.given)).jsonValue();
  assert.match(name, /^rangle-\w{4}\.rgk\.txt$/);
  const own = Buffer.from(text.match(/k=([\w-]+)/)[1], 'base64url');
  assert.equal(own.readFloatLE(28), 2);
  assert.ok(Math.abs(own.readDoubleLE(32) - 60_000 * 1e3 % 3600) < 3, `${own.readDoubleLE(32)}: the clock of the phone within the hour, a full minute`);
  await page.click('#track-keep');
  await page.setInputFiles('#gather-files', file(name, new TextEncoder().encode(text)));
  await sorry(page, /chosen twice/);
  assert.equal(await page.locator('#gather-list li').count(), 1, 'the own recording is there already');
  await page.click('#gather-list .bare');
  await page.setInputFiles('#gather-files', [file('a.rgk', person), file('b.rgk', person)]);
  await sorry(page, /chosen twice/);
  await page.setInputFiles('#gather-files', file('x.rgm', example));
  await sorry(page, /not the file of a phone/);
  await page.click('#gather-list .bare');
  await page.setInputFiles('#gather-files', file('a.rgk', person));
  assert.ok(await page.isDisabled('#gather-go'));
  await page.setInputFiles('#gather-files', file('b.rgk.txt', new TextEncoder().encode(`k=${Buffer.from(reflection).toString('base64url')}`)));
  await page.waitForSelector('#gather-list li:nth-child(2)');
  await page.setInputFiles('#gather-files', file('c.rgk', person.with(44, person[44] ^ 1)));
  await page.waitForSelector('#gather-list li:nth-child(3)');
  await page.click('#gather-go');
  await page.fill('#height-field', '170');
  await page.click('#height .main');
  await shown(page, 'one');
  assert.match(await page.textContent('#one-notes'), /stand close together/, 'remarks of the solver are shown');
  assert.match(await page.textContent('#one-notes'), /recording of phone 3 was not used/, 'and which phone it left out');
  await page.$eval('#one-tracks', node => { node.closest('details').open = true; });
  const [first] = await Promise.all([page.waitForEvent('download'), page.click('#one-tracks button')]);
  assert.match(first.suggestedFilename(), /^rangle-\d{14}-1\.rgk$/, 'whoever measures gets what the solver got');
  // The file of one phone is not a movement, and the page says where it belongs.
  await page.click('#one-save');
  await page.evaluate(() => { history.pushState({ screen: 'open' }, ''); dispatchEvent(new PopStateEvent('popstate', { state: { screen: 'open' } })); });
  await page.setInputFiles('#open-files', file('a.rgk', person));
  await sorry(page, /file of one phone/);
  await leave(page);
});

test('what is saved stays, is listed, and can be deleted', options, async () => {
  const page = await visit(fragmentOf([example]));
  await shown(page, 'one');
  await page.click('#one-save');
  await page.waitForFunction(() => document.querySelector('#said').textContent);
  await page.goto(site.home);
  await page.waitForSelector('#saved-list li');
  assert.match(await page.textContent('#saved-list li'), /Movement, 5\.0\ss/);
  await page.click('#to-choose');
  await page.click('#slot-example .shelf button');
  await page.click('#slot-attempt .shelf button');
  await page.click('#choose-go');
  await shown(page, 'pair');
  assert.match(await page.textContent('#pair-refused'), /cannot be compared/);
  await page.click('#see-example');
  await shown(page, 'one');
  await page.goBack();
  await shown(page, 'pair');
  await page.goBack();
  await page.goBack();
  await page.waitForSelector('#saved-list li');
  await page.click('#saved-list .bare');
  await page.click('#ask-yes');
  await page.waitForSelector('#saved', { state: 'hidden' });
  assert.deepEqual(await page.evaluate(async () => (await indexedDB.databases()).map(({ name }) => name)), ['rangle-anywhere']);
  await leave(page);
});

test('what only one of the two does, the pace, and what the comparison is silent about are shown', options, async () => {
  const found = JSON.parse(await readFile(new URL('any/comparison.json', import.meta.url)));
  const limits = found.limits.map(limit => /elbow|hand/.test(limit.joint) ? { ...limit, percent: 23 } : limit);
  /** The page with what the solver is made to answer. */
  const compare = async change => {
    const page = await visit();
    await page.context().route('**/comparison.json', route => route.fulfill({ json: { ...found, findings: [], tempo: [], limits, notes: [], ...change } }));
    await page.goto(`${site.home}?#${fragmentOf([example, attempt])}`);
    await shown(page, 'pair');
    return page;
  };
  let page = await compare({ pace: { percent: -40, limit: 5 }, only: [{ teacher: [20, 60], learner: [20, 20] }], notes: ['joints_unseen', 'ends_unseen'] });
  assert.match(await page.textContent('#only-list'), /0\.7\ss to 2\.0\ss.*Only in the example, for 1\.3\ss/);
  assert.match(await page.textContent('#pair-pace'), /All of it is 40% slower/);
  assert.ok(await page.isHidden('#pair-parts'));
  assert.match(await page.textContent('#pair-none'), /^Where both did the same, no difference/);
  assert.match(await page.innerText('#pair-found'), /Compared for less than half of the time: Left elbow \(23%\) and Right elbow \(23%\)/);
  assert.match(await page.textContent('#pair-unseen'), /Left hand and Right hand/);
  await page.click('#only-list button');
  assert.equal(await page.getAttribute('#only-list button', 'aria-pressed'), 'true');
  await leave(page);
  page = await compare({ notes: ['little_compared', 'body_unseen'] });
  assert.doesNotMatch(await page.innerText('#pair-found'), /No difference|no difference/);
  assert.match(await page.textContent('#pair-none'), /Too little of the body was measured/);
  assert.match(await page.textContent('#pair-notes'), /was not seen for a part of the time/);
  assert.deepEqual(await page.$$eval('#pair-only,#pair-tempo', cards => cards.map(({ hidden }) => hidden)), [true, true]);
  await leave(page);
});

test('strange links and files do no harm', options, async () => {
  const text = '<img src=x onerror="globalThis.hurt=1">\u202egnp.exe';
  const page = await visit(fragmentOf([example, attempt], [{ joint: 5, frame: 3, text }]));
  await shown(page, 'pair');
  assert.equal(await page.locator('#pair-marks img').count(), 0);
  assert.match(await page.textContent('#pair-marks li'), /<img src=x onerror="globalThis.hurt=1">gnp.exe/);
  assert.equal(await page.evaluate(() => globalThis.hurt), undefined);
  await leave(page);
  for (const fragment of [`p=${'A'.repeat(200)}`, fragmentOf([example]).slice(0, -20), 'x=1', '%00%ff']) {
    const other = await visit(fragment);
    assert.match(await other.textContent('#sorry-text'), /cannot be opened/, fragment.slice(0, 20));
    assert.ok(await other.isVisible('#to-how'), 'everything else still works');
    await leave(other);
  }
  const files = await visit();
  await files.click('#to-open');
  for (const bytes of [new Uint8Array(100), new Uint8Array(9e6), example.slice(0, 500)]) {
    await files.setInputFiles('#open-files', file('x.rgm', bytes));
    await sorry(files, /file cannot be opened/);
  }
  await files.setInputFiles('#open-files', file('x.rgp', encodePack([example, attempt])));
  await shown(files, 'pair');
  await leave(files);
});

test('every screen fits on small screens, with large text and from right to left', options, async () => {
  for (const [width, height, size, direction] of [[320, 568, 100, 'ltr'], [320, 568, 200, 'ltr'], [390, 844, 130, 'rtl'], [667, 375, 100, 'ltr'], [667, 375, 200, 'rtl']]) {
    const page = await visit(fragmentOf([example, attempt], [{ joint: 5, frame: 64, text: 'word '.repeat(24) }]), { width, height });
    await shown(page, 'pair');
    await page.evaluate(([size, direction]) => { document.documentElement.style.fontSize = `${size * 1.0625}%`; document.documentElement.dir = direction; }, [size, direction]);
    const wide = {};
    const look = async name => {
      const found = await page.evaluate(() => {
        const small = [...document.querySelectorAll('button,select,summary')].filter(node => node.offsetParent && node.getBoundingClientRect().height < 43.5).map(node => node.id || node.textContent);
        const out = [...document.querySelectorAll('main *')].filter(node => node.offsetParent && !node.closest('.shelf,svg')).filter(node => { const { left, right, width } = node.getBoundingClientRect(); return width && (left < -1 || right > innerWidth + 1); }).map(node => node.id || node.className || node.tagName);
        return [document.documentElement.scrollWidth > innerWidth ? ['the page'] : [], out, small].flat();
      });
      if (found.length) wide[name] = found;
    };
    await look('pair');
    await page.evaluate(() => { for (const section of document.querySelectorAll('.screen')) section.hidden = false; for (const id of ['controls', 'running', 'planned', 'opening', 'stored', 'sorry', 'pair-refused']) document.getElementById(id).hidden = false; });
    await look('all');
    for (const id of ['send', 'height', 'ask']) {
      await page.evaluate(id => { document.getElementById(id).showModal(); if (id === 'ask') { document.getElementById('ask-text').textContent = 'x '.repeat(60); document.getElementById('ask-yes').textContent = 'Yes, go on'; } }, id);
      const over = await page.$eval(`#${id}`, node => node.scrollWidth - node.clientWidth);
      if (over > 0) wide[id] = over;
      await page.evaluate(id => document.getElementById(id).close(), id);
    }
    assert.deepEqual(wide, {}, `${width} wide, ${size}% text, ${direction}`);
    await leave(page);
  }
});

test('everything can be reached and is named without seeing it', options, async () => {
  const page = await visit(fragmentOf([example, attempt], [{ joint: 5, frame: 64, text: '' }]), { locale: 'ja-JP' });
  await shown(page, 'pair');
  assert.equal(await page.evaluate(() => document.activeElement.tagName), 'H1', 'a new screen begins at its heading');
  assert.equal(await page.getAttribute('html', 'lang'), 'ja-JP');
  const nameless = await page.evaluate(() => { for (const section of document.querySelectorAll('.screen')) section.hidden = false; return [...document.querySelectorAll('button,select,input:not([type=file]),textarea,progress')].filter(node => node.id !== 'back' && !(node.textContent.trim() || node.getAttribute('aria-label') || node.closest('label') || node.labels?.length)).map(node => node.id); });
  assert.deepEqual(nameless.filter(id => !/progress|ask-yes|later|height-change/.test(id)), []);
  await leave(page);
});
