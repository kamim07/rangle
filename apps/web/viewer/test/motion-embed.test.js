import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test, { beforeEach } from 'node:test';

// As much of a browser as the element itself needs. What it shows is noted by a
// player without a screen.
globalThis.HTMLElement = class extends EventTarget {
  attributes = new Map();
  isConnected = false;
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  hasAttribute(name) { return this.attributes.has(name); }
  setAttribute(name, value) { this.change(name, String(value)); }
  removeAttribute(name) { this.change(name, null); }
  change(name, value) {
    const before = this.getAttribute(name);
    if (value === null) this.attributes.delete(name); else this.attributes.set(name, value);
    if (this.constructor.observedAttributes.includes(name)) this.attributeChangedCallback(name, before, value);
  }
  insert() { this.isConnected = true; this.connectedCallback(); }
  remove() { this.isConnected = false; this.disconnectedCallback(); }
};
globalThis.customElements = { get() {}, define() {} };
const { RangleMotionElement } = await import('../src/motion-embed.js');

let players, blind, files;
class Player extends EventTarget {
  constructor() { super(); players.push(this); }
  show(motion) { if (blind) return false; this.motion = motion; this.text = ''; return true; }
  clear(text = '') { this.motion = null; this.text = text; }
  dispose() { this.gone = true; }
}
RangleMotionElement.Player = Player;
const read = async name => new Uint8Array(await readFile(new URL(`../../../../testdata/motion/${name}.rgm`, import.meta.url)));
const A = await read('throw-standard'), B = await read('throw-gaps');
const wait = milliseconds => new Promise(resolve => setTimeout(resolve, milliseconds));

beforeEach(() => {
  players = [];
  blind = false;
  files = { 'a.rgm': [A, 1], 'b.rgm': [B, 1], 'slow-b.rgm': [B, 40], 'login.rgm': [new TextEncoder().encode('<html>'), 1] };
  globalThis.fetch = async (url, { signal }) => {
    const [bytes, delay] = files[url] ?? [null, 1];
    await wait(delay);
    signal.throwIfAborted();
    return { ok: !!bytes, status: bytes ? 200 : 404, headers: new Headers(), arrayBuffer: async () => bytes.slice().buffer };
  };
});
function element() {
  const made = new RangleMotionElement(), events = [];
  for (const type of ['ready', 'error']) made.addEventListener(type, () => events.push(type));
  return Object.assign(made, { events, shown: () => ({ 95: 'A', 76: 'B' })[made.player?.motion?.frames] ?? 'nothing' });
}

test('an element that is moved keeps its player and what it shows', async () => {
  for (const ask of [e => { e.load(A); e.insert(); }, e => { e.insert(); e.load(A); }, e => { e.load(B); e.insert(); e.load(A); }, async e => { e.load(B); e.insert(); e.setAttribute('src', 'a.rgm'); await wait(10); }]) {
    const e = element();
    await ask(e);
    const events = e.events.length;
    e.remove(); e.insert();
    await wait(10);
    assert.equal(e.shown(), 'A');
    assert.equal(e.events.length, events, 'moving is not loading');
    assert.equal(e.player.gone, undefined);
  }
});

test('an element that is taken out gives everything back and shows the same when it returns', async () => {
  for (const ask of [e => { e.load(A); e.insert(); }, e => { e.setAttribute('src', 'a.rgm'); e.insert(); }, e => { e.insert(); e.load(A); }]) {
    const e = element();
    ask(e);
    await wait(10);
    const first = e.player;
    e.remove();
    await wait(1);
    assert.equal(first.gone, true);
    assert.equal(e.player, null);
    e.insert();
    await wait(10);
    assert.equal(e.shown(), 'A');
  }
});

test('the last request wins, however long an earlier one takes', async () => {
  const e = element();
  e.insert();
  e.setAttribute('src', 'slow-b.rgm');
  await wait(5);
  assert.equal(e.load(A), true);
  await wait(60);
  assert.equal(e.shown(), 'A');
  assert.deepEqual(e.events, ['ready']);
  e.setAttribute('src', 'slow-b.rgm');
  e.setAttribute('src', 'a.rgm');
  await wait(60);
  assert.equal(e.shown(), 'A');
  // The same address again is a new request when something else came in between.
  e.load(B);
  e.setAttribute('src', 'a.rgm');
  await wait(10);
  assert.equal(e.shown(), 'A');
});

test('nothing is shown that does not belong to src', async () => {
  const e = element();
  e.setAttribute('src', 'a.rgm');
  e.insert();
  await wait(10);
  e.setAttribute('src', 'slow-b.rgm');
  assert.equal(e.shown(), 'nothing', 'not even while the next one is loading');
  await wait(60);
  assert.equal(e.shown(), 'B');
  for (const src of ['missing.rgm', 'login.rgm']) {
    e.setAttribute('src', src);
    await wait(10);
    assert.equal(e.shown(), 'nothing');
    assert.match(e.player.text, /ません(でした)?。$/, 'a sentence says why');
    assert.equal(e.events.at(-1), 'error');
  }
  // Asking for the same file again tries again.
  files['login.rgm'] = [A, 1];
  e.setAttribute('src', 'login.rgm');
  await wait(10);
  assert.equal(e.shown(), 'A');
  e.removeAttribute('src');
  assert.equal(e.shown(), 'nothing');
  assert.equal(e.load(new Uint8Array(20)), false);
  assert.equal(e.shown(), 'nothing');
});

test('an unreadable file is reported even before the element is in the page', async () => {
  const e = element();
  assert.equal(e.load(new Uint8Array(20)), false);
  assert.deepEqual(e.events, ['error']);
  e.insert();
  assert.match(e.player.text, /ません(でした)?。$/);
});

test('without a way to draw there is an error and no "ready"', async () => {
  blind = true;
  const e = element();
  e.setAttribute('src', 'a.rgm');
  e.insert();
  await wait(10);
  assert.deepEqual(e.events, ['error']);
});
