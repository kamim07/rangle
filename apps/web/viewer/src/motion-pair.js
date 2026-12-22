import { JOINT, JOINTS, MISSING } from './motion-codec.js';
import { BONES, poseBones, supportOf } from './motion-body.js';
import { PairRenderer } from './motion-ghost.js';
import { gapOf, HIPS, Match, placeOf } from './motion-match.js';
import { COLOURS, make, MotionPlayer, STYLE } from './motion-player.js';
import { pickJoint } from './motion-pose.js';
import { fill, JOINT_NAMES, PLAYER_WORDS } from './motion-words.js';

/** The words of the player for one figure, and those that two figures need. */
export const PAIR_WORDS = Object.freeze({
  ...PLAYER_WORDS,
  figure: '同じ瞬間の2人の動きを表す人形。ドラッグ、または上下とShift+左右の矢印キーで向き、{ctrl}ホイールまたは+と-のキーで大きさ、左右の矢印キーで時刻を変えます',
  // What the two figures are called, and the two ways to show them.
  teacher: '手本', learner: '学ぶ人',
  modes: '2人の並べ方', laid: '重ねて見る', beside: '並べて見る',
  // A stretch on the time line where the two differ, in the learner's time. It names a difference, not a mistake.
  marks: '違いのある所', mark: '{joint}の違い、{from}秒から{to}秒まで', hips: '腰', body: '全身',
});

/** The teacher's colour: apart from the learner's blue, orange and white, also for people who see fewer colours. */
export const TEACHER = '#b79cff';
const SOLID = { base: TEACHER, left: TEACHER, right: TEACHER };
/** Speed of a stretch that is looked at, seconds that it rests at its clearest moment, and seconds shown before and after it. */
const SLOW = 0.25, REST = 0.9, AROUND = 0.12;

const PAIR_STYLE = `
.modes{position:absolute;top:10px;inset-inline-end:10px;display:grid;gap:6px}.modes button{padding:6px;width:42px;height:42px}.modes button[aria-pressed=false]{background:#25201dcc}.modes svg{display:block;width:28px;height:28px;fill:currentColor;stroke:currentColor;stroke-width:1.5}.modes path:first-child{fill:none}
.views{inset-inline-end:62px}.key>span:last-child{display:contents}
/* The teacher is in the left half, whatever the direction of the page. */
.halves .key{direction:ltr;gap:0;flex-wrap:nowrap}.halves .key>span{flex:0 0 50%}.halves .key>span:last-child{display:flex;flex-wrap:wrap;gap:0 10px}
.arrow{position:absolute;inset:0;width:100%;height:100%;pointer-events:none;overflow:hidden}.arrow path{fill:#ffe04a;stroke:#101010;stroke-width:2;stroke-linejoin:round}.arrow .guess{fill:#101010b0;stroke:#ffe04a}
.aim{width:20px;height:20px;margin:-10px 0 0 -10px}.aim span{top:-3px;left:24px}.aim.west span{right:24px}.there{border-color:${TEACHER}}.halves .pane::after{content:'';position:absolute;inset:0 calc(50% - 1px);background:#4a413b}
.marks{position:relative;inset:auto;margin:0 8px;pointer-events:auto}.marks:not(:empty){height:24px}
.marks button{position:absolute;min-width:24px;min-height:0;padding:0;border:0;background:none}.marks button::before{content:'';position:absolute;inset:3px 0;border-radius:4px;background:#c7c0ba;border:1px solid #101010}.marks button[aria-pressed=true]::before{background:#ffe04a}
:is(.empty,.lost) .arrow,.empty .modes{visibility:hidden}
@container (max-height:300px){.marks:not(:empty){height:18px}}
@media (forced-colors:active){.arrow,.there,.marks button::before{forced-color-adjust:none}}`;

