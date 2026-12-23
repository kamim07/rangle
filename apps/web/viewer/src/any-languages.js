/**
 * Languages of anywhere.html, each by its own name. The page loads only the one
 * that it shows; a device stores all of them together with the page, because the
 * next person may read another one and there may be no network then. build.mjs
 * and build-offline.mjs read this list.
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
 * and add its name here. What is missing is shown in English. Words in braces
 * stay as they are, in any order. "npm test" says which keys are missing and
 * which braces were lost. Languages that are written from right to left need
 * nothing else.
 */
export const LANGUAGES = Object.freeze({
  ja: '日本語', en: 'English', es: 'Español', fr: 'Français', pt: 'Português', zh: '简体中文', hi: 'हिन्दी', ar: 'العربية', id: 'Indonesia',
});
/** Those in a file of their own. English is a part of the page: it takes the place of what is missing. */
export const LOADED = Object.freeze(Object.keys(LANGUAGES).filter(code => code !== 'en'));

/** The first language that somebody reads and this page speaks; English if there is none. */
export function languageFor(wanted, known = Object.keys(LANGUAGES)) {
  for (const tag of wanted) {
    const parts = String(tag).split('-');
    for (let n = parts.length; n; n--) {
      const found = known.find(code => code.toLowerCase() === parts.slice(0, n).join('-').toLowerCase());
      if (found) return found;
    }
  }
  return 'en';
}

/** The words that were loaded, by language. */
export const learned = {};

/** Loads the words of a language. Without them the page still works, in English. */
export async function learn(code) {
  if (!LOADED.includes(code) || learned[code]) return;
  const file = `./any-words-${code}.js`; // in a variable, or the build would put all of them into the page
  try { learned[code] = (await import(file)).words; } catch (error) { console.error(error); }
}
