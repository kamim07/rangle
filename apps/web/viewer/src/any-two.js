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

// ---- which way the mirror is -----------------------------------------------------------

/**
 * Lines from every joint to its reflection all run towards one point: where a
 * line straight at the mirror would vanish. It lies in the same place whichever
 * of the two bodies is called the person, so it can be found before that is
 * known. And of two bodies the reflection is always the one on the side of that
 * point, in every picture by itself. So the two cannot change places unnoticed
 * where they meet, or while one of them is hidden.
 *
 * A direction is [a, b, w] in pixels: at [x, y] it points to [a - w * x, b - w * y].
 */
const MIDDLES = [[J.head, J.head], [J.nose, J.nose], [J.leftShoulder, J.rightShoulder], [J.leftElbow, J.rightElbow], [J.leftWrist, J.rightWrist],
  [J.leftHip, J.rightHip], [J.leftKnee, J.rightKnee], [J.leftAnkle, J.rightAnkle], [J.leftHeel, J.rightHeel], [J.leftToe, J.rightToe]];
const FEWEST = 60, MOST_LINES = 1500; // lines
const LINE = 0.03, ASIDE = 0.06; // share of a body's size by which a joint may lie beside its line
const AGREE = 0.6; // share of the lines that have to run there

/** The middles between left and right, because detectors exchange these now and then. */
const middlesOf = person => MIDDLES.map(([a, b]) => seen(person, a) && seen(person, b) ? [(person[a][0] + person[b][0]) / 2, (person[a][1] + person[b][1]) / 2] : null);
const median = row => row.length ? [...row].sort((a, b) => a - b)[row.length >> 1] : NaN;
const towards = ([a, b, w], [x, y]) => { const u = [a - w * x, b - w * y], n = Math.hypot(...u) || 1; return [u[0] / n, u[1] / n, n]; };

/** How far the second body lies on the way to the mirror, and how far beside it, in pixels; null when too little was seen. */
function aside(direction, first, second) {
  const rows = first.flatMap((p, k) => {
    if (!p || !second[k]) return [];
    const [x, y] = towards(direction, p), dx = second[k][0] - p[0], dy = second[k][1] - p[1];
    return [[dx * x + dy * y, Math.abs(dx * y - dy * x)]];
  });
  return rows.length < 3 ? null : { along: median(rows.map(row => row[0])), beside: median(rows.map(row => row[1])) };
}

/** The direction in which all these pairs of bodies agree, without its sign, or null. */
function mirrorDirection(pairs) {
  let lines = pairs.flatMap(([a, b, size]) => a.flatMap((p, k) => p && b[k] && Math.hypot(b[k][0] - p[0], b[k][1] - p[1]) > 0.1 * size ? [[...p, b[k][0] - p[0], b[k][1] - p[1], size]] : []));
  if (lines.length < FEWEST) return null;
  if (lines.length > MOST_LINES) { const every = lines.length / MOST_LINES; lines = Array.from({ length: MOST_LINES }, (_, i) => lines[Math.floor(i * every)]); }
  // Numbers near one, around the middle of all of them.
  const mx = median(lines.map(line => line[0])), my = median(lines.map(line => line[1])), unit = median(lines.map(line => line[4])) || 1;
  const rows = lines.map(([x, y, dx, dy, size]) => ({ x: (x - mx) / unit, y: (y - my) / unit, dx: dx / unit, dy: dy / unit, allowed: LINE * size / unit }));
  let best = [1, 0, 0], share = 0;
  for (let round = 0; round < 12; round++) {
    const sum = [[1e-9, 0, 0], [0, 1e-9, 0], [0, 0, 1e-9]];
    let close = 0;
    for (const { x, y, dx, dy, allowed } of rows) {
      const line = [-dy, dx, dy * x - dx * y], size = round ? Math.hypot(best[0] - best[2] * x, best[1] - best[2] * y) || 1e-6 : 1;
      const off = round ? Math.abs(line[0] * best[0] + line[1] * best[1] + line[2] * best[2]) / size / allowed : 0, weight = 1 / (size * size * allowed * allowed * (1 + off * off));
      if (off < 2) close++;
      for (let a = 0; a < 3; a++) for (let b = 0; b < 3; b++) sum[a][b] += weight * line[a] * line[b];
    }
    share = close / rows.length;
    best = smallest(sum);
  }
  return share < AGREE ? null : [best[0] * unit + best[2] * mx, best[1] * unit + best[2] * my, best[2]];
}
/** The unit vector that a symmetric matrix makes smallest: what is left after dividing by it again and again. */
function smallest(m) {
  const c = (a, b) => { const [i, j] = [0, 1, 2].filter(k => k !== a), [p, q] = [0, 1, 2].filter(k => k !== b); return ((a + b) % 2 ? -1 : 1) * (m[i][p] * m[j][q] - m[i][q] * m[j][p]); };
  let v = [0.6, 0.5, 0.4];
  for (let i = 0; i < 60; i++) {
    const next = [0, 1, 2].map(a => c(a, 0) * v[0] + c(a, 1) * v[1] + c(a, 2) * v[2]), n = Math.hypot(...next) || 1;
    v = next.map(x => x / n);
  }
  return v;
}

