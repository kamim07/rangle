import { MAX_MARKS, MAX_TEXT, plain } from './any-pack.js';
import { sign } from './any-draw.js';
import { make } from './capture-dom.js';
import { JOINTS } from './motion-codec.js';

/**
 * What a teacher points at: a joint at a moment, with a few words if need be. A
 * joint is chosen by a tap on the figure or from a list, the moment is the one
 * that is shown.
 */
export class Marks {
  /**
   * box is where they are shown. told.add(mark), told.remove(mark) and
   * told.see(mark) tell the page; it keeps the list and draws it again.
   */
  constructor(box, speech, told) {
    Object.assign(this, { box, speech, told, joint: -1, time: 0, open: false });
  }
  show(marks, rate) {
    const { speech, box } = this, words = this.field?.value ?? '';
    Object.assign(this, { marks, rate });
    const rows = marks.map((mark, i) => make('li', { className: 'marked' },
      make('button', { type: 'button', className: 'found', onclick: () => this.told.see(mark) },
        make('span', {}, make('span', { className: 'number', textContent: speech.number(i + 1) }), make('b', { textContent: speech.joint(mark.joint) }), ` · ${speech.seconds(mark.frame / rate)}`),
        ...mark.text ? [make('span', { textContent: mark.text, dir: 'auto' })] : []),
      this.labelled(make('button', { type: 'button', className: 'bare', onclick: () => this.told.remove(mark) }, sign('no')), speech.say('mark.delete', { n: i + 1 }))));
    this.choice = make('select', { onchange: () => { this.joint = Number(this.choice.value); this.told.choose(this.joint); } }, new Option(speech.say('mark.whole'), -1), ...Array.from({ length: JOINTS }, (_, j) => new Option(speech.joint(j), j)));
    this.field = make('input', { type: 'text', maxLength: MAX_TEXT, value: words, autocomplete: 'off', dir: 'auto' });
    this.button = make('button', { type: 'button', onclick: () => { this.told.add({ joint: this.joint, text: plain(this.field.value) }); } }, sign('mark'), make('span'));
    const form = make('details', { open: this.open, ontoggle: () => { this.open = form.open; } }, make('summary', { textContent: speech.say('mark.new') }), make('div', { className: 'stack' }, make('p', { className: 'quiet', textContent: speech.say('mark.how') }), make('label', { className: 'field' }, make('span', { textContent: speech.say('mark.joint') }), this.choice),
      make('label', { className: 'field' }, make('span', { textContent: speech.say('mark.text') }), this.field), this.button));
    box.toggleAttribute('data-empty', !marks.length);
    box.replaceChildren(...marks.length ? [make('h2', { textContent: speech.say('mark.title') }), make('ol', {}, ...rows)] : [], marks.length < MAX_MARKS ? form : make('p', { textContent: speech.say('mark.full', { n: MAX_MARKS }) }));
    this.at(this.time);
    this.select(this.joint);
  }
  labelled(node, words) {
    node.setAttribute('aria-label', words);
    node.title = words;
    return node;
  }
  /** Somebody chose a joint of the figure. */
  select(joint) {
    this.joint = joint >= JOINTS ? -1 : joint;
    if (this.choice) this.choice.value = this.joint;
  }
  /** seconds of the moment that is shown. */
  at(seconds) {
    this.time = seconds;
    const words = this.speech.say('mark.add', { time: this.speech.seconds(seconds) }), label = this.button?.lastChild;
    if (label && label.textContent !== words) label.textContent = words;
  }
  /** After a new mark the form is another one, and whoever works with keys must not be lost. */
  focus(i) { this.box.querySelectorAll('.marked .found')[i]?.focus(); }
  /** The words were used up by a mark. */
  clear() { if (this.field) this.field.value = ''; }
}
