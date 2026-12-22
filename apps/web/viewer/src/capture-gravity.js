/**
 * Which way is up in the picture of the rear camera, from the motion sensor.
 * The server needs it to stand the figure upright, and a wrong answer is worse
 * than none, so everything doubtful gives null.
 */

const WINDOW = 1000; // milliseconds that are averaged
const FEWEST = 10; // samples
const STEADY = 0.35; // m/s², root mean square around the average
const STANDARD = 9.81, SPREAD = 1.2; // m/s²
const UPRIGHT = 0.35; // least share of "up" along the picture's height

/**
 * samples are accelerationIncludingGravity readings in device axes (x right and
 * y up along the screen in its natural orientation, z towards the user), angle
 * is screen.orientation.angle. The result is in image axes: x right, y down,
 * z into the scene.
 */
export function upInImage(samples, angle) {
  if (samples.length < FEWEST) return null;
  const mean = [0, 1, 2].map(k => samples.reduce((sum, s) => sum + s[k], 0) / samples.length);
  const spread = Math.sqrt(samples.reduce((sum, s) => sum + (s[0] - mean[0]) ** 2 + (s[1] - mean[1]) ** 2 + (s[2] - mean[2]) ** 2, 0) / samples.length);
  const size = Math.hypot(...mean);
  if (!(spread <= STEADY) || !(Math.abs(size - STANDARD) <= SPREAD)) return null;
  // The angle says how far the device was turned counterclockwise, so its own
  // axes appear turned by the same angle on the upright screen.
  const quarter = ((Math.round(angle / 90) % 4) + 4) % 4, cos = [1, 0, -1, 0][quarter], sin = [0, 1, 0, -1][quarter];
  const [x, y, z] = mean.map(v => v / size);
  const right = x * cos - y * sin, top = x * sin + y * cos;
  const up = [right, -top, -z];
  // Android reports the push of the ground, iOS the pull of gravity. The phone
  // stands upright, so of the two answers the one in the upper half is right.
  if (Math.abs(up[1]) < UPRIGHT) return null;
  return up[1] < 0 ? up.map(v => v + 0) : up.map(v => 0 - v);
}

/** The angle in degrees between two unit vectors. */
export function angleBetween(a, b) {
  return Math.acos(Math.min(1, Math.max(-1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2]))) * 180 / Math.PI;
}

/** Keeps the last second of readings. */
export class GravitySensor {
  constructor(target = globalThis, angle = () => globalThis.screen?.orientation?.angle ?? globalThis.orientation ?? 0) {
    this.target = target;
    this.angle = angle;
    this.samples = [];
    this.listen = event => {
      const a = event.accelerationIncludingGravity;
      if (a && [a.x, a.y, a.z].every(Number.isFinite)) this.add([a.x, a.y, a.z], performance.now());
    };
  }

  /**
   * Must run inside a tap: iOS asks for permission only then. The answer does
   * not matter, because browsers word it differently: without permission no
   * reading arrives, and without readings read() knows nothing.
   */
  async start() {
    this.target.addEventListener('devicemotion', this.listen);
    try { await globalThis.DeviceMotionEvent?.requestPermission?.(); } catch { /* not asked, or refused */ }
  }

  add(sample, now) {
    this.samples.push([...sample, now]);
    while (this.samples.length && now - this.samples[0][3] > WINDOW) this.samples.shift();
  }

  /** The up direction during the last second, or null. */
  read(now = performance.now()) {
    const fresh = this.samples.filter(s => now - s[3] <= WINDOW);
    return fresh.length && now - fresh.at(-1)[3] < WINDOW / 2 ? upInImage(fresh, this.angle()) : null;
  }

  stop() {
    this.target.removeEventListener('devicemotion', this.listen);
    this.samples.length = 0;
  }
}
