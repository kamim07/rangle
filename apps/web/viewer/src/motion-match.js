import { ESTIMATED, JOINT as J, JOINTS, MISSING } from './motion-codec.js';
import { middle } from './motion-body.js';
import { placesAt, prepare, sampleAt } from './motion-pose.js';

/**
 * Two movements that are shown at corresponding moments. matched lists those moments
 * as pairs of frames, one pair for each step, so a step is the unit of the time line.
 *
 * Playback follows the learner's own time and carries the teacher along. Frames are
 * whole numbers, though, and a body that jumps from one to the next would move in jerks
 * as soon as the two have a different tempo. So the way through both files is steadied.
 */

/** Steps on either side that times are averaged over, and seconds for the way over the floor and for the turn. */
const TIMES = 3, PLACES = 0.08, TURNS = 0.25;
/** Seconds from which on the teacher does something alone, while the learner stands still in the list. */
const ALONE = 0.5;
/** The middle of both hips, which has no number of its own in the files. */
export const HIPS = JOINTS;

/**
 * Averages over the same number of neighbours on both sides, fewer near the ends, and
 * does it twice. The ends stay where they are, and what only rises goes on rising.
 */
export function steadied(values, reach) {
  for (let round = 0; round < 2; round++) {
    const sums = [0];
    for (const v of values) sums.push(sums.at(-1) + v);
    values = values.map((_, i) => { const k = Math.min(reach, i, values.length - 1 - i); return (sums[i + k + 1] - sums[i - k]) / (2 * k + 1); });
  }
  return values;
}
/** Angles without the jump from half a turn to minus half a turn. */
export function unwound(angles) {
  let last = angles[0] ?? 0;
  return angles.map(a => last = a - 2 * Math.PI * Math.round((a - last) / (2 * Math.PI)));
}
/** A value between two steps. */
const between = (values, x) => { const i = Math.min(Math.floor(x), values.length - 1), next = Math.min(i + 1, values.length - 1); return values[i] + (values[next] - values[i]) * (x - i); };
const turned = ([x, y, z], angle) => { const c = Math.cos(angle), s = Math.sin(angle); return [c * x - s * y, s * x + c * y, z]; };

function check(teacher, learner, matched) {
  let before = [0, 0];
  for (const pair of matched) {
    if (pair.some((f, k) => !(Number.isInteger(f) && f >= before[k] && f < [teacher, learner][k].frames))) throw new RangeError('matched is not a rising list of frames of both movements');
    before = pair;
  }
  if (!matched.length) throw new RangeError('no matched moments');
}

export class Match {
  /**
   * teacher and learner are motions of motion-codec.js. turns, if given, has one entry
   * for each step: by how many degrees the learner has to be turned about the vertical
   * to face like the teacher. Without them they follow from hips and shoulders.
   */
  constructor(teacher, learner, matched, turns) {
    check(teacher, learner, matched);
    if (turns && turns.length !== matched.length) throw new RangeError('turns has not one entry for each step');
    this.matched = matched;
    this.frames = matched.length;
    this.teacher = prepare(teacher);
    this.learner = prepare(learner);
    this.times = [this.teacher, this.learner].map(({ motion }, k) => steadied(matched.map(pair => pair[k] / motion.frameRate), TIMES));
    const [there, here] = this.times;
    let at = 0;
    // The clock is the learner's. Should the learner stand still in the list, the teacher goes on a little
    // faster, but at its own speed when that lasts: it is something to look at that only the teacher does.
    const alone = matched.map(() => false);
    for (let from = 0, to; from < matched.length; from = to) {
      for (to = from + 1; to < matched.length && matched[to][1] === matched[from][1];) to++;
      if (matched[to - 1][0] - matched[from][0] > ALONE * teacher.frameRate) alone.fill(true, from + 1, to);
    }
    this.at = here.map((t, i) => at += i ? Math.max(t - here[i - 1], (there[i] - there[i - 1]) / (alone[i] ? 1 : 5)) : 0);
    this.duration = at;
    this.lay(turns);
    this.room = this.both();
  }

