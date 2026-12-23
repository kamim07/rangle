import { readFile } from 'node:fs/promises';
import { sourceOf, stage } from './browser.js';

/**
 * anywhere.html from its sources in a browser, with a camera that films an
 * artificial athlete at a mirror, a detector that knows where the joints are,
 * and a solver with prepared answers (test/any). Everything between them is real.
 */
const WEB = new URL('../../web/', import.meta.url), PREPARED = new URL('any/', import.meta.url), SENTENCES = new URL('../../../../testdata/motion/', import.meta.url);
const INSTEAD = { 'capture-camera.js': 'fake-camera.js', 'capture-detector.js': 'fake-detector.js', 'engine-worker.js': 'fake-engine.js' };

export const any = stage(async name => {
  if (name === 'anywhere.html') return { body: (await readFile(new URL(name, WEB), 'utf8')).replace('./viewer/any.js', './viewer/any-page.js') };
  if (INSTEAD[name]) return new URL(INSTEAD[name], PREPARED);
  if (name.endsWith('reasons.json')) return new URL(name, SENTENCES);
  return name === 'motion-sample.rgm' ? new URL(name, WEB) : /\.(rgk|rgm|json)$/.test(name) ? new URL(name, PREPARED) : sourceOf(name);
}, 120_000);
export const address = () => `${any.home}/any/place/anywhere.html`;

/** What a motion sensor of a phone reports that stands upright. */
export const upright = () => setInterval(() => {
  const event = new Event('devicemotion');
  event.accelerationIncludingGravity = { x: -0.02, y: 9.81, z: 0.08 };
  dispatchEvent(event);
}, 20);
/** For questions that are not about the figure: drawing it takes most of the time where no graphics card helps. */
export const flat = () => { HTMLCanvasElement.prototype.getContext = new Proxy(HTMLCanvasElement.prototype.getContext, { apply: (get, canvas, [kind, ...rest]) => kind === '2d' ? Reflect.apply(get, canvas, [kind, ...rest]) : null }); };
