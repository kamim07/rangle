import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import test, { after, before } from 'node:test';
import { LANGUAGES, learn, learned, LOADED } from '../src/any-languages.js';
import { fragmentOf } from '../src/any-pack.js';
import { Speech } from '../src/any-speech.js';
import { table } from '../src/any-words.js';
import { flat, serve } from './any-fixture.js';
import { findChromium } from './browser.js';

// What any-words.test.js asks of the keys, this asks of the languages themselves: that
// none lacks a word, that no sentence breaks when it is filled in or says more than the
// English one, that a page loads the one of its reader, and that the words fit on a
// small phone. The last two are skipped without a browser.

const all = table(), others = LOADED.filter(code => code !== 'ja');
for (const code of LOADED) await learn(code);
const braces = text => [...text.matchAll(/\{(\w+)\}/g)].map(([, name]) => name).sort();

test('every language in the list has its file, and every file is in the list', async () => {
  const files = (await readdir(new URL('../src/', import.meta.url))).flatMap(name => /^any-words-([\w-]+)\.js$/.exec(name)?.[1] ?? []);
  assert.deepEqual(files.sort(), Object.keys(LANGUAGES).sort());
  for (const [code, name] of Object.entries(LANGUAGES)) assert.ok(name, code);
});

test('other languages have the same keys and braces', () => {
  for (const code of others) {
    const words = learned[code];
    // A solver that is newer than this page may have more reasons; their words may be here already.
    assert.deepEqual(Object.keys(words).filter(key => !all[key] && !key.startsWith('reason.')), [], `${code} has keys that nobody asks for`);
    assert.deepEqual(Object.keys(all).filter(key => !words[key]), [], `${code} lacks words`);
    for (const [key, text] of Object.entries(words)) {
      assert.deepEqual(braces(text), braces(all[key]?.en ?? ''), `${code} ${key}`);
      assert.equal(text.trim(), text, `${code} ${key}`);
    }
  }
});

test('no language judges, promises or hides more than the English words do', () => {
  const never = {
    es: /anónim|puntuaci|puntaje|incorrect|equivoc|\bmal\b|mejor|salud|lesi[oó]n|perfect/i,
    fr: /anonym|\bscore|\bnote\b|incorrect|\bfaux\b|\bfausse|amélior|santé|bless|parfait/i,
    pt: /an[ôó]nim|pontua|incorret|errad|melhor|saúde|les(ão|ões)|perfeit/i,
    zh: /匿名|世界首|得分|分数|评分|进步|健康|受伤/, hi: /गुमनाम|अनाम|स्कोर|बेहतर|सेहत|स्वास्थ्य|चोट/, ar: /مجهول|نقاط|تحسين|صحة|إصابة/, id: /anonim|skor|nilai|meningkat|kesehatan|cedera/i,
  };
  // The word for a mistake stands only where the page says that a difference is none. What a measurement lacks has another name.
  const mistake = { es: /\berror(es)?\b/i, fr: /\berreurs?\b/i, pt: /\berros?\b/i, zh: /错/, hi: /ग़लत|गलत/, ar: /غلط|أخطاء/, id: /\bsalah\b(?! satu)|kesalahan|keliru/i };
  for (const code of others) {
    for (const [key, text] of Object.entries(learned[code])) assert.doesNotMatch(text, never[code], `${code} ${key}`);
    assert.deepEqual(Object.keys(learned[code]).filter(key => mistake[code].test(learned[code][key])), ['pair.judge'], code);
  }
});

test('whoever reads or hears that something is lower also reads than what', () => {
  // The sentences only say "lower". The heading of the screen and those of both lists say with what it was compared.
  const example = { ja: /手本/, en: /example/, es: /ejemplo/, fr: /exemple/, pt: /exemplo/, zh: /示范/, hi: /उदाहरण/, ar: /نموذج/, id: /contoh/ };
  for (const code of Object.keys(LANGUAGES)) for (const key of ['pair.title', 'pair.found', 'pair.tempo']) assert.match(new Speech(code).say(key), example[code], `${code} ${key}`);
});

test('marks belong to nobody in particular, because anybody can write a link', () => {
  const teacher = { ja: /先生/, en: /teacher/i, es: /enseña/, fr: /enseigne/, pt: /ensina/, zh: /老师/, hi: /शिक्षक/, ar: /معلّم/, id: /guru/ };
  for (const code of Object.keys(LANGUAGES)) for (const key of Object.keys(all).filter(key => key.startsWith('mark.'))) assert.doesNotMatch(new Speech(code).say(key, { n: 1, time: '2' }), teacher[code], `${code} ${key}`);
});

test('left stays left', () => {
  const sides = { es: [/izq/i, /\bder(\.|ech)/i], fr: [/\bg(au)?che/i, /\bd(te|roite?)\b/i], pt: [/\besq/i, /\bdir(\.|eit)/i] };
  const left = /^(player\.(left|seeLeft|legendLeft)|diff\.(left|turnedLeft))/, right = /^(player\.(right|seeRight|legendRight)|diff\.(right|turnedRight))/;
  for (const code of Object.keys(sides)) for (const [key, text] of Object.entries(learned[code])) {
    if (left.test(key)) assert.ok(sides[code][0].test(text) && !sides[code][1].test(text), `${code} ${key}`);
    if (right.test(key)) assert.ok(sides[code][1].test(text) && !sides[code][0].test(text), `${code} ${key}`);
  }
  // "Su izquierda" and "sua esquerda" would also be that of the reader.
  for (const code of ['es', 'pt']) for (const key of ['diff.turnedLeft', 'diff.turnedRight']) assert.match(learned[code][key], /propia|própria/);
});

