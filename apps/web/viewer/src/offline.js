import { OfflineError, Store } from './offline-store.js';

/**
 * Keeps the pages, the solver and the pose model on this device, so that they
 * open without a network:
 *
 *   const offline = await Offline.start();         // null: this page works as without it
 *   await offline?.keep(['engine', 'pose'], { progress: (done, all) => … });
 *   await offline?.status();
 *   await offline?.forget();
 *
 * Only files of this site are stored, never a recording, a movement or a link.
 * start comes before the first worker of a page is made: on a file server that
 * sends no security policy, the pose model runs in a worker only with it.
 */
export { OfflineError };

export const OFFLINE_REASONS = Object.freeze({
  no_network: { ja: '通信が途切れました。もう一度始めると、続きから保存します', en: 'The connection was lost. Start again to continue where it stopped.' },
  files_differ: { ja: 'サーバーのファイルが入れ替わっています。ページを読み込み直してください', en: 'The files on the server have changed. Load the page again.' },
  not_listed: { ja: 'このサイトには必要なファイルがありません。管理者に連絡してください', en: 'This site does not have the files that are needed. Contact its operator.' },
  no_space: { ja: 'この端末の空き容量が足りません', en: 'There is not enough free space on this device.' },
});

const folder = new URL('../', import.meta.url);

/** One question to a service worker, and its answer. */
const ask = (worker, question, patience = 4000) => new Promise((resolve, reject) => {
  const { port1, port2 } = new MessageChannel(), timer = setTimeout(() => reject(new Error('no answer')), patience);
  port1.onmessage = ({ data }) => { clearTimeout(timer); port1.close(); resolve(data); };
  worker.postMessage(question, [port2]);
});

export class Offline {
  /**
   * Resolves as soon as the files of the pages are stored and this page is
   * looked after, or with null when that is not possible. patience is how many
   * milliseconds a browser may take that does nothing; loading how many on the
   * first visit, once the files are on their way: a megabyte takes 20 seconds
   * where the network is slow. Meanwhile the page works as without this.
   */
  static async start({ patience = 8000, loading = 180_000, workers = globalThis.navigator?.serviceWorker, reload = () => location.reload() } = {}) {
    if (!workers) return null;
    const limit = new AbortController();
    let timer;
    const wait = time => { clearTimeout(timer); timer = setTimeout(() => limit.abort(new Error('too late')), time); };
    wait(patience);
    try {
      return await Promise.race([Offline.begin(workers, reload, limit.signal, () => wait(loading)), new Promise((_, reject) => limit.signal.addEventListener('abort', reject))]);
    } catch { return null; } finally { clearTimeout(timer); }
  }
  static async begin(workers, reload, limit, arriving) {
    const taken = new Promise(resolve => workers.addEventListener('controllerchange', resolve, { once: true }));
    const registration = await workers.register(new URL('motion-offline.js', folder), { updateViaCache: 'none' });
    if (!workers.controller && registration.installing) arriving();
    if (workers.controller && registration.waiting && !limit.aborted && await ask(registration.waiting, 'replace')) {
      // Nothing has happened on this page yet, so it can begin again with the new version. Later it could not.
      await taken;
      if (!limit.aborted) {
        reload();
        return new Promise(() => {});
      }
    }
    if (!workers.controller) {
      // An installation that has failed ends as "redundant", and nothing would come of waiting any longer.
      const { installing } = registration, failed = new Promise((_, reject) => installing?.addEventListener('statechange', () => {
        if (installing.state === 'redundant' && !registration.active) reject(new Error('not installed'));
      }));
      const { active } = await Promise.race([workers.ready, failed]);
      if (active.state === 'activated') void ask(active, 'claim').catch(() => {});
      if (!workers.controller) await taken;
    }
    return new Offline(registration, await ask(workers.controller, 'list'));
  }

  constructor(registration, files, store = new Store(folder)) { Object.assign(this, { registration, files, store }); }

  /** Per group: bytes of all its files, bytes of those stored here, and whether that is all. */
  async status() {
    const groups = {};
    for (const [group, size, hash] of Object.values(this.files)) {
      const row = groups[group] ??= { bytes: 0, stored: 0, complete: true }, there = await this.store.get(hash);
      row.bytes += size;
      if (there) row.stored += size; else row.complete = false;
    }
    return groups;
  }

  /**
   * Stores groups for good. progress gets the bytes that are there and those of
   * all files of the groups. Files that are complete stay when it is interrupted.
   */
  async keep(wanted, { signal, progress = () => {} } = {}) {
    // The pages are missing when everything was deleted on this same page before.
    const groups = [...new Set(['pages', ...wanted])], files = Object.entries(this.files).filter(([, [group]]) => groups.includes(group)), missing = [];
    for (const group of wanted) if (!files.some(([, file]) => file[0] === group)) throw new OfflineError('not_listed', group);
    const all = files.reduce((sum, [, [, size]]) => sum + size, 0);
    let done = 0;
    for (const row of files) if (await this.store.get(row[1][2])) done += row[1][1]; else missing.push(row);
    progress(done, all);
    // Asks the browser not to delete the files when the device runs short of space. It may say no.
    void navigator.storage?.persist?.().catch(() => {});
    const { quota, usage } = await navigator.storage?.estimate?.() ?? {};
    if (quota - usage < all - done) throw new OfflineError('no_space', `${all - done} bytes are needed`);
    for (const [name, file] of missing.sort(([, a], [, b]) => a[1] - b[1])) await this.store.fetch(name, file, { signal, told: bytes => progress(done += bytes, all) });
    await this.store.want(wanted);
    // Another tab may have deleted everything meanwhile. Then what arrived since goes, too.
    const now = await this.status(), { serviceWorker } = navigator;
    if (groups.some(group => now[group]?.complete === false) || serviceWorker && !await serviceWorker.getRegistration(folder)) {
      await this.forget();
      throw new OfflineError('files_differ', 'deleted while it was stored');
    }
  }

  /** Deletes everything. The next visit begins as if it were the first. */
  async forget() {
    await caches.delete(this.store.name);
    await this.registration.unregister();
  }
}
