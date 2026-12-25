import { JOINT as J, JOINTS, Motion } from '../src/motion-codec.js';

/**
 * A learner who does the same as the teacher somewhere else in the room, facing another
 * way, slower in one part, and with one elbow lower for a third of a second. Returns the
 * motion, the matched frames and the steps of the difference.
 */
export function pairOf(teacher, { angle = 1.2, shift = [0.7, -1.1], lower = 0.12, slower = [20, 48, 0.25] } = {}) {
  const when = f => f + slower[2] * (Math.min(Math.max(f, slower[0]), slower[1]) - slower[0]);
  const learner = new Motion(Math.floor(when(teacher.frames - 1)) + 1, teacher.frameRate), c = Math.cos(angle), s = Math.sin(angle), stretch = [44, 54];
  learner.standard = true;
  for (let f = 0, l = 0; l < learner.frames; l++) {
    while (f < teacher.frames - 2 && when(f + 1) <= l) f++;
    const u = (l - when(f)) / (when(f + 1) - when(f)), at = f + u;
    const down = lower * Math.min(Math.max((at - stretch[0]) / 3 + 1, 0), Math.max((stretch[1] - at) / 3 + 1, 0), 1);
    for (let j = 0; j < JOINTS; j++) {
      const a = teacher.at(f, j), b = teacher.at(f + 1, j), p = a.map((v, k) => v + (b[k] - v) * u);
      // The hand comes along, so that only the shoulder shows where it begins.
      if ([J.rightElbow, J.rightWrist, J.rightHand].includes(j)) p[2] -= down;
      learner.position.set([c * p[0] - s * p[1] + shift[0], s * p[0] + c * p[1] + shift[1], p[2]], (l * JOINTS + j) * 3);
      learner.state[l * JOINTS + j] = Math.min(teacher.state[f * JOINTS + j], teacher.state[(f + 1) * JOINTS + j]);
    }
  }
  return { learner, stretch, when, matched: Array.from({ length: teacher.frames }, (_, f) => [f, Math.min(Math.round(when(f)), learner.frames - 1)]) };
}
