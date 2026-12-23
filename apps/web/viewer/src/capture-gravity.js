/**
 * What the motion sensor knows about the camera: which way is up in its picture,
 * and whether it stood still. The server needs the first to stand the figure
 * upright, and a wrong answer is worse than none, so everything doubtful gives
 * null. The second has no other witness: with two phones, one that somebody
 * turns looks like an athlete who moves.
 */

const WINDOW = 1000; // milliseconds that are averaged
const FEWEST = 10; // samples
const STEADY = 0.35; // m/s², root mean square around the average
const STANDARD = 9.81, SPREAD = 1.2; // m/s²
const UPRIGHT = 0.35; // least share of "up" along the picture's height, or along the body of the athlete
const KEEP = 20000; // milliseconds of turning that are remembered, longer than any recording
const DRIFT = 0.2; // degrees per second that a gyroscope at rest may report
const LASTING = 300; // milliseconds; a phone that swings back sooner has spoiled a few pictures only

/**
 * Degrees by which a phone that stands still may appear to move. With several
 * phones 2 degrees are hardly seen in the result. At a mirror both views come
 * from the one phone, so its turn moves everything: 1 degree stays within the
 * error that the solver states, 2 degrees are far above it, and nothing in the
 * joints tells (docs/motion-mirror.md).
 */
export const STILL = Object.freeze({ phones: { tilted: 3, turned: 2, lasting: 0 }, mirror: { tilted: 1.5, turned: 1, lasting: LASTING } });

/**
 * The line along which gravity runs through the picture, or null. samples are
 * accelerationIncludingGravity readings in device axes (x right and y up along
 * the screen in its natural orientation, z towards the user), angle is
 * screen.orientation.angle. The result is in image axes: x right, y down, z into
 * the scene. Which of its two ends is up remains open: Android reports the push
 * of the ground, iOS the pull of gravity.
 */
export function gravityLine(samples, angle) {
  if (samples.length < FEWEST) return null;
  const mean = [0, 1, 2].map(k => samples.reduce((sum, s) => sum + s[k], 0) / samples.length);
  const spread = Math.sqrt(samples.reduce((sum, s) => sum + (s[0] - mean[0]) ** 2 + (s[1] - mean[1]) ** 2 + (s[2] - mean[2]) ** 2, 0) / samples.length);
  const size = Math.hypot(...mean);
  if (!(spread <= STEADY) || !(Math.abs(size - STANDARD) <= SPREAD)) return null;
  // The angle says how far the device was turned counterclockwise, so its own
  // axes appear turned by the same angle on the upright screen.
  const quarter = ((Math.round(angle / 90) % 4) + 4) % 4, cos = [1, 0, -1, 0][quarter], sin = [0, 1, 0, -1][quarter];
  const [x, y, z] = mean.map(v => v / size);
  return [x * cos - y * sin, -x * sin - y * cos, -z];
}

/**
 * The end of that line which is up, or null. sign is what this phone is known to
 * report, 1 or -1, or 0. body is where the athlete's head is as seen from the
 * feet, or null. Without both, the phone is believed to stand upright, and the
 * end in the upper half of the picture is right.
 */
export function chooseUp(line, body = null, sign = 0) {
  if (!line) return null;
  const along = body ? line[0] * body[0] + line[1] * body[1] : 0, agrees = sign || (Math.abs(along) >= UPRIGHT ? along : -line[1]);
  if (Math.abs(agrees) < UPRIGHT) return null;
  return agrees > 0 ? line.map(v => v + 0) : line.map(v => 0 - v);
}
export const upInImage = (samples, angle, body, sign) => chooseUp(gravityLine(samples, angle), body, sign);

/**
 * How the picture stands: "upright", "upside down", or "sideways" when the phone
 * was turned but its screen is locked and did not follow. A person who stands in
 * the picture settles it. Anybody else may lie down or stand on their hands, so
 * then the sensor is asked first.
 */
export function pictureStands(line, body = null, sign = 0) {
  if (body && -body[1] >= Math.abs(body[0])) return 'upright';
  const level = line && Math.abs(line[1]) >= Math.abs(line[0]), aside = line && !level && Math.hypot(line[0], line[1]) > 0.5;
  if (aside || body && !line && Math.abs(body[0]) > Math.abs(body[1])) return 'sideways';
  if (line && sign) return level && line[1] * sign > 0.5 ? 'upside down' : 'upright';
  return body && body[1] > Math.abs(body[0]) ? 'upside down' : 'upright';
}

/** The angle in degrees between two unit vectors. */
export function angleBetween(a, b) {
  return Math.acos(Math.min(1, Math.max(-1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2]))) * 180 / Math.PI;
}

