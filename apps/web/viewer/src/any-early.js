import { languageFor, learn } from './any-languages.js';
import { recall } from './any-store.js';

/**
 * Asks for the words of the reader while the page itself is still on its way. On
 * the first visit that saves the time in which a slow network carries a question
 * and its answer. any-page.js asks again and gets what has arrived meanwhile.
 */
void learn(languageFor([recall().language, ...navigator.languages ?? [navigator.language]]));
