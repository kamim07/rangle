/**
 * What this page keeps on this device: what was recorded or marked here, what
 * somebody saved, and the few answers that are asked for only once. Nothing
 * leaves the device from here.
 *
 * Phones close pages that are not in front, without asking and without telling
 * the page. So whatever was made here is written at once, not only when somebody
 * thinks of saving it, and stays until somebody deletes it.
 */

const NAME = 'rangle-anywhere', TABLE = 'movements';

const done = request => new Promise((resolve, reject) => {
  request.onsuccess = () => resolve(request.result);
  request.onerror = () => reject(request.error);
});

export class Shelf {
  constructor(database = globalThis.indexedDB) {
    this.database = database;
    this.base = null;
    this.loose = new Map(); // rows that could not be written: they exist as long as this page does
  }
  async open(create) {
    const request = this.database.open(NAME, 1);
    // Whoever only looks must not leave an empty store behind where everything was deleted.
    request.onupgradeneeded = () => { if (create) request.result.createObjectStore(TABLE, { keyPath: 'id' }); else request.transaction.abort(); };
    const base = await done(request);
    // Another tab deletes everything. As long as this one held on, nothing would be deleted there, and nobody would hear why.
    base.onversionchange = () => { base.close(); if (this.base === base) this.base = null; };
    return base;
  }
  /** One question in a transaction of its own. A row counts as written only when it has reached the disk. */
  async ask(mode, act, create = true) {
    if (!this.base) {
      const base = await this.open(create);
      if (this.base) base.close(); else this.base = base;
    }
    const work = this.base.transaction(TABLE, mode), finished = new Promise((resolve, reject) => { work.oncomplete = resolve; work.onabort = work.onerror = () => reject(work.error); });
    const answer = await done(act(work.objectStore(TABLE)));
    await finished;
    return answer;
  }
  /** Resolves to whether the row is on the device now. If not, it stays in the list as long as the page is open. */
  async save(row) {
    try {
      await this.ask('readwrite', table => table.put(row));
      this.loose.delete(row.id);
      // Asks the browser not to delete it when the device runs short of space. It may say no.
      void globalThis.navigator?.storage?.persist?.().catch(() => {});
      return true;
    } catch (error) {
      console.error(error);
      this.loose.set(row.id, row);
      return false;
    }
  }
  async delete(id) {
    const loose = this.loose.delete(id);
    try { await this.ask('readwrite', table => table.delete(id)); } catch (error) { if (!loose) throw error; }
  }
  /** All rows, the newest first. A private window may have no store; then these are the loose ones. */
  async list() {
    const rows = await this.ask('readonly', table => table.getAll(), false).catch(() => []);
    return [...rows.filter(({ id }) => !this.loose.has(id)), ...this.loose.values()].sort((a, b) => b.saved - a.saved);
  }
}

/** Small answers: the language, the height and how to record. A browser that refuses to keep them only asks again. */
const KEY = 'rangle-anywhere';
export function recall() {
  try { const known = JSON.parse(localStorage.getItem(KEY)); return known && typeof known === 'object' ? known : {}; } catch { return {}; }
}
export function remember(answers) {
  try { localStorage.setItem(KEY, JSON.stringify({ ...recall(), ...answers })); } catch { /* asked again next time */ }
}

/** Deletes everything this page keeps, apart from its programs, and lets the other tabs know. */
export async function forgetAll(shelf) {
  shelf.loose.clear();
  // The rows themselves first: this works at once, whatever other tabs do.
  await shelf.ask('readwrite', table => table.clear(), false).catch(() => {});
  shelf.base?.close();
  shelf.base = null;
  // Other tabs hear of a removal only if there was something to remove.
  try { localStorage.setItem(KEY, '{}'); localStorage.removeItem(KEY); } catch { /* nothing was kept */ }
  const request = shelf.database?.deleteDatabase(NAME);
  // A tab that does not let go keeps an empty store until it is closed. Nobody has to wait for that.
  if (request) await Promise.race([done(request).catch(() => {}), new Promise(resolve => { request.onblocked = resolve; })]);
}
/** Calls act when another tab has deleted everything: this one still holds in memory what it shows. */
export function onForgotten(act) {
  addEventListener('storage', ({ key, newValue }) => { if (key === KEY && newValue === null) act(); });
}