// ---- both through a recording ----------------------------------------------------------

/** The answers for one picture: who is the person and who the reflection, or -1 for nobody. */
function answers(count) {
  const all = [-1, ...Array(count).keys()];
  return all.flatMap(a => all.filter(b => b !== a || b < 0).map(b => [a, b]));
}

const WRONG = 9; // the most that one picture says about the order, or about somebody who is not in the mirror

/**
 * What a pair costs by itself: by where the mirror is if that is known, else by
 * the size alone.
 */
function pairCost(first, second, direction) {
  const found = direction && aside(direction, first.middles, second.middles), size = (first.box.size + second.box.size) / 2;
  if (!found) return order(first.box, second.box);
  return Math.min((Math.max(-found.along, 0) / (LINE * size)) ** 2 + (Math.max(found.beside - ASIDE * size, 0) / (ASIDE * size)) ** 2, WRONG);
}

/** Of all ways through the recording the one that costs least, so a doubtful moment is settled by what comes after it as well. */
function cheapest(frames, direction) {
  let ways = [{ cost: 0, chains: [null, null], before: null, pick: [null, null] }];
  for (const { time, bodies } of frames) {
    ways = answers(bodies.length).map(pair => {
      const chosen = pair.map(k => bodies[k] ?? null), missing = chosen.filter(body => !body).length * MISSING;
      const own = missing + (missing ? 0 : pairCost(...chosen, direction));
      let best = null, least = Infinity;
      for (const way of ways) {
        const cost = way.cost + own + chosen.reduce((sum, body, k) => sum + (body ? step(way.chains[k], body.box, time) : 0), 0);
        if (cost < least) { least = cost; best = way; }
      }
      return { cost: least, before: best, pick: chosen, chains: chosen.map((body, k) => body ? { box: body.box, time } : best.chains[k]) };
    });
  }
  let way = ways.reduce((a, b) => b.cost < a.cost ? b : a);
  const rows = [];
  for (; way.before; way = way.before) rows.push(way.pick);
  return rows.reverse();
}

/**
 * Follows both through a recording. frames is a list of { time, people } in the
 * order of time; person and reflection have one entry or null per frame. sure is
 * the share of the pictures in which there was no doubt who is who. Where one of
 * them is seen alone and could be either, it is left out: that picture could not
 * be used anyway. Where nobody can say where the mirror is, nothing is sure.
 */
