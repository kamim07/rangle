import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import test from 'node:test';

const read = path => readFile(new URL(path, import.meta.url), 'utf8');
const page = await read('../../web/motion.html'), script = await read('../src/motion-view.js');
const names = (await readdir(new URL('../src/', import.meta.url))).filter(name => name.startsWith('motion-'));
const sources = new Map(await Promise.all(names.map(async name => [name, await read(`../src/${name}`)])));

test('the page has every place the script fills, and says what to do when no script arrives', () => {
  const used = new Set([...script.matchAll(/(?:\$|say)\('([a-z-]+)'/g)].map(m => m[1])), there = new Set([...page.matchAll(/ id="([a-z-]+)"/g)].map(m => m[1]));
  assert.ok(used.size > 15);
  assert.deepEqual([...used].filter(id => !there.has(id)), []);
  // Shown by the style sheet alone after a few seconds; the script takes it away.
  assert.match(page, /<p id="late">[^<]*読み込み直して/);
  assert.match(page, /#late\{[^}]*animation:late \ds step-end/);
  assert.match(script, /\$\('late'\)\.remove\(\)/);
  assert.match(page, /<div role="alert"><h2 id="problem-title">/, 'a refusal is announced');
});

test('the key of a link is kept nowhere, and the page says where the browser keeps it', () => {
  for (const [name, text] of sources) assert.doesNotMatch(text, /localStorage|sessionStorage|indexedDB|\.cookie|\bcaches\b|serviceWorker/, name);
  assert.match(page, /閲覧履歴に残ります/);
  // The history keeps the title too, so a take must not give its name to it.
  assert.doesNotMatch(script, /document\.title/);
  assert.match(page, /connect-src 'self'/);
  for (const word of ['匿名', '撮影しない', '上達', 'スコア']) assert.ok(![page, ...sources.values()].some(text => text.includes(word)), word);
});
