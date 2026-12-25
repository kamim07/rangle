/**
 * The rules of a personal link, without the page around them: how to read the
 * address, until when the link works, what a note may contain and when to ask the
 * server again. Nothing here is stored.
 */

const MINUTE = 60_000, DAY = 86_400_000;
/** Whom a personal link can be for. */
export const ROLES = { athlete: '選手', guardian: '保護者', coach: '指導者', manager: '責任者' };
/** Letters of a token and of a movement inside a link. A whole token has 43 of them. */
const DATA = /^([vm])=([A-Za-z0-9_-]+)(.*)$/s, TOKEN = 43;

/**
 * What the part of the address behind # asks for: a token, a movement that is
 * carried in the link itself, or the sample when there is nothing. Null is a link
 * that was damaged on its way.
 */
export function readLink(hash) {
  let text = hash.replace(/^#/, '');
  if (!text) return { sample: true };
  try { text = decodeURIComponent(text); } catch { return null; }
  const [, kind, data, rest] = DATA.exec(text) ?? [];
  if (kind === 'm') return { carried: data };
  // Messages often end with a full stop or a bracket that is not part of the link.
  if (kind !== 'v' || rest && data.length !== TOKEN) return null;
  return { token: data, whole: data.length === TOKEN };
}

/** The bytes of a movement that is carried in a link. */
export const bytesOf = text => Uint8Array.from(atob(text.replaceAll('-', '+').replaceAll('_', '/')), c => c.charCodeAt(0));

export const dayOf = time => new Date(time).toLocaleDateString('ja-JP', { year: 'numeric', month: 'long', day: 'numeric' });
/**
 * Until when a link can be used, said so that it is true to the end of what is
 * named: the last whole day, or the minute when it ends within two days.
 */
export function usableUntil(end, now = Date.now()) {
  const last = new Date(end);
  if (last - now < 2 * DAY) return `${last.getMonth() + 1}月${last.getDate()}日${last.getHours()}時${last.getMinutes() ? `${last.getMinutes()}分` : ''}`;
  last.setDate(last.getDate() - 1);
  return dayOf(last);
}

/** The server refuses control characters, which come along when a table is pasted. */
export const cleanText = text => text.replace(/[\u0000-\u0009\u000b-\u001f\u007f-\u009f]/g, ' ').trim();

/**
 * Asks again whether the link still works: every minute while somebody looks, at
 * once when somebody comes back, and at the time it is known to end. check does the
 * asking; whatever it throws is no reason to stop.
 */
export class LinkWatch {
  constructor({ check, end, looking, now = Date.now, start = (run, wait) => setTimeout(run, wait), stop = timer => clearTimeout(timer) }) {
    Object.assign(this, { check, end, looking, now, start, stop, asked: -Infinity });
    this.plan();
  }
  /** Sets the next question; to be called when somebody starts or stops looking. */
  plan() {
    this.stop(this.timer);
    if (this.ended) return;
    const end = this.end() + 500, wait = Math.min(this.looking() ? MINUTE : Infinity, this.asked >= end ? Infinity : Math.max(end - this.now(), 0));
    // Longer waits than about 24 days overflow in browsers and would end at once.
    if (wait < Infinity) this.timer = this.start(() => void this.look(), Math.min(wait, 2 ** 31 - 1));
  }
  /** Asks now. A question that comes while another one is open is asked after it. */
  async look() {
    if (this.ended) return;
    if (this.asking) { this.again = true; return; }
    this.asking = true;
    this.asked = this.now();
    this.stop(this.timer);
    try { await this.check(); } catch { /* the next time may work */ }
    this.asking = false;
    if (this.again) { this.again = false; return this.look(); }
    this.plan();
  }
  close() {
    this.ended = true;
    this.stop(this.timer);
  }
}
