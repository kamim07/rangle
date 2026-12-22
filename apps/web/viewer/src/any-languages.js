/**
 * Languages of anywhere.html besides Japanese and English. To add one:
 *
 *   node -e "import('./src/any-words.js').then(({ table }) => console.log(JSON.stringify(table(), null, 2)))"
 *
 * prints every key with a note, the Japanese and the English words. Write the
 * words of the new language here, by its code of BCP 47:
 *
 *   xx: { name: 'its own name', words: { 'app.title': '…', … } },
 *
 * What is missing is shown in English. Words in braces stay as they are, in any
 * order. "npm test" says which keys are missing and which braces were lost.
 * Languages that are written from right to left need nothing else.
 */
export const MORE = Object.freeze({});
