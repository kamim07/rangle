/**
 * The solver on this device, without a server:
 *
 *   const engine = new Engine();
 *   const { motion, report } = await engine.solve(tracks, { stature: 1.7, signal });
 *   const file = await engine.export(motion, 'bvh');
 *
 * Files go in and come out as Uint8Array and are never changed. The first call
 * loads 1.3 MB, or 4.5 MB from a server that does not compress .wasm; nothing
 * leaves the device. One job runs at a time, the
 * others wait. A signal gives up a job at once, also in the middle of it, and
 * the promise then fails with the reason of the signal. Recordings that do not
 * fit together take longest, so a page should offer a way out.
 *
 * Everything else that goes wrong is an EngineError.
 */

/** Words for what goes wrong here. Those of the solver itself are in testdata/motion/reasons.json. */
export const ENGINE_REASONS = Object.freeze({
  not_supported: { ja: 'このブラウザでは計算できません。ブラウザを新しくするか、別の端末を使ってください',
    en: 'This browser cannot do the calculation. Update it or use another device.' },
  engine_missing: { ja: '計算プログラムを読み込めませんでした。通信を確認して、もう一度試してください',
    en: 'The solver could not be loaded. Check the connection and try again.' },
  engine_failed: { ja: '計算が途中で止まりました。ほかのアプリやタブを閉じて、もう一度試してください',
    en: 'The calculation stopped half way. Close other apps or tabs and try again.' },
  engine_stopped: { ja: '計算を止めました', en: 'The calculation was stopped.' },
  invalid_request: { ja: '記録のファイルを読み取れませんでした', en: 'The recording could not be read.' },
  invalid_options: { ja: '身長を確かめてください。70〜250cmで入れてください',
    en: 'Check the height. It has to be between 70 and 250 cm.' },
  not_available: { ja: 'この機能はまだ使えません', en: 'This is not available yet.' },
});

/**
 * code and reason are those of motion.Problem, or a key of ENGINE_REASONS for
 * both. message is the one of the solver, or technical English. report is there
 * when the solver had got far enough to write one.
 */
export class EngineError extends Error {
  constructor({ code, reason, message, report }) {
    super(message);
    Object.assign(this, { name: 'EngineError', code, reason, report });
  }
}
const failure = (code, message) => ({ failure: { code, reason: code, message } });

const makeWorker = () => new Worker(new URL('./engine-worker.js', import.meta.url), { type: 'module' });

export class Engine {
  constructor({ make = makeWorker } = {}) {
    this.make = make;
    this.jobs = []; // the first one is running
  }

  /**
   * tracks are the RGK files of one recording. Options, all of them optional:
   * stature in metres, standard, partial, mirror, freeClocks, ignoreClocks,
   * rate (a whole number of poses per second) and signal.
   */
  async solve(tracks, { signal, rate, ...options } = {}) {
    // The solver refuses a name it does not know. One that is off asks for nothing.
    const text = JSON.stringify({ ...options, frameRate: rate }, (_, value) => value === false ? undefined : value);
    const { file, json } = await this.ask('solve', tracks, text, signal);
    return { motion: file, report: JSON.parse(json) };
  }
  /** format is csv, trc, bvh, vrma or glb. */
  async export(motion, format, { signal } = {}) { return (await this.ask('export', [motion], format, signal)).file; }
  /** What a track or a movement holds, without its coordinates. */
  async inspect(file, { signal } = {}) { return JSON.parse((await this.ask('inspect', [file], '', signal)).json); }
  async compare(teacher, learner, { signal } = {}) { return JSON.parse((await this.ask('compare', [teacher, learner], '', signal)).json); }

  /** Ends all jobs and gives the memory back. The next call starts anew. */
  stop() {
    this.drop();
    for (const job of this.jobs.splice(0)) job.fail(new EngineError(failure('engine_stopped', 'the engine was stopped').failure));
  }

  ask(type, files, text, signal) {
    return new Promise((resolve, reject) => {
      if (signal?.aborted) return reject(signal.reason);
      const settle = act => value => { signal?.removeEventListener('abort', cancel); act(value); };
      const job = { request: { type, files, text }, done: settle(resolve), fail: settle(reject) };
      const cancel = () => {
        const running = this.jobs[0] === job;
        this.jobs.splice(this.jobs.indexOf(job), 1);
        job.fail(signal.reason);
        // A calculation cannot be interrupted, only ended together with its worker.
        if (running) { this.drop(); this.next(); }
      };
      signal?.addEventListener('abort', cancel);
      this.jobs.push(job);
      if (this.jobs.length === 1) this.next();
    });
  }
  next() {
    if (!this.jobs.length) return;
    if (typeof WebAssembly !== 'object') return this.finish(failure('not_supported', 'WebAssembly is not available'));
    try {
      this.worker ??= this.open();
      this.worker.postMessage(this.jobs[0].request);
    } catch (error) { this.finish(failure('engine_failed', error.message)); }
  }
  open() {
    const worker = this.make();
    let heard = false;
    worker.addEventListener('message', ({ data }) => { heard = true; if (worker === this.worker) this.finish(data); });
    // Before the first answer: the script did not arrive, or this browser does not know such workers.
    worker.addEventListener('error', event => { if (worker === this.worker) this.finish(failure(heard ? 'engine_failed' : 'engine_missing', event.message || 'the worker did not start')); });
    return worker;
  }
  finish({ file, json, failure }) {
    // What is left of a solver that broke is not used again.
    if (failure?.code.startsWith('engine_')) this.drop();
    const job = this.jobs.shift();
    if (failure) job?.fail(new EngineError(failure)); else job?.done({ file, json });
    this.next();
  }
  drop() {
    this.worker?.terminate();
    this.worker = null;
  }
}
