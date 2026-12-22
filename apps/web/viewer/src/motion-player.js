import { JOINT as J, JOINTS, MISSING } from './motion-codec.js';
import { BONES, BONE_JOINTS, middle, poseBones, restingJoints, sub } from './motion-body.js';
import { facingOf, OrbitCamera } from './motion-camera.js';
import { FigureRenderer } from './motion-gl.js';

export const COLOURS = { base: '#e9e2d8', left: '#6cbfe6', right: '#f39a4e' };
export const JOINT_LABELS = ['頭', '顔の向き', '左肩', '右肩', '左ひじ', '右ひじ', '左手首', '右手首', '左手', '右手', '左股関節', '右股関節',
  '左ひざ', '右ひざ', '左足首', '右足首', '左かかと', '右かかと', '左つま先', '右つま先'];
const SPEEDS = [[1, '標準'], [0.5, '1/2'], [0.25, '1/4'], [0.1, '1/10']];
const VIEWS = [['front', '正面', 0, 0.12], ['left', '左', Math.PI / 2, 0.12], ['right', '右', -Math.PI / 2, 0.12], ['back', '背面', Math.PI, 0.12], ['top', '真上', 0, 1.5]];
const TRAILS = [[J.leftHand, COLOURS.left], [J.rightHand, COLOURS.right], [J.leftAnkle, COLOURS.left], [J.rightAnkle, COLOURS.right]];

/**
 * Prepares a motion for drawing at any instant, not only at recorded frames.
 * Joints that were never seen get a harmless place; they are not drawn.
 */
export function prepare(motion) {
  const { frames, state } = motion, position = Float64Array.from(motion.position), rest = restingJoints(), hip = middle(rest[J.leftHip], rest[J.rightHip]);
  for (let j = 0; j < JOINTS; j++) {
    let last = -1;
    const copy = (to, from) => { for (let k = 0; k < 3; k++) position[(to * JOINTS + j) * 3 + k] = position[(from * JOINTS + j) * 3 + k]; };
    for (let f = 0; f < frames; f++) {
      if (state[f * JOINTS + j] === MISSING) { if (last >= 0) copy(f, last); continue; }
      if (last < 0) for (let g = 0; g < f; g++) copy(g, f);
      last = f;
    }
    if (last < 0) for (let f = 0; f < frames; f++) position.set(sub(rest[j], sub(hip, [0, 0, 0.85])), (f * JOINTS + j) * 3);
  }
  // The camera follows the pelvis slowly, so that the figure moves and not the room,
  // and stands back far enough for everything the movement reaches.
  const path = [], reach = Math.max(1, Math.round(motion.frameRate * 0.7));
  const root = f => middle(...[J.leftHip, J.rightHip].map(j => Array.from(position.subarray((f * JOINTS + j) * 3, (f * JOINTS + j) * 3 + 3))));
  for (let f = 0; f < frames; f++) {
    const sum = [0, 0, 0];
    let total = 0;
    for (let g = Math.max(0, f - reach); g <= Math.min(frames - 1, f + reach); g++) {
      const w = 1 + reach - Math.abs(g - f), p = root(g);
      for (let k = 0; k < 3; k++) sum[k] += p[k] * w;
      total += w;
    }
    path.push([sum[0] / total, sum[1] / total, 0]);
  }
  let low = 0, high = 1.7, across = 0.45;
  for (let i = 0; i < frames * JOINTS; i++) {
    if (state[i] === MISSING) continue;
    const centre = path[Math.floor(i / JOINTS)];
    low = Math.min(low, position[i * 3 + 2]);
    high = Math.max(high, position[i * 3 + 2] + 0.1);
    across = Math.max(across, Math.hypot(position[i * 3] - centre[0], position[i * 3 + 1] - centre[1]) + 0.08);
  }
  for (const centre of path) centre[2] = (low + high) / 2;
  return { motion, position, path, room: { upright: (high - low) / 2 + 0.06, across } };
}