const drawing = (...ways) => {
  const [svg, ...paths] = ['svg', ...ways].map((d, i) => { const node = document.createElementNS('http://www.w3.org/2000/svg', i ? 'path' : d); if (i) node.setAttribute('d', d); return node; });
  svg.setAttribute('aria-hidden', 'true');
  svg.append(...paths);
  return svg;
};
/** Somebody as seen from afar. On the buttons the teacher is an outline and the learner solid, as in the picture. */
const person = x => `M${x} 3a3.2 3.2 0 1 0 .01 0zM${x - 4.5} 25v-9.5a4.5 4.5 0 0 1 9 0v9.5z`;

/**
 * A teacher and a learner at corresponding moments. A step is one pair of matched frames;
 * the time line counts steps and the clock tells the learner's time.
 *
 * Events are those of MotionPlayer. "time" has detail { step, teacher, learner, seconds }:
 * the frames of both and the learner's time. "finding" has detail { index, finding } when
 * somebody chooses a stretch on the time line, and { index: -1, finding: null } when they
 * leave it. Like "joint", it only tells what the page did not do itself.
 */
export class PairPlayer extends MotionPlayer {
  static words = PAIR_WORDS;
  static style = STYLE + PAIR_STYLE;
  static Renderer = PairRenderer;
  static joints = [...JOINT_NAMES, 'hips'];
  // Two figures are enough to look at until somebody asks for more.
  static trails = false;

  constructor(element, { mode = 'laid', ...options } = {}) {
    super(element, options);
    this.setMode(mode);
  }

  build(compact) {
    super.build(compact);
    this.poses = [0, 1].map(() => ({ pose: new Float32Array(BONES.length * 12), known: new Float32Array(BONES.length) }));
    this.stretches = [];
    this.modes = [['laid', 11, 17], ['beside', 7, 21]].map(([name, ...x]) => { const b = this.button(name, () => this.setMode(name)); b.dataset.mode = name; b.append(drawing(...x.map(person))); return b; });
    const group = this.name(make('div', { className: 'modes' }, ...this.modes), null, 'modes');
    group.setAttribute('role', 'group');
    this.arrow = drawing('');
    this.arrow.setAttribute('class', 'arrow');
    this.there = make('div', { className: 'spot there', hidden: true });
    this.pane.after(this.there);
    this.spot.after(this.arrow, group);
    const swatch = (style, text) => make('span', {}, Object.assign(make('i'), { style }), this.name(make('span'), text));
    this.legend.replaceChildren(swatch(`border:2px solid ${TEACHER};background:${TEACHER}60`, 'teacher'), make('span', {}, swatch(`background:${COLOURS.base}`, 'learner'), ...this.legend.children));
    this.name(this.marks, null, 'marks').setAttribute('role', 'group');
    // The stretches come above the line that they are stretches of.
    this.slider.before(this.marks);
  }
  setWords(words) {
    super.setWords(words);
    this.setMarks(this.stretches);
  }

  /** "laid" puts the teacher over the learner, "beside" gives both a room of their own, seen from the same side. */
  setMode(mode) {
    this.mode = mode === 'beside' ? mode : 'laid';
    this.modes.forEach(b => b.setAttribute('aria-pressed', String(b.dataset.mode === this.mode)));
    this.all.classList.toggle('halves', this.mode === 'beside');
    this.changed();
  }

  /**
   * Shows two motions of motion-codec.js on the standard body. matched has a pair
   * [teacherFrame, learnerFrame] for each step, and neither number may ever fall. turns, if
   * given, are the degrees by which a comparison turned the learner to face like the
   * teacher, one for each step. False when this device cannot draw.
   */
  show(teacher, learner, matched, { turns, ...options } = {}) { return super.show(new Match(teacher, learner, matched, turns), options); }
  open(match) {
    this.leaveStretch();
    this.camera.zoomed = 1;
    this.ready = match && { motion: match, room: match.room };
    this.time = 0;
  }
  timeOf(step) { return this.motion.timeOf(step); }
  frameAt(time) { return Math.round(this.motion.placeOf(time)); }
  moment() { return this.motion.sample(this.time); }

  // ---- stretches in which the two differ -------------------------------------------

