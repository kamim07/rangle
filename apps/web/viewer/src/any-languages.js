/**
 * Languages of anywhere.html besides Japanese and English, each in a file of its
 * own. The page loads only the one that it shows; a device stores all of them
 * together with the page, because the next person may read another one and there
 * may be no network then. build.mjs and build-offline.mjs read this list.
 *
 * To add a language:
 *
 *   node -e "import('./src/any-words.js').then(({ table }) => console.log(JSON.stringify(table(), null, 2)))"
 *
 * prints every key with a note, the Japanese and the English words. Write them
 * into any-words-xx.js, where xx is the code of BCP 47:
 *
 *   export const words = { 'app.title': '…', … };
 *
 * and add a line with the language's own name here. What is missing is shown in
 * English. Words in braces stay as they are, in any order. "npm test" says which
 * keys are missing and which braces were lost. Languages that are written from
 * right to left need nothing else.
 */
export const MORE = Object.freeze({
  es: { name: 'Español', load: () => import('./any-words-es.js') },
  fr: { name: 'Français', load: () => import('./any-words-fr.js') },
  pt: { name: 'Português', load: () => import('./any-words-pt.js') },
  zh: { name: '简体中文', load: () => import('./any-words-zh.js') },
  hi: { name: 'हिन्दी', load: () => import('./any-words-hi.js') },
  ar: { name: 'العربية', load: () => import('./any-words-ar.js') },
  id: { name: 'Indonesia', load: () => import('./any-words-id.js') },
});

/** The words that were loaded, by language. */
export const learned = {};

/** Loads the words of a language. Without them the page still works, in English. */
export async function learn(code) {
  if (!MORE[code] || learned[code]) return;
  try { learned[code] = (await MORE[code].load()).words; } catch (error) { console.error(error); }
}
