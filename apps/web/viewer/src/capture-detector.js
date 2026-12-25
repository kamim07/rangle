import { PoseFiles } from './capture-files.js';
import { Patience } from './capture-patience.js';
import { explained, Pose, PoseError, proveConfined } from './capture-pose.js';

/**
 * Answers "which joints are in this picture". Both kinds below have the same
 * methods, and both close a picture as soon as it was looked at.
 *
 *   detect(image, searching)  → { people, each }  each = milliseconds of calculation
 *   tune(images)              → { chip, each }
 */

const SILENCE = 20000; // milliseconds after which a worker counts as broken
const STARTING = 60000; // the large files are there already, but phones take their time
/**
 * Milliseconds per picture from which on the smaller model is the better one.
 * The larger model is right more often: on public footage it lowered the error
 * by a third, even with half the pictures. Beyond this limit it could not look
 * at 15 pictures a second of a ten second recording in the time people wait.
 */
const TOO_SLOW = 280;
/**
 * Gigabytes of memory from which on a second worker, which takes about 400 MB,
 * is started to shorten the waiting, or only to keep the larger model. Browsers
 * that do not say how much there is get one worker: phones close a page that
 * takes too much, and then the recording is lost.
 */
const PLENTY = 8, ENOUGH = 4;

class WorkerDetector {
  /** Calculation continues during a recording. */
  parallel = true;

  constructor(files) {
    this.files = files;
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

  ask(type, { images = [], ...more } = {}, silence = SILENCE) {
    if (this.closed) {
      for (const image of images) image.close();
      return Promise.reject(new PoseError('worker_gone', '計算が途中で止まりました。'));
    }
    return new Promise((resolve, reject) => {
      const id = ++this.count, patience = new Patience(silence, () => this.close());
      const settle = act => value => { patience.stop(); act(value); };
      this.waiting.set(id, { resolve: settle(resolve), reject: settle(reject) });
      this.worker.postMessage({ id, type, images, ...more }, images);
    });
  }

  async open(model) {
    await this.ask('check'); // before anything large is loaded in vain
    const [data, runtime] = await Promise.all([this.files.model(model), this.files.runtime('module_')]);
    await this.ask('open', { files: { model: data, runtime } }, STARTING);
  }
  detect(image, searching) { return this.ask('detect', { images: [image], searching }); }
  tune(images) { return this.ask('tune', { images }); }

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
  constructor(files) { this.files = files; }
  async open(model) {
    await proveConfined();
    const [data, runtime] = await Promise.all([this.files.model(model), this.files.runtime('')]);
    this.pose = await Pose.open('', { model: data, runtime });
  }
  async run(images, act) {
    await new Promise(resolve => setTimeout(resolve, 0));
    try { return await act(); } catch (error) {
      if (error.code === 'context_lost') this.close();
      throw error;
    } finally { for (const image of images) image.close(); }
  }
  detect(image, searching) {
    return this.run([image], () => {
      const start = performance.now(), people = this.pose.detect(image, searching);
      return { people, each: performance.now() - start };
    });
  }
  tune(images) { return this.run(images, () => this.pose.tune(images, true)); }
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
  constructor({ cores = globalThis.navigator?.hardwareConcurrency ?? 2, memory = globalThis.navigator?.deviceMemory ?? 0, files = new PoseFiles(),
    make = parallel => parallel ? new WorkerDetector(files) : new PageDetector(files) } = {}) {
    Object.assign(this, { cores, memory, files, make });
    this.members = [];
    this.parallel = false;
    this.paired = false;
    this.model = 'heavy';
    this.chip = 'CPU';
    this.each = 0; // milliseconds per picture and detector, middle of the last few
    this.recent = [];
    this.settled = Promise.resolve();
  }
  /** False while nobody could look at a picture. */
  get alive() { return this.members.some(member => !member.closed); }
  /** Milliseconds per picture when all members work. */
  get pace() { return this.each / Math.max(this.members.filter(member => !member.closed).length, 1); }

  async open() {
    this.chip = 'CPU';
    try {
      this.members = [await this.opened(true)];
    } catch (error) {
      // What could not be loaded for a worker cannot be loaded for the page either.
      if (this.finished || ['model_missing', 'not_loaded'].includes(error.code)) throw error;
      // Old browsers, and servers that do not send the policy with the worker.
      this.reason = error.code;
      this.members = [await this.opened(false)];
    }
    this.parallel = this.members[0].parallel;
  }
  async opened(parallel) {
    const detector = this.make(parallel);
    try { await detector.open(this.model); } catch (error) { detector.close(); throw explained(error); }
    if (!this.finished) return detector;
    detector.close();
    throw new PoseError('closed', '計算を止めました。');
  }

  async detect(image, member = this.members[0], searching = false) {
    if (!member) {
      image.close();
      throw new PoseError('worker_gone', '計算が途中で止まりました。');
    }
    const { people, each } = await member.detect(image, searching);
    this.recent = [...this.recent, each].slice(-7);
    this.each = [...this.recent].sort((a, b) => a - b)[this.recent.length >> 1];
    return people;
  }

  /** One after the other, and a failure does not stand in the way of the next. */
  next(act) {
    const turn = this.settled.then(act);
    this.settled = turn.then(() => {}, () => {});
    return turn;
  }

  /**
   * Chooses the chip, then adds a second worker where that helps. True means
   * that this device needed the smaller model and has to be tuned once more.
   */
  tune(images) { return this.next(() => this.settle(images)); }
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
    const several = this.chip === 'CPU' && this.parallel && this.cores >= 4;
    this.paired = several && (this.memory >= PLENTY || this.memory >= ENOUGH && this.each > TOO_SLOW);
    if (this.model === 'heavy' && this.each / (this.paired ? 2 : 1) > TOO_SLOW) {
      this.model = 'full';
      this.paired = false;
      for (const member of this.members.splice(0)) member.close();
      await this.open();
      return true;
    }
    if (this.chip === 'CPU' && this.parallel && this.members[0] === first) {
      // Trying the graphics chip took memory that a worker never gives back.
      first.close();
      await this.open();
    }
    await this.pair();
    return false;
  }
  async pair() {
    if (this.paired && this.parallel && this.members.length === 1) await this.opened(true).then(second => this.members.push(second), () => {});
  }

  /** Replaces members that stopped answering. */
  repair() {
    return this.next(async () => {
      this.members = this.members.filter(member => !member.closed);
      if (!this.members.length) await this.open();
      await this.pair();
    });
  }
  /** For good: whatever is still being opened is closed as well. */
  close() {
    this.finished = true;
    this.files.stop();
    for (const member of this.members.splice(0)) member.close();
  }
}
