/**
 * Joint-only motion files. This is the browser twin of motion: the
 * layouts are documented in track.go, motion.go and compact.go, and
 * testdata/motion holds files that both sides must read identically.
 *
 * Decoding uses only + - * / and Math.sqrt on doubles, which every engine
 * rounds the same way, so a decoded joint equals the encoder's to the last bit.
 */

export const JOINTS = 20;
export const JOINT = Object.freeze({
  head: 0, nose: 1, leftShoulder: 2, rightShoulder: 3, leftElbow: 4, rightElbow: 5, leftWrist: 6, rightWrist: 7,
  leftHand: 8, rightHand: 9, leftHip: 10, rightHip: 11, leftKnee: 12, rightKnee: 13, leftAnkle: 14, rightAnkle: 15,
  leftHeel: 16, rightHeel: 17, leftToe: 18, rightToe: 19,
});
export const MISSING = 0, ESTIMATED = 1, MEASURED = 2;
export const MAX_FRAMES = 1800;
export const MAX_COMPACT_BYTES = 256 << 10;

const ABSENT = -32768;
const STANDARD_STATURE = 1.6;
// upper arm, forearm, hand, thigh, shank, heel, foot, shoulders, hips, trunk, neck, face
const SHARES = [0.172, 0.150, 0.050, 0.245, 0.243, 0.040, 0.095, 0.200, 0.115, 0.288, 0.130, 0.060];
const [UPPER_ARM, FOREARM, HAND, THIGH, SHANK, HEEL, FOOT, SHOULDERS, HIPS, TRUNK, NECK, FACE] = SHARES.keys();
export const standardLengths = () => SHARES.map(share => share * STANDARD_STATURE);

const J = JOINT;
/** Links whose length must stay human: [from a, from b, to a, to b, segment]. */
const LINKS = [
  [J.leftShoulder, J.leftShoulder, J.leftElbow, J.leftElbow, UPPER_ARM], [J.rightShoulder, J.rightShoulder, J.rightElbow, J.rightElbow, UPPER_ARM],
  [J.leftElbow, J.leftElbow, J.leftWrist, J.leftWrist, FOREARM], [J.rightElbow, J.rightElbow, J.rightWrist, J.rightWrist, FOREARM],
  [J.leftWrist, J.leftWrist, J.leftHand, J.leftHand, HAND], [J.rightWrist, J.rightWrist, J.rightHand, J.rightHand, HAND],
  [J.leftHip, J.leftHip, J.leftKnee, J.leftKnee, THIGH], [J.rightHip, J.rightHip, J.rightKnee, J.rightKnee, THIGH],
  [J.leftKnee, J.leftKnee, J.leftAnkle, J.leftAnkle, SHANK], [J.rightKnee, J.rightKnee, J.rightAnkle, J.rightAnkle, SHANK],
  [J.leftAnkle, J.leftAnkle, J.leftHeel, J.leftHeel, HEEL], [J.rightAnkle, J.rightAnkle, J.rightHeel, J.rightHeel, HEEL],
  [J.leftAnkle, J.leftAnkle, J.leftToe, J.leftToe, FOOT], [J.rightAnkle, J.rightAnkle, J.rightToe, J.rightToe, FOOT],
  [J.leftShoulder, J.leftShoulder, J.rightShoulder, J.rightShoulder, SHOULDERS], [J.leftHip, J.leftHip, J.rightHip, J.rightHip, HIPS],
  [J.leftHip, J.rightHip, J.leftShoulder, J.rightShoulder, TRUNK], [J.leftShoulder, J.rightShoulder, J.head, J.head, NECK],
  [J.head, J.head, J.nose, J.nose, FACE],
];

export class MotionError extends Error {}
const fail = text => { throw new MotionError(text); };

function asBytes(data) {
  if (data instanceof Uint8Array) return data;
  if (data instanceof ArrayBuffer) return new Uint8Array(data);
  return fail('not binary data');
}

