import { JOINT as J } from './motion-codec.js';

/**
 * From the pose model's 33 points to the 20 joints that may leave the phone.
 * Eyes, ears and mouth stop here: the ears only give the middle of the head.
 *
 * A person is an array of 20 entries, [x, y, confidence] in pixels of the
 * analysed image, or null for a joint that was not seen.
 */

/** Below this confidence the server ignores a joint (seenAbove in observe.go). */
export const SEEN = 0.3;
/** A frame is useful when this many joints and both feet were seen. */
export const ENOUGH = 14;

const EARS = [7, 8];
// Joints 1 to 19, in the order of internal/motion/skeleton.go.
const SOURCE = [0, 11, 12, 13, 14, 15, 16, 19, 20, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32];

/** Lines drawn between joints on the live picture. */
export const LINES = [
  [J.head, J.nose], [J.leftShoulder, J.rightShoulder], [J.leftHip, J.rightHip], [J.leftShoulder, J.leftHip], [J.rightShoulder, J.rightHip],
  [J.leftShoulder, J.leftElbow], [J.leftElbow, J.leftWrist], [J.leftWrist, J.leftHand],
  [J.rightShoulder, J.rightElbow], [J.rightElbow, J.rightWrist], [J.rightWrist, J.rightHand],
  [J.leftHip, J.leftKnee], [J.leftKnee, J.leftAnkle], [J.leftAnkle, J.leftHeel], [J.leftHeel, J.leftToe],
  [J.rightHip, J.rightKnee], [J.rightKnee, J.rightAnkle], [J.rightAnkle, J.rightHeel], [J.rightHeel, J.rightToe],
];

const certainty = p => (p.visibility ?? 1) * (p.presence ?? 1);

function place(x, y, confidence, width, height) {
  if (!(x >= 0 && x <= 1 && y >= 0 && y <= 1) || !(confidence > 0)) return null;
  return [x * width, y * height, Math.min(confidence, 1)];
}

/** landmarks are the model's 33 points, x and y as shares of the image. */
export function jointsOf(landmarks, width, height) {
  const [a, b] = EARS.map(i => landmarks[i]);
  // Half of the head's position comes from the ear that is hidden, so the less
  // certain ear decides.
  const head = place((a.x + b.x) / 2, (a.y + b.y) / 2, Math.min(certainty(a), certainty(b)), width, height);
  return [head, ...SOURCE.map(i => place(landmarks[i].x, landmarks[i].y, certainty(landmarks[i]), width, height))];
}

export const seen = (person, joint) => person[joint] !== null && person[joint][2] >= SEEN;
export const countSeen = person => person ? person.reduce((n, _, j) => n + seen(person, j), 0) : 0;

/** The box around the joints that were seen, or null. */
export function boxOf(person) {
  const rows = person.filter((_, j) => seen(person, j));
  if (!rows.length) return null;
  const x = rows.map(p => p[0]), y = rows.map(p => p[1]);
  const left = Math.min(...x), right = Math.max(...x), top = Math.min(...y), bottom = Math.max(...y);
  return { left, right, top, bottom, x: (left + right) / 2, y: (top + bottom) / 2, size: Math.hypot(right - left, bottom - top) };
}

/** Large and near the middle of the picture. */
function prominence(box, width, height) {
  const aside = Math.hypot(box.x - width / 2, box.y - height / 2) / Math.hypot(width / 2, height / 2);
  return box.size * (1 - 0.5 * aside);
}

/** The person to show on the live picture. */
export function choosePerson(people, width, height) {
  let best = null, most = 0;
  for (const person of people) {
    const box = boxOf(person), score = box ? prominence(box, width, height) : 0;
    if (score > most) { best = person; most = score; }
  }
  return best;
}

/**
 * The same person through a whole recording, one entry or null per frame.
 * Sightings that could belong together form a chain, and the most prominent
 * chain wins, so somebody who walks past does not take over a few frames.
 */
export function followPerson(frames, width, height) {
  const chains = [];
  frames.forEach(({ time, people }, i) => {
    const boxes = people.map(boxOf), pairs = [], homeless = new Set(people.keys());
    for (const chain of chains) {
      // Nobody crosses more than four body lengths per second.
      const reach = chain.box.size * (0.25 + 4 * (time - chain.time));
      boxes.forEach((box, k) => {
        const distance = box ? Math.hypot(box.x - chain.box.x, box.y - chain.box.y) : Infinity;
        if (distance < reach) pairs.push({ distance, chain, k });
      });
    }
    const join = (chain, k) => {
      chain.rows[i] = people[k];
      Object.assign(chain, { box: boxes[k], time, total: chain.total + prominence(boxes[k], width, height) });
      homeless.delete(k);
    };
    for (const { chain, k } of pairs.sort((a, b) => a.distance - b.distance)) if (homeless.has(k) && !chain.rows[i]) join(chain, k);
    for (const k of [...homeless]) if (boxes[k]) { chains.push({ rows: [], total: 0 }); join(chains.at(-1), k); }
  });
  const best = chains.reduce((a, b) => a && a.total >= b.total ? a : b, null);
  return frames.map((_, i) => best?.rows[i] ?? null);
}

const both = (person, left) => seen(person, left) && seen(person, left + 1);
export const feetSeen = person => both(person, J.leftAnkle) || both(person, J.leftHeel);
export const useful = person => !!person && countSeen(person) >= ENOUGH && feetSeen(person);

/** The share of frames that show the body well enough to be used, 0 to 1. */
export function coverage(people) {
  return people.length ? people.filter(useful).length / people.length : 0;
}

const EDGE = 0.015; // a body this close to the border is probably cut off
const SMALL = 0.45; // share of the picture height

/** What the person placing the phone should do now. */
export function framing(person, width, height) {
  const box = person && boxOf(person);
  if (!box || countSeen(person) < 5) return { good: false, text: '人が映っていません' };
  if (!feetSeen(person) || box.bottom > height * (1 - EDGE)) return { good: false, text: '足が切れています' };
  if (!seen(person, J.head) && !seen(person, J.nose) || box.top < height * EDGE) return { good: false, text: '頭が切れています' };
  if (box.left < width * EDGE || box.right > width * (1 - EDGE)) return { good: false, text: '体が横にはみ出しています' };
  if (box.bottom - box.top < height * SMALL) return { good: false, text: 'もっと近づけてください' };
  if (countSeen(person) < ENOUGH) return { good: false, text: '体の一部が隠れています' };
  return { good: true, text: '全身が入っています' };
}
