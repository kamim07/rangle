import { prepare } from './motion-pose.js';

/** The last pose stands for this many seconds of the movement, so that the end is not missed. */
const HOLD = 0.6;

/**
 * Where playback is, without anything on the screen. time is in seconds; frame is
 * always one that was recorded, because notes are kept with it.
 */
export class Playback extends EventTarget {
  speed = 1;
  time = 0;
  playing = false;
  before = null;

  open(motion) {
    this.ready = motion ? prepare(motion) : null;
    this.time = 0;
  }
  get motion() { return this.ready?.motion; }
  timeOf(frame) { return frame / this.motion.frameRate; }
  /** The frame nearest to a time. */
  frameAt(time) { return Math.round(time * this.motion.frameRate); }
  get frame() { return this.ready ? Math.min(this.frameAt(this.time), this.motion.frames - 1) : 0; }

  /** Called after every change; the player draws then. */
  changed() {}
  play() {
    if (!this.ready) return;
    if (this.time >= this.motion.duration) this.time = 0;
    this.playing = true;
    this.before = null;
    this.changed();
  }
  /** Stops on a recorded frame: what is seen, what the clock says and what a note is kept with are the same moment. */
  pause() {
    this.playing = false;
    if (this.ready) this.time = this.timeOf(this.frame);
    this.changed();
  }
  toggle() { if (this.playing) this.pause(); else this.play(); }
  step(n) { this.pause(); this.seek(this.frame + n); }
  seek(frame) {
    frame = Math.round(frame);
    if (!this.ready || Number.isNaN(frame)) return;
    this.time = this.timeOf(Math.min(Math.max(frame, 0), this.motion.frames - 1));
    this.changed();
  }

  /** Moves on to the time of the next picture; now is in milliseconds. */
  advance(now) {
    if (!this.playing) return;
    // A slow device shows fewer pictures, not a slower movement.
    const next = this.time + (this.before === null ? 0 : Math.min((now - this.before) / 1000, 1) * this.speed), end = this.motion.duration;
    this.before = now;
    this.time = this.time < end && next > end ? end : next > end + HOLD ? 0 : next;
  }
}
