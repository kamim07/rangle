import assert from 'node:assert/strict';
import test, { after, before } from 'node:test';
import { words as es } from '../src/any-words-es.js';
import { words as fr } from '../src/any-words-fr.js';
import { words as pt } from '../src/any-words-pt.js';
import { findChromium, flat, serve } from './any-fixture.js';

// What the general test of any-words.test.js cannot see in Spanish, French and Portuguese,
// and that a page really loads the language of whoever opens it.

const LANGUAGES = { es, fr, pt };

test('no text judges or promises', () => {
  const never = {
    es: [/anónim/i, /puntuaci/i, /puntaje/i, /incorrect/i, /equivoc/i, /\bmal\b/i, /mejor/i, /salud/i, /lesi[oó]n/i, /perfect/i],
    fr: [/anonym/i, /\bscore/i, /\bnote\b/i, /incorrect/i, /\bfaux\b/i, /\bfausse/i, /amélior/i, /santé/i, /bless/i, /parfait/i],
    pt: [/an[ôó]nim/i, /pontua/i, /incorret/i, /errad/i, /melhor/i, /saúde/i, /les(ão|ões)/i, /perfeit/i],
  };
  // The word for a mistake stands only where the page says that a difference is none. What a measurement lacks has another name.
  const mistake = { es: /\berror(es)?\b/i, fr: /\berreurs?\b/i, pt: /\berros?\b/i };
  for (const [code, words] of Object.entries(LANGUAGES)) {
    for (const [key, text] of Object.entries(words)) for (const word of never[code]) assert.doesNotMatch(text, word, `${code} ${key}`);
    assert.deepEqual(Object.keys(words).filter(key => mistake[code].test(words[key])), ['pair.judge'], code);
  }
});

test('left stays left', () => {
  const sides = { es: [/izq/i, /\bder(\.|ech)/i], fr: [/\bg(au)?che/i, /\bd(te|roite?)\b/i], pt: [/\besq/i, /\bdir(\.|eit)/i] };
  const left = /^(player\.(left|seeLeft|legendLeft)|diff\.(left|turnedLeft))/, right = /^(player\.(right|seeRight|legendRight)|diff\.(right|turnedRight))/;
  for (const [code, words] of Object.entries(LANGUAGES)) for (const [key, text] of Object.entries(words)) {
    if (left.test(key)) assert.ok(sides[code][0].test(text) && !sides[code][1].test(text), `${code} ${key}`);
    if (right.test(key)) assert.ok(sides[code][1].test(text) && !sides[code][0].test(text), `${code} ${key}`);
  }
  // "Su izquierda" and "sua esquerda" would also be that of the reader.
  for (const words of [es, pt]) for (const key of ['diff.turnedLeft', 'diff.turnedRight']) assert.match(words[key], /propia|própria/);
});

test('a button that a sentence names has that name', () => {
  for (const [code, words] of Object.entries(LANGUAGES)) assert.ok(words['trouble.trackHere'].includes(words['how.phones.gather']), code);
});

test('no French line ends before a colon or a question mark', () => {
  for (const [key, text] of Object.entries(fr)) assert.doesNotMatch(text, / [:;?!»]|« /, key);
});

const chromium = findChromium(), options = { skip: chromium ? false : 'needs Playwright with Chromium', timeout: 60_000 };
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
const loaded = () => site.asked.filter(url => /any-words-/.test(url)).map(url => url.split('/').at(-1));

test('a page loads the language of its reader and no other one', options, async () => {
  const page = await visit('pt-BR');
  assert.equal(await page.textContent('#start h1'), pt['app.title']);
  assert.equal(await page.getAttribute('html', 'lang'), 'pt-BR');
  assert.deepEqual(loaded(), ['any-words-pt.js']);
  await page.selectOption('#language', 'es');
  await page.waitForFunction(title => document.querySelector('#start h1').textContent === title, es['app.title']);
  assert.deepEqual(loaded(), ['any-words-pt.js', 'any-words-es.js']);
  await page.context().close();
});

test('without its words the page speaks English', options, async () => {
  const page = await visit('fr-CA', page => page.route('**/any-words-fr.js', route => route.abort()));
  assert.equal(await page.textContent('#start h1'), 'Movement, anywhere');
  await page.context().close();
});
