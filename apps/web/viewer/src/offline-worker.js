import { Store } from './offline-store.js';

/* global FILES -- name → [group, size, SHA-256], written by build-offline.mjs */

/**
 * The service worker of the pages that work without a server. It touches only
 * the files in its list and sends nothing anywhere by itself.
 *
 * A new version is downloaded and checked completely before it replaces the old
 * one; until then the old one goes on, and an interrupted download continues
 * where it stopped. Stored files of two versions are never mixed.
 */

// A worker does not hear its own requests, so it needs no query. Without one, most servers answer that a file
// which the page has just loaded is still the same, and it does not travel a second time.
const folder = new URL('./', self.location.href), store = new Store(folder, '');
const TYPES = { html: 'text/html; charset=utf-8', js: 'text/javascript; charset=utf-8', wasm: 'application/wasm' };

/**
 * The same policy as in internal/appserver/motion.go. File servers send none, and
 * a worker does not obey that of its page, only the one that comes with its own
 * script. The pose library runs in a worker and tries to report its use to its
 * maker; with this header the browser refuses.
 */
const POLICY = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; img-src 'self' data: blob:; " +
  "media-src 'self' blob:; style-src 'self' 'unsafe-inline'; worker-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'";
const guarded = name => /-worker\.js$|\.html$/.test(name);

function dressed(name, body) {
  const headers = { 'Content-Type': TYPES[name.split('.').at(-1)] ?? 'application/octet-stream', 'X-Content-Type-Options': 'nosniff' };
  if (guarded(name)) Object.assign(headers, { 'Content-Security-Policy': POLICY, 'Referrer-Policy': 'no-referrer' });
  return new Response(body, { headers });
}

async function answer(name, request) {
  const [group, , hash] = FILES[name];
  // Half a group is not used: the other half would come from the server, perhaps in another version.
  const whole = group === 'pages' || (await store.wanted().catch(() => [])).includes(group);
  const stored = whole && await store.get(hash).catch(() => null);
  if (stored) return dressed(name, stored.body);
  const response = await fetch(request);
  // Whatever type the file server gives: browsers refuse a script with the wrong one.
  return response.ok && !response.redirected ? dressed(name, response.body) : response;
}

self.addEventListener('install', event => event.waitUntil((async () => {
  const groups = ['pages', ...await store.wanted()];
  for (const [name, file] of Object.entries(FILES)) if (groups.includes(file[0]) && !await store.get(file[2])) await store.fetch(name, file);
})()));

self.addEventListener('activate', event => event.waitUntil(store.clean(FILES).then(() => self.clients.claim())));

self.addEventListener('fetch', event => {
  const { method, url } = event.request, { origin, pathname, search } = new URL(url);
  if (method !== 'GET' || origin !== folder.origin || !pathname.startsWith(folder.pathname) || search === '?store') return;
  // Some file servers leave .html out of the addresses of pages.
  const path = pathname.slice(folder.pathname.length) || 'index.html', name = [path, `${path}.html`].find(name => Object.hasOwn(FILES, name));
  if (name) event.respondWith(answer(name, event.request));
});

const requests = {
  list: () => FILES,
  /** For a page that was loaded without this worker, for example with "reload everything". */
  claim: () => self.clients.claim(),
  /** Lets this version replace the old one if no other page would notice. */
  async replace() {
    const pages = (await self.clients.matchAll({ type: 'window', includeUncontrolled: true })).filter(({ url }) => url.startsWith(folder.href));
    if (pages.length > 1) return false;
    void self.skipWaiting();
    return true;
  },
};
self.addEventListener('message', event => event.waitUntil((async () => event.ports[0].postMessage(await requests[event.data]() ?? null))()));
