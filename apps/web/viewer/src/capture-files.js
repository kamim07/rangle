import { Patience } from './capture-patience.js';
import { at, explained, PoseError } from './capture-pose.js';

const SILENCE = 30000; // milliseconds without a single byte
const RETRIES = [0, 1000, 4000]; // milliseconds before each attempt
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));

/** What the first visit loads, for telling people before they do it over a mobile network. */
export const MEGABYTES = 45;

/** Loads one file and says how much of it has arrived. */
async function load(name, heard, stopped) {
  const control = new AbortController(), stop = () => control.abort(), patience = new Patience(SILENCE, stop);
  stopped.addEventListener('abort', stop);
  try {
    const response = await fetch(at(name), { credentials: 'omit', signal: control.signal });
    if (response.status === 404) throw new PoseError('model_missing', '姿勢を読み取るためのファイルがサーバーにありません。管理者に連絡してください。');
    if (!response.ok) throw new Error(`${name} answered ${response.status}`);
    const size = Number(response.headers.get('Content-Length')) || 0, parts = [];
    let got = 0;
    for (const reader = response.body.getReader(); ;) {
      const { done, value } = await reader.read();
      if (done) return new Blob(parts);
      patience.heard();
      parts.push(value);
      got += value.length;
      heard(got, Math.max(got, size));
    }
  } finally {
    patience.stop();
    stopped.removeEventListener('abort', stop);
  }
}

/**
 * The two large files of the pose library, the model and its runtime. The page
 * loads each of them once and hands it to every worker. Workers that load for
 * themselves would do so again and again: browsers do not keep files of this
 * size in private windows. It also means that a worker can be replaced while
 * the connection is gone.
 */
export class PoseFiles {
  constructor() {
    this.loaded = new Map();
    this.progress = new Map();
    this.control = new AbortController();
  }
  /** name is "heavy" or "full". A blob costs the page no memory of its own. */
  model(name) { return this.once(`pose_landmarker_${name}.task`, blob => blob); }
  /** kind is "module_" for module workers and "" for the page. */
  runtime(kind) { return this.once(`vision_wasm_${kind}internal.wasm`, async blob => WebAssembly.compile(await blob.arrayBuffer())); }

  once(name, prepare) {
    if (!this.loaded.has(name)) {
      const ready = this.fetch(name).then(prepare);
      this.loaded.set(name, ready);
      ready.catch(() => this.loaded.delete(name)); // so that the next attempt can succeed
    }
    return this.loaded.get(name);
  }
  /** Loads nothing more. What has arrived completely stays for the next time. */
  stop() {
    this.control.abort();
    this.control = new AbortController();
  }
  async fetch(name) {
    const { signal } = this.control;
    for (const [attempt, wait] of RETRIES.entries()) {
      await pause(wait);
      if (signal.aborted) break;
      try {
        return await load(name, (got, size) => this.tell(name, got, size), signal);
      } catch (error) {
        if (signal.aborted) break;
        if (error instanceof PoseError) throw error;
        if (attempt === RETRIES.length - 1) throw Object.assign(explained(error), { code: 'not_loaded' });
      }
    }
    throw new PoseError('closed', '計算を止めました。');
  }
  tell(name, got, size) {
    this.progress.set(name, [got, size]);
    const rows = [...this.progress.values()], sum = k => rows.reduce((total, row) => total + row[k], 0);
    this.onProgress?.(sum(0), sum(1));
  }
}