/** Joint positions and states at a time in seconds, smooth between frames. */
export function sampleAt({ motion, position, path }, seconds) {
  const last = motion.frames - 1, at = Math.min(Math.max(seconds * motion.frameRate, 0), last), i = Math.min(Math.floor(at), last - 1), u = at - i;
  const a = Math.max(i - 1, 0), c = i + 1, d = Math.min(i + 2, last), joints = new Array(JOINTS), known = new Uint8Array(JOINTS);
  // Cubic weights pass through every recorded frame.
  const w = [((-u + 2) * u - 1) * u / 2, ((3 * u - 5) * u * u + 2) / 2, ((-3 * u + 4) * u + 1) * u / 2, (u - 1) * u * u / 2];
  for (let j = 0; j < JOINTS; j++) {
    const p = f => position.subarray((f * JOINTS + j) * 3, (f * JOINTS + j) * 3 + 3), rows = [p(a), p(i), p(c), p(d)];
    joints[j] = [0, 1, 2].map(k => rows[0][k] * w[0] + rows[1][k] * w[1] + rows[2][k] * w[2] + rows[3][k] * w[3]);
    known[j] = u < 1e-6 ? motion.state[i * JOINTS + j] : u > 1 - 1e-6 ? motion.state[c * JOINTS + j] : Math.min(motion.state[i * JOINTS + j], motion.state[c * JOINTS + j]);
  }
  return { joints, known, centre: [0, 1, 2].map(k => path[i][k] * (1 - u) + path[c][k] * u), frame: Math.round(at) };
}

const STYLE = `
:host{display:block;position:relative;container-type:inline-size;color:#f0f2ed;background:#101010;font:14px/1.5 system-ui,sans-serif;overflow:hidden;min-height:220px}
*{box-sizing:border-box}.stage{position:absolute;inset:0 0 var(--bar,96px) 0}canvas{display:block;width:100%;height:100%;touch-action:none;cursor:grab;outline-offset:-3px}canvas:active{cursor:grabbing}
button,select{font:inherit;color:inherit;background:#25201d;border:1px solid #7a716a;border-radius:8px;min-height:40px;padding:6px 12px;cursor:pointer;white-space:nowrap}
button[aria-pressed=true]{background:#ff6500;border-color:#ff6500;color:#101010}:is(button,select,input,canvas):focus-visible{outline:2px solid #ff6500;outline-offset:2px}
.views{position:absolute;top:10px;left:10px;right:10px;display:flex;gap:6px;flex-wrap:wrap;pointer-events:none}.views button{pointer-events:auto}.views button[aria-pressed=false]{background:#25201dcc}
.key{position:absolute;left:12px;bottom:8px;margin:0;font-size:12px;color:#c7c0ba;display:flex;gap:12px;flex-wrap:wrap;pointer-events:none}
.key i{display:inline-block;width:10px;height:10px;border-radius:3px;margin-right:5px;vertical-align:-1px}
.bar{position:absolute;left:0;right:0;bottom:0;height:var(--bar,96px);padding:6px 12px 10px;display:grid;gap:4px;align-content:center;background:#181513;border-top:1px solid #2c2622}
.row{display:flex;gap:8px;align-items:center}.row output{margin-left:auto;font-variant-numeric:tabular-nums;white-space:nowrap}
.track{position:relative}input[type=range]{width:100%;height:24px;margin:0;accent-color:#ff6500;display:block}
.marks{position:absolute;inset:0 8px;pointer-events:none}.marks i{position:absolute;top:-3px;width:3px;height:8px;margin-left:-1px;border-radius:2px;background:#6cbfe6}
.spot{position:absolute;width:26px;height:26px;margin:-13px 0 0 -13px;border:2px solid #ff6500;border-radius:50%;pointer-events:none;box-shadow:0 0 0 2px #1018}
.spot span{position:absolute;left:28px;top:0;white-space:nowrap;background:#101010d9;padding:1px 7px;border-radius:6px;font-size:12px}
.sorry{position:absolute;inset:0;display:grid;place-items:center;padding:24px;text-align:center;margin:0}
@container (max-width:430px){button,select{padding:6px 9px}}
@container (max-width:370px){button,select{padding:6px 8px}.row{gap:6px}.total{display:none}}`;

