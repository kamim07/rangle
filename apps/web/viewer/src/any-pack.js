import { crc32, JOINTS, MAX_COMPACT_BYTES, parseCompact, parseMotion } from './motion-codec.js';
import { bytesOf } from './motion-link.js';

/**
 * What travels between two people who have no server in common: one movement, or
 * the example and the attempt, with marks. All of it is in the part of a link
 * behind "#", which browsers never send, or in a file.
 *
 *   anywhere.html#m=<movement>   one movement, the same as for motion.html
 *   anywhere.html#p=<package>    everything else
 *
 * A package, in bytes:
 *
 *   "RP" 1                 the kind and its version
 *   n, n × (size, bytes)   one or two movements, first the example, then the attempt
 *   m, m × mark            joint (one byte, 255 for the whole body), frame, size, text in UTF-8
 *   CRC-32                 of everything before it, four bytes, the lowest first
 *
 * Numbers are written in groups of seven bits, the lowest first, as in motion/compact.go.
 * A mark belongs to a frame of the last movement. Who wrote a package cannot be
 * known, so whatever is in it is treated as if somebody wanted to do harm.
 */

const HEAD = [0x52, 0x50, 1], WHOLE = 255;
export const MAX_MARKS = 50, MAX_TEXT = 120;
/** Letters from which on many messengers cut a link or refuse to send it. */
export const LONG_LINK = 8000;
const MAX_BYTES = 4 * MAX_COMPACT_BYTES, MAX_LETTERS = Math.ceil(MAX_BYTES * 4 / 3);

export class PackError extends Error {}
const fail = text => { throw new PackError(text); };

/** Text by others: no control characters, nothing that turns the direction of what follows, and not too long. */
export function plain(text) {
  const line = String(text).replace(/[\p{Cc}\p{Zl}\p{Zp}]+/gu, ' ').replace(/[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069\ufeff]/g, '');
  return [...line.trim()].slice(0, MAX_TEXT).join('').trim();
}

/** Either kind of movement file, checked. */
export function parseMovement(bytes) {
  try { return bytes[0] === 0x52 && bytes[1] === 0x41 ? parseMotion(bytes) : parseCompact(bytes); } catch (error) { return fail(error.message); }
}
const checked = movements => movements.map(bytes => ({ bytes, motion: parseMovement(bytes) }));

/** movements is a list of one or two files, marks one of { joint, frame, text }, where joint -1 means the whole body. */
export function encodePack(movements, marks = []) {
  const out = [...HEAD], number = v => { for (; v > 127; v = Math.floor(v / 128)) out.push(v % 128 | 128); out.push(v); };
  const block = bytes => { number(bytes.length); for (const byte of bytes) out.push(byte); };
  number(movements.length);
  movements.forEach(block);
  number(marks.length);
  for (const { joint, frame, text } of marks) {
    out.push(joint < 0 ? WHOLE : joint);
    number(frame);
    block(new TextEncoder().encode(plain(text)));
  }
  const sum = crc32(out);
  for (let k = 0; k < 4; k++) out.push(sum >>> 8 * k & 255);
  return Uint8Array.from(out);
}

export function parsePack(bytes) {
  if (bytes.length > MAX_BYTES || HEAD.some((v, k) => bytes[k] !== v)) fail('not a package of this version');
  const end = bytes.length - 4;
  let at = HEAD.length;
  if (end < at || crc32(bytes.subarray(0, end)) !== (bytes[end] | bytes[end + 1] << 8 | bytes[end + 2] << 16 | bytes[end + 3] << 24) >>> 0) fail('damaged');
  const byte = () => at < end ? bytes[at++] : fail('ends early');
  const number = (most, least = 0) => {
    let value = 0;
    for (let shift = 1; ; shift *= 128) {
      const next = byte();
      value += (next & 127) * shift;
      if (value > most) fail('a number is too large');
      if (next < 128) return value >= least ? value : fail('a number is too small');
    }
  };
  const block = most => { const size = number(most); if (at + size > end) fail('ends early'); return bytes.slice(at, at += size); };
  const movements = checked(Array.from({ length: number(2, 1) }, () => block(MAX_COMPACT_BYTES))), last = movements.at(-1).motion;
  const marks = Array.from({ length: number(MAX_MARKS) }, () => {
    const joint = byte(), frame = number(last.frames - 1), text = block(MAX_TEXT * 4);
    if (joint > JOINTS && joint !== WHOLE) fail('no such joint');
    try { return { joint: joint === WHOLE ? -1 : joint, frame, text: plain(new TextDecoder('utf-8', { fatal: true }).decode(text)) }; } catch { return fail('text is not UTF-8'); }
  });
  if (at !== end) fail('something follows the last mark');
  return { movements, marks };
}

// ---- links and files -----------------------------------------------------------------

export function lettersOf(bytes) {
  let text = '';
  for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(text).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
}

/** The part of a link behind "#". One movement without marks also opens in motion.html. */
export function fragmentOf(movements, marks = []) {
  return movements.length === 1 && !marks.length ? `m=${lettersOf(movements[0])}` : `p=${lettersOf(encodePack(movements, marks))}`;
}

function carried(kind, letters) {
  let bytes;
  try { bytes = bytesOf(letters); } catch { fail('letters are missing'); }
  return kind === 'm' ? { movements: checked([bytes]), marks: [] } : parsePack(bytes);
}

/**
 * Finds what is in an address, or in any text around one: messages have words
 * before the link and often a full stop after it. Null if there is no such link.
 */
export function readText(text) {
  if (text.length > MAX_LETTERS + 10000) fail('too long');
  if (/%[0-9a-f]{2}/i.test(text)) try { text = decodeURIComponent(text); } catch { /* it was not written that way */ }
  const [, kind, letters] = /(?:^|[#?&\s])([mp])=([\w-]{40,})/.exec(text) ?? [];
  return kind ? carried(kind, letters) : null;
}

const starts = (bytes, text) => [...text].every((c, i) => bytes[i] === c.charCodeAt(0));

/** Whatever somebody opens: { track }, or { movements, marks }. A text file holds a link. */
export function readFile(bytes) {
  if (starts(bytes, 'RANGLEK1')) return { track: bytes };
  if (starts(bytes, 'RANGLEM1')) return { movements: checked([bytes]), marks: [] };
  if (HEAD.every((v, k) => bytes[k] === v)) return parsePack(bytes);
  if (bytes.length > MAX_LETTERS) fail('too large');
  let text = null;
  try { text = new TextDecoder('utf-8', { fatal: true }).decode(bytes); } catch { /* not text */ }
  const track = text && /(?:^|\s)k=([\w-]{40,})/.exec(text);
  if (track) try { return { track: bytesOf(track[1]) }; } catch { fail('letters are missing'); }
  return text && readText(text) || { movements: checked([bytes]), marks: [] };
}
