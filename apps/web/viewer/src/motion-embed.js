import { MAX_COMPACT_BYTES, parseCompact } from './motion-codec.js';
import { MotionPlayer, PLAYER_WORDS } from './motion-player.js';

/**
 * <rangle-motion src="movement.rgm"></rangle-motion>
 *
 * The replay as one element for any site. It loads nothing but the file it is
 * given, keeps no data and sends none. A page that protects its files can fetch
 * them itself and hand the bytes over: element.load(bytes).
 *
 * The last request counts, whether it came through src or load, and the element
 * never shows a movement that was not asked for last. It stays as it is when it is
 * moved to another place in the page.
 *
 * It is as wide as the place it stands in. Where the content decides, as in a row or a
 * centred column, it behaves like a picture of 480 px. The style of the page overrides
 * width and height; an aspect-ratio needs height:auto.
 *
 * It speaks Japanese until element.words is given an object with the keys of PLAYER_WORDS.
 *
 * Attributes: src, paused, compact. Events: "ready", "time" and "joint" with the
 * details documented in MotionPlayer, and "error".
 */
export class RangleMotionElement extends HTMLElement {
  static observedAttributes = ['src'];
  /** Tests put something without a screen here. */
  static Player = MotionPlayer;
  spoken = PLAYER_WORDS;

  get words() { return this.spoken; }
  set words(words) {
    this.spoken = { ...PLAYER_WORDS, ...words };
    this.player?.setWords(words);
    if (this.excuse) this.player?.clear(this.spoken[this.excuse]);
  }

  connectedCallback() {
    if (this.player) return;
    this.player = new RangleMotionElement.Player(this, { compactControls: this.hasAttribute('compact'), words: this.spoken });
    for (const type of ['time', 'joint']) this.player.addEventListener(type, event => this.dispatchEvent(new CustomEvent(type, { detail: event.detail, bubbles: true })));
    this.player.addEventListener('error', event => this.fail(event.detail));
    if (this.held) this.show(); else if (this.excuse) this.player.clear(this.spoken[this.excuse]); else void this.fetch(this.getAttribute('src'));
  }
  disconnectedCallback() {
    // An element that is only moved comes back within the same step.
    queueMicrotask(() => {
      if (this.isConnected || !this.player) return;
      this.abort?.abort();
      this.player.dispose();
      this.player = null;
    });
  }
  attributeChangedCallback(name, before, now) { if (now !== this.source) void this.fetch(now); }

  /** Forgets what was asked for before. */
  begin(source = null) {
    this.abort?.abort();
    this.source = source;
    this.held = null;
    this.excuse = '';
  }
  async fetch(source) {
    this.begin(source);
    if (!this.player) return;
    this.player.clear(source ? this.spoken.loading : '');
    if (!source) return;
    const { signal } = this.abort = new AbortController();
    try {
      const response = await fetch(source, { signal, credentials: 'same-origin' });
      if (!response.ok) throw new Error(`the file answered ${response.status}`);
      if (Number(response.headers.get('Content-Length')) > MAX_COMPACT_BYTES) throw new Error('the file is too large');
      const bytes = await response.arrayBuffer();
      if (!signal.aborted) this.take(new Uint8Array(bytes));
    } catch (error) { if (!signal.aborted) this.fail(error, 'unreachable'); }
  }
  /** Shows the bytes of a compact motion file; false when they are not one. */
  load(bytes) {
    this.begin();
    return this.take(bytes);
  }
  take(bytes) {
    try {
      this.held = { motion: parseCompact(bytes), size: bytes.byteLength };
    } catch (error) { this.fail(error, 'unreadable'); return false; }
    if (this.player) this.show();
    return true;
  }
  show() {
    const { motion, size } = this.held;
    if (!this.player.show(motion, this.hasAttribute('paused') ? { autoplay: false } : {})) return this.fail(new Error('WebGL2 is not available'));
    this.dispatchEvent(new CustomEvent('ready', { detail: { seconds: motion.duration, bytes: size, errorMm: motion.errorMm, standardBody: motion.standard }, bubbles: true }));
  }
  /** After a failure there is only a sentence to see; excuse is its key. Asking for the same src again tries again. */
  fail({ message }, excuse) {
    if (excuse) {
      this.begin();
      this.excuse = excuse;
      this.player?.clear(this.spoken[excuse]);
    }
    this.dispatchEvent(new CustomEvent('error', { detail: { message } }));
  }
  play() { this.player?.play(); }
  pause() { this.player?.pause(); }
  seek(frame) { this.player?.seek(frame); }
  view(name) { this.player?.view(name); }
}
if (!customElements.get('rangle-motion')) customElements.define('rangle-motion', RangleMotionElement);
