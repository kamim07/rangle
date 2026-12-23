import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import test from 'node:test';
import { GROUPS } from '../build-offline.mjs';
import { LOADED } from '../src/any-languages.js';

const folder = new URL('../src/', import.meta.url), read = name => readFile(new URL(`../../web/${name}`, import.meta.url), 'utf8');
const page = await read('anywhere.html'), names = (await readdir(folder)).filter(name => name.startsWith('any-') || name === 'dom.js');
const sources = new Map(await Promise.all(names.map(async name => [name, await readFile(new URL(name, folder), 'utf8')])));
const having = pattern => [...sources].filter(([, text]) => pattern.test(text)).map(([name]) => name).sort();

test('pictures exist in memory only', () => {
  for (const word of ['MediaRecorder', 'toBlob', 'toDataURL', 'convertToBlob', 'FileReader', 'captureStream', 'ImageCapture', 'getImageData', 'readPixels']) for (const [name, text] of sources) assert.ok(!text.includes(word), `${name} contains ${word}`);
  // any-eyes.js cuts out the parts that the pose model looks at, any-record.js draws lines over the live picture.
  assert.deepEqual(having(/drawImage|transferToImageBitmap|createImageBitmap/), ['any-eyes.js']);
  assert.deepEqual(having(/getContext\(/), ['any-eyes.js', 'any-record.js']);
});

test('what is stored and what leaves the page goes through one place each', () => {
  assert.deepEqual(having(/indexedDB|localStorage/), ['any-store.js']);
  assert.deepEqual(having(/navigator\.share|clipboard|createObjectURL|download:/), ['any-send.js']);
  // The sample figure, by its own address.
  assert.deepEqual(having(/(?<!\.)\bfetch\(/), ['any-page.js']);
  assert.deepEqual([...sources.get('any-page.js').matchAll(/fetch\((.*?)\)\)/g)].map(([, what]) => what), ["new URL('../motion-sample.rgm', import.meta.url"]);
  for (const word of ['sessionStorage', 'document.cookie', 'RTCPeerConnection', 'WebSocket', 'WebTransport', 'EventSource', 'XMLHttpRequest', 'sendBeacon', 'BroadcastChannel', 'innerHTML', 'insertAdjacentHTML', 'eval(']) for (const [name, text] of sources) assert.ok(!text.includes(word), `${name} contains ${word}`);
  for (const [name, text] of sources) assert.doesNotMatch(text, /https?:\/\/(?!www\.w3\.org\/2000\/svg)/, `${name} names another origin`);
});

test('the page forbids every other origin by itself, with the same policy as the camera page', async () => {
  const policy = text => /http-equiv="Content-Security-Policy" content="([^"]+)"/.exec(text)[1];
  assert.equal(policy(page), policy(await read('capture.html')));
  assert.ok(page.indexOf('Content-Security-Policy') < page.indexOf('<style'), 'before anything that loads');
  assert.match(page, /<meta name="referrer" content="no-referrer">/);
  assert.doesNotMatch(page, /https?:\/\/|\son[a-z]+=/);
});

test('the pages work without a network after the first visit', async () => {
  const scripts = [page, await read('motion.html')].flatMap(text => [...text.matchAll(/ src="\.\/([^"]+)"/g)].map(([, name]) => name));
  assert.equal(scripts.length, 3);
  for (const name of ['anywhere.html', 'motion.html', ...scripts, ...LOADED.map(code => `viewer/any-words-${code}.js`), 'motion-sample.rgm', 'viewer/engine-worker.js']) assert.ok(GROUPS.pages.includes(name), name);
});

test('all words come from any-words.js', () => {
  // Signs, the name of the program and what is there before a script has run.
  const text = page.replace(/<style>.*?<\/style>|<noscript>.*?<\/noscript>|<p id="late">.*?<\/p>|<!--.*?-->|<[^>]+>/gs, ' ').replace(/\s+/g, ' ').trim();
  assert.equal(text, 'rangle rangle');
  for (const [name, source] of sources) if (!/any-(words(-[\w-]+)?|languages)\.js/.test(name)) assert.doesNotMatch(source, /[\u3040-\u30ff\u4e00-\u9fff]/, name);
});
