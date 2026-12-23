import { $, say } from './dom.js';

/** Small helpers for the capture page. */

/** Moves on: shows a section and tells keyboard and screen reader users where it is. */
export function reveal(section) {
  section.hidden = false;
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  section.scrollIntoView({ block: 'start', behavior: calm ? 'auto' : 'smooth' });
  section.querySelector('h2')?.focus({ preventScroll: true });
}

/**
 * Keeps the status line from covering what has the focus: browsers scroll it
 * clear of the line when they know its height. A line that takes up much of the
 * screen, as with large text, scrolls away instead.
 */
export function keepClear(line) {
  const adjust = () => {
    const height = line.textContent ? line.offsetHeight : 0, tall = height > innerHeight / 5;
    line.toggleAttribute('data-tall', tall);
    document.documentElement.style.scrollPaddingTop = tall ? '' : `${height + 8}px`;
  };
  new ResizeObserver(adjust).observe(line);
  addEventListener('resize', adjust);
}

/** Asks before something that cannot be undone. Resolves to true or false. */
export function confirmed(question, yes) {
  const dialog = $('confirm');
  say($('confirm-text'), question);
  say($('confirm-yes'), yes);
  return new Promise(resolve => {
    const finish = answer => { dialog.onclose = null; if (dialog.open) dialog.close(); resolve(answer); };
    $('confirm-yes').onclick = () => finish(true);
    $('confirm-no').onclick = () => finish(false);
    dialog.onclose = () => finish(false);
    dialog.showModal();
    $('confirm-no').focus();
  });
}

export async function copyText(text, field) {
  try { await navigator.clipboard.writeText(text); return true; } catch {
    // Without permission the text is selected, so that it can be copied by hand.
    field?.select?.();
    return false;
  }
}

const CODE = /^[A-HJKMNP-Z2-9]{8}$/;
/** XXXX-XXXX from whatever was typed or scanned, or null. */
export function readCode(text) {
  const plain = String(text ?? '').normalize('NFKC').toUpperCase().replace(/[^A-Z0-9]/g, '');
  return CODE.test(plain) ? `${plain.slice(0, 4)}-${plain.slice(4)}` : null;
}
export const clockTime = text => new Date(text).toLocaleTimeString('ja-JP', { hour: 'numeric', minute: '2-digit' });
export const count = n => n.toLocaleString('ja-JP');
