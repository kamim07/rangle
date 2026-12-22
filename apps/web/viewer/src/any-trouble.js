/**
 * Something that went wrong and that people have to know about. key is one of
 * any-words.js behind "trouble.", or of any-reasons.js; values fill its braces.
 * The language is chosen where it is shown, so it can change meanwhile.
 */
export class Trouble extends Error {
  constructor(key, values = {}, cause) {
    super(key, { cause });
    Object.assign(this, { name: 'Trouble', key, values });
  }
}