  /** Finds out where the hips are and how far the teacher has to be turned, once for each step. */
  lay(turns) {
    const reach = seconds => Math.round(seconds * (this.frames - 1) / Math.max(this.duration, 0.01));
    // Left and right hip, left and right shoulder.
    const rows = this.times.map((times, k) => times.map(t => placesAt([this.teacher, this.learner][k], [J.leftHip, J.rightHip, J.leftShoulder, J.rightShoulder], t)));
    this.hips = rows.map(rows => [0, 1].map(axis => steadied(rows.map(([left, right]) => middle(left, right)[axis]), reach(PLACES))));
    if (turns) this.turn = steadied(unwound(turns.map(degrees => -degrees * Math.PI / 180)), 1);
    else {
      // The line from side to side says where a body faces, the less the steeper it stands. So does its weight here.
      const sums = rows[0].map((there, i) => [0, 2].reduce(([c, s], j) => {
        const [a, b] = [there, rows[1][i]].map(row => [row[j][0] - row[j + 1][0], row[j][1] - row[j + 1][1]]);
        return [c + a[0] * b[0] + a[1] * b[1], s + a[0] * b[1] - a[1] * b[0]];
      }, [0, 0]));
      const [c, s] = [0, 1].map(k => steadied(sums.map(row => row[k]), reach(TURNS)));
      this.turn = unwound(c.map((v, i) => Math.atan2(s[i], v)));
    }
  }
  /** Room for whatever either of the two reaches. */
  both() {
    const rooms = [this.teacher, this.learner].map(({ room, path }) => ({ ...room, low: path[0][2] - room.upright, high: path[0][2] + room.upright }));
    const low = Math.min(...rooms.map(r => r.low)), high = Math.max(...rooms.map(r => r.high));
    this.level = (low + high) / 2;
    return { upright: (high - low) / 2, across: Math.max(...rooms.map(r => r.across)) };
  }

  timeOf(step) { return this.at[step]; }
  /** The place between two steps that belongs to a time of the playback. */
  placeOf(time) {
    const { at } = this;
    let low = 0, high = at.length - 1;
    while (high - low > 1) { const mid = (low + high) >> 1; if (at[mid] <= time) low = mid; else high = mid; }
    return at[high] > at[low] ? low + Math.min(Math.max((time - at[low]) / (at[high] - at[low]), 0), 1) : low;
  }

  /**
   * Both figures at a time of the playback: the learner as recorded, the teacher as
   * recorded and "laid" on the learner, that is with the hips in the same place on the
   * floor and turned to the same side. Heights are never changed. The states have the
   * middle of the hips behind the joints.
   */
  sample(time) {
    const x = this.placeOf(time), step = Math.round(x), turn = between(this.turn, x), [there, here] = this.times.map(times => between(times, x));
    const [from, to] = this.hips.map(axes => axes.map(axis => between(axis, x)));
    const [teacher, learner] = [sampleAt(this.teacher, there), sampleAt(this.learner, here)];
    for (const one of [teacher, learner]) {
      one.centre[2] = this.level;
      one.known = [...one.known, Math.min(one.known[J.leftHip], one.known[J.rightHip])];
    }
    const lay = p => { const q = turned([p[0] - from[0], p[1] - from[1], p[2]], turn); return [q[0] + to[0], q[1] + to[1], q[2]]; };
    // Behind the joints are directions, which only turn.
    const laid = teacher.joints.map((p, j) => j < JOINTS ? lay(p) : turned(p, turn));
    return { ...learner, frame: step, seconds: here, total: this.times[1].at(-1), turn, lay, laid, teacher: { ...teacher, seconds: there },
      detail: { step, teacher: this.matched[step][0], learner: this.matched[step][1], seconds: here } };
  }

  /** The step in a stretch at which a joint of the two is farthest apart, or its middle if that cannot be told. */
  clearest(joint, from, to) {
    let best = Math.round((from + to) / 2), most = 0;
    for (let step = from; step <= to; step++) {
      const gap = joint < 0 ? null : gapOf(this.sample(this.at[step]), joint);
      if (gap && Math.hypot(...gap.way) > most) { most = Math.hypot(...gap.way); best = step; }
    }
    return best;
  }
}

/** Place of a joint, or of the middle of the hips. */
export const placeOf = (joints, joint) => joint === HIPS ? middle(joints[J.leftHip], joints[J.rightHip]) : joints[joint];

/** The way from the learner's joint to the teacher's, or null when one of them was not seen. */
export function gapOf(shown, joint) {
  const states = [shown.known, shown.teacher.known].map(known => known[joint]);
  if (states.includes(MISSING)) return null;
  const from = placeOf(shown.joints, joint), to = placeOf(shown.laid, joint);
  return { from, way: to.map((v, k) => v - from[k]), guessed: states.includes(ESTIMATED) };
}
