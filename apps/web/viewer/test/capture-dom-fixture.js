import { readFile } from 'node:fs/promises';

const page = await readFile(new URL('../../web/capture.html', import.meta.url), 'utf8');

/** As much of an element as the capture page uses. */
class Element extends EventTarget {
  constructor(tag, id = '') {
    super();
    Object.assign(this, { tag, id, children: [], own: '', hidden: false, disabled: false, value: '', dataset: {}, style: {}, attributes: new Map(), width: 300, height: 150 });
  }
  get textContent() { return this.own + this.children.map(child => typeof child === 'string' ? child : child.textContent).join(''); }
  set textContent(text) { this.children = []; this.own = String(text); }
  get childElementCount() { return this.children.length; }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.own = ''; this.children = children; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  toggleAttribute(name, on) { if (on) this.attributes.set(name, ''); else this.attributes.delete(name); }
  querySelectorAll(tag) { return this.children.flatMap(child => child.tag ? [...child.tag === tag ? [child] : [], ...child.querySelectorAll(tag)] : []); }
  querySelector(tag) { return this.querySelectorAll(tag)[0] ?? null; }
  get isConnected() { return true; }
  closest() { return null; }
  focus() { document.activeElement = this; }
  scrollIntoView() {}
  showModal() { this.open = true; }
  close() { this.open = false; }
  getBoundingClientRect() { return { width: 300, height: 150 }; }
  getContext() { return new Proxy({}, { get: () => () => {}, set: () => true }); }
}

/** A document with everything that has an id in capture.html, hidden or not as written there. What is in closing runs before it disappears. */
export function openPage(t) {
  const nodes = new Map(), before = {}, closing = [];
  for (const [, tag, rest] of page.matchAll(/<(\w+)((?:\s[^<>]*)? id="[^"]+"[^<>]*)>/g)) {
    const node = new Element(tag, / id="([^"]+)"/.exec(rest)[1]);
    node.hidden = / hidden\b/.test(rest);
    node.disabled = / disabled\b/.test(rest);
    nodes.set(node.id, node);
  }
  for (const [form, tag] of [['join-form', 'button'], ['session', 'h2'], ['record', 'h2'], ['result', 'h2'], ['start', 'h2'], ['welcome', 'h2'], ['share', 'h2']]) nodes.get(form).append(new Element(tag, `${form}-first`));
  const document = Object.assign(new EventTarget(), { hidden: false, activeElement: null, documentElement: new Element('html'), createElement: tag => new Element(tag), createElementNS: (_, tag) => new Element(tag),
    getElementById: id => { if (!nodes.has(id)) throw new Error(`capture.html has no ${id}`); return nodes.get(id); } });
  const target = new EventTarget(), globals = { document, location: { hash: '', hostname: 'rangle.example', href: 'https://rangle.example/demo/capture.html', pathname: '/demo/capture.html', reload() {} },
    history: { replaceState() {} }, matchMedia: () => ({ matches: true }), devicePixelRatio: 1, addEventListener: (...all) => target.addEventListener(...all), removeEventListener: (...all) => target.removeEventListener(...all), isSecureContext: true };
  for (const [name, value] of Object.entries(globals)) {
    before[name] = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  }
  t.after(() => { for (const act of closing) act(); for (const [name, old] of Object.entries(before)) if (old) Object.defineProperty(globalThis, name, old); else delete globalThis[name]; });
  return { $: id => document.getElementById(id), document, closing };
}

/** Waits until something is true, looking often. */
export async function until(true_, patience = 5000) {
  for (const end = performance.now() + patience; ;) {
    const value = true_();
    if (value) return value;
    if (performance.now() > end) throw new Error(`waited in vain for ${true_}`);
    await new Promise(resolve => setTimeout(resolve, 10));
  }
}
