import { boxOf, countSeen, ENOUGH, feetSeen, seen } from './capture-joints.js';
import { JOINT as J } from './motion-codec.js';

/**
 * Two bodies in one picture: the person, and the reflection in a mirror. They do
 * the same at the same time and look alike, so a look at one picture is not
 * enough to tell them apart when one of them is hidden for a moment. What tells
 * them apart is where they were before, and that a reflection is farther away
 * and therefore smaller. People here are what capture-joints.js calls a person.
 */

/**
 * How phone, person and mirror should stand, in metres: person and phone from
 * the wall with the mirror, and the phone to the side of the person. The angles
 * lie between the two views: 0 if the reflection shows the side that the phone
 * sees anyway, 180 if it shows the opposite one. The numbers come from
 * motion/mirror_test.go, where nine of nine artificial recordings worked here.
 */
export const MIRROR = Object.freeze({ person: 1, phone: 3, aside: 3, along: 50, straight: 130 });

const FOCAL = 0.8; // of a phone's lens as a share of the long side, as in motion/observe.go
const MISSING = 1.2, WORST = 9, ORDER = 6, RETURN = 1; // costs of an answer, see step()
const LONG = 0.3; // seconds
const MOST = 4; // bodies per picture that are considered

const clear = v => Math.min(v * v, WORST);

/**
 * Where a body is and how large, or null. A single joint that was found in the
 * wrong place would move a box around all of them, so the outer ones do not count.
 */
export function bodyOf(person) {
  const joints = person.filter((_, j) => seen(person, j));
  if (!joints.length) return null;
  const part = (axis, share) => { const row = joints.map(joint => joint[axis]).sort((a, b) => a - b); return row[Math.round((row.length - 1) * share)]; };
  return { x: part(0, 0.5), y: part(1, 0.5), size: 1.3 * Math.hypot(part(0, 0.9) - part(0, 0.1), part(1, 0.9) - part(1, 0.1)) || 1 };
}

/** What it costs to believe that this sighting continues that one. */
function step(last, box, time) {
  if (!last) return RETURN;
  // Whoever was hidden for longer than a moment is not believed to be just anywhere, or back for one picture only.
  const passed = Math.min(Math.max(time - last.time, 0), LONG), size = (last.box.size + box.size) / 2;
  // Bodies that are followed move by up to twice their size in a second, and grow or shrink no faster.
  const moved = Math.hypot(box.x - last.box.x, box.y - last.box.y) / size / (0.15 + 2 * passed), grown = Math.log(box.size / last.box.size) / (0.25 + 1.5 * passed);
  return clear(moved) + clear(grown) + (passed === LONG ? RETURN : 0);
}
/** A reflection that is larger than the person is hard to believe. */
const order = (person, reflection) => Math.max(Math.log(reflection.size / person.size), 0) * ORDER;

/** The answers for one picture: who is the person and who the reflection, or -1 for nobody. */
function answers(count) {
  const all = [-1, ...Array(count).keys()];
  return all.flatMap(a => all.filter(b => b !== a || b < 0).map(b => [a, b]));
}

/**
 * Follows both through a recording. frames is a list of { time, people } in the
 * order of time; the answer has one entry or null per frame for each of the two.
 * Of all ways through the recording it takes the one that costs least, so a
 * doubtful moment is settled by what comes after it as well.
 */
export function followTwo(frames) {
  let ways = [{ cost: 0, chains: [null, null], before: null, pick: [null, null] }];
  for (const { time, people } of frames) {
    // Feet and chairs are taken for whole people now and then.
    const bodies = people.map(person => ({ person, box: bodyOf(person) })).filter(({ person, box }) => box && countSeen(person) >= ENOUGH / 2)
      .sort((a, b) => b.box.size - a.box.size).slice(0, MOST);
    ways = answers(bodies.length).map(pair => {
      const chosen = pair.map(k => bodies[k] ?? null), missing = chosen.filter(body => !body).length * MISSING;
      const own = missing + (missing ? 0 : order(chosen[0].box, chosen[1].box));
      let best = null, least = Infinity;
      for (const way of ways) {
        const cost = way.cost + own + chosen.reduce((sum, body, k) => sum + (body ? step(way.chains[k], body.box, time) : 0), 0);
        if (cost < least) { least = cost; best = way; }
      }
      return { cost: least, before: best, pick: chosen.map(body => body?.person ?? null), chains: chosen.map((body, k) => body ? { box: body.box, time } : best.chains[k]) };
    });
  }
  let way = ways.reduce((a, b) => b.cost < a.cost ? b : a);
  const rows = [[], []];
  for (; way.before; way = way.before) way.pick.forEach((person, k) => rows[k].push(person));
  let [person, reflection] = rows.map(row => row.reverse());
  // Seen over the whole recording, the size is certain.
  if (usualSize(reflection) > usualSize(person)) [person, reflection] = [reflection, person];
  return { person, reflection };
}
function usualSize(people) {
  const sizes = people.filter(Boolean).map(person => bodyOf(person).size).sort((a, b) => a - b);
  return sizes[sizes.length >> 1] ?? 0;
}

