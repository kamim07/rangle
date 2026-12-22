import { JOINT as J, MEASURED } from './motion-codec.js';
import { BONES, poseBones, supportOf } from './motion-body.js';
import { facingOf, OrbitCamera } from './motion-camera.js';
import { canDraw, FigureRenderer } from './motion-gl.js';
import { Playback } from './motion-playback.js';
import { everSeen, pickJoint, prepare, sampleAt, trailAt } from './motion-pose.js';

export { prepare, sampleAt };
export const COLOURS = { base: '#e9e2d8', left: '#6cbfe6', right: '#f39a4e' };
export const JOINT_LABELS = ['頭', '顔の向き', '左肩', '右肩', '左ひじ', '右ひじ', '左手首', '右手首', '左手', '右手', '左股関節', '右股関節',
  '左ひざ', '右ひざ', '左足首', '右足首', '左かかと', '右かかと', '左つま先', '右つま先'];
const SPEEDS = [[1, '標準'], [0.5, '1/2'], [0.25, '1/4'], [0.1, '1/10']];
const VIEWS = [['front', '正面', 0, 0.12], ['left', '左', Math.PI / 2, 0.12], ['right', '右', -Math.PI / 2, 0.12], ['back', '背面', Math.PI, 0.12], ['top', '真上', 0, 1.5]];
// Some detectors report no hands; then the wrists leave the trail.
const TRAILS = [[J.leftHand, COLOURS.left, J.leftWrist], [J.rightHand, COLOURS.right, J.rightWrist], [J.leftAnkle, COLOURS.left], [J.rightAnkle, COLOURS.right]];
const BLIND = 'この端末では立体表示を使えません。ブラウザを更新するか、別の端末で開いてください。', LOST = '図を表示できなくなりました。';

const STYLE = `
:host{display:block;position:relative;contain:layout;height:min(480px,90vh);min-height:220px;min-width:max(90px,min(200px,20%));max-width:100%;overflow:hidden;color:#f0f2ed;background:#101010;font:14px/1.5 system-ui,sans-serif}
*{box-sizing:border-box}.all{position:absolute;inset:0;container-type:size;display:grid;grid-template:minmax(0,1fr) auto/minmax(0,1fr)}
.stage{position:relative}.width{display:block;width:480px;max-width:100%;height:0;visibility:hidden}.pane,.pane canvas{position:absolute;inset:0;width:100%;height:100%}.pane{cursor:grab}.pane:active{cursor:grabbing}
button,select{font:inherit;color:inherit;background:#25201d;border:1px solid #7a716a;border-radius:8px;min-height:40px;padding:6px 12px;cursor:pointer;white-space:nowrap}
button[aria-pressed=true]{background:#ff6500;border-color:#ff6500;color:#101010}:is(button,select,input,canvas):focus-visible{outline:2px solid #ff6500;outline-offset:2px}canvas:focus-visible{outline-offset:-3px}
.views{position:absolute;top:10px;left:10px;right:10px;display:flex;gap:6px;flex-wrap:wrap;pointer-events:none}.views button{pointer-events:auto}.views button[aria-pressed=false]{background:#25201dcc}
.key{position:absolute;left:12px;bottom:8px;margin:0;font-size:12px;color:#c7c0ba;display:flex;gap:12px;flex-wrap:wrap;pointer-events:none}
.key i{display:inline-block;width:10px;height:10px;border-radius:3px;margin-right:5px;vertical-align:-1px}
.bar{padding:6px 12px 10px;display:grid;grid-template-columns:minmax(0,1fr);gap:4px;background:#181513;border-top:1px solid #2c2622}
.row{display:flex;flex-wrap:wrap;gap:8px;align-items:center}.clock{margin-left:auto;font-variant-numeric:tabular-nums;white-space:nowrap}
.track{position:relative}input{width:100%;height:24px;margin:0;accent-color:#ff6500;display:block}
.marks{position:absolute;inset:0 8px;pointer-events:none}.marks i{position:absolute;top:-3px;width:3px;height:8px;margin-left:-1px;border-radius:2px;background:#6cbfe6}
.spot{position:absolute;left:0;top:0;width:26px;height:26px;margin:-13px 0 0 -13px;border:2px solid #ff6500;border-radius:50%;pointer-events:none;box-shadow:0 0 0 2px #1018}
.spot span{position:absolute;left:28px;top:0;white-space:nowrap;background:#101010d9;padding:1px 7px;border-radius:6px;font-size:12px}.spot.west span{left:auto;right:28px}
.sorry{position:absolute;inset:0;display:grid;place-content:center;justify-items:center;gap:10px;padding:16px;text-align:center;margin:0;animation:late .5s step-end}@keyframes late{from{visibility:hidden}}
[hidden],:host([hidden]){display:none!important}.empty :is(.bar,.views,.key,.pane,.spot),.lost :is(.pane,.spot){visibility:hidden}
@container (max-width:430px){button,select{padding:6px 8px}.row{gap:6px}}
@container (max-width:370px){.total{display:none}}
@container (max-height:300px){.views,.key,.row>:not(:first-child,.clock){display:none}.bar{grid-template-columns:auto minmax(0,1fr) auto;gap:10px;align-items:center;padding:4px 12px}.row{display:contents}.row>:first-child{order:-1}}
@media (forced-colors:active){.key i,.marks i,.spot,button[aria-pressed=true]{forced-color-adjust:none}button[aria-pressed=true]{background:Highlight;color:HighlightText;border-color:Highlight}}`;

