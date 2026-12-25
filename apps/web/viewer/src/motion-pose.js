import { JOINT as J, JOINTS, MEASURED, MISSING } from './motion-codec.js';
import { add, cross, dot, length, middle, relax, relaxedHinges, restingJoints, scale, sub, swing, unit } from './motion-body.js';

/**
 * Makes a movement drawable at any instant, not only at recorded frames. What was
 * measured, estimated or never seen is kept apart all the way: the states decide
 * what is drawn and how, places alone never do.
 */

// Elbows and knees: [above, joint, below, side they open to].
const HINGES = [[J.leftShoulder, J.leftElbow, J.leftWrist, -1], [J.rightShoulder, J.rightElbow, J.rightWrist, -1],
  [J.leftHip, J.leftKnee, J.leftAnkle, 1], [J.rightHip, J.rightKnee, J.rightAnkle, 1]];
/** How long an elbow or a knee remembers where it pointed, in seconds. */
const MEMORY = 0.15;

/**
 * Prepares a motion for sampleAt. Every frame gets a place for all joints, because
 * even a joint that nobody saw takes part in turning the figure, and behind them
 * the four directions of the hinges.
 */
export function prepare(motion) {
  const { frames, frameRate, state } = motion, states = f => state.subarray(f * JOINTS, f * JOINTS + JOINTS), still = restingJoints();
  const place = Array.from({ length: frames }, (_, f) => Array.from({ length: JOINTS }, (_, j) => motion.at(f, j)));
  for (let j = 0; j < JOINTS; j++) {
    let last = -1;
    for (let f = 0; f < frames; f++) {
      if (states(f)[j] === MISSING) { if (last >= 0) place[f][j] = place[last][j]; continue; }
      if (last < 0) for (let g = 0; g < f; g++) place[g][j] = place[f][j];
      last = f;
    }
    if (last < 0) for (const row of place) row[j] = still[j];
  }
  place.forEach((row, f) => {
    const both = j => Math.min(states(f)[j], states(f)[j + 1]) > MISSING, hips = both(J.leftHip), top = both(J.leftShoulder);
    // Half a trunk stands upright until the other half is seen.
    if (hips !== top) hang(row, hips ? J.leftHip : J.leftShoulder, hips ? J.leftShoulder : J.leftHip, still);
  });
  const relaxed = place.map(row => relaxedHinges(row)), keep = Math.exp(-1 / (MEMORY * frameRate));
  HINGES.forEach((hinge, n) => steady(place, hinge, states, relaxed.map(row => row[n]), keep));
  place.forEach((row, f) => relax(row, states(f)));

  // The camera follows the pelvis slowly, so that the figure moves and not the room,
  // and stands back far enough for everything the movement reaches.
  const path = [], reach = Math.max(1, Math.round(frameRate * 0.7));
  for (let f = 0; f < frames; f++) {
    const sum = [0, 0, 0];
    let total = 0;
    for (let g = Math.max(0, f - reach); g <= Math.min(frames - 1, f + reach); g++) {
      const w = 1 + reach - Math.abs(g - f), p = middle(place[g][J.leftHip], place[g][J.rightHip]);
      for (let k = 0; k < 3; k++) sum[k] += p[k] * w;
      total += w;
    }
    path.push([sum[0] / total, sum[1] / total, 0]);
  }
  let low = 0, high = 1.7, across = 0.45;
  place.forEach((row, f) => {
    for (let j = 0; j < JOINTS; j++) {
      if (states(f)[j] === MISSING) continue;
      const [x, y, z] = row[j];
      low = Math.min(low, z);
      high = Math.max(high, z + 0.1);
      across = Math.max(across, Math.hypot(x - path[f][0], y - path[f][1]) + 0.08);
    }
  });
  for (const centre of path) centre[2] = (low + high) / 2;
  return { motion, place, path, room: { upright: (high - low) / 2 + 0.06, across } };
}

/** Puts the unseen pair of trunk joints straight above or below the seen one. */
function hang(row, from, to, still) {
  const seen = middle(row[from], row[from + 1]), side = unit(sub(row[from], row[from + 1]), [0, 1, 0]);
  for (const [j, sign] of [[to, 1], [to + 1, -1]]) row[j] = add(add(seen, [0, 0, still[to][2] - still[from][2]]), scale(side, sign * still[to][1]));
}

/**
 * Finds where an elbow or a knee points. Its two bones only show that while it is
 * bent, and noise in a straight limb would spin it about its own axis. So every
 * frame votes as strongly as the joint is bent, the relaxed limb has a small vote,
 * and neighbouring frames count too. Angles are taken from a direction that turns
 * with the limb, but never about it.
 */
