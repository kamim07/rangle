import { JOINT as J, JOINTS, MEASURED, MISSING, standardLengths } from './motion-codec.js';

/**
 * The figure shown to viewers. Its surface is not downloaded: it is computed on
 * the device from a few rounded shapes, so it costs no bytes, stays smooth at any
 * zoom and carries nothing about the person who was recorded.
 *
 * Coordinates are metres, x forward, y to the figure's left, z up.
 */

// ---- small vector and quaternion helpers -----------------------------------

export const sub = (a, b) => [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
export const add = (a, b) => [a[0] + b[0], a[1] + b[1], a[2] + b[2]];
export const scale = (a, s) => [a[0] * s, a[1] * s, a[2] * s];
export const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
export const cross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
export const middle = (a, b) => scale(add(a, b), 0.5);
export const length = a => Math.hypot(a[0], a[1], a[2]);
export const unit = (a, fallback = [0, 0, 1]) => { const n = length(a); return n > 1e-9 ? scale(a, 1 / n) : fallback; };
const mix = (a, b, t) => add(scale(a, 1 - t), scale(b, t));
/** Turns v by the shortest rotation that takes direction a to direction b. */
export function swing(a, b, v) {
  const both = add(a, b);
  return add(sub(v, scale(both, dot(both, v) / Math.max(1 + dot(a, b), 1e-6))), scale(b, 2 * dot(a, v)));
}
const smooth = (t, from, to) => { const x = Math.min(Math.max((t - from) / (to - from), 0), 1); return x * x * (3 - 2 * x); };

/** Rotation as three columns: the images of the x, y and z axes. */
function frame(z, y) {
  z = unit(z);
  y = unit(sub(y, scale(z, dot(y, z))), unit(cross(z, Math.abs(z[0]) < 0.9 ? [1, 0, 0] : [0, 1, 0])));
  return [cross(y, z), y, z];
}
function toQuaternion([x, y, z]) {
  const t = x[0] + y[1] + z[2];
  let q;
  if (t > 0) q = [t + 1, y[2] - z[1], z[0] - x[2], x[1] - y[0]];
  else if (x[0] > y[1] && x[0] > z[2]) q = [y[2] - z[1], 1 + x[0] - y[1] - z[2], y[0] + x[1], z[0] + x[2]];
  else if (y[1] > z[2]) q = [z[0] - x[2], y[0] + x[1], 1 + y[1] - x[0] - z[2], z[1] + y[2]];
  else q = [x[1] - y[0], z[0] + x[2], z[1] + y[2], 1 + z[2] - x[0] - y[1]];
  const n = Math.hypot(...q);
  return q.map(v => v / n);
}
function fromQuaternion([w, x, y, z]) {
  return [[1 - 2 * (y * y + z * z), 2 * (x * y + w * z), 2 * (x * z - w * y)],
    [2 * (x * y - w * z), 1 - 2 * (x * x + z * z), 2 * (y * z + w * x)],
    [2 * (x * z + w * y), 2 * (y * z - w * x), 1 - 2 * (x * x + y * y)]];
}
/**
 * The rotation in the middle between two. Two half turns lead from one to the
 * other; the one on the side of "near" is meant. An arm held overhead would
 * otherwise turn its shoulder inside out.
 */
function halfway(a, b, near) {
  const same = (p, q) => p[0] * q[0] + p[1] * q[1] + p[2] * q[2] + p[3] * q[3] < 0 ? q.map(v => -v) : q;
  const p = toQuaternion(a), q = same(same(p, toQuaternion(near)), toQuaternion(b)), s = p.map((v, i) => v + q[i]), n = Math.hypot(...s) || 1;
  return fromQuaternion(s.map(v => v / n));
}

// ---- resting figure ----------------------------------------------------------

const [UPPER_ARM, FOREARM, HAND, THIGH, SHANK, HEEL, FOOT, SHOULDERS, HIPS, TRUNK, NECK, FACE] = standardLengths();

/** Joint positions of the figure standing with arms and legs slightly spread. */
export function restingJoints() {
  const p = new Array(20), pelvis = [0, 0, THIGH + SHANK + 0.075], chest = add(pelvis, [0, 0, TRUNK]);
  p[J.head] = add(chest, [0.012, 0, Math.sqrt(NECK * NECK - 0.012 * 0.012)]);
  p[J.nose] = add(p[J.head], [FACE, 0, 0]);
  for (const [side, sign] of [[0, 1], [1, -1]]) {
    const at = joint => joint + side;
    const arm = [0, sign * Math.sin(0.82), -Math.cos(0.82)], leg = unit([0, sign * 0.10, -1]);
    p[at(J.leftShoulder)] = add(chest, [0, sign * SHOULDERS / 2, 0]);
    p[at(J.leftElbow)] = add(p[at(J.leftShoulder)], scale(arm, UPPER_ARM));
    p[at(J.leftWrist)] = add(p[at(J.leftElbow)], scale(arm, FOREARM));
    p[at(J.leftHand)] = add(p[at(J.leftWrist)], scale(arm, HAND));
    p[at(J.leftHip)] = add(pelvis, [0, sign * HIPS / 2, 0]);
    p[at(J.leftKnee)] = add(p[at(J.leftHip)], scale(leg, THIGH));
    p[at(J.leftAnkle)] = add(p[at(J.leftKnee)], scale(leg, SHANK));
    p[at(J.leftHeel)] = add(p[at(J.leftAnkle)], scale(unit([-0.55, 0, -0.84]), HEEL));
    p[at(J.leftToe)] = add(p[at(J.leftAnkle)], scale(unit([0.94, sign * 0.06, -0.34]), FOOT));
  }
  return p;
}

// Bones. Helpers turn half as far as the joint they sit on, which keeps elbows,
// knees, hips and shoulders from collapsing when they bend.
export const BONES = ['pelvis', 'waist', 'chest', 'head', 'shoulderL', 'shoulderR', 'upperArmL', 'upperArmR', 'elbowL', 'elbowR',
  'forearmL', 'forearmR', 'handL', 'handR', 'hipL', 'hipR', 'thighL', 'thighR', 'kneeL', 'kneeR', 'shankL', 'shankR', 'footL', 'footR'];
const B = Object.fromEntries(BONES.map((name, i) => [name, i]));
const HELPERS = [['waist', 'pelvis', 'chest'], ['shoulderL', 'chest', 'upperArmL'], ['shoulderR', 'chest', 'upperArmR'],
  ['elbowL', 'upperArmL', 'forearmL'], ['elbowR', 'upperArmR', 'forearmR'], ['hipL', 'pelvis', 'thighL'], ['hipR', 'pelvis', 'thighR'],
  ['kneeL', 'thighL', 'shankL'], ['kneeR', 'thighR', 'shankR']].map(row => row.map(name => B[name]));

/**
 * The joints that set the place of a part, and those that only set its direction.
 * A helper needs what the two parts beside it need.
 */
const NEEDS = (() => {
  const top = [J.leftShoulder, J.rightShoulder], hips = [J.leftHip, J.rightHip];
  const rows = { pelvis: [hips, top], chest: [top, hips], head: [[...top, J.head], [J.nose]] };
  for (const [s, k] of [['L', 0], ['R', 1]]) {
    const a = J.leftShoulder + k, e = J.leftElbow + k, w = J.leftWrist + k, h = J.leftHip + k, n = J.leftKnee + k, f = J.leftAnkle + k;
    rows['upperArm' + s] = [[a, e], []]; rows['forearm' + s] = [[e, w], []]; rows['hand' + s] = [[e, w], [J.leftHand + k]];
    rows['thigh' + s] = [[h, n], []]; rows['shank' + s] = [[n, f], []]; rows['foot' + s] = [[n, f], [J.leftHeel + k, J.leftToe + k]];
  }
  for (const [helper, a, b] of HELPERS) rows[BONES[helper]] = [0, 1].map(i => [...rows[BONES[a]][i], ...rows[BONES[b]][i]]);
  return BONES.map(name => rows[name]);
})();
/** Every joint that a part depends on. */
export const BONE_JOINTS = NEEDS.map(row => [...new Set(row.flat())]);

/**
 * How each part may be drawn: 1 solid, only when all its joints were measured;
 * 0.5 hatched; 0 not at all, because nobody knows where it is.
 */
export function supportOf(known, out = new Float32Array(BONES.length)) {
  NEEDS.forEach(([place], i) => {
    out[i] = BONE_JOINTS[i].every(j => known[j] === MEASURED) ? 1 : place.some(j => known[j] === MISSING) ? 0 : 0.5;
  });
  return out;
}

// ---- surface -------------------------------------------------------------------

// Shapes return the distance from a point to their surface. They are called a
// few hundred thousand times while the surface is built, so they take plain
// numbers and allocate nothing.

/** A cone with rounded ends, optionally flattened along x. */
function roundCone(a, b, ra, rb, flat = 1) {
  const [ax, ay, az] = a, bx = (b[0] - ax) / flat, by = b[1] - ay, bz = b[2] - az, inverse = 1 / (bx * bx + by * by + bz * bz), slope = rb - ra, k = Math.min(1, flat);
  const shape = (x, y, z) => {
    x = (x - ax) / flat; y -= ay; z -= az;
    let t = (x * bx + y * by + z * bz) * inverse;
    t = t < 0 ? 0 : t > 1 ? 1 : t;
    x -= bx * t; y -= by * t; z -= bz * t;
    return (Math.sqrt(x * x + y * y + z * z) - ra - slope * t) * k;
  };
  const r = Math.max(ra, rb) * Math.max(1, flat);
  shape.ball = [...middle(a, b), length(sub(a, b)) / 2 + r];
  return shape;
}
function ellipsoid(c, r) {
  const [cx, cy, cz] = c, ix = 1 / r[0], iy = 1 / r[1], iz = 1 / r[2], small = Math.min(...r);
  const shape = (x, y, z) => {
    x = (x - cx) * ix; y = (y - cy) * iy; z = (z - cz) * iz;
    const k = Math.sqrt(x * x + y * y + z * z);
    x *= ix; y *= iy; z *= iz;
    const g = Math.sqrt(x * x + y * y + z * z);
    return g < 1e-9 ? -small : k * (k - 1) / g;
  };
  shape.ball = [...c, Math.max(...r)];
  return shape;
}
function blend(a, b, k) {
  const h = k - Math.abs(a - b), least = a < b ? a : b;
  return h > 0 ? least - h * h / k * 0.25 : least;
}
/** Two shapes melted together over a width of k. */
function melt(f, g, k) {
  const shape = (x, y, z) => blend(f(x, y, z), g(x, y, z), k);
  const [p, q] = [f.ball, g.ball], c = middle(p, q);
  shape.ball = [...c, Math.max(length(sub(p, c)) + p[3], length(sub(q, c)) + q[3]) + k / 4];
  return shape;
}

function makeParts(p) {
  const pelvis = middle(p[J.leftHip], p[J.rightHip]), chest = middle(p[J.leftShoulder], p[J.rightShoulder]), z = chest[2] - pelvis[2];
  const up = (h, x = 0) => [x, 0, pelvis[2] + z * h];
  const parts = [
    [B.pelvis, melt(ellipsoid(up(0.06, -0.004), [0.098, 0.142, 0.105]), ellipsoid(up(-0.03, -0.026), [0.088, 0.128, 0.088]), 0.05)],
    [B.chest, melt(melt(ellipsoid(up(0.70, 0.006), [0.108, 0.148, 0.172]), roundCone(up(0.25), up(0.62), 0.104, 0.118, 0.86), 0.09),
      roundCone(add(p[J.leftShoulder], [0, -0.012, 0.004]), add(p[J.rightShoulder], [0, 0.012, 0.004]), 0.052, 0.052), 0.08)],
    [B.head, melt(melt(ellipsoid(add(p[J.head], [0.004, 0, 0.022]), [0.096, 0.076, 0.108]), ellipsoid(add(p[J.head], [0.026, 0, -0.045]), [0.062, 0.052, 0.062]), 0.05),
      melt(roundCone(add(chest, [-0.004, 0, 0.02]), add(p[J.head], [-0.012, 0, -0.05]), 0.052, 0.047), roundCone(add(p[J.nose], [-0.012, 0, 0.012]), add(p[J.nose], [0.004, 0, -0.012]), 0.009, 0.013), 0.012), 0.022)],
  ];
  for (const [side, k] of [['L', 0], ['R', 1]]) {
    const at = joint => p[joint + k], bone = name => B[name + side];
    const a = at(J.leftShoulder), e = at(J.leftElbow), w = at(J.leftWrist), h = at(J.leftHand), arm = unit(sub(e, a));
    const hip = at(J.leftHip), n = at(J.leftKnee), f = at(J.leftAnkle), leg = unit(sub(f, n)), toe = at(J.leftToe), ground = toe[2] - 0.024;
    const foot = melt(roundCone(add(at(J.leftHeel), [0.012, 0, 0.004]), add(toe, [0.035, 0, 0.006]), 0.034, 0.024),
      roundCone(add(f, [0.004, 0, 0.01]), add(mix(f, toe, 0.55), [0, 0, 0.004]), 0.033, 0.026), 0.035);
    const sole = (x, y, z) => Math.max(foot(x, y, z), ground - z);
    sole.ball = foot.ball;
    parts.push(
      [bone('upperArm'), melt(roundCone(a, e, 0.049, 0.036), ellipsoid(add(a, scale(arm, 0.045)), [0.052, 0.050, 0.060]), 0.03)],
      [bone('forearm'), melt(roundCone(e, w, 0.036, 0.024), ellipsoid(add(e, scale(arm, 0.065)), [0.040, 0.038, 0.058]), 0.03)],
      [bone('hand'), melt(roundCone(add(w, scale(arm, 0.02)), add(h, scale(arm, 0.055)), 0.026, 0.017, 1.35), roundCone(add(w, [0.012, 0, 0]), add(h, [0.040, 0, 0]), 0.013, 0.010), 0.018)],
      [bone('thigh'), melt(roundCone(add(hip, [0, 0, -0.01]), n, 0.080, 0.049), ellipsoid(add(mix(hip, n, 0.38), [0.014, 0, 0]), [0.074, 0.070, 0.135]), 0.05)],
      [bone('shank'), melt(roundCone(n, f, 0.048, 0.031), ellipsoid(add(add(n, scale(leg, 0.125)), [-0.020, 0, 0]), [0.044, 0.044, 0.092]), 0.04)],
      [bone('foot'), sole],
    );
  }
  return parts;
}

// Shapes that may melt into each other; anything else keeps a crisp crease.
const NEIGHBOURS = (() => {
  const rows = BONES.map(() => new Set());
  const join = (a, b) => { rows[B[a]].add(B[b]); rows[B[b]].add(B[a]); };
  join('pelvis', 'chest'); join('chest', 'head');
  for (const s of 'LR') {
    join('chest', 'upperArm' + s); join('upperArm' + s, 'forearm' + s); join('forearm' + s, 'hand' + s);
    join('pelvis', 'thigh' + s); join('thigh' + s, 'shank' + s); join('shank' + s, 'foot' + s);
  }
  return rows;
})();
const MELT = 0.036;

/**
 * Left and right are told apart by the colour of forearms, hands, lower legs
 * and feet. It fades in around elbows and knees: +1 left, -1 right, 0 neutral.
 */
function sideOf(bone, point, joints) {
  const k = bone.endsWith('L') ? 0 : bone.endsWith('R') ? 1 : -1;
  if (k < 0) return 0;
  const [top, bend] = /Arm|arm|hand/.test(bone) ? [joints[J.leftShoulder + k], joints[J.leftElbow + k]] : [joints[J.leftHip + k], joints[J.leftKnee + k]];
  return (k ? -1 : 1) * smooth(dot(sub(point, bend), unit(sub(bend, top))), -0.11, 0.07);
}

let cached;
/**
 * Builds the surface once: positions, normals, bone indexes and weights, side
 * colour and a cheap ambient shade for creases.
 */
export function bodyMesh(cell = 0.017) {
  if (cached?.cell === cell) return cached;
  const joints = restingJoints(), parts = makeParts(joints), values = new Float64Array(parts.length), shapes = parts.map(row => row[1]);
  const balls = Float64Array.from(shapes.flatMap(shape => shape.ball));
  // A shape whose surrounding ball is farther away than the surface found so far
  // cannot change the result; its value is then only a lower bound.
  const distance = (x, y, z) => {
    let first = 0;
    for (let i = 0; i < shapes.length; i++) {
      const dx = x - balls[i * 4], dy = y - balls[i * 4 + 1], dz = z - balls[i * 4 + 2];
      values[i] = Math.sqrt(dx * dx + dy * dy + dz * dz) - balls[i * 4 + 3];
      if (values[i] < values[first]) first = i;
    }
    let least = values[first] = shapes[first](x, y, z);
    for (let i = 0; i < shapes.length; i++) if (i !== first && values[i] < least + MELT) { values[i] = shapes[i](x, y, z); if (values[i] < least) least = values[i]; }
    let d = values[0];
    for (let i = 1; i < shapes.length; i++) d = blend(d, values[i], MELT);
    return d;
  };
  const low = [-0.20, -0.72, -0.03], high = [0.30, 0.72, 1.72];
  const [nx, ny, nz] = low.map((v, k) => Math.ceil((high[k] - v) / cell) + 1);
  const field = new Float32Array(nx * ny * nz), id = (x, y, z) => x + nx * (y + ny * z);
  // Distances change by at most one metre per metre, so one coarse sample tells
  // for a whole block that the surface cannot pass through it.
  const step = 4, reach = cell * (step * 0.5 * Math.sqrt(3) + 1.8);
  for (let z = 0; z < nz; z += step) for (let y = 0; y < ny; y += step) for (let x = 0; x < nx; x += step) {
    const d = distance(low[0] + (x + 1.5) * cell, low[1] + (y + 1.5) * cell, low[2] + (z + 1.5) * cell), near = Math.abs(d) < reach;
    for (let c = z; c < Math.min(z + step, nz); c++) for (let b = y; b < Math.min(y + step, ny); b++) for (let a = x; a < Math.min(x + step, nx); a++) {
      field[id(a, b, c)] = near ? distance(low[0] + a * cell, low[1] + b * cell, low[2] + c * cell) : d;
    }
  }
  // Surface nets: one point per cell the surface crosses, one square per edge.
  const pointOf = new Int32Array(nx * ny * nz).fill(-1), points = [], corner = new Float64Array(8);
  for (let z = 0; z < nz - 1; z++) for (let y = 0; y < ny - 1; y++) for (let x = 0; x < nx - 1; x++) {
    let mask = 0;
    for (let k = 0; k < 8; k++) { corner[k] = field[id(x + (k & 1), y + (k >> 1 & 1), z + (k >> 2))]; if (corner[k] < 0) mask |= 1 << k; }
    if (mask === 0 || mask === 255) continue;
    const sum = [0, 0, 0];
    let n = 0;
    for (let a = 0; a < 8; a++) for (let bit = 1; bit < 8; bit *= 2) {
      const b = a | bit;
      if (b === a || (corner[a] < 0) === (corner[b] < 0)) continue;
      const t = corner[a] / (corner[a] - corner[b]);
      for (let k = 0; k < 3; k++) { const from = a >> k & 1, to = b >> k & 1; sum[k] += from + (to - from) * t; }
      n++;
    }
    pointOf[id(x, y, z)] = points.length;
    points.push([low[0] + (x + sum[0] / n) * cell, low[1] + (y + sum[1] / n) * cell, low[2] + (z + sum[2] / n) * cell]);
  }
  const index = [], strides = [1, nx, nx * ny];
  for (let z = 1; z < nz - 1; z++) for (let y = 1; y < ny - 1; y++) for (let x = 1; x < nx - 1; x++) {
    const here = id(x, y, z), inside = field[here] < 0;
    for (let k = 0; k < 3; k++) {
      if (inside === field[here + strides[k]] < 0) continue;
      const u = strides[(k + 1) % 3], w = strides[(k + 2) % 3];
      const [a, b, c, d] = [pointOf[here - u - w], pointOf[here - w], pointOf[here], pointOf[here - u]];
      if (inside) index.push(a, b, c, a, c, d); else index.push(a, c, b, a, d, c);
    }
  }
  const count = points.length, position = new Float32Array(count * 3), normal = new Float32Array(count * 3);
  const bones = new Uint8Array(count * 4), weights = new Uint8Array(count * 4), side = new Float32Array(count), shade = new Float32Array(count);
  const weight = new Float64Array(BONES.length), h = 0.004;
  points.forEach(([x, y, z], i) => {
    // Slide the point onto the true surface; its slope is the normal.
    const gx = distance(x + h, y, z) - distance(x - h, y, z), gy = distance(x, y + h, z) - distance(x, y - h, z), gz = distance(x, y, z + h) - distance(x, y, z - h);
    const g = unit([gx, gy, gz]), d = Math.min(Math.max(distance(x, y, z), -cell), cell);
    x -= g[0] * d; y -= g[1] * d; z -= g[2] * d;
    position.set([x, y, z], i * 3);
    normal.set(g, i * 3);
    let open = 0;
    for (const far of [0.035, 0.10]) open += Math.min(Math.max(distance(x + g[0] * far, y + g[1] * far, z + g[2] * far) / far, 0), 1) / 2;
    shade[i] = open;
    distance(x, y, z);
    let main = 0;
    for (let k = 1; k < values.length; k++) if (values[k] < values[main]) main = k;
    const mainBone = parts[main][0];
    let total = 0;
    weight.fill(0);
    for (let k = 0; k < parts.length; k++) {
      const bone = parts[k][0];
      if (bone === mainBone || NEIGHBOURS[mainBone].has(bone)) total += weight[bone] = 1 / (0.012 + Math.max(values[k], 0)) ** 4;
    }
    for (let k = 0; k < weight.length; k++) weight[k] /= total;
    for (const [helper, a, b] of HELPERS) {
      const shared = Math.min(weight[a], weight[b]) * 0.9;
      weight[a] -= shared; weight[b] -= shared; weight[helper] = shared * 2;
    }
    const best = [];
    for (let k = 0; k < weight.length; k++) if (weight[k] > 0.004) best.push(k);
    best.sort((a, b) => weight[b] - weight[a]).splice(4);
    const kept = best.reduce((n, k) => n + weight[k], 0);
    let rest = 255;
    for (let k = best.length - 1; k >= 0; k--) {
      const w = k === 0 ? rest : Math.round(weight[best[k]] / kept * 255);
      bones[i * 4 + k] = best[k];
      weights[i * 4 + k] = w;
      rest -= w;
    }
    side[i] = sideOf(BONES[mainBone], [x, y, z], joints);
  });
  cached = { cell, position, normal, bones, weights, side, shade, index: count < 65536 ? new Uint16Array(index) : new Uint32Array(index), joints };
  return cached;
}

// ---- posing ---------------------------------------------------------------------

let rest;
/**
 * Turns joint positions into one rotation and origin per bone. Behind the joints
 * p may carry four directions: the hinges of the left and right elbow and of the
 * left and right knee. A straight limb does not show its own; without them it is
 * swung there from the resting figure without turning about itself.
 */
function bonesOf(p) {
  const pelvis = middle(p[J.leftHip], p[J.rightHip]), chest = middle(p[J.leftShoulder], p[J.rightShoulder]), spine = sub(chest, pelvis);
  const rotation = new Array(BONES.length), origin = new Array(BONES.length), reach = new Float64Array(BONES.length).fill(1);
  const set = (bone, r, o, l) => { rotation[bone] = r; origin[bone] = o; if (l) reach[bone] = l; };
  // The axes of a part if it had only moved along with the one before it.
  const carried = (bone, before) => rest ? rest.rotation[bone].map(v => rest.rotation[before].reduce((sum, axis, k) => add(sum, scale(rotation[before][k], dot(v, axis))), [0, 0, 0])) : rotation[before];
  set(B.pelvis, frame(spine, sub(p[J.leftHip], p[J.rightHip])), pelvis);
  set(B.chest, frame(spine, sub(p[J.leftShoulder], p[J.rightShoulder])), chest);
  const [ahead, , upwards] = rotation[B.chest], face = unit(sub(p[J.nose], p[J.head]), ahead), neck = unit(sub(p[J.head], chest), upwards);
  const crown = unit(sub(neck, scale(face, dot(neck, face))), upwards);
  set(B.head, [face, cross(crown, face), crown], p[J.head]);
  for (const [s, k] of [['L', 0], ['R', 1]]) {
    const limb = (before, upper, lower, a, b, c, hinge) => {
      const long = sub(a, b), along = unit(long), still = carried(B[upper + s], before), side = hinge ?? swing(still[2], along, still[1]), low = sub(b, c);
      set(B[upper + s], frame(along, side), a, length(long));
      set(B[lower + s], frame(low, side), b, length(low));
      return rotation[B[lower + s]];
    };
    const wrist = p[J.leftWrist + k], ankle = p[J.leftAnkle + k];
    const fore = limb(B.chest, 'upperArm', 'forearm', p[J.leftShoulder + k], p[J.leftElbow + k], wrist, p[JOINTS + k]), palm = unit(sub(wrist, p[J.leftHand + k]), fore[2]);
    set(B['hand' + s], frame(palm, swing(fore[2], palm, fore[1])), wrist);
    const shank = limb(B.pelvis, 'thigh', 'shank', p[J.leftHip + k], p[J.leftKnee + k], ankle, p[JOINTS + 2 + k]);
    const toe = unit(sub(p[J.leftToe + k], p[J.leftHeel + k]), shank[0]), lift = unit(sub(shank[2], scale(toe, dot(shank[2], toe))), shank[2]);
    set(B['foot' + s], [toe, cross(lift, toe), lift], ankle);
  }
  for (const [helper, a, b] of HELPERS) set(helper, halfway(rotation[a], rotation[b], carried(b, a)), helper === B.waist ? middle(pelvis, chest) : origin[b]);
  return { rotation, origin, reach };
}

/** Where elbows and knees point in relaxed limbs: left and right elbow, left and right knee. */
export function relaxedHinges(joints) {
  rest ??= bonesOf(restingJoints());
  const { rotation } = bonesOf(joints.slice(0, JOINTS));
  return [B.upperArmL, B.upperArmR, B.thighL, B.thighR].map(bone => rotation[bone][1]);
}

/**
 * Fills out with one 3x4 matrix per bone (rows, 12 floats each) that carries the
 * resting surface to the given joints. joints[i] is [x, y, z].
 */
export function poseBones(joints, out = new Float32Array(BONES.length * 12)) {
  rest ??= bonesOf(restingJoints());
  const now = bonesOf(joints);
  for (let i = 0; i < BONES.length; i++) {
    const r = now.rotation[i], q = rest.rotation[i], stretch = now.reach[i] / rest.reach[i];
    // columns: r · diag(1, 1, stretch) · q'
    for (let row = 0; row < 3; row++) {
      let shift = now.origin[i][row];
      for (let c = 0; c < 3; c++) {
        const v = r[0][row] * q[0][c] + r[1][row] * q[1][c] + r[2][row] * q[2][c] * stretch;
        out[i * 12 + row * 4 + c] = v;
        shift -= v * rest.origin[i][c];
      }
      out[i * 12 + row * 4 + 3] = shift;
    }
  }
  return out;
}

// Joints that only turn a part: the joint they sit on and the part above it.
const TURNING = [[J.nose, J.head, 'chest'], ...[['L', 0], ['R', 1]].flatMap(([s, k]) => [[J.leftHand + k, J.leftWrist + k, 'forearm' + s],
  [J.leftHeel + k, J.leftAnkle + k, 'shank' + s], [J.leftToe + k, J.leftAnkle + k, 'shank' + s]])];

/**
 * Puts hands, feet and the nose where a relaxed body holds them when nobody saw
 * them: the hand in line with the forearm, the foot square to the shank but not
 * below the floor, the face ahead. Otherwise the part would fold or point at some
 * place in the room.
 */
export function relax(joints, known) {
  const missing = TURNING.filter(([j]) => known[j] === MISSING);
  if (!missing.length) return;
  const m = poseBones(joints), still = restingJoints();
  for (const [j, on, part] of missing) {
    const i = B[part] * 12, d = sub(still[j], still[on]), p = joints[on].map((v, row) => v + m[i + row * 4] * d[0] + m[i + row * 4 + 1] * d[1] + m[i + row * 4 + 2] * d[2]);
    if (j >= J.leftHeel) p[2] = Math.max(p[2], Math.min(joints[on][2], still[j][2]));
    joints[j] = p;
  }
}