const make = (tag, properties = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), properties);
  node.append(...children);
  return node;
};

/**
 * One figure with playback controls. Emits "time" (detail.frame) while playing
 * and "joint" (detail.joint) when a joint of the figure is chosen.
 */
export class MotionPlayer extends EventTarget {
  constructor(element, { compactControls = false, onError } = {}) {
    super();
    this.element = element;
    this.root = element.shadowRoot ?? element.attachShadow({ mode: 'open' });
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(STYLE);
    this.root.adoptedStyleSheets = [sheet];
    this.canvas = make('canvas', { tabIndex: 0 });
    this.canvas.setAttribute('role', 'img');
    this.canvas.setAttribute('aria-label', '動きを表す人形。ドラッグで見る角度を変えます');
    this.stage = make('div', { className: 'stage' }, this.canvas);
    this.root.replaceChildren(this.stage);
    this.speed = 1;
    this.time = 0;
    this.playing = false;
    this.trails = !compactControls;
    this.calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
    try {
      this.renderer = new FigureRenderer(this.canvas);
    } catch (error) {
      onError?.(error);
      this.stage.replaceChildren(make('p', { className: 'sorry', textContent: 'この端末では立体表示を使えません。ブラウザを更新するか、別の端末で開いてください。' }));
      return;
    }
    this.renderer.onRestored = () => this.wake();
    this.camera = new OrbitCamera(this.canvas, () => { this.markView(null); this.wake(); });
    this.buildControls(compactControls);
    this.observer = new ResizeObserver(() => this.measure());
    this.observer.observe(this.canvas);
    this.measure();
    this.pose = new Float32Array(BONES.length * 12);
    this.support = new Float32Array(BONES.length);
  }

  buildControls(compact) {
    const button = (text, label, run) => { const b = make('button', { type: 'button', textContent: text, title: label }); b.setAttribute('aria-label', label); b.addEventListener('click', run); return b; };
    this.views = VIEWS.map(([name, text]) => { const b = button(text, `${text}から見る`, () => this.view(name)); b.dataset.view = name; b.setAttribute('aria-pressed', 'false'); return b; });
    const group = this.group = make('div', { className: 'views' }, ...this.views);
    group.setAttribute('role', 'group');
    group.setAttribute('aria-label', '見る角度');
    const swatch = (colour, text) => make('span', {}, Object.assign(make('i'), { style: `background:${colour}` }), text);
    const guess = 'repeating-linear-gradient(135deg,#e9e2d8 0 2px,#101010 2px 4px)';
    this.spot = make('div', { className: 'spot', hidden: true }, make('span'));
    this.legend = make('p', { className: 'key' }, swatch(COLOURS.left, '左'), swatch(COLOURS.right, '右'), swatch(guess, '推定'));
    this.stage.append(group, this.legend, this.spot);
    this.playButton = button('再生', '再生', () => this.toggle());
    this.slider = make('input', { type: 'range', min: 0, max: 1, step: 1, value: 0 });
    this.slider.setAttribute('aria-label', '時刻');
    this.slider.addEventListener('input', () => { this.pause(); this.seek(Number(this.slider.value)); });
    this.marks = make('div', { className: 'marks' });
    this.clock = make('output', {}, make('span'), make('span', { className: 'total' }), '秒');
    const speed = make('select', { title: '速さ' }, ...SPEEDS.map(([value, text]) => make('option', { value, textContent: text })));
    speed.setAttribute('aria-label', '速さ');
    speed.addEventListener('change', () => { this.speed = Number(speed.value); });
    const trail = button('軌跡', '手足の軌跡を表示', () => { this.trails = !this.trails; trail.setAttribute('aria-pressed', String(this.trails)); this.wake(); });
    trail.setAttribute('aria-pressed', String(this.trails));
    if (compact) trail.hidden = true;
    this.bar = make('div', { className: 'bar' }, make('div', { className: 'track' }, this.slider, this.marks),
      make('div', { className: 'row' }, this.playButton, button('◀', '1コマ戻る', () => this.step(-1)), button('▶', '1コマ進む', () => this.step(1)), speed, trail, this.clock));
    this.root.append(this.bar);
    this.keys = event => {
      if (event.altKey || event.ctrlKey || event.metaKey || event.composedPath()[0]?.matches?.('select,input,textarea')) return;
      const run = { ' ': () => this.toggle(), ArrowLeft: () => this.step(-1), ArrowRight: () => this.step(1), 1: () => this.view('front'), 2: () => this.view('left'), 3: () => this.view('right'), 4: () => this.view('back'), 5: () => this.view('top') }[event.key];
      if (!run || event.key === ' ' && event.composedPath()[0]?.matches?.('button')) return;
      event.preventDefault();
      run();
    };
    this.element.addEventListener('keydown', this.keys);
    // A tap chooses a joint; a drag turns the view.
    let start;
    this.canvas.addEventListener('pointerdown', event => { start = [event.clientX, event.clientY, performance.now()]; });
    this.canvas.addEventListener('pointerup', event => {
      if (start && Math.hypot(event.clientX - start[0], event.clientY - start[1]) < 6 && performance.now() - start[2] < 450) this.pick(event);
    });
  }