const make = (tag, properties = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), properties);
  node.append(...children);
  return node;
};

/**
 * One figure with playback controls. Emits "time" (detail.frame) while playing,
 * "joint" (detail.joint) when a joint of the figure is chosen and "error" when this
 * device turns out to be unable to draw.
 *
 * A captive figure takes every drag and the wheel for itself. Otherwise the wheel
 * and vertical swipes scroll the page around it, and horizontal drags turn it.
 */
export class MotionPlayer extends Playback {
  constructor(element, { compactControls = false, captive = false } = {}) {
    super();
    this.element = element;
    this.root = element.shadowRoot ?? element.attachShadow({ mode: 'open' });
    this.captive = captive;
    this.trails = !compactControls;
    this.calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
    this.selected = -1;
    this.reason = '';
    this.pose = new Float32Array(BONES.length * 12);
    this.support = new Float32Array(BONES.length);
    this.abort = new AbortController();
    this.renderer = new FigureRenderer(() => { this.explain(); this.changed(); });
    this.build(compactControls);
    this.camera = new OrbitCamera(this.pane, () => { this.markView(null); this.changed(); }, captive);
    document.addEventListener('visibilitychange', () => { this.before = null; }, { signal: this.abort.signal });
    const box = element.getBoundingClientRect();
    this.visible = box.width > 0 && box.bottom > 0 && box.top < innerHeight;
    this.attend(this.visible);
    const look = (margin, act) => { const o = new IntersectionObserver(rows => act(rows.pop().isIntersecting), { rootMargin: margin }); o.observe(element); return o; };
    this.observers = [new ResizeObserver(() => this.measure()), look('100%', near => this.attend(near)), look('0px', seen => { this.visible = seen; this.before = null; this.changed(); })];
    this.observers[0].observe(this.pane);
    this.measure();
  }