/**
 * How far a phone turned away from its first direction, in degrees, or null when
 * the readings do not tell. rows are [x, y, z, time]: degrees per second about
 * the three axes, and milliseconds. With lasting only that counts which it was
 * away for at least so many milliseconds.
 */
export function turning(rows, lasting = 0) {
  if (rows.length < FEWEST || rows.some((row, i) => i && row[3] - rows[i - 1][3] > 500)) return null;
  // What it reports at rest: usual among averages of short times, because steps on
  // the floor cancel out within each and a push spoils only one or two of them.
  const size = Math.max(1, Math.round(rows.length / 20));
  const rest = [0, 1, 2].map(k => {
    const averages = [];
    for (let i = 0; i + size <= rows.length; i += size) averages.push(rows.slice(i, i + size).reduce((sum, row) => sum + row[k], 0) / size);
    averages.sort((a, b) => a - b);
    return Math.max(-DRIFT, Math.min(DRIFT, averages[averages.length >> 1]));
  });
  const sum = [0, 0, 0], away = [0];
  for (let i = 1; i < rows.length; i++) {
    const seconds = (rows[i][3] - rows[i - 1][3]) / 1000;
    for (let k = 0; k < 3; k++) sum[k] += ((rows[i][k] + rows[i - 1][k]) / 2 - rest[k]) * seconds;
    away.push(Math.hypot(...sum));
  }
  if (!lasting) return Math.max(...away);
  let far = 0;
  for (let i = 0, end = 0; i < rows.length; i++) {
    // What came just before the end of the recording may have lasted.
    while (end < rows.length && rows[end][3] < rows[i][3] + lasting) end++;
    if (end === rows.length && i) break;
    far = Math.max(far, Math.min(...away.slice(i, end)));
  }
  return Math.max(far, Math.min(...away.slice(-3)));
}

/**
 * What the sensors say about a recording: "moved", "still", or "unknown" when
 * nothing would have told. before and after are lines of gravity, and turned is
 * the answer of turning(). Gravity alone does not see a phone that turns to the
 * side, which is why it cannot vouch for one that stood still.
 */
export function stood(before, after, turned, limit) {
  if (before && after && angleBetween(before, after) > limit.tilted || turned > limit.turned) return 'moved';
  return turned === null ? 'unknown' : 'still';
}

const KNOWN = 6, MOST = 30; // votes about the sign

/** Keeps the last second of accelerations and the last recording of turns. */
export class GravitySensor {
  constructor(target = globalThis, angle = () => globalThis.screen?.orientation?.angle ?? globalThis.orientation ?? 0) {
    this.target = target;
    this.angle = angle;
    this.samples = [];
    this.turns = [];
    this.votes = 0;
    this.listen = event => {
      const a = event.accelerationIncludingGravity, r = event.rotationRate, now = performance.now();
      if (a && [a.x, a.y, a.z].every(Number.isFinite)) this.add([a.x, a.y, a.z], now);
      if (r && [r.alpha, r.beta, r.gamma].every(Number.isFinite)) this.turn([r.beta, r.gamma, r.alpha], now);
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

  turn(rate, now) {
    this.turns.push([...rate, now]);
    while (now - this.turns[0][3] > KEEP) this.turns.shift();
  }

  /** How far the phone turned between two moments, in degrees, or null. */
  turned(from, to, lasting) { return turning(this.turns.filter(row => row[3] >= from && row[3] <= to), lasting); }

  /** The line of gravity during the last second, or null. */
  line(now = performance.now()) {
    const fresh = this.samples.filter(s => now - s[3] <= WINDOW);
    return fresh.length && now - fresh.at(-1)[3] < WINDOW / 2 ? gravityLine(fresh, this.angle()) : null;
  }
  /** The up direction, or null. */
  read(now, body) { return chooseUp(this.line(now), body, this.sign); }

  /**
   * 1 for a phone that reports the push of the ground, -1 for one that reports
   * the pull of gravity, 0 while that is open. It never changes, so athletes who
   * stood in the picture have settled it before they stand on their hands.
   */
  get sign() { return Math.abs(this.votes) >= KNOWN ? Math.sign(this.votes) : 0; }
  learn(body, line = this.line()) {
    const along = body && line ? line[0] * body[0] + line[1] * body[1] : 0;
    if (Math.abs(along) > 0.7) this.votes = Math.max(-MOST, Math.min(MOST, this.votes + Math.sign(along)));
  }

  stop() {
    this.target.removeEventListener('devicemotion', this.listen);
    this.samples.length = this.turns.length = 0;
  }
}
