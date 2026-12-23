import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import test from 'node:test';
import { learn, learned, MORE } from '../src/any-languages.js';
import { LANGUAGES, languageFor, Speech, table, WORDS } from '../src/any-words.js';
import { PAIR_WORDS } from '../src/motion-pair.js';
import { PLAYER_WORDS } from '../src/motion-words.js';
import { asModule, reasons } from '../pack-reasons.mjs';

const read = path => readFile(new URL(path, import.meta.url), 'utf8');
const all = table(), page = await read('../../web/anywhere.html');
const names = (await readdir(new URL('../src/', import.meta.url))).filter(name => name.startsWith('any-') && !/^any-(words|reasons)/.test(name));
const sources = (await Promise.all(names.map(name => read(`../src/${name}`)))).join('\n');
const braces = text => [...text.matchAll(/\{(\w+)\}/g)].map(([, name]) => name).sort();

test('every key has a note, Japanese and English with the same braces', () => {
  for (const [key, { note, ja, en }] of Object.entries(all)) {
    assert.ok(note && ja && en, key);
    assert.deepEqual(braces(ja), braces(en), key);
    if (!key.startsWith('reason.')) for (const name of braces(en)) assert.ok(note.includes(`{${name}}`) || /same/i.test(note), `${key}: the note does not say what {${name}} is`);
  }
});

test('other languages have the same keys and braces', async () => {
  for (const [code, { name }] of Object.entries(MORE)) {
    await learn(code);
    const words = learned[code];
    assert.ok(name && words, code);
    // A solver that is newer than this page may have more reasons; their words may be here already.
    assert.deepEqual(Object.keys(words).filter(key => !all[key] && !key.startsWith('reason.')), [], `${code} has keys that nobody asks for`);
    assert.deepEqual(Object.keys(all).filter(key => !words[key]), [], `${code} lacks words`);
    for (const [key, text] of Object.entries(words)) assert.deepEqual(braces(text), braces(all[key]?.en ?? ''), `${code} ${key}`);
  }
});

