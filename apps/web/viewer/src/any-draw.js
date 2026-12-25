import { LINES } from './capture-joints.js';
import { make } from './dom.js';
import { JOINT as J, JOINTS } from './motion-codec.js';
import { facingOf } from './motion-camera.js';
import { COLOURS } from './motion-player.js';
import { MIRROR } from './any-two.js';

/**
 * Drawings without a word in them. They stand beside text that says the same,
 * so screen readers pass over them.
 */

/** The person and the reflection, on the live picture and in the drawing. Far apart also for people who see few colours. */
export const BODIES = { person: '#6cbfe6', reflection: '#ffe04a' };
const LIGHT = '#f0f2ed', QUIET = '#8d837b', PHONE = '#ff6500';

function s(name, attributes = {}, ...children) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', name);
  for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
  node.append(...children);
  return node;
}
const picture = (box, className, ...children) => s('svg', { viewBox: box, class: className, 'aria-hidden': 'true', focusable: 'false' }, ...children);
const at = (x, y, turn, ...children) => s('g', { transform: `translate(${x} ${y}) rotate(${turn})` }, ...children);

/** Somebody from above, who looks up the picture. Sizes are in metres. */
const above = (x, y, turn, colour, dashed = false) => at(x, y, turn,
  s('ellipse', { rx: 0.36, ry: 0.17, fill: dashed ? 'none' : colour, stroke: colour, 'stroke-width': 0.05, ...dashed ? { 'stroke-dasharray': '.12 .09' } : {} }),
  // Both hands in front, so that nobody takes the shoulders and the head for an eye.
  ...[-1, 1].map(side => s('path', { d: `M${0.31 * side}-.04C${0.36 * side}-.2 ${0.3 * side}-.32 ${0.2 * side}-.38`, fill: 'none', stroke: colour, 'stroke-width': 0.09, 'stroke-linecap': 'round' })),
  s('path', { d: 'M-.07-.13L0-.25L.07-.13Z', fill: colour, stroke: '#101010', 'stroke-width': 0.03 }),
  s('circle', { r: 0.16, fill: dashed ? '#101010' : colour, stroke: dashed ? colour : '#101010', 'stroke-width': 0.04 }));
/** A phone on a stand from above, and what it sees, up the picture. */
const phone = (x, y, turn, far, wide = 27, faint = false) => {
  const side = far * Math.tan(wide * Math.PI / 180);
  return at(x, y, turn, s('path', { d: `M0 0L${-side} ${-far}H${side}Z`, fill: PHONE, opacity: faint ? 0.07 : 0.13 }),
    s('path', { d: 'M0 .1L-.24.42M0 .1L.24.42M0 .1V-.05', stroke: QUIET, 'stroke-width': 0.05, 'stroke-linecap': 'round' }),
    s('rect', { x: -0.3, y: -0.09, width: 0.6, height: 0.16, rx: 0.05, fill: faint ? '#101010' : PHONE, stroke: PHONE, 'stroke-width': 0.05, ...faint ? { 'stroke-dasharray': '.12 .09' } : {} }));
};
const bearing = (from, to) => Math.atan2(to[0] - from[0], from[1] - to[1]) * 180 / Math.PI;
const sight = (from, to, colour) => s('path', { d: `M${from}L${to}`, stroke: colour, 'stroke-width': 0.04, 'stroke-dasharray': '.14 .1', fill: 'none' });

