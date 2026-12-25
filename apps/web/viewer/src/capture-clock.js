/**
 * Converts this device's performance.now() into the server's session time.
 *
 * A request leaves, the server writes its time into the reply, the reply comes
 * back. The server's time belongs to some moment in between, so the middle is
 * wrong by at most half the round trip. The shortest round trip therefore gives
 * the best answer, and half of it is the honest limit of what can be known.
 */

/** Seconds; the unknown delay between light on the sensor and a frame's time. */
export const CAMERA_LATENCY = 0.025;
const DRIFT = 50e-6; // seconds per second, more than phone clocks usually differ
const LONGEST_TRIP = 5000; // milliseconds
const KEPT = 40;

export class SessionClock {
  constructor() { this.samples = []; }

  /** sent and received are performance.now() in milliseconds, server is in seconds. */
  add(sent, received, server) {
    const trip = received - sent;
    if (!Number.isFinite(server) || !(trip >= 0 && trip <= LONGEST_TRIP)) return;
    const sample = { at: (sent + received) / 2, offset: server - (sent + received) / 2000, half: trip / 2000 };
    const best = this.best(sample.at);
    // Two honest samples overlap. If they do not, the device slept or the
    // session was replaced, and everything known before is worthless.
    if (best && Math.abs(best.offset - sample.offset) > this.doubt(best, sample.at) + sample.half + 0.002) this.samples.length = 0;
    this.samples.push(sample);
    if (this.samples.length > KEPT) {
      const worst = this.samples.reduce((a, b) => this.doubt(a, sample.at) >= this.doubt(b, sample.at) ? a : b);
      this.samples.splice(this.samples.indexOf(worst), 1);
    }
  }

  get ready() { return this.samples.length > 0; }
  /** Seconds by which a sample may be wrong at a later moment. */
  doubt(sample, at) { return sample.half + DRIFT * Math.abs(at - sample.at) / 1000; }
  best(at) {
    return this.samples.reduce((a, b) => a && this.doubt(a, at) <= this.doubt(b, at) ? a : b, null);
  }

  /** The number to add to performance.now() / 1000. One recording uses one value. */
  offset(at) { return this.best(at)?.offset ?? NaN; }
  seconds(at) { return at / 1000 + this.offset(at); }
  /** What to tell the server about our certainty, in seconds. */
  sigma(at) {
    const best = this.best(at);
    return best ? Math.min(1, Math.hypot(this.doubt(best, at), CAMERA_LATENCY)) : 1;
  }
}

/**
 * The time a video frame was taken, on the performance.now() scale. Browsers
 * that know when the sensor was read say so; the others only know when the
 * frame arrived.
 */
export function frameTime(now, metadata) {
  const taken = metadata?.captureTime;
  return Number.isFinite(taken) && taken <= now + 5 && now - taken < 1000 ? taken : now;
}
