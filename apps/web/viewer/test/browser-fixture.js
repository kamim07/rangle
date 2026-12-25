import { sourceOf, stage } from './browser.js';

// A page for parts of the replay that are run from their sources.

const pages = {};
export const parts = stage((name, path) => pages[path] ? { body: pages[path], type: 'text/html; charset=utf-8' }
  : name === 'pair-fixture.js' ? new URL(name, import.meta.url) : name.endsWith('.js') ? sourceOf(name) : new URL(`../../../../testdata/motion/${name}`, import.meta.url));

/** Opens a page with this body and module script. The script says window.ready = true when it is done. */
export async function visit(body, script, { width = 390, height = 664, html = 'lang="ja"', prepare, ...look } = {}) {
  pages['/'] = `<!doctype html><html ${html}><meta charset="utf-8"><meta name="viewport" content="width=device-width"><link rel="icon" href="data:,">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src data:; style-src 'unsafe-inline'">
    <style>body{margin:0;background:#101010}</style>${body}<script type="module">${script};window.ready = true;</script>`;
  const page = await parts.browser.newPage({ viewport: { width, height }, hasTouch: width < 900, isMobile: width < 900, reducedMotion: 'reduce', ...look });
  page.setDefaultTimeout(20_000);
  page.asked = []; // everything that the browser asked for, to see that it asked nobody else
  page.on('pageerror', error => { page.broken = error; });
  page.on('request', request => { page.asked.push(request.url()); });
  if (prepare) await page.addInitScript(prepare);
  await page.goto(parts.home);
  await page.waitForFunction(() => window.ready);
  return page;
}
export async function leave(page) {
  const { broken } = page;
  await page.close();
  if (broken) throw broken;
}
/** Waits until everything that was asked for is on the screen. */
export const settled = page => page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