  build(compact) {
    const button = (text, label, run) => { const b = make('button', { type: 'button', textContent: text, title: label }); b.setAttribute('aria-label', label); b.addEventListener('click', run); return b; };
    this.pane = make('div', { className: 'pane' });
    this.pane.style.touchAction = this.captive ? 'none' : 'pan-y';
    this.renew();
    this.views = VIEWS.map(([name, text]) => { const b = button(text, `${text}から見る`, () => this.view(name)); b.dataset.view = name; b.setAttribute('aria-pressed', 'false'); return b; });
    const group = this.group = make('div', { className: 'views' }, ...this.views);
    group.setAttribute('role', 'group');
    group.setAttribute('aria-label', '見る角度');
    const swatch = (colour, text) => make('span', {}, Object.assign(make('i'), { style: `background:${colour}` }), text);
    const guess = 'repeating-linear-gradient(135deg,#e9e2d8 0 2px,#101010 2px 4px)';
    this.spot = make('div', { className: 'spot', hidden: true }, make('span'));
    this.legend = make('p', { className: 'key' }, swatch(COLOURS.left, '左'), swatch(COLOURS.right, '右'), swatch(guess, '推定'));
    this.again = button('もう一度表示する', 'もう一度表示する', () => { this.attend(false); this.attend(true); });
    this.sorry = make('div', { className: 'sorry' }, make('span'), this.again);
    this.playButton = button('再生', '再生', () => this.toggle());
    this.slider = make('input', { type: 'range', min: 0, max: 1, step: 1, value: 0 });
    this.slider.setAttribute('aria-label', '時刻');
    this.slider.addEventListener('input', () => { this.pause(); this.seek(Number(this.slider.value)); });
    this.marks = make('div', { className: 'marks' });
    // No live region: it changes with every picture. The slider tells the time to screen readers.
    this.clock = make('div', { className: 'clock' }, make('span'), make('span', { className: 'total' }), '秒');
    const speed = make('select', { title: '速さ' }, ...SPEEDS.map(([value, text]) => make('option', { value, textContent: text })));
    speed.setAttribute('aria-label', '速さ');
    speed.addEventListener('change', () => { this.speed = Number(speed.value); });
    const trail = button('軌跡', '手足の軌跡を表示', () => { this.trails = !this.trails; trail.setAttribute('aria-pressed', String(this.trails)); this.changed(); });
    trail.setAttribute('aria-pressed', String(this.trails));
    trail.hidden = compact;
    this.all = make('div', { className: 'all empty' }, this.stage = make('div', { className: 'stage' }, this.pane, group, this.legend, this.spot),
      make('div', { className: 'bar' }, make('div', { className: 'track' }, this.slider, this.marks),
        make('div', { className: 'row' }, this.playButton, button('◀', '1コマ戻る', () => this.step(-1)), button('▶', '1コマ進む', () => this.step(1)), speed, trail, this.clock)));
    // Rows, centred columns, tables and dialogs of a host page ask how wide the element wants to be. Everything in it
    // fills the space there is and has no answer, so it would be 0 px wide. This canvas answers like a picture:
    // 480 px, and less where there is less. It takes no context.
    this.root.replaceChildren(this.all, make('canvas', { className: 'width' }));
    try {
      const sheet = new CSSStyleSheet();
      sheet.replaceSync(STYLE);
      this.root.adoptedStyleSheets = [sheet];
    } catch { this.root.append(make('style', { textContent: STYLE })); }   // Safari before 16.4
    this.element.addEventListener('keydown', event => this.key(event), { signal: this.abort.signal });
    // A tap chooses a joint; a drag turns the view.
    let start;
    this.pane.addEventListener('pointerdown', event => { start = [event.clientX, event.clientY, performance.now()]; });
    this.pane.addEventListener('pointerup', event => {
      if (start && Math.hypot(event.clientX - start[0], event.clientY - start[1]) < 6 && performance.now() - start[2] < 450) this.pick(event);
    });
  }

  key(event) {
    const from = event.composedPath()[0], figure = from === this.canvas;
    if (event.altKey || event.ctrlKey || event.metaKey || from?.matches?.('select,input,textarea') || event.key === ' ' && from?.matches?.('button')) return;
    const run = { ' ': () => this.toggle(), ArrowLeft: () => this.step(-1), ArrowRight: () => this.step(1),
      ShiftArrowLeft: () => this.camera.turn(0.15, 0), ShiftArrowRight: () => this.camera.turn(-0.15, 0),
      // Elsewhere these scroll the page.
      ArrowUp: figure && (() => this.camera.turn(0, 0.1)), ArrowDown: figure && (() => this.camera.turn(0, -0.1)),
      Home: figure && (() => this.step(-Infinity)), End: figure && (() => this.step(Infinity)),
      '+': () => this.camera.zoom(0.85), '-': () => this.camera.zoom(1 / 0.85),
      1: () => this.view('front'), 2: () => this.view('left'), 3: () => this.view('right'), 4: () => this.view('back'), 5: () => this.view('top') }[(event.shiftKey && event.key.length > 1 ? 'Shift' : '') + event.key];
    if (!run || !this.ready) return;
    event.preventDefault();
    run();
  }

