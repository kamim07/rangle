/**
 * Files of this site that a device keeps. They are stored under their SHA-256,
 * so two versions of a page can be there at the same time and share what did
 * not change. Used by the page (offline.js) and by the worker (offline-worker.js).
 */

/** code is a key of OFFLINE_REASONS in offline.js. */
export class OfflineError extends Error {
  constructor(code, message) { super(message); this.name = 'OfflineError'; this.code = code; }
}

export class Store {
  /** folder is the address of the pages. Other folders of the same origin have a store of their own. */
  constructor(folder) {
    this.folder = folder;
    this.name = `rangle-motion ${folder.pathname}`;
  }
  key(hash) { return new URL(`motion-offline/${hash}`, this.folder).href; }
  open() { return caches.open(this.name); }
  get(hash) { return caches.match(this.key(hash), { cacheName: this.name }); }

  /**
   * Fetches a file and stores it if it is complete and the right one. told gets
   * the number of bytes of each piece. After an interruption it goes on where it
   * stopped, because the model of 30 MB may never arrive in one piece. The query
   * keeps the request out of the worker, which browsers stop after some minutes.
   */
  async fetch(name, [, size, hash], { signal, told = () => {} } = {}) {
    const url = new URL(name, this.folder), data = new Uint8Array(size);
    url.search = '?store';
    let at = 0, idle = 0;
    while (at < size) {
      const before = at;
      try {
        const response = await fetch(url, { cache: 'no-cache', credentials: 'same-origin', signal, headers: at ? { Range: `bytes=${at}-` } : {} });
        if (!response.ok) throw response.status < 500 ? new OfflineError('files_differ', `${name} answered ${response.status}`) : new Error(`answered ${response.status}`);
        if (at && response.status !== 206) { told(-at); at = 0; }
        for (const reader = response.body.getReader(); ;) {
          const { value, done } = await reader.read();
          if (done) break;
          if (at + value.length > size) { void reader.cancel(); throw new OfflineError('files_differ', `${name} is longer than ${size} bytes`); }
          data.set(value, at);
          at += value.length;
          told(value.length);
        }
        if (at < size) throw new Error('ended early');
      } catch (error) {
        if (error instanceof OfflineError || signal?.aborted) throw error;
        idle = at > before ? 0 : idle + 1;
        if (!at || idle > 2) throw new OfflineError('no_network', `${name}: ${error.message}`);
        await new Promise(done => setTimeout(done, 500 * 2 ** idle));
      }
    }
    const sum = [...new Uint8Array(await crypto.subtle.digest('SHA-256', data))].map(byte => byte.toString(16).padStart(2, '0')).join('');
    if (sum !== hash) throw new OfflineError('files_differ', `${name} is not the file of this version`);
    try {
      await (await this.open()).put(this.key(hash), new Response(data));
    } catch (error) { throw new OfflineError('no_space', `${name}: ${error.message}`); }
  }

  /** The groups that somebody wanted to have on this device. */
  async wanted() { return await (await this.get('wanted'))?.json() ?? []; }
  async want(groups) {
    const all = [...new Set([...await this.wanted(), ...groups])];
    await (await this.open()).put(this.key('wanted'), new Response(JSON.stringify(all)));
  }

  /** Deletes what is not in this list of files. */
  async clean(files) {
    const keep = new Set([...Object.values(files).map(([, , hash]) => this.key(hash)), this.key('wanted')]), cache = await this.open();
    for (const { url } of await cache.keys()) if (!keep.has(url)) await cache.delete(url);
  }
}