function steady(place, [above, joint, below, sign], states, relaxed, keep) {
  const run = rows => { let sum = [0, 0]; return rows.map(row => sum = sum.map((x, k) => x * keep + row[k])); };
  // Every frame gets the sum over all frames, the farther away the less.
  const spread = rows => { const ahead = run(rows), back = run([...rows].reverse()).reverse(); return rows.map((row, f) => row.map((x, k) => ahead[f][k] + back[f][k] - x)); };
  let along, side, turn = 0;
  const axes = [], votes = place.map((row, f) => {
    const upper = unit(sub(row[joint], row[above])), lower = unit(sub(row[below], row[joint]));
    side = along ? swing(along, upper, side) : cross(upper, Math.abs(upper[0]) < 0.9 ? [1, 0, 0] : [0, 1, 0]);
    side = unit(sub(side, scale(upper, dot(side, upper))));
    along = upper;
    const bend = [above, joint, below].every(j => states(f)[j]) ? cross(upper, lower) : [0, 0, 0], other = cross(upper, side);
    const vote = add(scale(bend, sign * length(bend)), scale(relaxed[f], 0.05));
    axes.push([side, other]);
    return [dot(vote, side), dot(vote, other)];
  });
  // A second round over the angles themselves makes a change of mind a slow turn.
  const turns = spread(votes).map(([x, y]) => { const angle = Math.atan2(y, x); return [turn = angle - 2 * Math.PI * Math.round((angle - turn) / (2 * Math.PI)), 1]; });
  spread(turns).forEach(([sum, weight], f) => place[f].push(add(scale(axes[f][0], Math.cos(sum / weight)), scale(axes[f][1], Math.sin(sum / weight)))));
}

/** The recorded frame before a time in seconds, and how far on the way to the next one it is. */
function locate({ frames, frameRate }, seconds) {
  const at = Math.min(Math.max(seconds * frameRate, 0), frames - 1), i = Math.min(Math.floor(at), frames - 2);
  return [i, at - i];
}
function stateAt({ state }, j, [i, u]) {
  const a = state[i * JOINTS + j], b = state[(i + 1) * JOINTS + j];
  return u < 1e-6 ? a : u > 1 - 1e-6 ? b : Math.min(a, b);
}
/** The curve of one joint passes through every recorded frame. */
function placeAt({ motion, place }, j, [i, u]) {
  const seen = f => j >= JOINTS || motion.state[f * JOINTS + j] !== MISSING, b = place[i][j], c = place[i + 1][j];
  // A place from the other side of a gap says nothing about the way to this one.
  const a = i > 0 && (seen(i - 1) || !seen(i)) ? place[i - 1][j] : b, d = i + 2 < motion.frames && (seen(i + 2) || !seen(i + 1)) ? place[i + 2][j] : c;
  const w = [((-u + 2) * u - 1) * u / 2, ((3 * u - 5) * u * u + 2) / 2, ((-3 * u + 4) * u + 1) * u / 2, (u - 1) * u * u / 2];
  return [0, 1, 2].map(k => a[k] * w[0] + b[k] * w[1] + c[k] * w[2] + d[k] * w[3]);
}

/** Joint places, hinge directions behind them, and joint states at a time in seconds. */
export function sampleAt(ready, seconds) {
  const at = locate(ready.motion, seconds), [i, u] = at, { path } = ready;
  return { joints: ready.place[i].map((_, j) => placeAt(ready, j, at)), known: Uint8Array.from({ length: JOINTS }, (_, j) => stateAt(ready.motion, j, at)),
    centre: path[i].map((v, k) => v * (1 - u) + path[i + 1][k] * u), frame: Math.round(i + u) };
}

/** Only the places of some joints. */
export function placesAt(ready, joints, seconds) {
  const at = locate(ready.motion, seconds);
  return joints.map(j => placeAt(ready, j, at));
}

/** Whether a joint has a place in at least one frame. */
export const everSeen = ({ state }, joint) => state.some((s, i) => s !== MISSING && i % JOINTS === joint);

const STEPS = 56, SECONDS = 0.55;
/**
 * The way a joint came during the last half second, newest point last: x, y, z,
 * metres travelled since the start of the motion, and 1 where it was measured or 0
 * where it was only estimated. Null where it was not seen.
 */
export function trailAt(ready, j, seconds) {
  const { motion, place } = ready, ways = ready.ways ??= {};
  let way = 0;
  const travelled = ways[j] ??= place.map((row, f) => way += f ? length(sub(row[j], place[f - 1][j])) : 0);
  return Array.from({ length: STEPS }, (_, n) => {
    const t = seconds - SECONDS * (1 - n / (STEPS - 1)), at = locate(motion, t), [i, u] = at, known = t < 0 ? MISSING : stateAt(motion, j, at);
    return known === MISSING ? null : [...placeAt(ready, j, at), travelled[i] * (1 - u) + travelled[i + 1] * u, known === MEASURED ? 1 : 0];
  });
}

/**
 * The joint that a tap means. spots[j] is [x, y, metres from the eye], or null. Of
 * joints that lie over each other the one in front is meant: a metre farther away
 * counts like 45 pixels, enough to tell the two hips apart from the side.
 */
export function pickJoint(spots, x, y) {
  let best = -1, least = Infinity;
  spots.forEach((spot, j) => {
    const off = spot ? Math.hypot(spot[0] - x, spot[1] - y) : Infinity;
    if (off < 34 && off + spot[2] * 45 < least) { least = off + spot[2] * 45; best = j; }
  });
  return best;
}
