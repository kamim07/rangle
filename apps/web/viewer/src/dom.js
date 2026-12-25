/** Small helpers for every page. */
export const $ = id => document.getElementById(id);

export function make(tag, properties = {}, ...children) {
  const node = Object.assign(document.createElement(tag), properties);
  node.append(...children);
  return node;
}

/** Changes text only when it differs, so that screen readers do not repeat it. */
export function say(node, text) { if (node.textContent !== text) node.textContent = text; }

/**
 * Fills a definition list with pairs of name and value. As long as the names are
 * the same, the lines stay: selected text and the place of a screen reader would
 * be lost with them.
 */
export function facts(list, rows) {
  const names = [...list.querySelectorAll('dt')].map(node => node.textContent);
  if (names.length !== rows.length || rows.some(([name], i) => name !== names[i])) {
    list.replaceChildren(...rows.flatMap(([name]) => [make('dt', { textContent: name }), make('dd')]));
  }
  list.querySelectorAll('dd').forEach((node, i) => say(node, rows[i][1]));
}
