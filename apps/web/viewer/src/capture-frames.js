/**
 * Which camera frames are analysed, and in which order.
 *
 * Every frame is one of three classes. Class 0 alone gives 15 frames per second,
 * classes 0 and 1 give 22, all three give 30. The needed frames are analysed
 * first; when memory or time runs out, the highest class is given up as a whole.
 * What remains is still evenly spread, instead of ending in the middle.
 *
 * More than 30 per second is not worth the heat: on artificial athletes, going
 * from 15 to 30 lowered the position error by a fifth, from 30 to 60 by a
 * twentieth. A camera running at 60 is still welcome, its pictures blur less.
 */

export const MAX_WAITING = 160; // pictures of at most 640 x 640 x 4 bytes
export const LONG_SIDE = 640;
const FINE = 1000 / 30, COARSE = 1000 / 15; // milliseconds
const DEBT = 8; // frames that may be paid back after the camera skipped some

/** Sorts camera frames into classes by their time; -1 means not needed. */
export class Pace {
  constructor() { this.fine = -Infinity; this.last = null; this.owed = 1; this.odd = false; }

  classOf(time) {
    const step = this.last === null ? 0 : Math.max(0, time - this.last);
    this.last = time;
    // Class 0 owes one frame every 1/15 second. A camera that is irregular pays
    // its debt with the next frames, so the average holds whenever it can.
    this.owed = Math.min(this.owed + step / COARSE, DEBT);
    // Cameras do not tick evenly: accept what is nearest to the grid.
    const slack = Math.min(16, step / 2);
    if (time < this.fine - slack) return -1;
    this.fine = Math.max(this.fine, time - slack) + FINE;
    if (this.owed >= 0.75) {
      this.owed--;
      return 0;
    }
    this.odd = !this.odd;
    return this.odd ? 1 : 2;
  }
}

/** Pictures waiting to be analysed. It is the only place that keeps any. */
export class FrameQueue {
  constructor(capacity = MAX_WAITING) {
    this.capacity = capacity;
    this.waiting = [];
    this.finest = 2;
    this.lost = 0; // class 0 frames given up
    this.closed = false;
    this.wake = [];
  }
  get length() { return this.waiting.length; }
  /** Nothing is left and nothing will come. */
  get over() { return this.closed && !this.waiting.length; }

  /** frame is { time, level, image }; image.close() is called when it is given up. */
  push(frame) {
    if (this.closed || frame.level > this.finest) return frame.image.close();
    this.waiting.push(frame);
    if (this.waiting.length > this.capacity && !this.giveUpFinest()) {
      // Only needed frames are left and memory is full.
      this.waiting.pop().image.close();
      this.lost++;
    }
    this.wake.shift()?.();
  }

  /** Discards the highest class still taken; false when only needed frames remain. */
  giveUpFinest() {
    if (this.finest === 0) return false;
    this.finest--;
    const keep = frame => frame.level <= this.finest;
    for (const frame of this.waiting) if (!keep(frame)) frame.image.close();
    this.waiting = this.waiting.filter(keep);
    return this.waiting.length <= this.capacity || this.giveUpFinest();
  }

  /** The next frame, needed ones first, or null once finished and empty. */
  async take() {
    for (;;) {
      if (this.waiting.length) {
        const next = this.waiting.reduce((a, b) => b.level < a.level || b.level === a.level && b.time < a.time ? b : a);
        this.waiting.splice(this.waiting.indexOf(next), 1);
        return next;
      }
      if (this.closed) return null;
      await new Promise(resolve => this.wake.push(resolve));
    }
  }

  /** No more frames will come. */
  finish() {
    this.closed = true;
    for (const resolve of this.wake.splice(0)) resolve();
  }
  /** Drops everything at once. */
  clear() {
    for (const frame of this.waiting.splice(0)) frame.image.close();
    this.finish();
  }
}

/** The size at which a picture is analysed. */
export function analysedSize(width, height, longest = LONG_SIDE) {
  const scale = Math.min(1, longest / Math.max(width, height));
  return [Math.max(1, Math.round(width * scale)), Math.max(1, Math.round(height * scale))];
}

/**
 * How dense some ascending times (seconds) are. The server does not bridge
 * holes of more than 0.15 seconds, so a good average is not enough.
 */
export function density(times) {
  const span = times.length > 1 ? times.at(-1) - times[0] : 0;
  if (!(span > 0)) return { span: 0, rate: 0, steady: false, enough: false };
  let bridged = 0;
  for (let i = 1; i < times.length; i++) if (times[i] - times[i - 1] <= 0.15) bridged += times[i] - times[i - 1];
  const rate = (times.length - 1) / span;
  const steady = bridged >= 0.85 * span;
  return { span, rate, steady, enough: rate >= 13 && steady };
}