  /** Draws stretches [{ from, to, joint }] on the time line, in steps. Each can be chosen there. */
  setMarks(list) {
    const stretches = this.stretches = this.ready ? list : [];
    const { frames, times } = this.motion ?? {}, last = Math.max(frames - 1, 1), rows = [], ends = [];
    // Stretches at the same time lie one above the other, in three rows at most.
    for (const i of [...stretches.keys()].sort((a, b) => stretches[a].from - stretches[b].from)) {
      const free = ends.findIndex(end => end < stretches[i].from);
      rows[i] = free >= 0 ? free : ends.length < 3 ? ends.length : ends.indexOf(Math.min(...ends));
      ends[rows[i]] = stretches[i].to;
    }
    this.marks.replaceChildren(...stretches.map((stretch, i) => {
      const { from, to, joint } = stretch, at = step => this.number.format(times[1][Math.min(step, frames - 1)]);
      const b = make('button', { type: 'button', style: `left:${from / last * 100}%;width:${(to - from) / last * 100}%;top:${rows[i] / ends.length * 100}%;height:${100 / ends.length}%` });
      b.title = fill(this.words.mark, { joint: this.words[PairPlayer.joints[jointOf(joint)] ?? 'body'], from: at(from), to: at(to) });
      b.setAttribute('aria-label', b.title);
      b.addEventListener('click', () => {
        const finding = this.finding === stretch ? null : stretch;
        this.setFinding(finding);
        this.tellFinding();
      });
      return b;
    }));
    this.press();
  }
  press() { [...this.marks.children].forEach((b, i) => b.setAttribute('aria-pressed', String(this.stretches[i] === this.finding))); }
  tellFinding() { this.dispatchEvent(new CustomEvent('finding', { detail: { index: this.stretches.indexOf(this.finding), finding: this.finding } })); }

  /**
   * Goes to a difference and repeats its stretch slowly, with a ring around the learner's
   * joint and an arrow from there to where the teacher has it. Null ends that.
   *
   * finding: { joint, from, to, at, vector }. joint is a number or a name of motion-codec.js
   * or of the Go package, or "hips"; from, to and at are steps, and at is the clearest one.
   * vector is the way from the learner's joint to the teacher's in metres, [forward, left,
   * up] as the learner faces. Without it the arrow joins the two figures as they are drawn,
   * and at is where they are farthest apart.
   */
  setFinding(finding) {
    if (!this.ready) return;
    if (!finding) {
      const { azimuth, height } = this.camera, near = this.loop;
      this.leaveStretch();
      if (near) this.camera.goTo({ azimuth, height, zoomed: 1 }, this.calm);
      return;
    }
    this.leaveStretch();
    const last = this.motion.frames - 1, step = v => Math.min(Math.max(Math.round(v) || 0, 0), last), from = step(finding.from), to = Math.max(step(finding.to), from), joint = jointOf(finding.joint);
    const at = Math.min(Math.max(finding.at === undefined ? this.motion.clearest(joint, from, to) : step(finding.at), from), to);
    this.finding = finding;
    this.selected = joint;
    this.loop = { joint, from: Math.max(this.timeOf(from) - AROUND, 0), to: Math.min(this.timeOf(to) + AROUND, this.motion.duration), at: this.timeOf(at), rest: REST, rested: true };
    this.usual = this.speed;
    this.setSpeed(SLOW);
    this.press();
    this.pause();
    this.time = this.loop.at;
    this.approach();
    if (!this.calm && !this.blind) this.play();
  }
  /** Back to the whole movement, without touching the camera. */
  leaveStretch() {
    if (!this.finding) return;
    this.finding = this.loop = this.focus = null;
    this.selected = -1;
    this.setSpeed(this.usual);
    this.press();
    this.changed();
  }
  /** Whoever goes to a moment outside of the stretch has left it. */
  seek(step) {
    super.seek(step);
    if (!this.loop || this.time >= this.loop.from - 1e-6 && this.time <= this.loop.to + 1e-6) return;
    this.setFinding(null);
    this.tellFinding();
  }
  advance(now) {
    const { loop } = this;
    if (!loop || !this.playing) return super.advance(now);
    let passed = this.before === null ? 0 : Math.min((now - this.before) / 1000, 1);
    this.before = now;
    const rest = Math.min(loop.rest, passed);
    loop.rest -= rest;
    passed -= rest;
    const next = Math.max(this.time, loop.from) + passed * this.speed;
    if (!loop.rested && next >= loop.at) { this.time = loop.at; loop.rest = REST; loop.rested = true; }
    else if (next > loop.to) { this.time = loop.from; loop.rested = false; } else this.time = next;
  }

