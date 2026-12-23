/**
 * Files of this site that a device keeps. They are stored under their SHA-256,
 * so two versions of a page can be there at the same time and share what did
 * not change. Used by the page (offline.js) and by the worker (offline-worker.js).
 */

/** code is a key of OFFLINE_REASONS in offline.js. */
export class OfflineError extends Error {
  constructor(code, message) { super(message); this.name = 'OfflineError'; this.code = code; }
}

const PIECE = 4e6; // bytes
const QUIET = 20000; // milliseconds without a byte; a weak signal keeps connections open that deliver nothing

export class Store {
  /**
   * folder is the address of the pages. Other folders of the same origin have a
   * store of their own. query keeps the requests of a page out of the worker,
   * which browsers stop after some minutes.
   */
  constructor(folder, query = '?store') {
    Object.assign(this, { folder, query });
    this.name = `rangle-motion ${folder.pathname}`;
  }
  key(hash) { return new URL(`motion-offline/${hash}`, this.folder).href; }
  open() { return caches.open(this.name); }
  get(hash) { return caches.match(this.key(hash), { cacheName: this.name }); }

  /**
   * Fetches a file and stores it if it is complete and the right one. told gets
   * the number of bytes of each piece. After an interruption it goes on where it
   * stopped, also when the page was closed meanwhile, because the model of 30 MB
   * may never arrive in one piece.
   */
  async fetch(name, [, size, hash], { signal, told = () => {}, quiet = QUIET } = {}) {
    const url = new URL(name, this.folder), data = new Uint8Array(size), pieces = this.pieces(hash);
    url.search = this.query;
    let at = 0, idle = 0;
    for (let next; (next = await pieces.get(at))?.length && at + next.length <= size; at += next.length) data.set(next, at);
    let saved = at;
    const save = async () => { if (at > saved) saved = await pieces.put(saved, data.slice(saved, at)) ? at : saved; };
    if (at) told(at);
    while (at < size) {
      const before = at, patience = new AbortController(), stop = () => patience.abort(signal.reason);
      let timer;
      const heard = () => { clearTimeout(timer); timer = setTimeout(() => patience.abort(new Error('nothing arrives')), quiet); };
      signal?.addEventListener('abort', stop);
      if (signal?.aborted) stop();
      heard();
      try {
        const response = await fetch(url, { cache: 'no-cache', credentials: 'same-origin', signal: patience.signal, headers: at ? { Range: `bytes=${at}-` } : {} });
        if (!response.ok) throw response.status < 500 ? new OfflineError('files_differ', `${name} answered ${response.status}`) : new Error(`answered ${response.status}`);
        if (at && response.status !== 206) { told(-at); at = saved = 0; }
        for (const reader = response.body.getReader(); ;) {
          const { value, done } = await reader.read();
          if (done) break;
          heard();
          if (at + value.length > size) { void reader.cancel(); throw new OfflineError('files_differ', `${name} is longer than ${size} bytes`); }
          data.set(value, at);
          at += value.length;
          told(value.length);
          if (at - saved >= PIECE && at < size) await save();
        }
        if (at < size) throw new Error('ended early');
      } catch (error) {
        if (error instanceof OfflineError) throw error;
        await save();
        if (signal?.aborted) throw error;
        idle = at > before ? 0 : idle + 1;
        if (!at || idle > 2) throw new OfflineError('no_network', `${name}: ${error.message}`);
        await new Promise(done => setTimeout(done, 500 * 2 ** idle));
      } finally {
        clearTimeout(timer);
        signal?.removeEventListener('abort', stop);
      }
    }
    const sum = [...new Uint8Array(await crypto.subtle.digest('SHA-256', data))].map(byte => byte.toString(16).padStart(2, '0')).join('');
    await pieces.drop(); // before the whole file is stored: a device may not have room for both
    if (sum !== hash) throw new OfflineError('files_differ', `${name} is not the file of this version`);
    try {
      await (await this.open()).put(this.key(hash), new Response(data));
    } catch (error) { throw new OfflineError('no_space', `${name}: ${error.message}`); }
  }

  /**
   * What has arrived of a file, each piece under the place where it begins. So
   * two tabs that load the same file cannot spoil each other's work.
   */
  pieces(hash) {
    const key = at => this.key(`${hash}-${at}`);
    return {
      get: async at => { const piece = await this.get(`${hash}-${at}`).catch(() => null); return piece && new Uint8Array(await piece.arrayBuffer()); },
      // Without room for it the download goes on, and only starts anew after an interruption.
      put: async (at, bytes) => { try { await (await this.open()).put(key(at), new Response(bytes)); return true; } catch { return false; } },
      drop: async () => { try { const cache = await this.open(); for (const { url } of await cache.keys()) if (url.startsWith(key(''))) await cache.delete(url); } catch { /* the next version clears it away */ } },
    };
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