/** A length: a line with an end on both sides, and its number beside it. middle is where that stands. */
const measure = (from, to, [x, y], text) => {
  const across = from[1] === to[1] ? 'v.24' : 'h.24', back = across[0] === 'v' ? [0, -0.12] : [-0.12, 0];
  return s('g', {}, s('path', { d: `M${from}L${to}${[from, to].map(end => `M${end.map((v, k) => v + back[k])}${across}`).join('')}`, stroke: LIGHT, 'stroke-width': 0.035, fill: 'none' }),
    s('text', { x, y, 'font-size': 0.38, 'font-weight': 700, 'text-anchor': 'middle', fill: LIGHT, stroke: '#101010', 'stroke-width': 0.12, 'paint-order': 'stroke' }, text));
};
/** Somebody from the side of the phone, with the feet at [x, y]. */
const standing = (x, y, tall, colour, dashed = false) => s('g', { stroke: colour, 'stroke-width': 0.07 * tall, 'stroke-linecap': 'round', fill: 'none', ...dashed ? { 'stroke-dasharray': `${0.1 * tall} ${0.12 * tall}` } : {} },
  s('circle', { cx: x, cy: y - 0.9 * tall, r: 0.08 * tall, 'stroke-dasharray': 'none' }),
  s('path', { d: `M${x} ${y - 0.78 * tall}V${y - 0.45 * tall}L${x - 0.11 * tall} ${y}M${x} ${y - 0.45 * tall}L${x + 0.11 * tall} ${y}M${x - 0.2 * tall} ${y - 0.42 * tall}L${x} ${y - 0.74 * tall}L${x + 0.2 * tall} ${y - 0.42 * tall}` }));

/**
 * One phone in front of a mirror, to scale: the wall with the mirror is above, and
 * behind it is the reflection. The mirror is one and a half metres wide, as many
 * are. In that width only somebody in front of its far end is seen in it by the
 * phone. Below stands what the phone has to see, turned on its side. metres
 * writes a length as the reader does.
 */
export function drawMirror(metres) {
  const { person, phone: apart, aside } = MIRROR, body = [0, person], image = [0, -person], eye = [aside, apart], middle = (bearing(eye, body) + bearing(eye, image)) / 2;
  const crossing = [eye[0] - eye[0] * apart / (apart + person), 0], below = apart + 0.5;
  return picture('-1.9 -1.6 5.9 5.45', 'drawing',
    phone(...eye, middle, 5.4, 24),
    s('path', { d: 'M-1.9-.09H4', stroke: '#3a332e', 'stroke-width': 0.22 }),
    s('path', { d: `M${crossing[0] - 0.75} 0h1.5`, stroke: LIGHT, 'stroke-width': 0.1 }),
    sight(eye, body, BODIES.person), sight(eye, crossing, BODIES.reflection), sight(crossing, image, BODIES.reflection),
    above(...image, 160, BODIES.reflection, true), above(...body, 20, BODIES.person),
    measure([-0.8, 0], [-0.8, person], [-1.35, person / 2 + 0.13], metres(person)), measure([3.8, 0], [3.8, apart], [3.05, 1.3], metres(apart)), measure([0, below], [aside, below], [aside / 2, below - 0.17], metres(aside)),
    s('path', { d: 'M-.75 2.95v.2M-.75 3.1l-.3.65M-.75 3.1l.3.65M-.75 3.1v.6', stroke: QUIET, 'stroke-width': 0.06, 'stroke-linecap': 'round' }),
    s('rect', { x: -1.8, y: 1.78, width: 2.1, height: 1.2, rx: 0.13, fill: '#101010', stroke: PHONE, 'stroke-width': 0.08 }),
    standing(-1.15, 2.85, 0.92, BODIES.person), standing(-0.3, 2.66, 0.6, BODIES.reflection, true));
}

/** Several phones around a person. The dashed ones are not needed, but help. */
export function drawPhones() {
  const place = degrees => [2.5 * Math.sin(degrees * Math.PI / 180), 2.5 * Math.cos(degrees * Math.PI / 180)];
  return picture('-3.2 -3 6.4 5.3', 'drawing', ...[[50, false], [-50, false], [165, true]].map(([degrees, faint]) => { const eye = place(degrees); return phone(...eye, bearing(eye, [0, 0]), 3.1, 22, faint); }), above(0, 0, 180, BODIES.person));
}

// ---- small signs ---------------------------------------------------------------------