  /** The arrow at a moment: { from, way, guessed }, or null when there is nothing to point at. */
  gap(shown) {
    // Whoever taps another joint meanwhile sees that one, but nobody said that it differs.
    if (!this.loop || this.selected < 0 || this.selected !== this.loop.joint) return null;
    const gap = gapOf(shown, this.selected), v = this.finding.vector;
    if (!gap || !v) return gap;
    const hips = [JOINT.leftHip, JOINT.rightHip].map(j => shown.joints[j]), side = [hips[0][0] - hips[1][0], hips[0][1] - hips[1][1]], n = Math.hypot(...side) || 1, [x, y] = side.map(s => s / n);
    return { ...gap, way: [y * v[0] + x * v[1], -x * v[0] + y * v[1], v[2]] };
  }
  /** Turns the camera only as far as it takes to see the arrow from the side and the joint not behind the body, and comes closer. */
  approach() {
    const shown = this.moment(), gap = this.gap(shown), { camera } = this;
    if (!gap) return;
    const { from, way } = gap, size = Math.hypot(...way) || 1e-6, centre = shown.centre, out = [from[0] - centre[0], from[1] - centre[1]].map(v => v / 0.25), height = Math.min(Math.max(camera.height, 0.1), 0.35);
    const worth = turn => {
      const a = camera.azimuth + turn, eye = [Math.cos(height) * Math.cos(a), Math.cos(height) * Math.sin(a), Math.sin(height)], along = (way[0] * eye[0] + way[1] * eye[1] + way[2] * eye[2]) / size;
      return Math.sqrt(Math.max(1 - along * along, 0)) + 0.4 * Math.min(Math.max(out[0] * eye[0] + out[1] * eye[1], -1), 1) - 0.12 * Math.abs(turn);
    };
    let best = 0;
    for (let k = -12; k <= 12; k++) if (worth(k * Math.PI / 12) > worth(best) + (best ? 0 : 0.2)) best = k * Math.PI / 12;
    const zoomed = Math.min(Math.max(size / 0.3, this.mode === 'beside' ? 0.6 : 0.5), 0.85);
    this.focus = { zoomed, shift: from.map((v, k) => (v + way[k] / 2 - centre[k]) * (1 - zoomed) * 1.1) };
    camera.goTo({ azimuth: camera.azimuth + best, height, ...this.focus }, this.calm);
  }

  // ---- drawing -----------------------------------------------------------------------

  /** The camera as it has to stand in the teacher's own room to see the teacher from the same side. */
  turnedView({ turn, teacher }, aspect) {
    const { camera } = this, { azimuth, centre, shift } = camera, c = Math.cos(turn), s = Math.sin(turn);
    Object.assign(camera, { azimuth: azimuth - turn, centre: teacher.centre, shift: [c * shift[0] + s * shift[1], c * shift[1] - s * shift[0], shift[2]] });
    const view = camera.matrices(aspect);
    Object.assign(camera, { azimuth, centre, shift });
    return view;
  }
  render(shown) {
    const beside = this.mode === 'beside', [first, second] = this.poses, { teacher } = shown;
    poseBones(shown.joints, first.pose);
    supportOf(shown.known, first.known);
    poseBones(beside ? teacher.joints : shown.laid, second.pose);
    supportOf(teacher.known, second.known);
    this.renderer.draw({ camera: this.camera, tint: TEACHER, turnedView: beside && (aspect => this.turnedView(shown, aspect)),
      first: { ...first, centre: shown.centre, colours: COLOURS, trails: this.trailsOf(this.motion.learner, shown.seconds) },
      second: { ...second, centre: teacher.centre, colours: SOLID, trails: beside ? this.trailsOf(this.motion.teacher, teacher.seconds, TEACHER) : [] } });
  }

