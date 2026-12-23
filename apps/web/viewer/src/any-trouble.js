/**
 * Something that went wrong and that people have to know about. key is one of
 * any-words.js behind "trouble." or "reason."; values fill its braces.
 * The language is chosen where it is shown, so it can change meanwhile.
 */
export class Trouble extends Error {
  constructor(key, values = {}, cause) {
    super(key, { cause });
    Object.assign(this, { name: 'Trouble', key, values });
  }
}
/** The same for an error of any kind: key says what could not be done, unless the error is a Trouble and says it better. */
export const troubleWith = (key, error) => error instanceof Trouble ? error : new Trouble(key, {}, error);
