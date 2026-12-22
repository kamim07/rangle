/** Small helpers for the capture page. */
export const $ = id => document.getElementById(id);

export function make(tag, properties = {}, ...children) {
  const node = Object.assign(document.createElement(tag), properties);
  node.append(...children);
  return node;
}

/** Fills a definition list with pairs of name and value. */
export function facts(list, rows) {
  list.replaceChildren(...rows.flatMap(([name, value]) => [make('dt', { textContent: name }), make('dd', { textContent: value })]));
}

/** Changes text only when it differs, so that screen readers do not repeat it. */
export function say(node, text) { if (node.textContent !== text) node.textContent = text; }

/** Moves on: shows a section and tells keyboard and screen reader users where it is. */
export function reveal(section) {
  section.hidden = false;
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  section.scrollIntoView({ block: 'start', behavior: calm ? 'auto' : 'smooth' });
  section.querySelector('h2')?.focus({ preventScroll: true });
}

/** Asks before something that cannot be undone. Resolves to true or false. */
export function confirmed(question, yes) {
  const dialog = $('confirm');
  $('confirm-text').textContent = question;
  $('confirm-yes').textContent = yes;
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
export const day = text => new Date(text).toLocaleDateString('ja-JP', { year: 'numeric', month: 'long', day: 'numeric' });
export const clockTime = text => new Date(text).toLocaleTimeString('ja-JP', { hour: 'numeric', minute: '2-digit' });
export const count = n => n.toLocaleString('ja-JP');
