/**
 * Movements that somebody saved on this device, and the few answers that are
 * asked for only once. Nothing is written before somebody presses a button for
 * it, and nothing leaves the device from here.
 */

const NAME = 'rangle-anywhere', TABLE = 'movements';

const done = request => new Promise((resolve, reject) => {
  request.onsuccess = () => resolve(request.result);
  request.onerror = () => reject(request.error);
});

export class Shelf {
  constructor(database = globalThis.indexedDB) { this.database = database; }
  async open() {
    const request = this.database.open(NAME, 1);
    request.onupgradeneeded = () => { request.result.createObjectStore(TABLE, { keyPath: 'id' }); };
    return done(request);
  }
  /** One question in a transaction of its own. A save counts only when it has reached the disk. */
  async ask(mode, act) {
    const base = this.base ??= await this.open(), work = base.transaction(TABLE, mode), finished = new Promise((resolve, reject) => { work.oncomplete = resolve; work.onabort = work.onerror = () => reject(work.error); });
    const answer = await done(act(work.objectStore(TABLE)));
    await finished;
    return answer;
  }
  /** row: { id, saved, movements, marks }, where movements is a list of files. */
  save(row) { return this.ask('readwrite', table => table.put(row)); }
  delete(id) { return this.ask('readwrite', table => table.delete(id)); }
  /** The newest first; empty in a private window that has no such store. */
  async list() {
    try { return (await this.ask('readonly', table => table.getAll())).sort((a, b) => b.saved - a.saved); } catch { return []; }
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
/** Deletes everything this page keeps, apart from its programs. */
export async function forgetAll(database = globalThis.indexedDB, shelf) {
  shelf?.base?.close();
  if (shelf) shelf.base = null;
  try { localStorage.removeItem(KEY); } catch { /* nothing was kept */ }
  await done(database.deleteDatabase(NAME)).catch(() => {});
}