test('the page asks for no key that is not there, and no key waits in vain', () => {
  const used = new Set([...page.matchAll(/data-(?:t|label)="([^"]+)"/g), ...sources.matchAll(/'((?:app|start|saved|stored|how|height|live|calc|track|gather|view|facts|note|open|pair|diff|tempo|time|mark|send|trouble)\.[\w.]+)'/g)].map(([, key]) => key));
  for (const key of used) assert.ok(WORDS[key], `${key} has no words`);
  // Written in the source without their first part.
  for (const [, key] of sources.matchAll(/new Trouble\('([\w.]+)'/g)) used.add(`trouble.${key}`);
  for (const key of ['camera.denied', 'camera.failed', 'pose.missing', 'pose.unsafe', 'pose.network', 'too_long', 'unknown', 'refused', 'no_level']) used.add(`trouble.${key}`);
  for (const flaw of ['missing', 'feet', 'head', 'side', 'small', 'hidden']) for (const body of ['person', 'mirror']) used.add(`live.${body}.${flaw}`);
  for (const key of ['live.mirror.along', 'live.mirror.straight', 'live.sideways', 'live.down', 'live.upright', 'live.level.silent', 'live.level.unsure', 'note.cut', 'note.crowd', 'note.mixed', 'note.unwatched']) used.add(key);
  assert.deepEqual([...used].filter(key => !WORDS[key]), []);
  assert.deepEqual(Object.keys(WORDS).filter(key => !used.has(key)), []);
});

test('the players get every word they have, in every language', async () => {
  for (const code of Object.keys(LANGUAGES)) {
    await learn(code);
    const words = new Speech(code), one = words.player(), two = words.player(true);
    assert.deepEqual(Object.keys(PLAYER_WORDS).filter(key => !one[key]), []);
    assert.deepEqual(Object.keys(PAIR_WORDS).filter(key => !two[key]), []);
    if (code !== 'ja') continue;
    for (const [key, text] of Object.entries(PLAYER_WORDS)) if (key !== 'lang') assert.equal(one[key], text);
    for (const [key, text] of Object.entries(PAIR_WORDS)) if (key !== 'lang') assert.equal(two[key], text);
  }
});

test('the sentences of the solver are the ones in testdata', async () => {
  // After a change there: node pack-reasons.mjs
  assert.equal(await read('../src/any-reasons.js'), asModule(await reasons()));
});

test('the language is one that somebody reads', () => {
  assert.equal(languageFor(['ja-JP', 'en']), 'ja');
  assert.equal(languageFor(['tlh', 'ja']), 'ja');
  assert.equal(languageFor(['tlh']), 'en');
  assert.equal(languageFor([]), 'en');
  assert.equal(languageFor(['zh-hant-TW'], ['en', 'zh', 'zh-Hant']), 'zh-Hant');
  assert.equal(languageFor(['pt-BR'], ['en', 'pt']), 'pt');
  assert.deepEqual(Object.keys(LANGUAGES).slice(0, 2), ['ja', 'en']);
});

test('numbers, units and days are written as in the language', () => {
  const ja = new Speech('ja', ['ja-JP']), en = new Speech('en', ['fr', 'en-GB']), ar = new Speech('ar', ['ar-EG']);
  assert.deepEqual([ja.length(123), ja.angle(25), ja.seconds(2.44), ja.metres(3)], ['12cm', '25°', '2.4秒', '3m']);
  assert.deepEqual([en.length(-120), en.angle(25), en.seconds(6, 0), en.metres(3)], ['-12\u00a0cm', '25°', '6\u00a0s', '3\u00a0m']);
  assert.equal(en.tag, 'en-GB');
  assert.match(en.percent(20), /^20\s?%$/);
  assert.equal(ar.direction, 'rtl');
  assert.equal(ja.direction, 'ltr');
  assert.match(ar.length(120), /١٢/);
  assert.equal(new Speech('fa').say('app.back'), 'Back', 'what is not translated is English');
  assert.equal(ja.joint(-1), '全身');
  assert.equal(ja.joint(20), '腰');
  assert.throws(() => ja.say('no.such'), /no words/);
});

test('every kind of error has a sentence in the language that is shown now', () => {
  const ja = new Speech('ja'), en = new Speech('en');
  assert.equal(en.sorry({ key: 'take.dark', values: { rate: 9 } }), 'The camera gave only 9 pictures a second. Record again where there is more light.');
  assert.equal(en.sorry({ code: 'too_few_cameras', reason: 'few_cameras' }), 'At least two cameras are needed.');
  assert.equal(en.sorry({ code: 'no_network' }), all['reason.no_network'].en);
  assert.equal(en.sorry({ name: 'EngineError', code: 'new_thing', reason: 'nobody_knows' }), en.say('trouble.refused'));
  assert.equal(en.sorry({ code: 'new_thing', reason: 'nobody_knows' }), en.say('trouble.unknown'));
  assert.equal(ja.sorry(new TypeError('x')), ja.say('trouble.unknown'));
  assert.equal(ja.sorry(undefined), ja.say('trouble.unknown'));
});

test('no text judges, promises or says what is not true', () => {
  const words = Object.values(all).flatMap(({ ja, en }) => [ja, en]).join('\n');
  for (const word of ['匿名', '世界初', '特定できません', '上達', 'スコア', '点数', '怪我', 'ケガ', '安全に', '正しい動き', '間違']) assert.ok(!words.includes(word), word);
  for (const word of [/anonym/i, /\bscore/i, /world.?s? first/i, /\bwrong\b/i, /injur/i, /health/i, /improve/i, /\bcorrect/i, /perfect/i]) assert.doesNotMatch(words, word);
  // A difference is no mistake, and the page says so once.
  assert.deepEqual(Object.entries(all).filter(([, { en }]) => /mistake/i.test(en)).map(([key]) => key), ['pair.judge']);
});