let crcTable;
export function crc32(bytes) {
  if (!crcTable) {
    crcTable = new Uint32Array(256);
    for (let n = 0; n < 256; n++) {
      let c = n;
      for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      crcTable[n] = c >>> 0;
    }
  }
  let c = 0xffffffff;
  for (const b of bytes) c = crcTable[(c ^ b) & 255] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

/**
 * A motion in memory: position[(frame * 20 + joint) * 3 + axis] in metres with z
 * up and the floor at zero, and state[frame * 20 + joint].
 */
export class Motion {
  constructor(frames, frameRate) {
    this.frames = frames;
    this.frameRate = frameRate;
    this.position = new Float64Array(frames * JOINTS * 3);
    this.state = new Uint8Array(frames * JOINTS);
    this.standard = false;
    this.errorMm = 0;
    this.cameras = 0;
    this.measuredPercent = 0;
  }
  get duration() { return (this.frames - 1) / this.frameRate; }
  at(frame, joint) {
    const i = (frame * JOINTS + joint) * 3;
    return [this.position[i], this.position[i + 1], this.position[i + 2]];
  }
}

/** Lengths are judged in whole millimetres, as in the uncompressed file. */
function checkLinks(motion) {
  const body = standardLengths(), p = motion.position.map(v => millimetres(v) / 1000);
  for (let f = 0; f < motion.frames; f++) {
    const base = f * JOINTS;
    for (const [a, b, c, d, segment] of LINKS) {
      if (!motion.state[base + a] || !motion.state[base + b] || !motion.state[base + c] || !motion.state[base + d]) continue;
      let sum = 0;
      for (let k = 0; k < 3; k++) {
        const from = (p[(base + a) * 3 + k] + p[(base + b) * 3 + k]) * 0.5, to = (p[(base + c) * 3 + k] + p[(base + d) * 3 + k]) * 0.5;
        sum += (from - to) * (from - to);
      }
      const length = Math.sqrt(sum), want = body[segment];
      // No distance between whole millimetres equals one of these limits, so
      // every reader decides alike.
      const likely = motion.standard ? Math.abs(length - want) <= 0.0031 : length <= want * 2.2 + 0.0501 && want * 0.3 - 0.0301 <= length;
      if (!likely) fail('a segment length does not belong to a person');
    }
  }
}

/** Reads the uncompressed file, 20 + 123 bytes per frame. */
export function parseMotion(data) {
  const bytes = asBytes(data);
  if (bytes.length < 20 || String.fromCharCode(...bytes.subarray(0, 8)) !== 'RANGLEM1') fail('missing RANGLEM1 header');
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const frames = view.getUint16(8, true);
  if (frames < 2 || frames > MAX_FRAMES || bytes.length !== 20 + frames * 123) fail('size does not match the frame count');
  if (bytes[10] !== JOINTS || bytes[11] > 1 || bytes[19] > 100) fail('unknown joint layout, flags or summary');
  const rate = view.getFloat32(12, true);
  if (!(rate >= 1 && rate <= 240)) fail('frame rate is outside 1..240');
  const motion = new Motion(frames, rate);
  motion.standard = bytes[11] === 1;
  motion.errorMm = view.getUint16(16, true);
  motion.cameras = bytes[18];
  motion.measuredPercent = bytes[19];
  const bitsAt = 20 + frames * JOINTS * 6;
  let present = 0;
  for (let f = 0; f < frames; f++) {
    const bits = bytes[bitsAt + 3 * f] | bytes[bitsAt + 3 * f + 1] << 8 | bytes[bitsAt + 3 * f + 2] << 16;
    if (bits >> JOINTS) fail('reserved bits are set');
    for (let j = 0; j < JOINTS; j++) {
      const at = 20 + (f * JOINTS + j) * 6, q = [view.getInt16(at, true), view.getInt16(at + 2, true), view.getInt16(at + 4, true)];
      const gone = q.filter(v => v === ABSENT).length, measured = bits >> j & 1;
      if (gone === 3 && !measured) continue;
      if (gone) fail('a joint is partly missing');
      present++;
      motion.state[f * JOINTS + j] = measured ? MEASURED : ESTIMATED;
      for (let k = 0; k < 3; k++) motion.position[(f * JOINTS + j) * 3 + k] = q[k] / 1000;
    }
  }
  if (!present) fail('no joint is present');
  checkLinks(motion);
  return motion;
}

/** Half away from zero, like Go's math.Round. */
const millimetres = metres => {
  const size = Math.abs(metres * 1000), whole = Math.floor(size);
  return Math.sign(metres) * (whole + (size - whole >= 0.5));
};

/** Writes the uncompressed file. */
export function encodeMotion(motion) {
  const bytes = new Uint8Array(20 + motion.frames * 123), view = new DataView(bytes.buffer);
  bytes.set([...'RANGLEM1'].map(c => c.charCodeAt(0)));
  view.setUint16(8, motion.frames, true);
  bytes[10] = JOINTS;
  bytes[11] = motion.standard ? 1 : 0;
  view.setFloat32(12, motion.frameRate, true);
  view.setUint16(16, motion.errorMm, true);
  bytes[18] = motion.cameras;
  bytes[19] = motion.measuredPercent;
  for (let f = 0; f < motion.frames; f++) {
    let bits = 0;
    for (let j = 0; j < JOINTS; j++) {
      const i = f * JOINTS + j;
      if (motion.state[i] === MEASURED) bits |= 1 << j;
      for (let k = 0; k < 3; k++) {
        view.setInt16(20 + i * 6 + k * 2, motion.state[i] === MISSING ? ABSENT : millimetres(motion.position[i * 3 + k]), true);
      }
    }
    const at = 20 + motion.frames * JOINTS * 6 + 3 * f;
    bytes[at] = bits; bytes[at + 1] = bits >> 8; bytes[at + 2] = bits >> 16;
  }
  return bytes;
}

// ---- compact form ----------------------------------------------------------

const LEARNING = [26000, 18000, 13500, 10800, 9000, 7700, 6700, 5900, 5200, 4600, 4100, 3700, 3300, 3000, 2800, 2600, 2400];

/** Binary range decoder; a chance is an index into parallel p and n arrays. */
class Decoder {
  constructor(bytes, chances) {
    this.in = bytes;
    this.at = 0;
    this.size = 0xffffffff;
    this.code = 0;
    this.p = new Uint32Array(chances).fill(1 << 15);
    this.n = new Uint8Array(chances);
    for (let i = 0; i < 4; i++) this.code = (this.code << 8 | this.next()) >>> 0;
  }
  next() { return this.at++ < this.in.length ? this.in[this.at - 1] : 0; }
  bit(c) {
    // Products stay below 2^48, so doubles hold them exactly.
    const bound = Math.floor(this.size * this.p[c] / 65536);
    const rate = LEARNING[this.n[c]];
    let bit = 0, p = this.p[c];
    if (this.code < bound) {
      this.size = bound;
      p += Math.floor((65535 - p) * rate / 65536);
    } else {
      this.code -= bound;
      this.size -= bound;
      bit = 1;
      p -= Math.floor(p * rate / 65536);
    }
    this.p[c] = p < 200 ? 200 : p > 65335 ? 65335 : p;
    if (this.n[c] < LEARNING.length - 1) this.n[c]++;
    this.normalise();
    return bit;
  }
  even() {
    this.size >>>= 1;
    let bit = 0;
    if (this.code >= this.size) { this.code -= this.size; bit = 1; }
    this.normalise();
    return bit;
  }
  normalise() {
    while (this.size < 0x1000000) {
      this.size = (this.size << 8) >>> 0;
      this.code = (this.code << 8 | this.next()) >>> 0;
    }
  }
}

const COARSEST = 4, LEVELS = 4, SIZE_STEPS = 10, MAX_BITS = 20;
const [ROOT, TRUNK_GROUP, UPPER, LOWER, TIP] = [0, 1, 2, 3, 4], GROUPS = 5;
// [segment, from a, from b, to a, to b, across, group]; parents come first.
const CHANNELS = [
  [HIPS, J.leftHip, J.rightHip, J.leftHip, J.rightHip, true, TRUNK_GROUP],
  [TRUNK, J.leftHip, J.rightHip, J.leftShoulder, J.rightShoulder, false, TRUNK_GROUP],
  [SHOULDERS, J.leftShoulder, J.rightShoulder, J.leftShoulder, J.rightShoulder, true, TRUNK_GROUP],
  [NECK, J.leftShoulder, J.rightShoulder, J.head, J.head, false, TRUNK_GROUP],
  [FACE, J.head, J.head, J.nose, J.nose, false, TIP],
  [UPPER_ARM, J.leftShoulder, J.leftShoulder, J.leftElbow, J.leftElbow, false, UPPER],
  [UPPER_ARM, J.rightShoulder, J.rightShoulder, J.rightElbow, J.rightElbow, false, UPPER],
  [FOREARM, J.leftElbow, J.leftElbow, J.leftWrist, J.leftWrist, false, LOWER],
  [FOREARM, J.rightElbow, J.rightElbow, J.rightWrist, J.rightWrist, false, LOWER],
  [HAND, J.leftWrist, J.leftWrist, J.leftHand, J.leftHand, false, TIP],
  [HAND, J.rightWrist, J.rightWrist, J.rightHand, J.rightHand, false, TIP],
  [THIGH, J.leftHip, J.leftHip, J.leftKnee, J.leftKnee, false, UPPER],
  [THIGH, J.rightHip, J.rightHip, J.rightKnee, J.rightKnee, false, UPPER],
  [SHANK, J.leftKnee, J.leftKnee, J.leftAnkle, J.leftAnkle, false, LOWER],
  [SHANK, J.rightKnee, J.rightKnee, J.rightAnkle, J.rightAnkle, false, LOWER],
  [HEEL, J.leftAnkle, J.leftAnkle, J.leftHeel, J.leftHeel, false, TIP],
  [HEEL, J.rightAnkle, J.rightAnkle, J.rightHeel, J.rightHeel, false, TIP],
  [FOOT, J.leftAnkle, J.leftAnkle, J.leftToe, J.leftToe, false, TIP],
  [FOOT, J.rightAnkle, J.rightAnkle, J.rightToe, J.rightToe, false, TIP],
];
const TOP = LEVELS * GROUPS * SIZE_STEPS * MAX_BITS, FAR = TOP + MAX_BITS + 1, STATE = FAR + 1, CHANCES = STATE + 6;

export const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
export const cross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
function unit(a) {
  const n = Math.sqrt(dot(a, a));
  return n > 1e-9 ? [a[0] / n, a[1] / n, a[2] / n] : [0, 0, 1];
}
function tangent(d) {
  let k = 0;
  for (let i = 1; i < 3; i++) if (Math.abs(d[i]) < Math.abs(d[k])) k = i;
  const axis = [0, 0, 0];
  axis[k] = 1;
  const e1 = unit(cross(d, axis));
  return [e1, cross(d, e1)];
}
const half = (a, b) => [(a[0] + b[0]) * 0.5, (a[1] + b[1]) * 0.5, (a[2] + b[2]) * 0.5];

const KERNELS = {
  first: [[-1, 1.5], [-2, -0.5]],
  wide: [[-5, 0.01171875], [-3, -0.09765625], [-1, 0.5859375], [1, 0.5859375], [3, -0.09765625], [5, 0.01171875]],
  full: [[-3, -0.0625], [-1, 0.5625], [1, 0.5625], [3, -0.0625]],
  start: [[-1, 0.375], [1, 0.75], [3, -0.125]],
  end: [[-3, -0.125], [-1, 0.75], [1, 0.375]],
  pair: [[-1, 0.5], [1, 0.5]],
  beyond: [[-1, 1.5], [-3, -0.5]],
};
function predict(rows, i, stride, frames) {
  let kernel;
  if (stride === COARSEST) {
    if (i === 0) return [0, 0, 0];
    if (i < 2 * stride) return [...rows[i - stride]];
    kernel = KERNELS.first;
  } else {
    const near = i + stride < frames, far = i + 3 * stride < frames, early = i - 3 * stride >= 0;
    if (i - 5 * stride >= 0 && i + 5 * stride < frames) kernel = KERNELS.wide;
    else if (near && far && early) kernel = KERNELS.full;
    else if (near && far) kernel = KERNELS.start;
    else if (near && early) kernel = KERNELS.end;
    else if (near) kernel = KERNELS.pair;
    else if (early) kernel = KERNELS.beyond;
    else return [...rows[i - stride]];
  }
  const out = [0, 0, 0];
  for (const [offset, weight] of kernel) {
    const v = rows[i + offset * stride];
    for (let k = 0; k < 3; k++) out[k] = out[k] + v[k] * weight;
  }
  return out;
}

function decodeBody(decoder, motion, body, step) {
  const { frames, position, state } = motion;
  const recent = new Int32Array((CHANNELS.length + 1) * 3);
  const number = (level, group, slot) => {
    const context = (((level * GROUPS + group) * SIZE_STEPS) + Math.min((recent[slot] + 4) >> 3, SIZE_STEPS - 1)) * MAX_BITS;
    let length = 0;
    while (length < MAX_BITS && decoder.bit(context + length)) length++;
    recent[slot] = Math.floor((recent[slot] * 2 + length * 8 + 1) / 3);
    if (!length) return 0;
    let out = 1;
    for (let k = length - 2; k >= 0; k--) out = out * 2 + (k === length - 2 ? decoder.bit(TOP + length) : decoder.even());
    return decoder.even() ? -out : out;
  };
  const before = new Uint8Array(JOINTS);
  for (let f = 0; f < frames; f++) {
    for (let j = 0; j < JOINTS; j++) {
      let value = MEASURED;
      if (decoder.bit(STATE + before[j])) value = MISSING;
      else if (decoder.bit(STATE + 3 + before[j])) value = ESTIMATED;
      state[f * JOINTS + j] = before[j] = value;
    }
  }
  const roots = new Array(frames), directions = CHANNELS.map(() => new Array(frames));
  const visit = (i, stride, level) => {
    const base = i * JOINTS, seen = j => state[base + j] !== MISSING, points = new Array(JOINTS).fill(null);
    const root = predict(roots, i, stride, frames);
    if (seen(J.leftHip) && seen(J.rightHip)) {
      for (let k = 0; k < 3; k++) root[k] = root[k] + number(level, ROOT, CHANNELS.length * 3 + k) * step;
    }
    roots[i] = root;
    let chest = [0, 0, 0];
    for (let c = 0; c < CHANNELS.length; c++) {
      const [segment, fromA, fromB, toA, toB, across, group] = CHANNELS[c], length = body[segment];
      const start = segment === SHOULDERS || segment === NECK ? chest : segment === HIPS || segment === TRUNK ? root : half(points[fromA], points[fromB]);
      let d = unit(i === 0 ? [0, 0, 1] : predict(directions[c], i, stride, frames));
      if (seen(fromA) && seen(fromB) && seen(toA) && seen(toB)) {
        if (decoder.bit(FAR)) {
          let axis = 0;
          for (let k = 0; k < 3; k++) axis = axis << 1 | decoder.even();
          axis = Math.min(axis, 5);
          d = [0, 0, 0];
          d[axis >> 1] = 1 - 2 * (axis & 1);
        }
        const grain = across ? step / (length * 0.5) : step / length;
        const [e1, e2] = tangent(d);
        const a = number(level, group, c * 3) * grain, b = number(level, group, c * 3 + 1) * grain;
        d = unit([d[0] + e1[0] * a + e2[0] * b, d[1] + e1[1] * a + e2[1] * b, d[2] + e1[2] * a + e2[2] * b]);
      }
      directions[c][i] = d;
      if (across) {
        const h = length * 0.5;
        points[toA] = [start[0] + d[0] * h, start[1] + d[1] * h, start[2] + d[2] * h];
        points[toB] = [start[0] - d[0] * h, start[1] - d[1] * h, start[2] - d[2] * h];
        continue;
      }
      const end = [start[0] + d[0] * length, start[1] + d[1] * length, start[2] + d[2] * length];
      if (segment === TRUNK) chest = end; else points[toA] = end;
    }
    for (let j = 0; j < JOINTS; j++) if (seen(j)) position.set(points[j], (base + j) * 3);
  };
  for (let i = 0; i < frames; i += COARSEST) visit(i, COARSEST, Math.min(i, 1));
  for (let stride = COARSEST / 2, level = 2; stride >= 1; stride /= 2, level++) {
    for (let i = stride; i < frames; i += 2 * stride) visit(i, stride, level);
  }
}

/** Reads the compact form and applies every check of the uncompressed file. */
export function parseCompact(data) {
  const bytes = asBytes(data);
  if (bytes.length < 14 || bytes.length > MAX_COMPACT_BYTES || bytes[0] !== 0xb6 || bytes[1] > 1) fail('not a compact motion');
  const end = bytes.length - 4, view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (crc32(bytes.subarray(0, end)) !== view.getUint32(end, true)) fail('compact motion is damaged');
  let at = 4;
  const varint = limit => {
    let value = 0, scale = 1;
    for (let k = 0; k < 4; k++) {
      if (at >= end) break;
      const b = bytes[at++];
      value += (b & 127) * scale;
      scale *= 128;
      // Only the shortest spelling of a number is valid.
      if (b < 128) return value <= limit && (b || !k) ? value : fail('header value is out of range');
    }
    return fail('header is cut short');
  };
  const frames = varint(MAX_FRAMES), errorMm = varint(65535);
  if (frames < 2 || bytes[2] < 1 || bytes[2] > 240 || bytes[3] === 0 || at + 2 > end) fail('frame count, rate or step is out of range');
  const motion = new Motion(frames, bytes[2]);
  motion.standard = bytes[1] === 1;
  motion.errorMm = errorMm;
  motion.cameras = bytes[at++];
  motion.measuredPercent = bytes[at++];
  if (motion.measuredPercent > 100) fail('summary is out of range');
  let body = standardLengths();
  if (!motion.standard) {
    if (at + 2 * body.length > end) fail('segment lengths are missing');
    body = body.map((_, i) => view.getUint16(at + 2 * i, true) / 10000);
    if (body.includes(0)) fail('segment length is zero');
    at += 2 * body.length;
  }
  const decoder = new Decoder(bytes.subarray(at, end), CHANCES);
  decodeBody(decoder, motion, body, bytes[3] / 16000);
  // There is one proper ending, so nothing can be hidden behind the movement.
  if (decoder.at !== decoder.in.length + 3 || decoder.code >= 0x1000000) fail('compact motion is cut short or has bytes left over');
  let present = false;
  for (let i = 0; i < motion.position.length; i++) if (!(Math.abs(millimetres(motion.position[i])) <= 32767)) fail('position is out of range');
  for (const s of motion.state) present ||= s !== MISSING;
  if (!present) fail('no joint is present');
  checkLinks(motion);
  return motion;
}

// ---- what a phone sends ----------------------------------------------------

/**
 * Packs joint tracks. Every frame takes exactly 104 bytes: a time and twenty
 * times x, y and confidence. There is no field that could hold an image.
 * points[j] is [x, y, confidence] in pixels, or null when unseen.
 */
export function encodeTrack({ width, height, up = null, clockSigma, frames }) {
  if (frames.length < 15 || frames.length > MAX_FRAMES) fail('a track needs 15 to 1800 frames');
  const bytes = new Uint8Array(40 + frames.length * 104), view = new DataView(bytes.buffer);
  bytes.set([...'RANGLEK1'].map(c => c.charCodeAt(0)));
  view.setUint16(8, width, true);
  view.setUint16(10, height, true);
  view.setUint16(12, frames.length, true);
  bytes[14] = JOINTS;
  if (up) {
    const n = Math.hypot(...up);
    if (!(n > 0)) fail('up direction is not a direction');
    bytes[15] = 1;
    up.forEach((v, k) => view.setFloat32(16 + 4 * k, v / n, true));
  }
  view.setFloat32(28, clockSigma, true);
  view.setFloat64(32, frames[0].time, true);
  frames.forEach((frame, i) => {
    const at = 40 + i * 104;
    view.setUint32(at, Math.round((frame.time - frames[0].time) * 1e6), true);
    for (let j = 0; j < JOINTS; j++) {
      const point = frame.points[j], confidence = point ? Math.round(Math.min(Math.max(point[2], 0), 1) * 255) : 0;
      if (!confidence || !(point[0] >= 0 && point[0] <= width && point[1] >= 0 && point[1] <= height)) continue;
      view.setUint16(at + 4 + 5 * j, Math.round(point[0] / width * 65535), true);
      view.setUint16(at + 6 + 5 * j, Math.round(point[1] / height * 65535), true);
      bytes[at + 8 + 5 * j] = confidence;
    }
  });
  return bytes;
}