const SIGNS = {
  record: ['M12 4a8 8 0 1 0 .01 0z', 'M12 8.5a3.5 3.5 0 1 0 .01 0z'],
  open: ['M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2.5h8.5A1.5 1.5 0 0 1 21 10v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18z'],
  compare: ['M8.5 4a2 2 0 1 0 .01 0z', 'M5 20v-7a3.5 3.5 0 0 1 7 0v7', 'M15.5 6.5a1.8 1.8 0 1 0 .01 0z', 'M14 11.6a3 3 0 0 1 4.6 2.6V20'],
  person: ['M12 3.5a2.6 2.6 0 1 0 .01 0z', 'M7.5 20.5v-7.6a4.5 4.5 0 0 1 9 0v7.6z'],
  mirror: ['M4 3v18', 'M14 5a2.4 2.4 0 1 0 .01 0z', 'M10 20.500v-6.500a4 4 0 0 1 8 0v6.500z'],
  send: ['M12 15V4M7.500 8.500 12 4l4.500 4.500', 'M5 13v6.500h14V13'],
  save: ['M12 4v11M7.500 10.500 12 15l4.500-4.500', 'M5 15v4.500h14V15'],
  again: ['M5 12a7 7 0 1 1 2.200 5.100', 'M5 18v-5h5'],
  mark: ['M12 21s-6.500-6-6.500-11a6.500 6.500 0 0 1 13 0c0 5-6.500 11-6.500 11z', 'M12 8a2 2 0 1 0 .01 0z'],
  yes: ['M5 12.500 10 17.500 19 7'], no: ['M6 6l12 12M18 6 6 18'], none: ['M12 6v7M12 17.500v.01'],
  back: ['M14.500 5 8 12l6.500 7'],
};
export const sign = name => picture('0 0 24 24', 'sign', ...SIGNS[name].map(d => s('path', { d, fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' })));

/** A button that takes something away. It shows a cross only, so its words are read aloud. */
export function remover(words, onclick) {
  const button = make('button', { type: 'button', className: 'bare', title: words, onclick }, sign('no'));
  button.setAttribute('aria-label', words);
  return button;
}

/** A movement as a small picture: the figure from the front at the moment in which it reaches out farthest. */
export function thumbnail(motion) {
  let best = -1, frame = 0;
  for (let f = 0; f < motion.frames; f += Math.max(1, Math.floor(motion.frames / 40))) {
    const there = Array.from({ length: JOINTS }, (_, j) => motion.state[f * JOINTS + j] ? motion.at(f, j) : null);
    const [left, right] = [there[J.leftHip], there[J.rightHip]];
    const reach = left && right ? there.reduce((sum, p) => sum + (p ? Math.hypot(p[0] - left[0], p[1] - left[1], (p[2] - left[2]) / 2) : -1), 0) : -1;
    if (reach > best) { best = reach; frame = f; }
  }
  const p = Array.from({ length: JOINTS }, (_, j) => motion.state[frame * JOINTS + j] ? motion.at(frame, j) : null), hips = [p[J.leftHip], p[J.rightHip]];
  // Whoever faces the reader has the left hand on the right side of the picture.
  const angle = hips.every(Boolean) ? facingOf(...hips) + 0.35 : 0, flat = p.map(v => v && [-Math.sin(angle) * v[0] + Math.cos(angle) * v[1], -v[2]]), known = flat.filter(Boolean);
  const [x, y] = [0, 1].map(k => known.map(v => v[k])), low = [Math.min(...x), Math.min(...y)], size = [Math.max(...x) - low[0], Math.max(...y) - low[1]], side = Math.max(...size, 0.5) + 0.24;
  const box = [low[0] + (size[0] - side) / 2, low[1] + (size[1] - side) / 2, side, side].map(v => v.toFixed(3)).join(' '), colour = j => j < 2 ? COLOURS.base : j % 2 ? COLOURS.right : COLOURS.left;
  return picture(box, 'thumb', ...LINES.filter(([a, b]) => flat[a] && flat[b]).map(([a, b]) => s('path', { d: `M${flat[a].map(v => v.toFixed(3))}L${flat[b].map(v => v.toFixed(3))}`, stroke: a % 2 === b % 2 ? colour(b) : COLOURS.base, 'stroke-width': 0.075, 'stroke-linecap': 'round' })),
    ...flat[J.head] ? [s('circle', { cx: flat[J.head][0].toFixed(3), cy: flat[J.head][1].toFixed(3), r: 0.1, fill: COLOURS.base })] : []);
}