test('no French line ends before a colon or a question mark', () => {
  for (const [key, text] of Object.entries(learned.fr)) assert.doesNotMatch(text, / [:;?!»]|« /, key);
});

test('Arabic keeps what is written from left to right in one piece, and has the digits of the country', () => {
  assert.match(learned.ar['trouble.trackWanted'], /\u2066\.rgk\u2069/);
  assert.match(new Speech('ar', ['ar-EG']).say('mark.full', { n: 20 }), /٢٠/);
  assert.match(new Speech('ar', ['ar-MA']).say('mark.full', { n: 20 }), /20/);
});

const chromium = findChromium(), options = { skip: chromium ? false : 'needs Playwright with Chromium', timeout: 240_000 };
const read = async name => new Uint8Array(await readFile(new URL(`any/${name}`, import.meta.url)));
let browser, site;
before(async () => {
  if (!chromium) return;
  site = await serve();
  browser = await chromium.launch();
});
after(async () => {
  await browser?.close();
  site?.close();
});
async function visit(locale, prepare = () => {}) {
  const page = await (await browser.newContext({ locale, viewport: { width: 390, height: 844 } })).newPage();
  await page.addInitScript(flat);
  await prepare(page);
  site.asked.length = 0;
  await page.goto(site.home);
  await page.waitForSelector('#start:not([hidden])');
  return page;
}
const loaded = () => site.asked.filter(url => /any-words-/.test(url)).map(url => url.split('/').at(-1)).filter(name => name !== 'any-words-en.js');

test('a page loads the language of its reader and no other one', options, async () => {
  // The words are asked for before the page itself has arrived.
  const page = await visit('pt-BR', page => { const words = page.waitForRequest(/any-words-pt/); return page.route('**/any-page.js', async route => { await words; await route.continue(); }); });
  assert.equal(await page.textContent('#start h1'), learned.pt['app.title']);
  assert.equal(await page.getAttribute('html', 'lang'), 'pt-BR');
  assert.deepEqual(loaded(), ['any-words-pt.js']);
  await page.selectOption('#language', 'es');
  await page.waitForFunction(title => document.querySelector('#start h1').textContent === title, learned.es['app.title']);
  assert.deepEqual(loaded(), ['any-words-pt.js', 'any-words-es.js']);
  await page.context().close();
});

test('without its words the page speaks English', options, async () => {
  const page = await visit('fr-CA', page => page.route('**/any-words-fr.js', route => route.abort()));
  assert.equal(await page.textContent('#start h1'), 'Movement, anywhere');
  await page.context().close();
});

test('the words of every language fit on small phones', options, async () => {
  const fragment = fragmentOf([await read('example.rgm'), await read('attempt.rgm')], [{ joint: 5, frame: 64, text: '' }]);
  for (const width of [320, 390]) {
    const context = await browser.newContext({ viewport: { width, height: 700 }, isMobile: true, hasTouch: true, locale: 'en-GB', reducedMotion: 'reduce' }), page = await context.newPage();
    page.setDefaultTimeout(30_000);
    await page.addInitScript(flat);
    await page.goto(`${site.home}#${fragment}`);
    await page.waitForSelector('#pair:not([hidden])');
    // Every screen and everything that is hidden most of the time, all at once.
    await page.evaluate(() => {
      for (const section of document.querySelectorAll('.screen')) section.hidden = false;
      for (const id of ['controls', 'running', 'planned', 'opening', 'level', 'saved', 'stored', 'keep', 'drop', 'drop-all', 'sorry', 'sorry-elsewhere', 'sorry-again', 'sorry-copy', 'gather-here', 'how-load', 'one-claimed', 'one-drop', 'one-state', 'pair-refused', 'pair-retry', 'pair-drop', 'pair-state', 'pair-whole', 'settings', 'delay-field', 'go', 'plan', 'back']) document.getElementById(id).hidden = false;
      for (const details of document.querySelectorAll('details')) details.open = true;
    });
    for (const code of Object.keys(LANGUAGES)) {
      await page.selectOption('#language', code);
      await page.waitForFunction(code => document.documentElement.lang.split('-')[0] === code.split('-')[0], code);
      assert.equal(await page.getAttribute('html', 'dir'), new Speech(code).direction);
      const wide = await page.evaluate(() => {
        const found = document.documentElement.scrollWidth > innerWidth ? ['the page'] : [], roots = [document, ...[...document.querySelectorAll('*')].flatMap(node => node.shadowRoot ?? [])];
        for (const dialog of document.querySelectorAll('dialog')) dialog.show();
        for (const root of roots) for (const node of root.querySelectorAll('button,summary,h1,h2,label,p,dt,dd,.chip')) {
          if (!node.offsetParent || !node.textContent.trim() || node.closest('.shelf')) continue;
          const { left, right } = node.getBoundingClientRect();
          if (left < -1 || right > innerWidth + 1 || node.scrollWidth > node.clientWidth + 1 && node.clientWidth) found.push(node.textContent);
        }
        for (const dialog of document.querySelectorAll('dialog')) dialog.close();
        return found;
      });
      assert.deepEqual(wide, [], `${code}, ${width} wide`);
    }
    await context.close();
  }
});
