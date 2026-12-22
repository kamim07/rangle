import { fragmentOf, encodePack, lettersOf, LONG_LINK } from './any-pack.js';
import { $, make, say } from './capture-dom.js';

/**
 * Handing over: a link with everything in it, or a file. This page sends
 * nothing by itself. It asks another app of the device to do it, or puts the
 * link on the clipboard and the file among the downloads.
 */

/** Formats of motion/export for one movement: CSV for tables, TRC for biomechanics, the others for 3D programs. */
const FORMATS = ['bvh', 'vrma', 'glb', 'csv', 'trc'];

const fileOf = (parts, name, type = 'application/octet-stream') => new File(parts, name, { type });
const possible = file => { try { return !!navigator.canShare?.({ files: [file] }); } catch { return false; } };

/** Puts a file among the downloads. */
export function download(file) {
  const address = URL.createObjectURL(file), link = make('a', { href: address, download: file.name });
  link.click();
  setTimeout(() => URL.revokeObjectURL(address), 60_000);
}

/**
 * Gives a file to another app, or to the downloads: "shared", "stored" or null
 * when somebody changed their mind. Some browsers hand on only kinds of files
 * that they know. text is the same content in letters, and a text file may go.
 */
export async function giveFile(bytes, name, text) {
  const file = fileOf([bytes], name), written = fileOf([text], `${name}.txt`, 'text/plain'), shared = [file, written].find(possible);
  if (shared) try {
    await navigator.share({ files: [shared] });
    return 'shared';
  } catch (error) { if (error.name === 'AbortError') return null; }
  download(file);
  return 'stored';
}
/** Tells the files of several phones and takes apart, and nothing about when they were made. */
const letters = () => Math.random().toString(36).slice(2, 6);

/** Everything that went into one calculation, numbered in the order in which the solver got it. */
export function keepTracks(files) {
  const name = letters();
  files.forEach((bytes, i) => setTimeout(() => download(fileOf([bytes], `rangle-${name}-${i + 1}.rgk`)), i * 400)); // browsers drop downloads that come at once
}
/** The file of one phone. The name keeps the files of several phones apart. */
export const giveTrack = bytes => giveFile(bytes, `rangle-${letters()}.rgk`, `k=${lettersOf(bytes)}`);

/** Puts a link on the clipboard. Where that is refused it stands in field, selected, so that it can be copied by hand. */
export async function copyLink(link, field) {
  field.value = link;
  try {
    await navigator.clipboard.writeText(link);
    return true;
  } catch {
    field.hidden = false;
    field.select();
    return false;
  }
}

export class Sender {
  /** engine writes the formats for other programs. onSent() is called when something was handed over. */
  constructor({ speech, engine, onSent }) {
    Object.assign(this, { speech, engine, onSent });
    $('consent').addEventListener('change', () => this.allow());
    $('send-link').addEventListener('click', () => { void this.share(); });
    $('send-copy').addEventListener('click', () => { void this.copy(); });
    $('send-file').addEventListener('click', () => { void this.file(); });
    $('formats').append(...FORMATS.map(format => make('button', { type: 'button', textContent: format.toUpperCase(), onclick: () => { void this.export(format); } })));
  }
  /** movements is a list of files. Whoever agreed did so for these movements, so another one asks again. */
  open(movements, marks) {
    const same = this.movements?.length === movements.length && movements.every((bytes, i) => bytes === this.movements[i]);
    Object.assign(this, { movements, marks });
    if (!same) $('consent').checked = false;
    this.link = `${location.origin}${location.pathname}#${fragmentOf(movements, marks)}`;
    $('link').hidden = true;
    $('send-link').hidden = !navigator.share;
    $('send-other').hidden = movements.length > 1;
    say($('send-said'), '');
    this.write();
    this.allow();
    $('send').showModal();
  }
  write() {
    if (!this.link) return;
    const { speech } = this, long = this.link.length > LONG_LINK, two = this.movements.length > 1, count = this.marks.length;
    say($('send-size'), `${speech.say('send.size', { letters: this.link.length })}${long ? ` ${speech.say('send.long')}` : ''}`);
    // Two people were recorded, and both of them are in it.
    say($('send-consent'), speech.say(two ? 'send.consentTwo' : 'send.consent'));
    const parts = [...two ? [speech.say('pair.example'), speech.say('pair.attempt')] : [], ...count ? [speech.say('saved.marks', { n: count })] : []];
    $('send-holds').hidden = !parts.length;
    say($('send-holds'), parts.length ? speech.say('send.holds', { parts: speech.list(parts) }) : '');
    // The surest way that this browser has is the usual one.
    const usual = long ? 'send-file' : navigator.share ? 'send-link' : 'send-copy';
    for (const id of ['send-link', 'send-copy', 'send-file']) $(id).classList.toggle('main', id === usual);
  }
  allow() { for (const button of $('send').querySelectorAll('button:not(#send-close)')) button.disabled = !$('consent').checked; }
  tell(key) { say($('send-said'), key ? this.speech.say(key) : ''); }

  async share() {
    try {
      await navigator.share({ text: this.speech.say('send.message'), url: this.link });
      this.onSent();
    } catch (error) { if (error.name !== 'AbortError') await this.copy(); }
  }
  async copy() {
    if (!await copyLink(this.link, $('link'))) return this.tell('send.byHand');
    this.tell('send.copied');
    this.onSent();
  }
  /** Forgets what was handed over last. */
  forget() {
    this.movements = this.marks = this.link = null;
    $('link').value = '';
  }
  async file() {
    const [first, second] = this.movements, one = !second && !this.marks.length;
    const way = await giveFile(one ? first : encodePack(this.movements, this.marks), one ? 'rangle-movement.rgm' : 'rangle-movements.rgp', this.link);
    if (way === 'stored') this.tell('send.stored');
    if (way) this.onSent();
  }
  async export(format) {
    try {
      download(fileOf([await this.engine.export(this.movements[0], format)], `rangle-movement.${format}`));
      this.tell('send.stored');
    } catch (error) { say($('send-said'), this.speech.sorry(error)); }
  }
}
