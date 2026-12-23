import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import test from 'node:test';

const folder = new URL('../src/', import.meta.url), page = await readFile(new URL('../../web/capture.html', import.meta.url), 'utf8');
const names = (await readdir(folder)).filter(name => name.startsWith('capture-') || name === 'dom.js');
const sources = new Map(await Promise.all(names.map(async name => [name, await readFile(new URL(name, folder), 'utf8')])));

// Every way a browser offers to keep a picture, or to send one past the policy.
const FORBIDDEN = ['MediaRecorder', 'toBlob', 'toDataURL', 'convertToBlob', 'indexedDB', 'localStorage', 'sessionStorage', 'document.cookie', 'createObjectURL', 'FileReader',
  'showSaveFilePicker', 'getDirectory', 'serviceWorker', 'RTCPeerConnection', 'WebSocket', 'WebTransport', 'EventSource', 'XMLHttpRequest', 'sendBeacon',
  'captureStream', 'ImageCapture', 'getImageData', 'readPixels', 'BroadcastChannel', 'SharedWorker', 'innerHTML', 'eval('];

test('the capture page has no way to store or export a picture', () => {
  assert.ok(sources.size >= 14, 'finds the sources');
  for (const [name, text] of [...sources, ['capture.html', page]]) {
    for (const word of FORBIDDEN) assert.ok(!text.includes(word), `${name} contains ${word}`);
    assert.doesNotMatch(text, /\bcaches\b|\bdownload\b|navigator\.share/, name);
  }
});

test('pictures are made in one place and requests leave from known places', () => {
  const having = pattern => [...sources].filter(([, text]) => pattern.test(text)).map(([name]) => name).sort();
  assert.deepEqual(having(/createImageBitmap|transferToImageBitmap/), ['capture-camera.js']);
  // capture-pose.js paints over a person before it looks for others. That copy stays in its function.
  assert.deepEqual(having(/drawImage|OffscreenCanvas\(/), ['capture-camera.js', 'capture-pose.js']);
  // capture-api.js talks to the server, capture-files.js reads the files of the pose library, capture-pose.js tests the policy.
  assert.deepEqual(having(/(?<!\.)\bfetch\(|scope\.fetch\(/), ['capture-api.js', 'capture-files.js', 'capture-pose.js']);
  assert.deepEqual(having(/postMessage\(/), ['capture-detector.js', 'capture-worker.js']);
  const asks = name => [...sources.get(name).matchAll(/(?:await|return) (?:scope\.)?fetch\(([^,)]*[,)])/g)].map(match => match[1]);
  assert.deepEqual(asks('capture-pose.js'), ["'data:,"]);
  assert.deepEqual(asks('capture-files.js'), ['at(name)']);
  for (const [name, text] of sources) assert.doesNotMatch(text, /https?:\/\/(?!www\.w3\.org\/2000\/svg)/, `${name} names another origin`);
});

test('the page forbids every other origin by itself', () => {
  const policy = /http-equiv="Content-Security-Policy" content="([^"]+)"/.exec(page)[1];
  const rules = Object.fromEntries(policy.split(';').map(rule => rule.trim().split(/\s+(.*)/)));
  assert.equal(rules['default-src'], "'none'");
  assert.equal(rules['connect-src'], "'self'");
  assert.equal(rules['script-src'], "'self' 'wasm-unsafe-eval'");
  assert.equal(rules['worker-src'], "'self'");
  assert.equal(rules['form-action'], "'none'");
  assert.doesNotMatch(policy, /\*|https?:|unsafe-eval'(?<!'wasm-unsafe-eval')/);
  assert.ok(page.indexOf('Content-Security-Policy') < page.indexOf('<style'), 'before anything that loads');
  assert.match(page, /<meta name="referrer" content="no-referrer">/);
  assert.doesNotMatch(page, /https?:\/\//);
  assert.doesNotMatch(page, /\son[a-z]+=/, 'no inline handlers');
});

test('says what happens to pictures, and does not say more', () => {
  assert.ok(page.includes('画像はこの端末のメモリの中だけで処理し、保存も送信もしません。'));
  assert.ok(page.includes('送った内容を見る'));
  assert.match(page, /停止しても、相手が画面を写真や動画に撮っていた場合、その写しは消せません/);
  const words = page + [...sources.values()].join('');
  for (const word of ['匿名', '撮影しません', '世界初', '特定できません', '盗撮', '怪我', 'ケガ', '点数', 'スコア']) assert.ok(!words.includes(word), word);
});