  /** Where the joints of both are in the picture: the learner's, and the teacher's where the teacher is drawn. */
  places(shown) {
    const { clientWidth: width, clientHeight: height } = this.canvas, half = this.mode === 'beside' ? 2 : 1, aspect = width / half / height;
    const into = (matrix, offset) => point => { const at = this.project(point, matrix); return at && [at[0] / half + offset, at[1], at[2]]; };
    const learner = into(this.camera.matrices(aspect).matrix, width - width / half), teacher = half === 1 ? learner : into(this.turnedView(shown, aspect).matrix, 0);
    const all = (at, joints, known) => Array.from({ length: JOINTS + 1 }, (_, j) => known[j] === MISSING ? null : at(placeOf(joints, j)));
    return { at: learner, learner: all(learner, shown.joints, shown.known), teacher: all(teacher, half === 1 ? shown.laid : shown.teacher.joints, shown.teacher.known) };
  }
  spots(shown = this.moment()) { return this.places(shown).learner; }
  pick(event) {
    if (!this.ready) return;
    const box = this.canvas.getBoundingClientRect(), x = event.clientX - box.left, y = event.clientY - box.top, { learner, teacher } = this.places(this.moment());
    const joint = pickJoint((this.mode === 'beside' && x < box.width / 2 ? teacher : learner).slice(0, HIPS), x, y);
    this.select(joint);
    this.dispatchEvent(new CustomEvent('joint', { detail: { joint } }));
  }
  paint(figure) {
    const shown = super.paint(figure), { selected } = this, places = selected < 0 ? null : this.places(shown), gap = this.gap(shown);
    const there = this.mode === 'beside' && places?.teacher[selected], path = this.arrow.firstChild;
    this.there.hidden = !there;
    if (there) this.there.style.transform = `translate(${there[0]}px,${there[1]}px)`;
    const from = places?.learner[selected], to = gap && places.at(gap.from.map((v, k) => v + gap.way[k]));
    path.setAttribute('d', from && to ? arrowOf(from, to) : '');
    path.setAttribute('class', gap?.guessed ? 'guess' : '');
    for (const ring of [this.spot, this.there]) ring.classList.toggle('aim', !!gap);
    if (from && to) this.spot.classList.toggle('west', to[0] > from[0] ? from[0] > 100 : from[0] > this.canvas.clientWidth - 140);
    return shown;
  }
}

/** The number of a joint that is given as a number or by a name such as leftElbow or left_elbow; -1 for the whole body. */
function jointOf(joint) {
  if (typeof joint !== 'string') return Number.isInteger(joint) && joint >= 0 && joint <= HIPS ? joint : -1;
  return PairPlayer.joints.indexOf(joint.replace(/_(\w)/g, (_, c) => c.toUpperCase()));
}

/** An arrow as an SVG path, or none if it would be too short to tell its direction. */
export function arrowOf([x, y], [toX, toY]) {
  const n = Math.hypot(toX - x, toY - y);
  if (!(n >= 7)) return '';
  const u = [(toX - x) / n, (toY - y) / n], head = Math.min(15, n * 0.75), wide = Math.max(head * 0.62, 6), thin = wide * 0.36;
  const at = (along, across) => `${(x + u[0] * along - u[1] * across).toFixed(1)} ${(y + u[1] * along + u[0] * across).toFixed(1)}`;
  return `M${at(0, thin)}L${at(n - head, thin)}L${at(n - head, wide)}L${at(n, 0)}L${at(n - head, -wide)}L${at(n - head, -thin)}L${at(0, -thin)}Z`;
}
