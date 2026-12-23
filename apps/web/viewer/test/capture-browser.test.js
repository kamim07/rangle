import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { sourceOf, stage } from './browser.js';

// What only a browser can answer: whether the staff page fits on a small screen with
// large text, and whether its status line covers what has the focus. The page runs from
// its sources. Without Playwright and Chromium these tests are skipped.

const staff = stage(async name => {
  if (name === 'me') return { body: '{"identity":{"account":{"id":"club","name":"Club"},"staff":{"username":"coach"}}}', type: 'application/json' };
  if (name === 'takes') return { body: '{"takes":[],"next_cursor":""}', type: 'application/json' };
  if (name === 'capture.html') return { body: (await readFile(new URL(`../../web/${name}`, import.meta.url), 'utf8')).replace('./viewer/capture.js', './viewer/capture-page.js') };
  return sourceOf(name);
});

/** The staff page with every section open at once. */
async function open(width, height) {
  const page = await (await staff.browser.newContext({ viewport: { width, height }, reducedMotion: 'reduce' })).newPage();
  await page.goto(`${staff.home}/demo/capture.html`);
  await page.waitForSelector('#start:not([hidden])');
  await page.evaluate(() => {
    for (const id of ['session', 'timer', 'solve-form', 'height-again', 'result', 'save', 'share', 'new-link', 'stopping', 'only-here', 'wait-more']) document.getElementById(id).hidden = false;
    document.querySelector('#status').textContent = '計算が終わりました。動きを確かめてください。';
  });
  return page;
}

test('every form fits on a small screen, with large text as well', staff.options, async () => {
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

test('the status line never covers what has the focus', staff.options, async () => {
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
