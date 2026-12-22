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
// Joints 1 to 19, in the order of motion/skeleton.go.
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

/** Boxes on top of each other belong to one body. */
function samePlace(a, b) {
  const [small, large] = [a, b].map(box => box.size).sort((x, y) => x - y);
  return small > large / 2 && Math.hypot(a.x - b.x, a.y - b.y) < large / 4;
}

/**
 * Everybody once. The model sometimes finds one body twice, the second time
 * upside down and less certain.
 */
export function distinct(people) {
  const trust = person => person.reduce((sum, joint) => sum + (joint?.[2] ?? 0), 0), kept = [];
  for (const person of [...people].sort((a, b) => trust(b) - trust(a))) {
    const box = boxOf(person);
    if (box && !kept.some(other => samePlace(box, boxOf(other)))) kept.push(person);
  }
  return kept;
}

const NEARBY = 0.4; // share of the athlete's size from which on somebody else disturbs

/**
 * Who else is in the picture and near enough to be taken for the athlete, or to
 * make the model overlook the athlete. Things that look a little like a person
 * have few joints.
 */
export function othersThan(person, people) {
  const box = person && boxOf(person);
  if (!box) return [];
  return people.filter(other => {
    const its = countSeen(other) >= ENOUGH && boxOf(other);
    return its && other !== person && its.size >= NEARBY * box.size && !samePlace(box, its);
  });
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

const PRESENT = 1 / 3; // of the longest chain; whoever is there for less walks past
const ALMOST = 0.85; // of the greatest prominence; closer than that, the longer chain is right

/**
 * The same person through a whole recording, one entry or null per frame.
 * Sightings that could belong together form a chain, so somebody who walks past
 * does not take over a few frames. The chains are compared by how prominent they
 * are each time and not in total: the model overlooks people who move more often
 * than people who stand and watch.
 */
export function followPerson(frames, width, height) {
  const chains = [];
  frames.forEach(({ time, people }, i) => {
    const boxes = people.map(boxOf), pairs = [], homeless = new Set(people.keys());
    for (const chain of chains) {
      // Nobody crosses more than four body lengths per second.
      const reach = chain.size * (0.25 + 4 * (time - chain.time));
      boxes.forEach((box, k) => {
        // Now and then the model takes a foot for a whole person.
        if (!box || box.size < NEARBY * chain.size) return;
        const distance = Math.hypot(box.x - chain.box.x, box.y - chain.box.y);
        if (distance < reach) pairs.push({ distance, chain, k });
      });
    }
    const join = (chain, k) => {
      const box = boxes[k], size = chain.size ? chain.size + 0.2 * (box.size - chain.size) : box.size;
      chain.rows[i] = people[k];
      Object.assign(chain, { box, size, time, count: chain.count + 1, total: chain.total + prominence(box, width, height) });
      homeless.delete(k);
    };
    for (const { chain, k } of pairs.sort((a, b) => a.distance - b.distance)) if (homeless.has(k) && !chain.rows[i]) join(chain, k);
    for (const k of [...homeless]) if (boxes[k]) { chains.push({ rows: [], count: 0, total: 0 }); join(chains.at(-1), k); }
  });
  const usual = chain => chain.total / chain.count, longest = Math.max(...chains.map(chain => chain.count));
  const there = chains.filter(chain => chain.count >= PRESENT * longest), top = Math.max(...there.map(usual));
  const best = there.filter(chain => usual(chain) >= ALMOST * top).reduce((a, b) => a && a.count >= b.count ? a : b, null);
  return frames.map((_, i) => best?.rows[i] ?? null);
}

/**
 * How much another person was in the way of the one that was followed. Only
 * frames count in which somebody else was searched for. share is the part of
 * them that shows another person, likeness how prominent that person is next to
 * the followed one: 1 means that it could as well be the athlete.
 */
export function companyOf(frames, followed, width, height) {
  const size = person => prominence(boxOf(person), width, height), met = [];
  const searched = frames.flatMap(({ people, searched }, i) => searched && followed[i] ? [{ people, person: followed[i] }] : []);
  for (const { people, person } of searched) {
    const others = othersThan(person, people);
    if (others.length) met.push(Math.max(...others.map(size)) / size(person));
  }
  met.sort((a, b) => a - b);
  return { times: met.length, share: met.length / Math.max(searched.length, 1), likeness: met[met.length >> 1] ?? 0 };
}

/** The middle between two joints, or the one of them that was seen, or null. */
function between(person, a, b) {
  const rows = [a, b].filter(j => seen(person, j)).map(j => person[j]);
  return rows.length ? [0, 1].map(k => rows.reduce((sum, p) => sum + p[k], 0) / rows.length) : null;
}

/**
 * Where the heads of these sightings of one person are, as seen from the feet:
 * a unit vector in the picture, or null. A single picture is not enough, because
 * the model sometimes sees somebody upside down.
 */
export function bodyDirection(people) {
  const rows = [];
  for (const person of people) {
    const head = person && between(person, J.head, J.nose), feet = person && (between(person, J.leftAnkle, J.rightAnkle) ?? between(person, J.leftHip, J.rightHip));
    const long = head && feet ? Math.hypot(head[0] - feet[0], head[1] - feet[1]) : 0;
    if (long > 0) rows.push([(head[0] - feet[0]) / long, (head[1] - feet[1]) / long]);
  }
  if (rows.length < 3) return null;
  const [x, y] = [0, 1].map(k => rows.map(row => row[k]).sort((a, b) => a - b)[rows.length >> 1]), size = Math.hypot(x, y);
  return size > 0.5 ? [x / size, y / size] : null;
}

const both = (person, left) => seen(person, left) && seen(person, left + 1);
export const feetSeen = person => both(person, J.leftAnkle) || both(person, J.leftHeel);
export const useful = person => !!person && countSeen(person) >= ENOUGH && feetSeen(person);

/** The share of frames that show the body well enough to be used, 0 to 1. */
export function coverage(people) {
  return people.length ? people.filter(useful).length / people.length : 0;
}

const EDGE = 0.015; // a body this close to the border is probably cut off
// Share of the picture's long side. It covers the same angle however the phone is
// held: 1.4 metres of athlete are still large enough at 4 metres.
const SMALL = 0.25;

/** What the person placing the phone should do now. */
export function framing(person, width, height) {
  const box = person && boxOf(person);
  if (!box || countSeen(person) < 5) return { good: false, text: '人が映っていません' };
  if (!feetSeen(person) || box.bottom > height * (1 - EDGE)) return { good: false, text: '足が切れています' };
  if (!seen(person, J.head) && !seen(person, J.nose) || box.top < height * EDGE) return { good: false, text: '頭が切れています' };
  if (box.left < width * EDGE || box.right > width * (1 - EDGE)) return { good: false, text: '体が横にはみ出しています' };
  if (box.size < Math.max(width, height) * SMALL) return { good: false, text: 'もっと近づけてください' };
  if (countSeen(person) < ENOUGH) return { good: false, text: '体の一部が隠れています' };
  return { good: true, text: '全身が入っています' };
}