/** The same for the live picture, one look after the other. */
export class LiveTwo {
  constructor() { this.last = []; }
  /** Resolves who is who among people, { person, reflection }, either of them null. */
  look(people, time) {
    this.last = [...this.last.filter(frame => time - frame.time < 2), { time, people }];
    const { person, reflection } = followTwo(this.last);
    return { person: person.at(-1), reflection: reflection.at(-1) };
  }
}

// ---- what the live picture says about the places ---------------------------------------

/** Height of a body in the picture, from the feet to the head, or null. */
function tall(person) {
  const middle = (a, b) => { const rows = [a, b].filter(j => seen(person, j)).map(j => person[j]); return rows.length ? [0, 1].map(k => rows.reduce((sum, p) => sum + p[k], 0) / rows.length) : null; };
  const head = middle(J.head, J.nose), feet = middle(J.leftAnkle, J.rightAnkle);
  return head && feet ? { size: Math.hypot(head[0] - feet[0], head[1] - feet[1]), at: [(head[0] + feet[0]) / 2, (head[1] + feet[1]) / 2] } : null;
}

/**
 * The angle between the two views in degrees, or null when it cannot be told.
 * Whoever is half as tall in the picture is twice as far away. With the angle
 * between both in the picture that gives the triangle of phone, person and
 * reflection, and the mirror stands upright on the line between the last two.
 */
export function viewsApart(person, reflection, width, height) {
  const [a, b] = [person, reflection].map(body => body && tall(body));
  if (!a?.size || !b?.size) return null;
  const focal = FOCAL * Math.max(width, height), ray = ({ at }) => { const v = [(at[0] - width / 2) / focal, (at[1] - height / 2) / focal, 1], n = Math.hypot(...v); return v.map(x => x / n); };
  const [p, q] = [a, b].map(body => ray(body).map(v => v / body.size)), between = q.map((v, k) => v - p[k]), n = Math.hypot(...between);
  if (!(n > 0)) return null;
  const normal = between.map(v => v / n), along = q.reduce((sum, v, k) => sum + v * normal[k], 0);
  // The ways back to the phone: from the person, and from the reflection as the mirror turns it.
  const there = p.map(v => -v), turned = q.map((v, k) => 2 * along * normal[k] - v), dot = there.reduce((sum, v, k) => sum + v * turned[k], 0);
  return Math.acos(Math.min(Math.max(dot / Math.hypot(...there) / Math.hypot(...turned), -1), 1)) * 180 / Math.PI;
}

const EDGE = 0.015; // a body this close to the border is probably cut off
// Shares of the long side of the picture. Smaller bodies cannot be measured well.
const SMALL = { person: 0.25, reflection: 0.16 };

/** What is wrong with one body in the picture: "missing", "feet", "head", "side", "small", "hidden" or null. */
export function flawOf(body, width, height, small = SMALL.person) {
  const box = body && boxOf(body);
  if (!box || countSeen(body) < 5) return 'missing';
  if (!feetSeen(body) || box.bottom > height * (1 - EDGE)) return 'feet';
  if (!seen(body, J.head) && !seen(body, J.nose) || box.top < height * EDGE) return 'head';
  if (box.left < width * EDGE || box.right > width * (1 - EDGE)) return 'side';
  if (box.size < Math.max(width, height) * small) return 'small';
  return countSeen(body) < ENOUGH ? 'hidden' : null;
}

/**
 * The one thing to put right now, as a key of any-words.js behind "live.", or
 * null when all is well. Without a mirror there is no reflection to look for.
 */
export function advice(person, reflection, width, height, mirror) {
  const own = flawOf(person, width, height);
  if (own) return `person.${own}`;
  if (!mirror) return null;
  const other = flawOf(reflection, width, height, SMALL.reflection);
  if (other) return `mirror.${other}`;
  const apart = viewsApart(person, reflection, width, height);
  return apart === null ? null : apart < MIRROR.along ? 'mirror.along' : apart > MIRROR.straight ? 'mirror.straight' : null;
}
