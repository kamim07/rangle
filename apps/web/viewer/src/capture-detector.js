import { Pose, PoseError } from './capture-pose.js';

/**
 * Answers "which joints are in this picture". Both kinds below have the same
 * methods, and both close a picture as soon as it was looked at.
 *
 *   detect(image)  → { people, each }  each = milliseconds of calculation
 *   tune(images)   → { chip, each }
 */

const SILENCE = 20000; // milliseconds after which a worker counts as broken
const LOADING = 300000; // the first visit loads about 45 MB, perhaps over a mobile network
/**
 * Milliseconds per picture from which on the smaller model is the better one.
 * The larger model is right more often: on public footage it lowered the error
 * by a third, even with half the pictures. Beyond this limit it could not look
 * at 15 pictures a second of a ten second recording in the time people wait.
 */
const TOO_SLOW = 280;

class WorkerDetector {
  /** Calculation continues during a recording. */
  parallel = true;

  constructor() {
    this.waiting = new Map();
    this.count = 0;
    this.worker = new Worker(new URL('./capture-worker.js', import.meta.url), { type: 'module' });
    this.worker.addEventListener('message', ({ data }) => {
      const asked = this.waiting.get(data.id);
      this.waiting.delete(data.id);
      if (data.failure) asked?.reject(new PoseError(data.failure.code, data.failure.message)); else asked?.resolve(data.value);
      if (data.failure?.code === 'context_lost') this.close();
    });
    this.worker.addEventListener('error', () => this.close());
  }

  ask(type, images = [], patience = SILENCE, more = {}) {
    if (this.closed) {
      for (const image of images) image.close();
      return Promise.reject(new PoseError('worker_gone', '計算が途中で止まりました。'));
    }
    return new Promise((resolve, reject) => {
      const id = ++this.count, timer = setTimeout(() => this.close(), patience);
      const settle = act => value => { clearTimeout(timer); act(value); };
      this.waiting.set(id, { resolve: settle(resolve), reject: settle(reject) });
      this.worker.postMessage({ id, type, images, ...more }, images);
    });
  }

  open(model) { return this.ask('open', [], LOADING, { model }); }
  detect(image) { return this.ask('detect', [image]); }
  tune(images) { return this.ask('tune', images); }

  close() {
    this.closed = true;
    this.worker.terminate();
    for (const asked of this.waiting.values()) asked.reject(new PoseError('worker_gone', '計算が途中で止まりました。'));
    this.waiting.clear();
  }
}

/** The fallback. Each picture blocks the page, so it breathes in between. */
class PageDetector {
  parallel = false;
  async open(model) { this.pose = await Pose.open('script', model); }
  async run(images, act) {
    await new Promise(resolve => setTimeout(resolve, 0));
    try { return await act(); } catch (error) {
      if (error.code === 'context_lost') this.close();
      throw error;
    } finally { for (const image of images) image.close(); }
  }
  detect(image) {
    return this.run([image], () => {
      const start = performance.now(), people = this.pose.detect(image);
      return { people, each: performance.now() - start };
    });
  }
  tune(images) { return this.run(images, () => this.pose.tune(images)); }
  close() {
    if (!this.closed) this.pose?.close();
    this.closed = true;
  }
}

/**
 * One or two detectors that calculate side by side. Pictures do not depend on
 * each other, so two workers on a phone with enough cores halve the waiting.
 */
export class DetectorPool {
  constructor({ cores = globalThis.navigator?.hardwareConcurrency ?? 2, make = parallel => parallel ? new WorkerDetector() : new PageDetector() } = {}) {
    this.cores = cores;
    this.make = make;
    this.members = [];
    this.model = 'heavy';
    this.chip = 'CPU';
    this.each = 0; // milliseconds per picture and detector, middle of the last few
    this.recent = [];
    this.settled = Promise.resolve();
  }
  get parallel() { return this.members[0]?.parallel ?? false; }
  /** Milliseconds per picture when all members work. */
  get pace() { return this.each / Math.max(this.members.length, 1); }

  async open() {
    this.chip = 'CPU';
    try {
      this.members = [await this.opened(true)];
    } catch (error) {
      if (error.code === 'model_missing' || this.finished) throw error;
      // Old browsers, and servers that do not send the policy with the worker.
      this.reason = error.code;
      this.members = [await this.opened(false)];
    }
  }
  async opened(parallel) {
    const detector = this.make(parallel);
    try { await detector.open(this.model); } catch (error) { detector.close(); throw error; }
    if (!this.finished) return detector;
    detector.close();
    throw new PoseError('closed', '計算を止めました。');
  }

  async detect(image, member = this.members[0]) {
    const { people, each } = await member.detect(image);
    this.recent = [...this.recent, each].slice(-7);
    this.each = [...this.recent].sort((a, b) => a - b)[this.recent.length >> 1];
    return people;
  }

  /**
   * Chooses the chip, then adds a second worker where that helps. True means
   * that this device needed the smaller model and has to be tuned once more.
   */
  tune(images) { return this.settled = this.settled.then(() => this.settle(images)); }
  async settle(images) {
    const [first] = this.members;
    if (!first) {
      for (const image of images) image.close();
      return false;
    }
    try {
      const { chip, each } = await first.tune(images);
      Object.assign(this, { chip, each, recent: [each] });
    } catch {
      // The graphics chip took the worker down. Start again without it.
      first.close();
      await this.open();
    }
    await this.pair();
    if (this.model !== 'heavy' || this.pace <= TOO_SLOW) return false;
    this.model = 'full';
    for (const member of this.members.splice(0)) member.close();
    await this.open();
    return true;
  }
  async pair() {
    if (this.chip !== 'CPU' || !this.parallel || this.cores < 4 || this.members.length !== 1) return;
    await this.opened(true).then(second => this.members.push(second), () => {});
  }

  /** Replaces members that stopped answering. */
  repair() {
    return this.settled = this.settled.then(async () => {
      const before = this.members.length;
      this.members = this.members.filter(member => !member.closed);
      if (this.members.length === before && before) return;
      if (!this.members.length) await this.open();
      if (before > 1) await this.pair();
    });
  }
  /** For good: whatever is still being opened is closed as well. */
  close() {
    this.finished = true;
    for (const member of this.members.splice(0)) member.close();
  }
}
