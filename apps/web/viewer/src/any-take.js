import { chooseUp } from './capture-gravity.js';
import { bodyDirection, boxOf, companyOf, countSeen, coverage, ENOUGH, followPerson } from './capture-joints.js';
import { density, MAX_WAITING } from './capture-frames.js';
import { MARGIN, Take } from './capture-take.js';
import { cutOut, Eyes, partOf, TimedQueue } from './any-eyes.js';
import { Trouble } from './any-trouble.js';
import { followTwo } from './any-two.js';
import { encodeTrack, JOINTS } from './motion-codec.js';

/**
 * One recording of one person by this phone alone, with or without a mirror.
 * Pictures are handled as in capture-take.js: in memory only, each until it was
 * looked at. What differs is the end: files with joints for the solver on this
 * device, and keys of any-words.js where something is wrong.
 */

const LEAST = 15; // frames, MinTrackFrames in motion/track.go
const FAIR = 0.7, USELESS = 0.25; // share of frames that show the whole body
const NOTICED = 0.2, MOSTLY = 0.5, ALIKE = 0.7; // see capture-take.js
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
    super(mirror ? new Eyes(pool) : pool, seconds, MAX_WAITING);
    Object.assign(this, { mirror, detectors: pool, begun: tuned, chosen: tuned });
    if (mirror) this.queue = new TimedQueue(MAX_WAITING);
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

  /** Throws when these pictures cannot become a movement. */
  check() {
    const camera = density(this.filmed), times = this.rows.map(row => row.time / 1000), analysed = density(times);
    if (this.turned) throw new Trouble('take.turned');
    if (camera.span < this.seconds * 0.8 || !camera.steady) throw new Trouble('take.stopped');
    if (!camera.enough) throw new Trouble('take.dark', { rate: Math.round(camera.rate) });
    if (!analysed.enough && this.queue.lost) throw new Trouble('take.slow');
    if (!analysed.enough || times.length < LEAST || analysed.span < camera.span * 0.9) throw new Trouble('take.part');
  }

  /**
   * The files for the solver, and keys of remarks: { files, notes }. With a mirror
   * there are two files from the same pictures, the person and the reflection.
   * plumb is the line of gravity in the picture and sign says which end of it
   * this phone reports, as in capture-gravity.js. clock is the number of
   * milliseconds between the times of the pictures and the time of day.
   */
  tracks({ plumb, sign, clock }) {
    this.check();
    const [width, height] = this.size, frames = this.rows.map(row => ({ ...row, time: row.time / 1000 })), { files, notes } = this.mirror ? this.both(frames) : this.alone(frames, width, height);
    // Several phones: their clocks tell this recording from an earlier one of the same movement. Minute
    // and second within the hour are enough for that, and nobody learns from them when somebody was filmed.
    const began = this.mirror ? MARGIN : Math.floor((clock / 1000 + frames[0].time) % HOUR * 10) / 10;
    const up = chooseUp(plumb, bodyDirection(files[0]), sign), start = frames[0].time - began;
    const pack = people => encodeTrack({ width, height, up, clockSigma: this.mirror ? 0 : OWN_CLOCK, frames: frames.map(({ time }, i) => ({ time: time - start, points: people[i] ?? new Array(JOINTS).fill(null) })) });
    return { files: files.map(pack), notes };
  }
  both(frames) {
    const { person, reflection, sure } = followTwo(frames), shared = person.filter((body, i) => body && reflection[i]).length / frames.length;
    // If only one was found, it was the person, whatever following it made of that.
    if (coverage(person.map((body, i) => body ?? reflection[i])) < USELESS) throw new Trouble('take.person');
    if (coverage(reflection) < USELESS || shared < TOGETHER) throw new Trouble('take.reflection');
    if (coverage(person) < USELESS) throw new Trouble('take.person');
    return { files: [person, reflection], notes: [...Math.min(coverage(person), coverage(reflection)) < FAIR ? ['cut'] : [], ...sure < SURE ? ['mixed'] : []] };
  }
  alone(frames, width, height) {
    const person = followPerson(frames, width, height), company = companyOf(frames, person, width, height), others = company.times > 1 ? company.share : 0, whole = coverage(person);
    if (others >= MOSTLY && company.likeness >= ALIKE) throw new Trouble('take.crowd');
    if (whole < USELESS) throw new Trouble('take.person');
    return { files: [person], notes: [...whole < FAIR ? ['cut'] : [], ...others >= NOTICED ? ['crowd'] : []] };
  }
}