  /** Tells the camera how much of the picture the controls cover. */
  measure() {
    const height = this.canvas.clientHeight || 1;
    this.camera.covered = { top: Math.min((this.group.offsetTop + this.group.offsetHeight + 4) / height, 0.4), bottom: Math.min((this.legend.offsetHeight + 8) / height, 0.2) };
    this.wake();
  }

  /** Shows a motion from parseCompact or parseMotion. */
  show(motion, { autoplay = !this.calm } = {}) {
    if (!this.renderer) return;
    this.ready = prepare(motion);
    this.camera.room = this.ready.room;
    this.time = 0;
    this.selected = -1;
    this.slider.max = motion.frames - 1;
    this.view('front', true, 0.55);
    this.markView(null);
    this.setMarks([]);
    if (autoplay) this.play(); else this.pause();
  }
  get motion() { return this.ready?.motion; }
  get frame() { return this.ready ? Math.round(this.time * this.motion.frameRate) : 0; }

  play() { if (!this.ready) return; this.playing = true; this.before = null; this.label('停止'); this.wake(); }
  pause() { this.playing = false; this.label('再生'); this.wake(); }
  toggle() { if (this.playing) this.pause(); else this.play(); }
  label(text) { if (this.playButton) { this.playButton.textContent = text; this.playButton.setAttribute('aria-label', text); } }
  step(n) { this.pause(); this.seek(this.frame + n); }
  seek(frame) {
    if (!this.ready) return;
    this.time = Math.min(Math.max(frame, 0), this.motion.frames - 1) / this.motion.frameRate;
    this.wake();
  }

  /** Turns the camera relative to where the figure faces right now. */
  view(name, instant = this.calm, turn = 0) {
    if (!this.ready) return;
    const [, , azimuth, height] = VIEWS.find(row => row[0] === name), { joints } = sampleAt(this.ready, this.time);
    this.camera.goTo({ azimuth: facingOf(joints[J.leftHip], joints[J.rightHip]) + azimuth + turn, height }, instant);
    this.markView(name);
    this.wake();
  }
  markView(name) { this.views?.forEach(b => b.setAttribute('aria-pressed', String(b.dataset.view === name))); }

  /** Small ticks on the time line, for example one per note. */
  setMarks(frames) {
    if (!this.ready) return;
    this.marks.replaceChildren(...frames.map(f => Object.assign(make('i'), { style: `left:${f / (this.motion.frames - 1) * 100}%` })));
  }