  /** A canvas gets only one context in its life, so every new context needs a new one. */
  renew() {
    const focused = this.canvas && this.root.activeElement === this.canvas;
    this.canvas = make('canvas', { tabIndex: 0 });
    this.drawn = false;
    this.canvas.setAttribute('role', 'img');
    this.canvas.setAttribute('aria-label', `動きを表す人形。ドラッグ、または上下とShift+左右の矢印キーで向き、${this.captive ? '' : 'Ctrl+'}ホイールまたは+と-のキーで大きさ、左右の矢印キーで時刻を変えます`);
    this.pane.replaceChildren(this.canvas);
    if (focused) this.canvas.focus({ preventScroll: true });
  }
  /** Browsers allow only a few graphics contexts, so a figure far outside the screen has none. */
  attend(near) {
    if (this.blind || near === !!this.renderer.gl) return;
    if (!near) { this.renderer.close(); this.renew(); } else {
      try { this.renderer.open(this.canvas); } catch ({ message }) {
        this.giveUp();
        if (this.ready) this.dispatchEvent(new CustomEvent('error', { detail: { message } }));
      }
    }
    this.explain();
    this.changed();
  }
  giveUp() {
    this.renderer.close();
    this.blind = true;
    this.pause();
  }
  /** Says in words why there is no figure to see. */
  explain() {
    const { gone } = this.renderer, text = this.blind ? BLIND : !this.ready ? this.reason : gone ? LOST : '';
    this.all.classList.toggle('empty', !!this.blind || !this.ready);
    this.all.classList.toggle('lost', gone);
    this.sorry.firstChild.textContent = text;
    this.again.hidden = text !== LOST;
    if (text) this.stage.append(this.sorry); else this.sorry.remove();
  }

  /** Tells the camera how much of the picture the controls cover. */
  measure() {
    const height = this.pane.clientHeight || 1;
    this.camera.covered = { top: Math.min((this.group.offsetTop + this.group.offsetHeight + 4) / height, 0.4), bottom: Math.min((this.legend.offsetHeight + 8) / height, 0.2) };
    this.changed();
  }

  /** Shows a motion from parseCompact or parseMotion; false when this device cannot draw it. */
  show(motion, { autoplay = !this.calm } = {}) {
    if (!this.blind && !this.renderer.gl && !canDraw()) this.giveUp();
    this.open(motion);
    this.trailing = TRAILS.map(([joint, tint, instead = joint]) => [everSeen(motion, joint) ? joint : instead, tint]);
    this.camera.room = this.ready.room;
    this.selected = this.told = -1;
    this.slider.max = motion.frames - 1;
    this.setMarks([]);
    this.view('front', true, 0.55);
    this.markView(null);
    if (autoplay && !this.blind) this.play(); else this.pause();
    // A canvas that was drawn on still holds the movement before. That would come into view for a moment if the
    // new one waited for its turn, above all outside the screen, where nothing is drawn.
    this.paint(this.drawn);
    this.explain();
    return !this.blind;
  }
  /** Takes the movement away. A sentence can say why there is none. */
  clear(reason = '') {
    this.pause();
    this.open(null);
    this.reason = reason;
    this.explain();
  }

  /** Turns the camera relative to where the figure faces right now. */
  view(name, instant = this.calm, turn = 0) {
    const row = VIEWS.find(row => row[0] === name);
    if (!this.ready || !row) return;
    const { joints } = sampleAt(this.ready, this.time);
    this.camera.goTo({ azimuth: facingOf(joints[J.leftHip], joints[J.rightHip]) + row[2] + turn, height: row[3] }, instant);
    this.markView(name);
    this.changed();
  }
  markView(name) { this.views.forEach(b => b.setAttribute('aria-pressed', String(b.dataset.view === name))); }

