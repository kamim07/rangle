import { chooseUp } from './capture-gravity.js';
import { bodyDirection, boxOf, countSeen, coverage, ENOUGH } from './capture-joints.js';
import { MAX_WAITING } from './capture-frames.js';
import { FAIR, MARGIN, Take, USELESS } from './capture-take.js';
import { cutOut, Eyes, partOf, TimedQueue } from './any-eyes.js';
import { Trouble } from './any-trouble.js';
import { followTwo } from './any-two.js';

/**
 * One recording of one person by this phone alone, with or without a mirror.
 * Pictures are handled as in capture-take.js: in memory only, each until it was
 * looked at. What differs is the end: files with joints for the solver on this
 * device, and keys of any-words.js where something is wrong.
 */

const TOGETHER = 0.4; // share of frames that have to show both, the person and the reflection
/**
 * Seconds that the clock of this phone may be off. A network sets it, but some
 * phones leave it alone while it is less than two seconds off, and without a
 * network it loses or gains about one a day.
 */
const OWN_CLOCK = 2;
const HOUR = 3600; // seconds
const SURE = 0.9; // share of frames in which it has to be clear who of the two is who

export class AnyTake extends Take {
  /**
   * tuned says whether the pool has chosen its chip already. That takes pictures
   * of a person, and somebody who records alone is not in the picture before the
   * recording. So the first one waits until its own pictures have settled it.
   */
  constructor(pool, seconds, { mirror = false, tuned = false } = {}) {
    super(mirror ? new Eyes(pool) : pool, seconds);
    Object.assign(this, { mirror, detectors: pool, begun: tuned, chosen: tuned });
    if (mirror) this.queue = new TimedQueue();
    if (pool.parallel) this.work();
  }
  /** Take calls this before anything above is there, and that call is not meant. */
  work() { if (this.begun) super.work(); }

  offer(time, grab) {
    super.offer(time, grab);
    // A longer recording does not fit into the memory. By now the person is in the picture.
    if (!this.begun && !this.mirror && this.detectors.parallel && this.queue.length > MAX_WAITING / 2) void this.settle().catch(() => {}); // finish() reports it
  }
  /** Chooses the chip, once, and begins to look for joints. */
  settle() {
    return this.settled ??= (async () => {
      // The smaller model is tuned once more, see DetectorPool.
      for (let round = 0; !this.begun && round < 2 && await this.choose(); round++);
      this.begun = true;
      this.work();
    })();
  }

  async finish() {
    this.queue.finish();
    await this.settle();
    await super.finish();
  }
  /**
   * Lets the pool try its chips on three pictures from the middle. It compares
   * what they find, and of two bodies they might find different ones. So at a
   * mirror it gets the part around one of them.
   */
  async choose() {
    const frames = this.queue.waiting.filter(({ level }) => !level), three = frames.slice(frames.length >> 1).slice(0, 3).map(({ image }) => image.image ?? image);
    if (!three.length) return false;
    let part;
    if (this.mirror) {
      const [body] = (await this.detectors.detect(cutOut(three[0]), undefined, true)).filter(person => countSeen(person) >= ENOUGH);
      // With nobody to look at, there is nothing to choose by.
      if (!body) return false;
      part = partOf(boxOf(body), 200, three[0].width, three[0].height);
    }
    this.chosen = true;
    return this.detectors.tune(three.map(picture => cutOut(picture, part)));
  }

  /** With keys of any-words.js, where pictures that stopped for a moment have the same words as those that stopped for good. */
  refuse(key, values) { throw new Trouble(`take.${key === 'jerky' ? 'stopped' : key}`, values); }

  /**
   * The files for the solver, and keys of remarks: { files, notes }. With a mirror
   * there are two files from the same pictures, the person and the reflection.
   * plumb is the line of gravity in the picture and sign says which end of it
   * this phone reports, as in capture-gravity.js. clock is the number of
   * milliseconds between the times of the pictures and the time of day.
   */
  tracks({ plumb, sign, clock }) {
    const { frames } = this.frames(), { bodies, ...remarks } = this.mirror ? this.both(frames) : this.alone(frames);
    // Several phones: their clocks tell this recording from an earlier one of the same movement. Minute
    // and second within the hour are enough for that, and nobody learns from them when somebody was filmed.
    const began = this.mirror ? MARGIN : Math.floor((clock / 1000 + frames[0].time) % HOUR * 10) / 10;
    const facts = { offset: began - frames[0].time, clockSigma: this.mirror ? 0 : OWN_CLOCK, up: chooseUp(plumb, bodyDirection(bodies[0]), sign) };
    return { files: bodies.map(body => this.pack(frames, body, facts)), notes: Object.keys(remarks).filter(key => remarks[key]) };
  }
  both(frames) {
    const { person, reflection, sure } = followTwo(frames), shared = person.filter((body, i) => body && reflection[i]).length / frames.length;
    // If only one was found, it was the person, whatever following it made of that.
    if (coverage(person.map((body, i) => body ?? reflection[i])) < USELESS) this.refuse('person');
    if (coverage(reflection) < USELESS || shared < TOGETHER) this.refuse('reflection');
    if (coverage(person) < USELESS) this.refuse('person');
    return { bodies: [person, reflection], cut: Math.min(coverage(person), coverage(reflection)) < FAIR, mixed: sure < SURE };
  }
  alone(frames) {
    const { person, cut, crowd } = this.person(frames);
    return { bodies: [person], cut, crowd };
  }
}
