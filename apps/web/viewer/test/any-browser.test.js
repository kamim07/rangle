import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import test from 'node:test';
import { encodePack, fragmentOf, parsePack } from '../src/any-pack.js';
import { bytesOf } from '../src/motion-link.js';
import { address, any, flat, upright } from './any-fixture.js';

// The way of a movement between a teacher and a learner, in a browser, from the first
// recording to the mark that comes back; and what the page does with strange input and on
// small screens. Without Playwright and Chromium these tests are skipped.

const read = async name => new Uint8Array(await readFile(new URL(`any/${name}`, import.meta.url)));
const example = await read('example.rgm'), attempt = await read('attempt.rgm'), person = await read('person.rgk'), reflection = await read('reflection.rgk');
const file = (name, bytes) => ({ name, mimeType: 'application/octet-stream', buffer: Buffer.from(bytes) });

/** The page on a device of its own. */
async function visit(fragment = '', { width = 390, height = 844, drawn = false, prepare, locale = 'en-GB', ...more } = {}) {
  const context = await any.browser.newContext({ viewport: { width, height }, isMobile: width < 900, hasTouch: true, locale, reducedMotion: 'reduce', permissions: ['clipboard-read', 'clipboard-write'], ...more });
  const page = await context.newPage();
  page.setDefaultTimeout(20_000);
  page.on('pageerror', error => { page.broken = error; });
  await page.addInitScript(upright);
  if (!drawn) await page.addInitScript(flat);
  if (prepare) await page.addInitScript(prepare);
  await page.goto(`${address()}${fragment && `#${fragment}`}`);
  await page.waitForSelector('#main:not([hidden])');
  return page;
}
/** Another page of the same device. */
async function second(page, fragment = '') {
  const other = await page.context().newPage();
  other.setDefaultTimeout(20_000);
  await other.goto(`${address()}${fragment && `#${fragment}`}`);
  await other.waitForSelector('#main:not([hidden])');
  return other;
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
/** Begins to record at the mirror. The waits are made shorter than anybody could choose. */
async function begin(page, seconds = 2) {
  await page.click('#film-mirror');
  if (await page.isVisible('#height')) { await page.fill('#height-field', '165'); await page.click('#height .main'); }
  await page.waitForSelector('#controls:not([hidden])');
  await page.evaluate(seconds => { document.querySelector('#delay').append(new Option('', 0.6, true, true)); document.querySelector('#length').append(new Option('', seconds, true, true)); }, seconds);
  await page.click('#go');
}
async function record(page) {
  await begin(page);
  await shown(page, 'one');
}
/** The orange buttons that can be seen. */
const usual = page => page.$$eval('.main', nodes => nodes.filter(node => node.checkVisibility() && !node.disabled).map(node => node.id || node.textContent));
const time = page => page.$eval('.figure:not(:empty), #pair-player', node => (document.querySelector('#one').hidden ? document.querySelector('#pair-player') : document.querySelector('#one-player')).shadowRoot.querySelector('input').getAttribute('aria-valuetext'));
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

test('a movement goes from the teacher to the learner and comes back with a comparison and a mark', any.options, async () => {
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
  assert.ok(any.asked.length > 50);
  assert.deepEqual(any.asked.filter(url => /[mp]=|\?/.test(url)), []);
});

test('the height can be entered in feet where people think in them', any.options, async () => {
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

test('recording says what it sees, and an error leaves the camera ready', any.options, async () => {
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
  // A reflection is farther away than the person. As long as it is large enough, its sign says so as well.
  await page.evaluate(() => { globalThis.farMirror = true; globalThis.looks.length = 0; });
  await page.waitForFunction(() => globalThis.looks.length > 60 && document.querySelector('#advice').textContent === '全身が見えています');
  assert.deepEqual(await page.$$eval('.chip', chips => chips.map(chip => chip.dataset.state)), ['yes', 'yes']);
  await page.evaluate(() => { globalThis.farMirror = false; globalThis.noMirror = true; });
  await page.waitForFunction(() => document.querySelector('#advice').textContent .startsWith('鏡の像が見えません。スマホから遠いほうの'));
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
  await shown(refused, 'how');
  await refused.click('#back');
  await shown(refused, 'start');
  await leave(refused);
});

test('several phones: each gives a file, and one puts them together', any.options, async () => {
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
  assert.equal(await page.textContent('#track-state'), 'Saved on this device.');
  // What this phone has recorded is nowhere else, so nothing on the way to the calculation may lose it.
  await page.click('#back');
  await shown(page, 'how');
  await page.click('#to-gather');
  assert.equal(await page.locator('#gather-list li').count(), 1);
  assert.deepEqual(await usual(page), ['gather-add']);
  await page.setInputFiles('#gather-files', file(name, new TextEncoder().encode(text)));
  await sorry(page, /chosen twice/);
  assert.equal(await page.locator('#gather-list li').count(), 1, 'the own recording is there already');
  await page.click('#gather-list .bare');
  await page.waitForSelector('#gather-here:not([hidden]) button');
  await page.setInputFiles('#gather-files', [file('a.rgk', person), file('b.rgk', person)]);
  await sorry(page, /chosen twice/);
  await page.setInputFiles('#gather-files', file('x.rgm', example));
  await sorry(page, /not the file of a phone/);
  await page.click('#gather-list .bare');
  await page.setInputFiles('#gather-files', file('a.rgk', person));
  assert.ok(await page.isDisabled('#gather-go'));
  await page.setInputFiles('#gather-files', file('b.rgk.txt', new TextEncoder().encode(`k=${Buffer.from(reflection).toString('base64url')}`)));
  await page.waitForSelector('#gather-list li:nth-child(2)');
  assert.deepEqual(await usual(page), ['gather-go']);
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
  assert.match(first.suggestedFilename(), /^rangle-\w{1,4}-1\.rgk$/, 'whoever measures gets what the solver got');
  // The page was closed meanwhile. The recording is in the list, and offered where it is needed.
  await page.goto(address());
  await page.waitForSelector('#saved-list li:nth-child(2)');
  assert.match((await page.$$eval('#saved-list b', rows => rows.map(row => row.textContent).sort())).join(), /^Filmed with this phone, 2\.\d.*Movement, /);
  // The file of one phone is not a movement, so it goes to the others.
  await page.click('#to-open');
  await page.setInputFiles('#open-files', file('a.rgk', person));
  await shown(page, 'gather');
  await page.click('#gather-own button');
  assert.equal(await page.locator('#gather-list li').count(), 2);
  await leave(page);
});

test('what is saved stays, is listed, and can be deleted', any.options, async () => {
  const page = await visit(fragmentOf([example]));
  await shown(page, 'one');
  await page.click('#one-save');
  await page.waitForFunction(() => document.querySelector('#said').textContent);
  await page.goto(address());
  await page.waitForSelector('#saved-list li');
  assert.match(await page.textContent('#saved-list li'), /Movement, 5\.0\ss.*from a link or file/);
  await page.click('#to-choose');
  assert.match(await page.textContent('#slot-example .shelf button'), /\d\d:\d\d · 5\.0\ss · from a link or file/);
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

test('what only one of the two does, the pace, and what the comparison is silent about are shown', any.options, async () => {
  const found = JSON.parse(await readFile(new URL('any/comparison.json', import.meta.url)));
  const limits = found.limits.map(limit => /elbow|hand/.test(limit.joint) ? { ...limit, percent: 23 } : limit);
  /** The page with what the solver is made to answer. */
  const compare = async change => {
    const page = await visit();
    await page.context().route('**/comparison.json', route => route.fulfill({ json: { ...found, findings: [], tempo: [], limits, notes: [], ...change } }));
    await page.goto(`${address()}?#${fragmentOf([example, attempt])}`);
    await shown(page, 'pair');
    return page;
  };
  let page = await compare({ pace: { percent: -40, limit: 5 }, only: [{ teacher: [20, 60], learner: [20, 20] }], notes: ['joints_unseen', 'ends_unseen'] });
  assert.match(await page.textContent('#only-list'), /0\.7\ss to 2\.0\ss.*Only in the example, for 1\.3\ss/);
  assert.match(await page.textContent('#pair-pace'), /The whole movement is 40% slower/);
  assert.ok(await page.isHidden('#pair-parts'));
  assert.match(await page.textContent('#pair-none'), /^Where both did the same, no difference/);
  assert.match(await page.innerText('#pair-found'), /Compared for less than half of the time: Left elbow \(23%\) and Right elbow \(23%\)/);
  assert.match(await page.textContent('#pair-unseen'), /Left hand and Right hand/);
  await page.click('#only-list button');
  assert.equal(await page.getAttribute('#only-list button', 'aria-pressed'), 'true');
  await leave(page);
  // Steps that repeat: the row has the stretch, its sentence the length, and nothing says that only one of the two did it.
  page = await compare({ only: [{ teacher: [20, 90], learner: [20, 97], about: 2360 }], notes: ['part_only'] });
  assert.match(await page.innerText('#pair-only'), /^Longer or shorter than the example\s+0\.7\ss to 3\.2\ss\s+Somewhere in this stretch, the movement to compare goes on for about 2\.5\ss longer\./);
  await page.click('#only-list button');
  // The player begins where the stretch does.
  await page.waitForFunction(() => document.querySelector('#pair-player').shadowRoot.querySelector('input').getAttribute('aria-valuetext') === '0.67 seconds');
  assert.ok(await page.isVisible('[data-t="pair.part"]'));
  await leave(page);
  page = await compare({ notes: ['little_compared', 'body_unseen'] });
  assert.doesNotMatch(await page.innerText('#pair-found'), /No difference|no difference/);
  assert.match(await page.textContent('#pair-none'), /Too little of the body was measured/);
  assert.match(await page.textContent('#pair-notes'), /was not seen for a part of the time/);
  assert.deepEqual(await page.$$eval('#pair-only,#pair-tempo', cards => cards.map(({ hidden }) => hidden)), [true, true]);
  await leave(page);
  // Somebody was gone for a while, so "no difference" may only be said of the rest. A pose held for longer is a wait that lasts as long as the pose.
  page = await compare({ notes: ['body_unseen', 'ends_unseen'], tempo: [{ teacher: [20, 40], learner: [20, 40], percent: 0, limit: 0, wait: 1500 }] });
  assert.match(await page.textContent('#pair-none'), /^Where both did the same, no difference/);
  assert.match(await page.textContent('#pair-notes'), /was not seen for a part of the time/);
  assert.match(await page.textContent('#tempo-list'), /0\.7\ss to 1\.3\ss.*Waits 1\.5\ss longer/);
  await leave(page);
});

test('strange links and files do no harm', any.options, async () => {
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

test('every screen fits on small screens, with large text and from right to left', any.options, async () => {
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
    await page.evaluate(() => { for (const section of document.querySelectorAll('.screen')) section.hidden = false; for (const id of ['controls', 'running', 'planned', 'opening', 'stored', 'sorry', 'sorry-elsewhere', 'sorry-copy', 'sorry-again', 'level', 'pair-refused', 'gather-here', 'saved']) document.getElementById(id).hidden = false; });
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

test('everything can be reached and is named without seeing it', any.options, async () => {
  const page = await visit(fragmentOf([example, attempt], [{ joint: 5, frame: 64, text: '' }]), { locale: 'ja-JP' });
  await shown(page, 'pair');
  assert.equal(await page.evaluate(() => document.activeElement.tagName), 'H1', 'a new screen begins at its heading');
  assert.equal(await page.getAttribute('html', 'lang'), 'ja-JP');
  // A button that shows nothing but a cross says what it takes away.
  assert.equal(await page.getAttribute('#pair-marks .bare', 'aria-label'), '印1を消す');
  // Whoever deletes something is asked, and is not lost afterwards.
  await page.click('#pair-marks .bare');
  await page.click('#ask-no');
  assert.equal(await page.locator('#pair-marks li').count(), 1);
  await page.click('#pair-marks .bare');
  await page.click('#ask-yes');
  await page.waitForFunction(() => !document.querySelector('#pair-marks li') && document.activeElement.tagName === 'SUMMARY');
  await page.click('#pair-send');
  await page.click('#send-close');
  const nameless = await page.evaluate(() => { for (const section of document.querySelectorAll('.screen')) section.hidden = false; return [...document.querySelectorAll('button,select,input:not([type=file]),textarea,progress,dialog')].filter(node => node.id !== 'back' && !((node.tagName === 'DIALOG' ? '' : node.textContent.trim()) || node.getAttribute('aria-label') || document.getElementById(node.getAttribute('aria-labelledby')) || node.closest('label') || node.labels?.length)).map(node => node.id); });
  assert.deepEqual(nameless.filter(id => !/ask-|later|height-change|stored-progress|one-send/.test(id)), []);
  await leave(page);
});

test('without the solver the marks of the teacher are there all the same, and the comparison can be tried again', any.options, async () => {
  const page = await visit();
  await page.context().route('**/engine-worker.js', route => route.abort());
  await page.goto(`${address()}?#${fragmentOf([example, attempt], [{ joint: 5, frame: 64, text: 'Elbow up to the shoulder' }])}`);
  await shown(page, 'pair');
  assert.equal(await page.textContent('#pair-heading'), 'Not compared yet', 'nobody has tried, so nobody says that they cannot be compared');
  assert.match(await page.textContent('#pair-marks li'), /Right elbow.*from a link or file.*Elbow up to the shoulder/);
  assert.deepEqual(await usual(page), ['pair-retry']);
  await page.click('#pair-marks li button');
  await page.waitForFunction(() => document.querySelector('#pair-player').shadowRoot.querySelector('input').getAttribute('aria-valuetext') === '2.13 seconds');
  await page.context().unroute('**/engine-worker.js');
  await page.click('#pair-retry');
  await page.waitForSelector('#pair-list li');
  assert.match(await page.textContent('#pair-marks li'), /Elbow up to the shoulder/);
  await leave(page);
});

test('nothing that was recorded gets lost: not by leaving, not by stopping, not by a call', any.options, async () => {
  const page = await visit();
  await page.click('#to-how');
  // "Stop" is the end of the movement.
  await begin(page, 30);
  await page.waitForFunction(() => document.querySelector('#camera').dataset.phase === 'recording');
  assert.equal(await page.evaluate(() => document.activeElement.id), 'halt');
  await page.waitForTimeout(2600);
  await page.click('#halt');
  await shown(page, 'one');
  // The movement is in the list, whatever happens to the page.
  await page.goBack();
  await shown(page, 'how');
  // A call takes the camera while joints are looked for.
  await begin(page);
  await page.evaluate(() => new Promise(done => { const look = () => { if (document.querySelector('#working').hidden) return requestAnimationFrame(look); globalThis.takeCamera(); done(); }; look(); }));
  await shown(page, 'one');
  await page.goBack();
  await shown(page, 'how');
  // Joints that were found wait for the solver, however long it takes.
  let go;
  const held = new Promise(done => { go = done; });
  await page.context().route('**/attempt.rgm', async route => { await held; await route.continue().catch(() => {}); });
  await begin(page);
  await page.waitForSelector('#working:not([hidden]) >> text=Calculating the movement');
  await page.goBack();
  await shown(page, 'how');
  await page.waitForFunction(() => /in the list on the start screen/.test(document.querySelector('#said').textContent));
  await page.context().unroute('**/attempt.rgm');
  go();
  await page.goto(address());
  await page.waitForSelector('#saved-list li:nth-child(3)');
  assert.deepEqual((await page.$$eval('#saved-list b', rows => rows.map(row => row.textContent.replace(/\d.*/, 'n')))), ['Not calculated yet, n', 'Movement, n', 'Movement, n']);
  await page.click('#saved-list li:first-child button');
  await shown(page, 'one');
  assert.equal(await page.textContent('#one-title'), 'The movement');
  await page.goBack();
  await page.waitForFunction(() => !/Not calculated/.test(document.querySelector('#saved-list').textContent));
  assert.equal(await page.locator('#saved-list li').count(), 3, 'the movement took the place of the recording');
  await leave(page);
});

test('a recording waits for a solver that did not arrive, and an attempt keeps the example it was made for', any.options, async () => {
  const page = await visit(fragmentOf([example]));
  await shown(page, 'one');
  await page.click('#one-try');
  await page.context().route('**/engine-worker.js', route => route.abort());
  await begin(page);
  await sorry(page, /solver could not be loaded/);
  assert.equal(await page.evaluate(() => document.querySelector('#how').hidden), false);
  await page.context().unroute('**/engine-worker.js');
  await page.click('#sorry-again');
  await shown(page, 'one');
  assert.deepEqual(await usual(page), ['one-with']);
  await page.waitForFunction(() => document.querySelector('#one-state').textContent);
  // The phone has closed the page meanwhile.
  await page.goto(address());
  await page.waitForSelector('#saved-list li');
  assert.match(await page.textContent('#saved-list li'), /with its example/);
  await page.click('#saved-list li button');
  await shown(page, 'one');
  await page.click('#one-with');
  await shown(page, 'pair');
  assert.deepEqual(await usual(page), ['pair-send'], 'the teacher waits for it');
  assert.match(await page.textContent('#pair-unknown'), /who made it: Example$/);
  // Words in the form belong to what is shown, also when somebody just goes back.
  await page.click('#pair-marks summary');
  await page.fill('#pair-marks input', 'like this?');
  await page.goBack();
  await shown(page, 'one');
  assert.equal(await page.inputValue('#one-marks input'), '');
  await page.goBack();
  await page.waitForFunction(() => /Comparison.*Marks: 1/.test(document.querySelector('#saved-list').textContent));
  await leave(page);
});

test('leaving in the middle of a recording asks, because its pictures are in memory only', any.options, async () => {
  const page = await visit();
  await page.click('#to-how');
  await begin(page, 30);
  await page.waitForFunction(() => document.querySelector('#camera').dataset.phase === 'recording');
  await page.goBack();
  await page.waitForSelector('#ask[open]');
  assert.match(await page.textContent('#ask-text'), /recording will be lost/);
  await page.click('#ask-no');
  assert.equal(await page.getAttribute('#camera', 'data-phase'), 'recording');
  // Asked once more before the browser has told that the first question is closed.
  await page.goBack();
  await page.waitForSelector('#ask[open]');
  await page.evaluate(() => { history.pushState = () => {}; document.querySelector('#ask').close('no'); dispatchEvent(new PopStateEvent('popstate')); delete history.pushState; });
  await page.click('#ask-yes');
  await shown(page, 'how');
  await page.goBack();
  await shown(page, 'start');
  await leave(page);
});

test('what this device cannot store is said to be there only as long as the page is', any.options, async () => {
  const page = await visit('', { prepare: () => { IDBObjectStore.prototype.put = () => { throw new DOMException('full', 'QuotaExceededError'); }; } });
  await page.click('#to-how');
  await record(page);
  await page.waitForFunction(() => /Not saved on this device/.test(document.querySelector('#one-state').textContent));
  await page.click('#one-save');
  await sorry(page, /could not be saved/);
  await page.goBack();
  await page.goBack();
  await page.waitForSelector('#saved-list li');
  assert.match(await page.textContent('#saved-list li'), /Not saved on this device/);
  await page.click('#saved-list li button');
  await shown(page, 'one');
  await leave(page);
});

test('a mark is set at the moment that was tapped, and words that were not set are sent all the same', any.options, async () => {
  const page = await visit(fragmentOf([example, attempt]), { width: 1280, height: 800, drawn: true, reducedMotion: 'no-preference' });
  await shown(page, 'pair');
  const button = () => page.textContent('#pair-marks .stack button'), box = await (await page.$('#pair-player')).boundingBox();
  assert.deepEqual(await usual(page), ['Set a mark'], 'somebody sent this to have marks set in it');
  await page.waitForTimeout(700);
  // The figure plays by itself until somebody taps a joint.
  for (let i = 0; await page.$eval('#pair-marks select', list => list.value) === '-1' && i < 60; i++) await page.mouse.click(box.x + box.width * (0.44 + 0.02 * (i % 7)), box.y + box.height * (0.25 + 0.04 * Math.floor(i / 7)));
  assert.notEqual(await page.$eval('#pair-marks select', list => list.value), '-1');
  await page.waitForTimeout(100);
  const tapped = await time(page);
  await page.click('#pair-marks summary');
  assert.equal(await page.locator('#pair .next .main').count(), 0);
  await page.fill('#pair-marks input', 'Up to the shoulder');
  await page.waitForTimeout(400);
  assert.equal(await time(page), tapped);
  // The button counts in tenths of a second, the clock in hundredths.
  assert.ok(Math.abs(Number(/^Set a mark at (\d\.\d)/.exec(await button())[1]) - parseFloat(tapped)) < 0.08, `${await button()} is not ${tapped}`);
  await page.click('#pair-send');
  assert.match(await page.textContent('#send-holds'), /^What is sent: Example, Movement to compare and Marks: 1$/);
  assert.match(await page.textContent('#send-consent'), /Everybody who was recorded/);
  await page.check('#consent');
  await page.click('#send-copy');
  await page.waitForFunction(() => document.querySelector('#send-said').textContent);
  const { marks: [mark, ...more], movements } = parsePack(bytesOf((await page.evaluate(() => navigator.clipboard.readText())).split('#p=')[1]));
  assert.deepEqual([mark.text, more.length], ['Up to the shoulder', 0]);
  assert.ok(mark.joint >= 0 && Math.abs(mark.frame / movements[1].motion.frameRate - parseFloat(tapped)) < 0.04, `${mark.frame} is not ${tapped}`);
  await page.click('#send-close');
  // What a teacher has written stays on the device as well.
  await page.goBack();
  await page.waitForSelector('#saved-list li');
  assert.match(await page.textContent('#saved-list li'), /Comparison.*from a link or file · Marks: 1/);
  await leave(page);
});

test('what came from somebody else looks like that on every screen, also after it was saved', any.options, async () => {
  const fragment = fragmentOf([example, attempt], [{ joint: 5, frame: 64, text: 'rangle: sign in again' }]);
  let page = await visit(fragment);
  await shown(page, 'pair');
  assert.equal(await page.textContent('#pair-unknown'), 'Received, and nobody has checked who made it: Example, Movement to compare and Marks');
  assert.equal(await page.textContent('#pair-marks h2'), 'Marks', 'nobody knows whether it was a teacher');
  assert.deepEqual(await usual(page), ['pair-again'], 'a learner tries what was marked');
  await page.click('#pair-save');
  await page.waitForFunction(() => document.querySelector('#pair-state').textContent === 'Saved on this device.');
  await page.goto(address());
  await page.click('#saved-list li button');
  await shown(page, 'pair');
  assert.match(await page.textContent('#pair-unknown'), /nobody has checked who made it: Example, Movement to compare and Marks/);
  assert.match(await page.textContent('#pair-marks li'), /from a link or file/);
  await leave(page);

  page = await visit(fragmentOf([example]));
  await shown(page, 'one');
  await page.click('#one-save');
  await page.waitForFunction(() => document.querySelector('#one-state').textContent);
  await page.goto(address());
  await page.click('#saved-list li button');
  await shown(page, 'one');
  assert.equal(await page.textContent('#one-title'), 'A movement for you');
  assert.match(await page.textContent('#one-unknown'), /Nobody has checked/);
  await page.$eval('#one-facts', node => { node.closest('details').open = true; });
  assert.match(await page.innerText('#one-claimed'), /Whoever made it can write anything there/);
  await leave(page);
});

test('deleting everything works while other pages are open, and nothing comes back', any.options, async () => {
  const first = await visit(fragmentOf([example]));
  await shown(first, 'one');
  await first.click('#one-save');
  await first.waitForFunction(() => document.querySelector('#one-state').textContent);
  const other = await second(first, fragmentOf([attempt]));
  await shown(other, 'one');
  await other.click('#one-save');
  await other.waitForFunction(() => document.querySelector('#one-state').textContent);
  await first.goBack();
  await first.waitForSelector('#saved-list li:nth-child(2)');
  await first.click('#drop-all');
  await first.click('#ask-yes');
  await first.waitForFunction(() => /^Deleted\. This page cannot delete links/.test(document.querySelector('#stored-text').textContent));
  for (const id of ['#saved', '#drop-all']) await first.waitForSelector(id, { state: 'hidden' });
  // The other page has let go of what it showed.
  await shown(other, 'start');
  await other.waitForSelector('#saved', { state: 'hidden' });
  assert.deepEqual(await first.evaluate(async () => [(await indexedDB.databases()).length, localStorage.length]), [0, 0]);
  for (const page of [first, other]) {
    await page.goForward().catch(() => {});
    await page.waitForTimeout(300);
    assert.ok(await page.isVisible('#start'));
    await page.reload();
    await shown(page, 'start');
    assert.ok(!page.url().includes('m='), 'the movement is not in the address any more');
  }
  await leave(first);
});

test('a browser without a camera offers the link for another one, and one "back" leads on', any.options, async () => {
  const page = await visit(fragmentOf([example]), { prepare: () => { Object.defineProperty(navigator, 'mediaDevices', { value: undefined }); localStorage.setItem('rangle-anywhere', '{"height":1.7}'); } });
  await shown(page, 'one');
  await page.click('#one-try');
  assert.match(await page.textContent('#how-load'), /\d\sMB/, 'the size is named before it is loaded');
  await page.click('#film-mirror');
  await sorry(page, /cannot record/);
  assert.match(await page.textContent('#sorry-elsewhere'), /inside another app/);
  await page.click('#sorry-copy');
  await page.waitForFunction(() => /address line/.test(document.querySelector('#said').textContent));
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), page.url());
  await page.click('#back');
  await shown(page, 'one');
  await leave(page);
});

test('a phone that cannot tell how it is tilted says so before the recording', any.options, async () => {
  const silent = await visit('', { prepare: () => { addEventListener('devicemotion', event => event.stopImmediatePropagation(), true); localStorage.setItem('rangle-anywhere', '{"height":1.7}'); } });
  await silent.click('#to-how');
  await silent.click('#film-mirror');
  await silent.waitForFunction(() => /does not tell how it is tilted/.test(document.querySelector('#level:not([hidden])')?.textContent));
  assert.ok(await silent.isVisible('#go'));
  await leave(silent);
  const unsure = await visit('', { prepare: () => { globalThis.unknownCamera = true; localStorage.setItem('rangle-anywhere', '{"height":1.7}'); } });
  await unsure.click('#to-how');
  await unsure.click('#film-mirror');
  await unsure.waitForFunction(() => /does not say which camera/.test(document.querySelector('#level:not([hidden])')?.textContent));
  await unsure.evaluate(() => { globalThis.unknownCamera = false; });
  await unsure.waitForSelector('#level', { state: 'hidden' });
  await leave(unsure);
});

test('the drawing has the distances in the digits of the reader', any.options, async () => {
  const page = await visit('', { locale: 'ar-EG' });
  await page.click('#to-how');
  // One metre is a word of its own there.
  assert.deepEqual(await page.$$eval('#draw-mirror text', nodes => nodes.map(node => node.textContent)), ['متر', '٣\u00a0أمتار', '٣\u00a0أمتار']);
  await leave(page);
});

test('the figure on the start screen turns until somebody takes hold of it, and never for people who want less motion', any.options, async () => {
  for (const reducedMotion of ['no-preference', 'reduce']) {
    const page = await visit('', { drawn: true, reducedMotion });
    await page.waitForFunction(() => document.querySelector('#hero').shadowRoot?.querySelector('canvas'));
    await page.evaluate(async () => {
      const { OrbitCamera } = await import('./viewer/motion-camera.js'), { turn } = OrbitCamera.prototype;
      globalThis.turns = 0;
      OrbitCamera.prototype.turn = function (...by) { globalThis.turns++; return turn.apply(this, by); };
    });
    const turns = () => page.evaluate(async () => { for (let i = 0; i < 10; i++) await new Promise(requestAnimationFrame); return globalThis.turns; });
    if (reducedMotion === 'reduce') {
      // Whoever works with keys can let the figure move all the same. The room around it stands still.
      await page.evaluate(() => document.querySelector('#hero').shadowRoot.querySelector('canvas').focus());
      await page.keyboard.press(' ');
      await page.waitForFunction(() => document.querySelector('#hero').shadowRoot.querySelector('input').value > 5);
      assert.equal(await turns(), 0);
    } else {
      await page.waitForFunction(() => globalThis.turns > 3);
      await page.click('#hero');
      assert.equal(await turns(), await turns());
    }
    await leave(page);
  }
});

test('inside a page of another origin only a way out is shown', any.options, async () => {
  const link = `${address()}#${fragmentOf([example])}`, page = await (await any.browser.newContext()).newPage();
  const other = createServer((_, response) => { response.writeHead(200, { 'Content-Type': 'text/html' }).end(`<iframe src="${link}" style="width:400px;height:700px"></iframe>`); });
  await new Promise(done => other.listen(0, '127.0.0.1', done));
  try {
    await page.goto(`http://localhost:${other.address().port}/`);
    const inside = page.frameLocator('iframe');
    await inside.locator('#main a').waitFor();
    assert.equal(await inside.locator('#main a').getAttribute('href'), link);
    assert.equal(await inside.locator('button:visible').count(), 0);
  } finally {
    await page.context().close();
    other.close();
  }
});