  /** Small ticks on the time line, for example one per note. */
  setMarks(frames) {
    const last = this.ready ? this.motion.frames - 1 : 1;
    this.marks.replaceChildren(...frames.map(f => Object.assign(make('i'), { style: `left:${Math.min(f / last, 1) * 100}%` })));
  }

  select(joint) {
    this.selected = joint;
    this.changed();
  }
  /** Pixels in the picture and metres from the eye, or null for what lies behind it. */
  project(point, matrix) {
    const v = [0, 1, 2, 3].map(r => matrix[r] * point[0] + matrix[4 + r] * point[1] + matrix[8 + r] * point[2] + matrix[12 + r]);
    return v[3] > 0 ? [(v[0] / v[3] + 1) / 2 * this.canvas.clientWidth, (1 - v[1] / v[3]) / 2 * this.canvas.clientHeight, v[3]] : null;
  }
  spots() {
    const { matrix } = this.camera.matrices(this.canvas.clientWidth / this.canvas.clientHeight), { joints, known } = sampleAt(this.ready, this.time);
    return Array.from(known, (state, j) => state ? this.project(joints[j], matrix) : null);
  }
  pick(event) {
    if (!this.ready) return;
    const box = this.canvas.getBoundingClientRect(), joint = pickJoint(this.spots(), event.clientX - box.left, event.clientY - box.top);
    this.select(joint);
    this.dispatchEvent(new CustomEvent('joint', { detail: { joint } }));
  }

  changed() {
    const text = this.playing ? '停止' : '再生';
    if (this.playButton.textContent !== text) { this.playButton.textContent = this.playButton.title = text; this.playButton.setAttribute('aria-label', text); }
    if (!this.request && !this.stopped) this.request = requestAnimationFrame(now => { this.request = 0; this.draw(now); });
  }
  draw(now) {
    if (!this.ready || this.stopped) return;
    // What nobody can see stands still, but still says where it is.
    if (this.visible) this.advance(now);
    const turning = this.visible && this.camera.step(now), { frame } = this.paint(this.visible);
    if (frame !== this.told) { this.told = frame; this.dispatchEvent(new CustomEvent('time', { detail: { frame } })); }
    if (this.visible && (this.playing || turning)) this.changed();
  }
  /** Puts the present moment on the screen: the figure, the clock and the ring. */
  paint(figure) {
    const { motion, time } = this, shown = sampleAt(this.ready, time);
    this.camera.centre = shown.centre;
    if (figure) {
      this.drawn = true;
      poseBones(shown.joints, this.pose);
      supportOf(shown.known, this.support);
      this.renderer.draw({ camera: this.camera, pose: this.pose, known: this.support, centre: shown.centre, colours: COLOURS, trails: this.trails ? this.trailsAt(time) : [] });
    }
    this.slider.value = shown.frame;
    this.slider.setAttribute('aria-valuetext', `${(shown.frame / motion.frameRate).toFixed(2)}秒`);
    this.clock.children[0].textContent = Math.min(time, motion.duration).toFixed(2);
    this.clock.children[1].textContent = ` / ${motion.duration.toFixed(2)}`;
    const at = this.selected >= 0 && this.spots()[this.selected];
    this.spot.hidden = !at;
    if (at) {
      this.spot.style.transform = `translate(${at[0]}px,${at[1]}px)`;
      this.spot.classList.toggle('west', at[0] > this.canvas.clientWidth - 140);
      this.spot.firstChild.textContent = `${JOINT_LABELS[this.selected]}${shown.known[this.selected] === MEASURED ? '' : '（推定）'}`;
    }
    return shown;
  }
  trailsAt(time) { return this.trailing.map(([joint, tint]) => ({ tint, points: trailAt(this.ready, joint, Math.min(time, this.motion.duration)) })); }

  dispose() {
    this.stopped = true;
    cancelAnimationFrame(this.request);
    this.observers.forEach(observer => observer.disconnect());
    this.abort.abort();
    this.camera.dispose();
    this.renderer.close();
    this.root.replaceChildren();
  }
}
