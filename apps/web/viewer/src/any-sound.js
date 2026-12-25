/**
 * Loud signals for somebody who stands three metres away and cannot see the
 * screen. They need no language: a high tone while everything can be seen, a
 * low double tone while something is cut off, a long one at the start and three
 * rising ones at the end.
 */

/** Tones as [seconds after now, hertz, seconds]. */
const SIGNALS = {
  good: [[0, 1320, 0.09]],
  bad: [[0, 330, 0.1], [0.16, 330, 0.1]],
  start: [[0, 1760, 0.6]],
  end: [[0, 1046, 0.16], [0.2, 1318, 0.16], [0.4, 1760, 0.5]],
};

export class Sound {
  /** Has to be called by a tap: browsers keep a page silent until somebody touches it. */
  open() {
    const Context = globalThis.AudioContext ?? globalThis.webkitAudioContext;
    if (!Context) return;
    // Otherwise the switch at the side of an iPhone silences the signals.
    try { if (navigator.audioSession) navigator.audioSession.type = 'playback'; } catch { /* they stay as loud as the phone allows */ }
    this.context ??= new Context();
    void this.context.resume?.().catch(() => {});
  }
  play(name) {
    const { context } = this;
    if (!context || context.state === 'closed') return;
    for (const [after, pitch, long] of SIGNALS[name]) {
      const tone = context.createOscillator(), loud = context.createGain(), at = context.currentTime + after;
      // A square wave has the overtones that small loudspeakers can play.
      tone.type = 'square';
      tone.frequency.value = pitch;
      loud.gain.setValueAtTime(0.0001, at);
      loud.gain.exponentialRampToValueAtTime(0.8, at + 0.01);
      loud.gain.setValueAtTime(0.8, at + long - 0.03);
      loud.gain.exponentialRampToValueAtTime(0.0001, at + long);
      tone.connect(loud).connect(context.destination);
      tone.start(at);
      tone.stop(at + long);
    }
  }
  close() {
    void this.context?.close?.().catch(() => {});
    this.context = null;
  }
}
