import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { fill, JOINT_NAMES, PLAYER_WORDS } from '../src/motion-words.js';
import { leave, parts, settled, visit } from './browser-fixture.js';

const WRITTEN = /[\u3040-\u30ff\u4e00-\u9fff]/;

test('everything the player and the element say is among the words', async () => {
  for (const name of ['motion-player.js', 'motion-embed.js']) {
    const code = (await readFile(new URL(`../src/${name}`, import.meta.url), 'utf8')).replace(/\/\*\*[^]*?\*\/|^\s*\/\/.*$/gm, '');
    assert.doesNotMatch(code, WRITTEN, name);
    for (const [, key] of code.matchAll(/(?:this\.words|spoken)\.(\w+)/g)) assert.ok(key in PLAYER_WORDS, `${name} says ${key}`);
  }
  assert.ok(Object.values(PLAYER_WORDS).every(text => typeof text === 'string' && text));
  for (const name of JOINT_NAMES) assert.ok(name in PLAYER_WORDS, name);
});

test('values go where the braces are, and nothing else is touched', () => {
  assert.equal(fill('{joint} (≈{joint}) {other} $&', { joint: '$1' }), '$1 (≈$1) {other} $&');
});

const PLAYER = `import { MotionPlayer } from '/motion-player.js'; import { parseCompact } from '/motion-codec.js';
  const movement = window.movement = parseCompact(new Uint8Array(await (await fetch('/throw-gaps.rgm')).arrayBuffer()));`;
/** Every word of a made-up language is its own key, so that nothing can hide. */
const SPOKEN = `const made = Object.fromEntries(Object.keys(PLAYER_WORDS).map(key => [key, '«' + key + '»'])); Object.assign(made, { lang: 'de', clock: '⟨{time}⟩', seconds: '{time} Sekunden', estimated: '≈{joint}', figure: 'F{ctrl}' });`;
/** All that can be read or is read aloud. */
const spoken = page => page.evaluate(() => { const { root } = window.player; return [...root.querySelectorAll('*')].filter(e => e.tagName !== 'STYLE').flatMap(e => [...[...e.childNodes].filter(n => n.nodeType === 3).map(n => n.data), e.title, e.getAttribute('aria-label'), e.getAttribute('aria-valuetext')]).filter(Boolean); });

test('another language while it runs leaves no word of the one before', parts.options, async () => {
  const page = await visit('<div id="p" style="height:480px"></div>', `${PLAYER} import { PLAYER_WORDS } from '/motion-player.js'; ${SPOKEN} window.made = made;
    const player = window.player = new MotionPlayer(document.getElementById('p')); player.show(movement); player.select(5); player.seek(26)`);
  await settled(page);
  assert.ok((await spoken(page)).some(text => /[\u3040-\u30ff]/.test(text)));
  await page.evaluate(() => { player.setWords(made); });
  await settled(page);
  // While it plays, a slow computer may already be where this joint was not seen.
  assert.ok((await spoken(page)).some(text => /^≈?«rightElbow»$/.test(text)), 'the joint in the ring');
  await page.evaluate(() => { player.play(); });
  await settled(page);
  const now = await spoken(page);
  assert.deepEqual(now.filter(text => WRITTEN.test(text)), []);
  for (const text of ['«front»', '«seeFront»', '«legendEstimated»', '«pause»', '«speed10»', '«stepBack»', '«time»', '⟨', '⟩', 'FCtrl+']) assert.ok(now.includes(text), text);
  assert.ok(now.some(text => /^\d,\d\d Sekunden$/.test(text)), 'numbers are written as in that language');
  // The sentence that explains an empty picture changes too.
  await page.evaluate(() => { player.giveUp(); player.explain(); });
  assert.ok((await spoken(page)).includes('«blind»'));
  await page.evaluate(() => player.setWords({ play: 'Los' }));
  const mixed = await spoken(page);
  assert.ok(mixed.includes('Los') && mixed.includes('正面'), 'what is left out comes from the default');
  assert.equal(await page.evaluate(() => { try { player.setWords({ lang: 'not a language' }); } catch { return player.words.play; } }), 'Los');
  await leave(page);
});

test('on a page from right to left the controls turn round, but time, room and body do not', parts.options, async () => {
  const places = async html => {
    const page = await visit('<div id="p" style="height:480px"></div>', `${PLAYER} const player = window.player = new MotionPlayer(document.getElementById('p')); player.show(movement); player.seek(20); player.select(9)`, { html, width: 600 });
    await settled(page);
    const found = await page.evaluate(() => {
      const { root } = player, x = (selector, i = 0) => { const box = root.querySelectorAll(selector)[i].getBoundingClientRect(); return box.x + box.width / 2; };
      return { play: x('.row > button') < x('select'), views: x('.views button') < x('.views button', 4), key: x('.key > span') < x('.key > span', 2), clock: x('.row > button') < x('.clock'),
        steps: x('.steps button') < x('.steps button', 1), times: x('.clock bdi') < x('.clock bdi', 1), ring: root.querySelector('.spot').getBoundingClientRect().x, sideways: document.documentElement.scrollWidth - innerWidth };
    });
    // The time line: its left end is the beginning.
    const box = await page.evaluate(() => { const { x, y, width, height } = player.slider.getBoundingClientRect(); return { x, y, width, height }; });
    await page.mouse.click(box.x + box.width * 0.1, box.y + box.height / 2);
    found.early = await page.evaluate(() => player.frame < 15);
    await page.keyboard.press('ArrowRight');
    await leave(page);
    return found;
  };
  const { ring, ...left } = await places('lang="ja"'), { ring: same, ...right } = await places('lang="ar" dir="rtl"');
  assert.deepEqual(left, { play: true, views: true, key: true, clock: true, steps: true, times: true, sideways: 0, early: true });
  assert.deepEqual(right, { play: false, views: false, key: false, clock: false, steps: true, times: true, sideways: 0, early: true });
  assert.equal(same, ring);
});

test('the element speaks the words it is given, also about a file it cannot read', parts.options, async () => {
  const page = await visit('<rangle-motion id="e"></rangle-motion>', `import '/motion-embed.js'; const e = document.getElementById('e'); e.load(new Uint8Array(20)); window.player = e.player; e.words = { unreadable: 'No se puede leer.', lang: 'es' }`);
  assert.ok((await spoken(page)).includes('No se puede leer.'));
  await leave(page);
});
