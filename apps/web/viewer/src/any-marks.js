import { MAX_MARKS, MAX_TEXT, plain } from './any-pack.js';
import { sign } from './any-draw.js';
import { make } from './capture-dom.js';
import { JOINTS } from './motion-codec.js';

/**
 * What a teacher points at: a joint at a moment, with a few words if need be. A
 * joint is chosen by a tap on the figure or from a list. The moment is the last
 * one at which the figure stood still, so it does not run away from somebody who
 * is looking for words.
 */
export class Marks {
  /**
   * box is where they are shown. told.add(mark), told.remove(mark) and
   * told.see(mark) tell the page; it keeps the list and draws it again.
   * told.form() is called when the form for a new mark was opened or closed.
   */
  constructor(box, speech, told) {
    Object.assign(this, { box, speech, told, joint: -1, frame: 0, rate: 1, open: false, chosen: false });
  }
  /** Whether the form holds a mark that somebody began and did not set: words, or a place that was chosen while it was open. */
  get begun() { return this.open && this.chosen || !!plain(this.field?.value ?? ''); }
  /** Sets that mark. Whoever sends, saves or leaves what is shown means it, too. */
  finish() { if (this.begun) this.set(); }
  set() { this.told.add({ joint: this.joint, frame: this.frame, text: plain(this.field.value) }); }
  show(marks, rate) {
    const { speech, box } = this, words = this.field?.value ?? '';
    Object.assign(this, { marks, rate });
    const rows = marks.map((mark, i) => make('li', { className: 'marked' },
      make('button', { type: 'button', className: 'found', onclick: () => this.told.see(mark) },
        make('span', {}, make('span', { className: 'number', textContent: speech.number(i + 1) }), make('b', { textContent: speech.joint(mark.joint) }), ` · ${speech.seconds(mark.frame / rate)}`),
        // Anybody can write anything into a link, so these words never look like those of the page.
        ...mark.received ? [make('small', { textContent: speech.say('view.from') })] : [],
        ...mark.text ? [make('span', { textContent: mark.text, dir: 'auto' })] : []),
      this.labelled(make('button', { type: 'button', className: 'bare', onclick: () => this.told.remove(mark) }, sign('no')), speech.say('mark.delete', { n: i + 1 }))));
    this.choice = make('select', { onchange: () => { this.joint = Number(this.choice.value); this.chosen = true; this.told.choose(this.joint); } }, new Option(speech.say('mark.whole'), -1), ...Array.from({ length: JOINTS }, (_, j) => new Option(speech.joint(j), j)));
    this.field = make('input', { type: 'text', maxLength: MAX_TEXT, value: words, autocomplete: 'off', dir: 'auto' });
    this.button = make('button', { type: 'button', className: 'main', onclick: () => this.set() }, sign('mark'), make('span'));
    const form = this.form = make('details', { open: this.open, ontoggle: () => { if (form === this.form && form.open !== this.open) { Object.assign(this, { open: form.open, chosen: false }); this.told.form(); } } }, make('summary', { textContent: speech.say('mark.new') }), make('div', { className: 'stack' }, make('p', { className: 'quiet', textContent: speech.say('mark.how') }), make('label', { className: 'field' }, make('span', { textContent: speech.say('mark.joint') }), this.choice),
      make('label', { className: 'field' }, make('span', { textContent: speech.say('mark.text') }), this.field), this.button));
    box.toggleAttribute('data-empty', !marks.length);
    box.replaceChildren(...marks.length ? [make('h2', { textContent: speech.say('mark.title') }), make('ol', {}, ...rows)] : [], marks.length < MAX_MARKS ? form : make('p', { textContent: speech.say('mark.full', { n: MAX_MARKS }) }));
    this.at(this.frame);
    this.choice.value = this.joint;
  }
  labelled(node, words) {
    node.setAttribute('aria-label', words);
    node.title = words;
    return node;
  }
  /** Shows a joint in the list. tapped says that somebody chose it on the figure. */
  select(joint, tapped = false) {
    this.joint = joint >= JOINTS ? -1 : joint;
    if (tapped && this.open) this.chosen = this.joint >= 0;
    if (this.choice) this.choice.value = this.joint;
  }
  /** The moment to which the next mark will belong. */
  at(frame) {
    this.frame = frame;
    const words = this.speech.say('mark.add', { time: this.speech.seconds(frame / this.rate) }), label = this.button?.lastChild;
    if (label && label.textContent !== words) label.textContent = words;
  }
  /** After a new mark the form is another one, and whoever works with keys must not be lost. */
  focus(i) { this.box.querySelectorAll('.marked .found')[i]?.focus(); }
  /** Where a mark was deleted. */
  rest() { (this.box.querySelector('.marked .found') ?? this.box.querySelector('summary'))?.focus(); }
  /** Makes the way to the form the next step on the screen, or no longer. */
  lead(is) { this.box.querySelector('summary')?.classList.toggle('main', is && !this.open); }
  /** The words were used up by a mark, or belong to something that is not shown any more. */
  clear() {
    if (this.field) this.field.value = '';
    this.chosen = false;
  }
  /** Something else is shown now. */
  reset() {
    this.clear();
    Object.assign(this, { open: false, joint: -1, frame: 0 });
  }
}
