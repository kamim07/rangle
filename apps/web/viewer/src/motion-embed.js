import { MAX_COMPACT_BYTES, parseCompact } from './motion-codec.js';
import { MotionPlayer } from './motion-player.js';

/**
 * <rangle-motion src="movement.rgm"></rangle-motion>
 *
 * The replay as one element for any site. It loads nothing but the file it is
 * given, keeps no data and sends none. A page that protects its files can fetch
 * them itself and hand the bytes over: element.load(bytes).
 *
 * Attributes: src, paused, compact. Events: "ready", "time" and "joint" with the
 * details documented in MotionPlayer, and "error".
 */
export class RangleMotionElement extends HTMLElement {
  static observedAttributes = ['src'];
  connectedCallback() {
    if (this.player) return;
    this.player = new MotionPlayer(this, { compactControls: this.hasAttribute('compact') });
    for (const type of ['time', 'joint']) this.player.addEventListener(type, event => this.dispatchEvent(new CustomEvent(type, { detail: event.detail, bubbles: true })));
    if (this.waiting) this.load(this.waiting); else if (this.getAttribute('src')) void this.fetch(this.getAttribute('src'));
  }
  disconnectedCallback() {
    this.abort?.abort();
    this.player?.dispose();
    this.player = null;
  }
  attributeChangedCallback(name, before, now) { if (this.player && now && now !== before) void this.fetch(now); }

  async fetch(source) {
    this.abort?.abort();
    const { signal } = this.abort = new AbortController();
    try {
      const response = await fetch(source, { signal, credentials: 'same-origin' });
      if (!response.ok) throw new Error(`the file answered ${response.status}`);
      if (Number(response.headers.get('Content-Length')) > MAX_COMPACT_BYTES) throw new Error('the file is too large');
      this.load(new Uint8Array(await response.arrayBuffer()));
    } catch (error) { if (!signal.aborted) this.fail(error); }
  }
  /** Shows the bytes of a compact motion file; false when they are not one. */
  load(bytes) {
    if (!this.player) { this.waiting = bytes; return true; }
    try {
      const motion = parseCompact(bytes);
      this.player.show(motion, this.hasAttribute('paused') ? { autoplay: false } : {});
      this.dispatchEvent(new CustomEvent('ready', { detail: { seconds: motion.duration, bytes: bytes.length, errorMm: motion.errorMm, standardBody: motion.standard }, bubbles: true }));
      return true;
    } catch (error) { this.fail(error); return false; }
  }
  fail(error) { this.dispatchEvent(new CustomEvent('error', { detail: { message: error.message } })); }
  play() { this.player?.play(); }
  pause() { this.player?.pause(); }
  seek(frame) { this.player?.seek(frame); }
  view(name) { this.player?.view(name); }
}
if (!customElements.get('rangle-motion')) customElements.define('rangle-motion', RangleMotionElement);