  select(joint) {
    this.selected = joint;
    this.wake();
  }
  project(point, matrix) {
    const v = [0, 1, 2, 3].map(r => matrix[r] * point[0] + matrix[4 + r] * point[1] + matrix[8 + r] * point[2] + matrix[12 + r]);
    return v[3] > 0 ? [(v[0] / v[3] + 1) / 2 * this.canvas.clientWidth, (1 - v[1] / v[3]) / 2 * this.canvas.clientHeight] : null;
  }
  pick(event) {
    if (!this.ready) return;
    const box = this.canvas.getBoundingClientRect(), x = event.clientX - box.left, y = event.clientY - box.top;
    const { matrix } = this.camera.matrices(box.width / box.height), { joints, known } = sampleAt(this.ready, this.time);
    let best = -1, near = 34;
    joints.forEach((p, j) => {
      const q = known[j] && this.project(p, matrix);
      const d = q ? Math.hypot(q[0] - x, q[1] - y) : Infinity;
      if (d < near) { near = d; best = j; }
    });
    this.select(best);
    this.dispatchEvent(new CustomEvent('joint', { detail: { joint: best } }));
  }

  wake() {
    if (!this.renderer || this.request || this.stopped) return;
    this.request = requestAnimationFrame(now => { this.request = 0; this.draw(now); });
  }
  draw(now) {
    if (!this.ready || this.stopped) return;
    const { motion } = this.ready, end = motion.duration;
    if (this.playing) {
      this.time += (this.before === null ? 0 : Math.min((now - this.before) / 1000, 0.1)) * this.speed;
      this.before = now;
      // Hold the last pose for a moment, so that the end is not missed.
      if (this.time > end + 0.6) this.time = 0;
    }
    const turning = this.camera.step(now), shown = sampleAt(this.ready, Math.min(this.time, end));
    poseBones(shown.joints, this.pose);
    BONE_JOINTS.forEach((rows, i) => { this.support[i] = Math.min(...rows.map(j => shown.known[j])) / 2; });
    this.camera.centre = shown.centre;
    this.renderer.draw({ camera: this.camera, pose: this.pose, known: this.support, centre: shown.centre, colours: COLOURS, trails: this.trails ? this.trailsAt(Math.min(this.time, end)) : [] });
    this.slider.value = shown.frame;
    this.slider.setAttribute('aria-valuetext', `${(shown.frame / motion.frameRate).toFixed(2)}秒`);
    this.clock.children[0].textContent = Math.min(this.time, end).toFixed(2);
    this.clock.children[1].textContent = ` / ${end.toFixed(2)}`;
    this.placeSpot(shown);
    if (shown.frame !== this.told) { this.told = shown.frame; this.dispatchEvent(new CustomEvent('time', { detail: { frame: shown.frame } })); }
    if (this.playing || turning) this.wake();
  }
  trailsAt(time) {
    const { motion } = this.ready, steps = 56, length = 0.55;
    return TRAILS.map(([joint, tint]) => ({ tint, points: Array.from({ length: steps }, (_, i) => {
      const t = time - length * (1 - i / (steps - 1));
      if (t < 0) return null;
      const s = sampleAt(this.ready, t);
      return s.known[joint] && motion ? s.joints[joint] : null;
    }) }));
  }
  placeSpot({ joints, known }) {
    const j = this.selected, point = j >= 0 && known[j] ? this.project(joints[j], this.camera.matrices(this.canvas.clientWidth / this.canvas.clientHeight).matrix) : null;
    this.spot.hidden = !point;
    if (!point) return;
    this.spot.style.transform = `translate(${point[0]}px,${point[1]}px)`;
    this.spot.firstChild.textContent = JOINT_LABELS[j];
  }

  dispose() {
    this.stopped = true;
    cancelAnimationFrame(this.request);
    this.observer?.disconnect();
    this.camera?.dispose();
    this.element.removeEventListener('keydown', this.keys);
    this.renderer?.dispose();
    this.root.replaceChildren();
  }
}
