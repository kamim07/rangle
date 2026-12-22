import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test, { after, before } from 'node:test';
import { fragmentOf } from '../src/any-pack.js';
import { learn, learned, MORE } from '../src/any-languages.js';
import { LANGUAGES, languageFor, Speech, table } from '../src/any-words.js';
import { findChromium, flat, serve } from './any-fixture.js';

// What any-words.test.js asks of the keys, this asks of the languages themselves:
// that a phone finds its own, that no sentence breaks when it is filled in, and that
// the words fit on a small phone. The last one is skipped without a browser.

const codes = Object.keys(MORE), all = table();
for (const code of codes) await learn(code);

test('a phone finds its language by whatever name it has for it', () => {
  // As phones name them. Without its own words a region gets those of the language.
  const wanted = { 'zh-CN': 'zh', 'zh-Hans-CN': 'zh', 'zh-SG': 'zh', 'hi-IN': 'hi', 'ar-EG': 'ar', 'ar-MA': 'ar', ar: 'ar', 'id-ID': 'id' };
  for (const [tag, code] of Object.entries(wanted)) assert.equal(languageFor([tag, 'en']), code, tag);
});

test('nothing in braces is left over, and no language falls back to English', () => {
  for (const code of codes) {
    const speech = new Speech(code);
    for (const [key, { en }] of Object.entries(all)) {
      const names = [...en.matchAll(/\{(\w+)\}/g)].map(([, name]) => name);
      const said = speech.say(key, Object.fromEntries(names.map((name, i) => [name, i + 2])));
      assert.doesNotMatch(said, /[{}]/, `${code} ${key}`);
      assert.equal(said.trim(), said, `${code} ${key}`);
    }
    assert.deepEqual(Object.keys(all).filter(key => learned[code][key] === undefined), [], code);
  }
});

test('Arabic keeps what is written from left to right in one piece, and has the digits of the country', () => {
  assert.match(learned.ar['trouble.trackWanted'], /\u2066\.rgk\u2069/);
  assert.match(new Speech('ar', ['ar-EG']).say('mark.full', { n: 20 }), /٢٠/);
  assert.match(new Speech('ar', ['ar-MA']).say('mark.full', { n: 20 }), /20/);
});

test('a difference is called a mistake nowhere but where it is said to be none', () => {
  const mistake = { zh: /错/, hi: /ग़लत|गलत/, ar: /غلط|أخطاء/, id: /\bsalah\b(?! satu)|kesalahan|keliru/i };
  for (const [code, word] of Object.entries(mistake)) assert.deepEqual(Object.entries(learned[code]).filter(([, text]) => word.test(text)).map(([key]) => key), ['pair.judge'], code);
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

test('nothing promises or hides more than the English words do', () => {
  const never = { zh: /匿名|世界首|得分|分数|评分|进步|健康|受伤/, hi: /गुमनाम|अनाम|स्कोर|बेहतर|सेहत|स्वास्थ्य|चोट/, ar: /مجهول|نقاط|تحسين|صحة|إصابة/, id: /anonim|skor|nilai|meningkat|kesehatan|cedera/i };
  for (const [code, words] of Object.entries(never)) for (const [key, text] of Object.entries(learned[code])) assert.doesNotMatch(text, words, `${code} ${key}`);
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
