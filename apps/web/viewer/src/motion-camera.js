import { add, cross, scale, sub, unit } from './motion-body.js';

const LOWEST = -0.02, HIGHEST = Math.PI / 2 - 0.03, NEAREST = 0.2, FARTHEST = 4;
const clamp = (v, a, b) => Math.min(Math.max(v, a), b);

/**
 * Orbit around the figure: one finger or the mouse turns, two fingers or the
 * wheel zoom, two fingers or shift+drag move. azimuth 0 looks from +x. Unless the
 * figure is captive, a plain wheel is left to the page around it, which scrolls;
 * then zooming takes Ctrl or Cmd.
 */
export class OrbitCamera {
  constructor(element, onChange, captive = false) {
    this.element = element;
    this.onChange = onChange;
    this.captive = captive;
    this.azimuth = 0.6;
    this.height = 0.22;
    /** 1 shows everything the movement reaches; smaller is closer. */
    this.zoomed = 1;
    this.shift = [0, 0, 0];
    this.centre = [0, 0, 0.85];
    /** Metres the movement reaches from the centre, up or down and sideways. */
    this.room = { upright: 1.05, across: 0.7 };
    /** Parts of the picture's height that controls cover. */
    this.covered = { top: 0, bottom: 0 };
    this.fov = 0.62;
    this.glide = null;
    this.pointers = new Map();
    this.abort = new AbortController();
    const on = (type, handler, options = {}) => element.addEventListener(type, handler, { signal: this.abort.signal, ...options });
    on('pointerdown', event => this.down(event));
    on('pointermove', event => this.move(event));
    for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) on(type, event => { this.pointers.delete(event.pointerId); });
    on('wheel', event => {
      if (!captive && !event.ctrlKey && !event.metaKey) return;
      event.preventDefault();
      // A pinch on a touchpad arrives as Ctrl and a wheel with small steps.
      this.zoom(Math.exp(clamp(event.deltaY, -120, 120) * (event.ctrlKey && Math.abs(event.deltaY) < 30 ? 0.01 : 0.0016)));
    }, { passive: false });
    on('contextmenu', event => event.preventDefault());
  }
  down(event) {
    this.element.setPointerCapture(event.pointerId);
    // A finger that starts upwards or downwards may be about to scroll the page.
    this.undecided = !this.captive && event.pointerType === 'touch' && !this.pointers.size;
    this.pointers.set(event.pointerId, [event.clientX, event.clientY]);
    this.glide = null;
  }
  move(event) {
    const before = this.pointers.get(event.pointerId);
    if (!before) return;
    const now = [event.clientX, event.clientY], size = Math.max(this.element.clientHeight, 200);
    if (this.undecided && Math.abs(now[0] - before[0]) < 8) return;
    this.undecided = false;
    if (this.pointers.size === 1) {
      const dx = (now[0] - before[0]) / size, dy = (now[1] - before[1]) / size;
      if (event.shiftKey || event.buttons === 2) this.slide(-dx, dy);
      else this.turn(-dx * 4.2, dy * 3.2);
    } else {
      const other = [...this.pointers].find(([id]) => id !== event.pointerId)[1];
      const a = Math.hypot(before[0] - other[0], before[1] - other[1]), b = Math.hypot(now[0] - other[0], now[1] - other[1]);
      if (a > 8 && b > 8) this.zoom(a / b);
      this.slide(-(now[0] - before[0]) / size / 2, (now[1] - before[1]) / size / 2);
    }
    this.pointers.set(event.pointerId, now);
  }
  turn(azimuth, height) {
    this.azimuth += azimuth;
    this.height = clamp(this.height + height, LOWEST, HIGHEST);
    this.onChange();
  }
  zoom(factor) {
    this.zoomed = clamp(this.zoomed * factor, NEAREST, FARTHEST);
    this.onChange();
  }
  slide(x, y) {
    const { right, up } = this.axes(), reach = this.distance(1) * this.fov * 1.1;
    this.shift = add(this.shift, add(scale(right, x * reach), scale(up, y * reach)));
    const n = Math.hypot(...this.shift);
    if (n > 3) this.shift = scale(this.shift, 3 / n);
    this.onChange();
  }
  /** Moves to a view over half a second, or at once when motion is unwanted. */
  goTo({ azimuth, height, zoomed = this.zoomed, shift = [0, 0, 0] }, instant) {
    const turn = ((azimuth - this.azimuth + Math.PI) % (2 * Math.PI) + 2 * Math.PI) % (2 * Math.PI) - Math.PI;
    const from = [this.azimuth, this.height, this.zoomed, ...this.shift], to = [this.azimuth + turn, height, zoomed, ...shift];
    this.glide = { from, to, start: null, time: instant ? 0 : 450 };
    // At once means before the next picture is drawn, whoever draws it.
    if (instant) this.step(0);
    this.onChange();
  }
  /** Advances a running transition; true while it runs. */
  step(now) {
    const g = this.glide;
    if (!g) return false;
    g.start ??= now;
    const t = g.time ? clamp((now - g.start) / g.time, 0, 1) : 1, e = t * t * (3 - 2 * t), v = g.from.map((a, i) => a + (g.to[i] - a) * e);
    [this.azimuth, this.height, this.zoomed] = v;
    this.shift = v.slice(3);
    if (t === 1) this.glide = null;
    return true;
  }
  axes() {
    const c = Math.cos(this.height), back = [c * Math.cos(this.azimuth), c * Math.sin(this.azimuth), Math.sin(this.height)];
    const right = unit(cross([0, 0, 1], back)), up = cross(back, right);
    return { back, right, up };
  }
  /** Metres from the eye to the centre that fit the movement into the picture. */
  distance(aspect) {
    const tan = Math.tan(this.fov / 2), { upright, across } = this.room, { top, bottom } = this.covered;
    return (Math.max(upright / (tan * Math.max(1 - top - bottom, 0.3)), across / (tan * aspect)) + across * 0.5) * this.zoomed;
  }
  /** Column-major view-projection matrix and the eye position. */
  matrices(aspect) {
    const { back, right, up } = this.axes(), target = add(this.centre, this.shift);
    const eye = add(target, scale(back, this.distance(aspect)));
    eye[2] = Math.max(eye[2], 0.05);
    const f = 1 / Math.tan(this.fov / 2), near = 0.05, far = 60, depth = 1 / (near - far);
    const view = [right, up, back].map(axis => [...axis, -(axis[0] * eye[0] + axis[1] * eye[1] + axis[2] * eye[2])]);
    // The centre goes to the middle of the part that no control covers.
    const lift = this.covered.bottom - this.covered.top;
    const rows = [view[0].map(v => v * f / aspect), view[1].map((v, i) => v * f - view[2][i] * lift), view[2].map((v, i) => v * (near + far) * depth + (i === 3 ? 2 * near * far * depth : 0)), view[2].map(v => -v)];
    const m = new Float32Array(16);
    for (let row = 0; row < 4; row++) for (let column = 0; column < 4; column++) m[column * 4 + row] = rows[row][column];
    return { matrix: m, eye };
  }
  dispose() { this.abort.abort(); }
}

/** Azimuth from which the figure is seen from the front. */
export function facingOf(pelvisLeft, pelvisRight) {
  const across = sub(pelvisLeft, pelvisRight), ahead = cross(across, [0, 0, 1]);
  return Math.atan2(ahead[1], ahead[0]);
}