export function followTwo(frames) {
  const rows = frames.map(({ time, people }) => ({ time,
    // Feet and chairs are taken for whole people now and then.
    bodies: people.map(person => ({ person, box: bodyOf(person), middles: middlesOf(person) })).filter(({ person, box }) => box && countSeen(person) >= ENOUGH / 2)
      .sort((a, b) => b.box.size - a.box.size).slice(0, MOST) }));
  let pairs = cheapest(rows, null);
  const both = () => pairs.filter(([a, b]) => a && b);
  let direction = mirrorDirection(both().map(([a, b]) => [a.middles, b.middles, (a.box.size + b.box.size) / 2]));
  if (direction) {
    direction = signed(direction, both());
    // Where both are seen apart, their places say more than the way they came.
    pairs = cheapest(rows, direction).map(([a, b]) => a && b && aside(direction, a.middles, b.middles)?.along < -LINE * (a.box.size + b.box.size) / 2 ? [b, a] : [a, b]);
  }
  // Without it the sizes have to tell, seen over the whole recording.
  else if (usualSize(pairs, 1) > usualSize(pairs, 0)) pairs = pairs.map(([a, b]) => [b, a]);
  const doubtful = doubts(rows, pairs, direction), there = pairs.filter(pair => pair.some(Boolean)).length;
  const sure = !there ? 1 : both().length && !direction ? 0 : 1 - doubtful.filter(Boolean).length / there;
  const kept = pairs.map((pair, i) => doubtful[i] && !(pair[0] && pair[1]) ? [null, null] : pair);
  return { person: kept.map(([a]) => a?.person ?? null), reflection: kept.map(([, b]) => b?.person ?? null), sure };
}

/**
 * The direction with the sign that leads to the mirror. A reflection is farther
 * away, and what is farther away is nearer to the point where lines vanish. Only
 * when that point is very far off, the sizes have to tell.
 */
function signed(direction, pairs) {
  const deeper = median(pairs.map(([a, b]) => { const [p, q] = [a, b].map(({ box }) => towards(direction, [box.x, box.y])[2]); return Math.abs(Math.log(p / q)); }));
  const turn = direction.map(v => -v);
  if (deeper > 0.03) return direction[2] > 0 ? direction : turn;
  const votes = pairs.reduce((sum, [a, b]) => { const found = aside(direction, a.middles, b.middles); return sum + (found ? Math.sign(found.along) * Math.log(a.box.size / b.box.size) : 0); }, 0);
  return votes >= 0 ? direction : turn;
}

/** Whether somebody could as well be the other one, for each picture. */
function doubts(rows, pairs, direction) {
  const alone = pairs.map(([a, b]) => !a !== !b), votes = pairs.map(() => 0);
  // Whoever is seen alone was seen before and will be seen again. Is that where this one was, or the other one?
  for (const order of [pairs.keys(), [...pairs.keys()].reverse()]) {
    const last = [null, null];
    for (const i of order) {
      const k = pairs[i][0] ? 0 : 1;
      if (alone[i] && last[0] && last[1]) {
        const [mine, other] = [k, 1 - k].map(who => step({ box: last[who].box, time: 0 }, pairs[i][k].box, Math.abs(last[who].time - rows[i].time))), vote = Math.sign(other - mine) * (Math.abs(other - mine) > 1);
        votes[i] += vote;
        if (vote <= 0) continue;
      }
      pairs[i].forEach((body, who) => { if (body) last[who] = { box: body.box, time: rows[i].time }; });
    }
  }
  const met = pairs.some(([a, b]) => a && b);
  return pairs.map(([a, b], i) => {
    if (alone[i]) return met && votes[i] <= 0;
    if (!a) return false;
    const found = direction && aside(direction, a.middles, b.middles);
    // Without a direction the two were told apart by their sizes and their way only.
    return found ? found.along < LINE * (a.box.size + b.box.size) / 2 : Math.abs(Math.log(a.box.size / b.box.size)) < 0.1;
  });
}
function usualSize(pairs, k) {
  return median(pairs.map(pair => pair[k]?.box.size).filter(Boolean)) || 0;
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
