import { LANGUAGES, learned } from './any-languages.js';
import { words as english } from './any-words-en.js';
import { JOINT } from './motion-codec.js';
import { fill } from './motion-words.js';

/** How the words of anywhere.html are said: in which language, with which numbers and units. The words themselves are in any-words.js. */
const RIGHT_TO_LEFT = new Set(['ar', 'ckb', 'dv', 'fa', 'he', 'ps', 'sd', 'ug', 'ur', 'yi']);

/** The first language that somebody reads and this page speaks; English if there is none. */
export function languageFor(wanted, known = Object.keys(LANGUAGES)) {
  for (const tag of wanted) {
    const parts = tag.split('-');
    for (let n = parts.length; n; n--) {
      const found = known.find(code => code.toLowerCase() === parts.slice(0, n).join('-').toLowerCase());
      if (found) return found;
    }
  }
  return 'en';
}

/** All words in one language, with numbers and units as they are written there. */
export class Speech {
  /** tags are the languages of the browser: somebody in London writes numbers and days as in London. */
  constructor(code, tags = []) {
    this.code = code;
    this.direction = RIGHT_TO_LEFT.has(code) ? 'rtl' : 'ltr';
    this.tag = tags.find(tag => tag.toLowerCase().startsWith(`${code.toLowerCase()}-`)) ?? code;
  }
  has(key) { return Object.hasOwn(english, key); }
  /** The words of a key with its values. A number is written as in this language. */
  say(key, values = {}) {
    // Those of any-languages.js, as soon as they were loaded.
    const text = learned[this.code]?.[key] ?? english[key];
    if (text === undefined) throw new Error(`no words for ${key}`);
    return fill(text, Object.fromEntries(Object.entries(values).map(([name, value]) => [name, typeof value === 'number' ? this.number(value) : value])));
  }
  /** One sentence for an error, a Trouble or a refusal of the solver. */
  sorry(error) {
    const own = [`trouble.${error?.key}`, `trouble.${error?.reason ?? error?.code}`, `reason.${error?.key}`, `reason.${error?.reason ?? error?.code}`].find(key => this.has(key));
    // A solver that is newer than this page may have reasons of its own.
    return this.say(own ?? (error?.name === 'EngineError' ? 'trouble.refused' : 'trouble.unknown'), error?.values);
  }
  /** The words for MotionPlayer or, with pair, for PairPlayer. */
  player(pair = false) {
    const words = Object.fromEntries(Object.keys(english).filter(key => key.startsWith('player.')).map(key => [key.slice(7), this.say(key)]));
    return { ...words, lang: this.tag, figure: pair ? words.pairFigure : words.figure };
  }
  /** Name of a joint by its number in the files, 20 for the hips, -1 for the whole body. */
  joint(number) { return this.say(`player.${[...Object.keys(JOINT), 'hips'][number] ?? 'body'}`); }

  number(value, options) { return new Intl.NumberFormat(this.tag, options).format(value); }
  /** A number with its unit, which must not be torn apart at the end of a line. Japanese and Chinese write no space between them. */
  unit(value, unit, digits = 0) {
    const text = this.number(value, { style: 'unit', unit, unitDisplay: unit === 'degree' ? 'narrow' : 'short', minimumFractionDigits: digits, maximumFractionDigits: digits });
    return text.replace(/\s/g, /^(ja|zh)/.test(this.code) ? '' : '\u00a0');
  }
  /** Written as on the clock of the player. */
  seconds(value, digits = 1) { return this.say('player.clock', { time: this.number(value, { minimumFractionDigits: digits, maximumFractionDigits: digits }) }).replace(' ', '\u00a0'); }
  length(millimetres) { return this.unit(millimetres / 10, 'centimeter'); }
  metres(value) { return this.unit(value, 'meter'); }
  angle(degrees) { return this.unit(degrees, 'degree'); }
  percent(value) { return this.number(value / 100, { style: 'percent' }); }
  megabytes(bytes) { return this.unit(bytes / 1e6, 'megabyte', bytes < 1e7 ? 1 : 0); }
  date(time) { return new Intl.DateTimeFormat(this.tag, { dateStyle: 'medium', timeStyle: 'short' }).format(time); }
  /** With 24 hours in every language: people compare it between phones, and these may speak different ones. */
  clock(time) { return new Intl.DateTimeFormat(this.tag, { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }).format(time); }
  list(parts) { return Intl.ListFormat ? new Intl.ListFormat(this.tag, { type: 'conjunction' }).format(parts) : parts.join(', '); }
}
