import { BODIES, drawMirror, drawPhones, sign, thumbnail } from './any-draw.js';
import { AnyEngine } from './any-engine.js';
import { differenceWords, onlyWords, paceWords, tempoWords, timeWords, unseenJoints } from './any-findings.js';
import { learn } from './any-languages.js';
import { Marks } from './any-marks.js';
import { parseMovement, readFile, readText } from './any-pack.js';
import { nextMinute, Recorder } from './any-record.js';
import { giveTrack, keepTracks, Sender } from './any-send.js';
import { forgetAll, recall, remember, Shelf } from './any-store.js';
import { Trouble } from './any-trouble.js';
import { MIRROR } from './any-two.js';
import { LANGUAGES, languageFor, Speech } from './any-words.js';
import { $, make, say } from './capture-dom.js';
import { MEGABYTES } from './capture-files.js';
import { readTrack } from './capture-take.js';
import { JOINTS } from './motion-codec.js';
import { MotionPlayer, STYLE } from './motion-player.js';
import { PairPlayer } from './motion-pair.js';
import { Offline } from './offline.js';

/**
 * One page with which two people can work on a movement who have no server, no
 * network and no language in common: record it with one phone and a mirror, look
 * at it from every side, lay one on the other, mark a joint and a moment, and
 * hand all of it over as a link or a file.
 *
 *   anywhere.html            the start
 *   anywhere.html#m=…, #p=…  what somebody sent, see any-pack.js
 *
 * What is behind "#" is never sent with a request. A screen is a <section>; the
 * way back through them is the one of the browser, so the gesture of the phone
 * for "back" works. What is open here:
 *
 *   shown    { movements: [{ bytes, motion }], marks, own, kept, comparison }
 *            one movement, or the example and the attempt. own says that it was
 *            recorded just now, kept that it was saved or handed over.
 *   example  the movement that the next one is compared with
 */

const LENGTHS = [4, 6, 8, 10], DELAYS = [10, 5]; // seconds, the usual one first; three metres take longer than somebody thinks
const TOGETHER = [10, 15]; // seconds that several phones record: their clocks differ, and what they have in common has to be long enough
const MOST_PHONES = 4;

const known = recall(), tags = [...navigator.languages ?? [navigator.language ?? 'en']];
let speech = new Speech(LANGUAGES[known.language] ? known.language : languageFor(tags), tags);
const t = (key, values) => speech.say(key, values);

const shelf = new Shelf(), engine = new AnyEngine();
const offline = Offline.start();
const presented = []; // what the way back through the screens may lead to
let shown = null, example = null, player = null, hero = null, tracks = [], screen = '', busy = null, purpose = 'view', slots = {};
let height = known.height >= 0.7 && known.height <= 2.3 ? known.height : null;

// ---- screens -------------------------------------------------------------------------

/** What has to be drawn anew whenever a screen appears or the language changes. */
const draw = {
  start() { void drawSaved(); void drawStored(); startHero(); },
  how() {
    say($('how-phone'), t('how.mirror.phone', { phone: speech.metres(MIRROR.phone), aside: speech.metres(MIRROR.aside) }));
    say($('how-person'), t('how.mirror.person', { person: speech.metres(MIRROR.person) }));
    // What the recording will be compared with.
    $('how-example').hidden = !example;
    if (example) $('how-example').replaceChildren(thumbnail(example.motion), make('b', { textContent: t('pair.example') }), ` ${speech.seconds(example.motion.duration)}`);
  },
  camera() { drawCamera(); },
  gather: drawGathered,
  choose: drawSlots,
  one: drawOne,
  pair: drawPair,
};
/** Screens that show something which is gone after the page was loaded again. */
const empty = { camera: () => recorder.phase === 'closed', track: () => !tracks.length, one: () => shown?.movements.length !== 1, pair: () => !shown?.comparison };

function appear(name) {
  if (empty[name]?.()) name = 'start';
  if (screen === 'camera' && name !== 'camera') recorder.close();
  if (name !== 'one' && name !== 'pair') { player?.dispose(); player = null; }
  if (name !== 'start') { hero?.dispose(); hero = null; }
  screen = name;
  settle();
  $('back').hidden = name === 'start';
  hush();
  say($('said'), '');
  draw[name]?.();
  scrollTo(0, 0);
  $(name).querySelector('[tabindex="-1"]:not([hidden])')?.focus({ preventScroll: true });
}
/** A calculation covers the screen it belongs to. */
function settle() {
  for (const section of document.querySelectorAll('.screen')) section.hidden = section.id !== (busy ? 'working' : screen);
}
/** Goes to a screen. With instead, "back" does not return to the one before. */
function go(name, instead = false) {
  if (screen !== name || name === 'one' || name === 'pair') history[instead ? 'replaceState' : 'pushState']({ screen: name, item: presented.indexOf(shown) }, '');
  appear(name);
}
addEventListener('popstate', ({ state }) => {
  cancel();
  if (['one', 'pair'].includes(state?.screen) && presented[state.item]) use(presented[state.item]);
  appear(state?.screen ?? 'start');
});
/** From now on this is what is shown. */
function use(what) {
  shown = what;
  player?.dispose();
  player = null;
}
// Another link pasted into the same tab changes only the part behind "#".
addEventListener('hashchange', () => location.reload());

function hush() { $('sorry').hidden = true; }
function sorry(error) {
  // Whoever looks for the reason finds it on the console.
  if (error.cause ?? !(error.key || error.reason)) console.error(error.cause ?? error);
  $('sorry').problem = error;
  say($('sorry-text'), speech.sorry(error));
  $('sorry').hidden = false;
  $('sorry').scrollIntoView({ block: 'nearest' });
}
let silence;
function tell(key) {
  say($('said'), t(key));
  clearTimeout(silence);
  silence = setTimeout(() => say($('said'), ''), 4000);
}

/** Asks before something that cannot be undone. */
function sure(question, yes) {
  say($('ask-text'), t(question));
  say($('ask-yes'), t(yes));
  $('ask').returnValue = 'no';
  $('ask').showModal();
  return new Promise(resolve => $('ask').addEventListener('close', () => resolve($('ask').returnValue === 'yes'), { once: true }));
}
/** A movement that exists nowhere else must not disappear without a word. */
async function mayLeave() {
  if (shown && !shown.kept && await sure('view.leave', 'view.leave.yes')) shown.kept = true;
  return !shown || shown.kept;
}
addEventListener('beforeunload', event => { if (presented.some(one => !one.kept)) event.preventDefault(); });
/** What was saved or handed over keeps every part of it. */
function keep() { for (const one of presented) if (one.movements.every(movement => shown.movements.includes(movement))) one.kept = true; }

// ---- work that takes a while ------------------------------------------------------------

/** Runs act(signal) and shows what it is doing. Null when somebody stopped it or it failed; then fallback says where to go. */
async function work(key, act, fallback = () => {}) {
  const control = busy = new AbortController();
  progress(key);
  settle();
  try { return await act(control.signal); } catch (error) {
    const stopped = control.signal.aborted;
    done(control);
    fallback();
    if (!stopped) sorry(error);
    return null;
  } finally { done(control); }
}
function done(control) { if (busy === control) { busy = null; settle(); } }
function progress(key, value, all) {
  say($('working-text'), t(key));
  $('working').what = key;
  if (all) Object.assign($('working-progress'), { max: all, value }); else $('working-progress').removeAttribute('value');
}
function cancel() {
  busy?.abort(new DOMException('stopped', 'AbortError'));
  busy = null;
}
$('working-stop').addEventListener('click', () => {
  const searching = recorder.phase === 'finding';
  cancel();
  if (searching) history.back(); else settle();
});

// ---- start -----------------------------------------------------------------------------

class Hero extends MotionPlayer {
  static style = `${STYLE}.bar,.views,.key{display:none!important}:host{background:none}`;
  static trails = false;
}
let sample;
async function startHero() {
  try { sample ??= parseMovement(new Uint8Array(await (await fetch(new URL('../motion-sample.rgm', import.meta.url))).arrayBuffer())); } catch { $('hero').parentElement.hidden = true; return; }
  if (screen !== 'start' || hero) return hero?.setWords(speech.player());
  hero = new Hero($('hero'), { words: speech.player() });
  hero.show(sample);
  hero.view('front', true, 0.6);
  // It turns by itself until somebody takes hold of it.
  let still = hero.calm, before = 0;
  $('hero').addEventListener('pointerdown', () => { still = true; }, { once: true });
  const turn = now => {
    if (still || !hero || hero.stopped) return;
    if (hero.visible && before) hero.camera.turn((now - before) / 1000 * 0.35, 0);
    before = now;
    requestAnimationFrame(turn);
  };
  requestAnimationFrame(turn);
}

async function drawSaved() {
  const rows = await shelf.list(), items = rows.flatMap(row => {
    const open = opened(row);
    if (!open) return [];
    const last = open.movements.at(-1).motion, kind = open.movements.length > 1 ? t('saved.two') : t('saved.one', { seconds: speech.seconds(last.duration) }), date = speech.date(row.saved);
    const remove = make('button', { type: 'button', className: 'bare', title: t('saved.delete', { date }), onclick: async () => { if (await sure('saved.sure', 'saved.yes')) { await shelf.delete(row.id); void drawSaved(); } } }, sign('no'));
    remove.setAttribute('aria-label', remove.title);
    return [make('li', { className: 'kept' }, make('button', { type: 'button', onclick: () => { void present(open); } }, thumbnail(last),
      make('span', {}, make('b', { textContent: kind }), make('small', { textContent: [date, ...open.marks.length ? [t('saved.marks', { n: open.marks.length })] : []].join(' · ') }))), remove)];
  });
  $('saved-list').replaceChildren(...items);
  $('saved').hidden = !items.length;
}
/** A saved row as it is shown, or null for one that cannot be read any more. */
function opened({ id, movements, marks }) {
  try { return { id, movements: movements.map(bytes => ({ bytes, motion: parseMovement(bytes) })), marks, own: false, kept: true }; } catch { return null; }
}
async function save() {
  try {
    shown.id ??= `${Date.now()}-${Math.random()}`;
    await shelf.save({ id: shown.id, saved: Date.now(), movements: shown.movements.map(({ bytes }) => bytes), marks: shown.marks });
    keep();
    tell('saved.done');
  } catch (error) { sorry(new Trouble('save', {}, error)); }
}

async function drawStored() {
  if ($('drop-all').hidden) return gone();
  const store = await offline, groups = store && await store.status().catch(() => null), large = groups ? ['engine', 'pose'].filter(name => groups[name]) : [];
  const size = large.reduce((sum, name) => sum + groups[name].bytes, 0), complete = large.length === 2 && large.every(name => groups[name].complete);
  say($('stored-text'), !groups ? t('stored.impossible') : t(complete ? 'stored.all' : 'stored.none', { size: speech.megabytes(size || MEGABYTES * 1e6) }));
  $('stored').hidden = false;
  $('keep').hidden = !groups || complete;
  $('drop').hidden = !groups || !large.some(name => groups[name].stored);
}
$('keep').addEventListener('click', async () => {
  const store = await offline;
  $('keep').disabled = true;
  $('stored-progress').hidden = false;
  try {
    await store.keep(['engine', 'pose'], { progress: (now, all) => { Object.assign($('stored-progress'), { max: all, value: now }); say($('stored-text'), loading(now, all)); } });
  } catch (error) { sorry(error); } finally {
    $('keep').disabled = false;
    $('stored-progress').hidden = true;
    void drawStored();
  }
});
const loading = (now, all) => t('stored.load', { done: speech.megabytes(now), all: speech.megabytes(all) });
$('drop').addEventListener('click', async () => {
  await (await offline)?.forget();
  gone();
});
/** The next visit stores the page itself again, so nothing more can be stored before it. */
function gone() {
  for (const id of ['keep', 'drop', 'drop-all']) $(id).hidden = true;
  say($('stored-text'), t('stored.gone'));
}
$('drop-all').addEventListener('click', async () => {
  if (!await sure('stored.sure', 'saved.yes')) return;
  await (await offline)?.forget().catch(() => {});
  await forgetAll(undefined, shelf);
  height = null;
  void drawSaved();
  gone();
});

// ---- height ----------------------------------------------------------------------------

/** The height in metres, asked for once. Null when somebody does not want to answer now. */
function askHeight(again = false) {
  if (height && !again) return Promise.resolve(height);
  $('height-field').value = height ? Math.round(height * 100) : '';
  say($('height-wrong'), '');
  drawFeet();
  $('height').showModal();
  return new Promise(resolve => { $('height').addEventListener('close', () => resolve($('height').returnValue === 'yes' ? height : null), { once: true }); $('height').returnValue = ''; });
}
/** Whatever digits somebody writes with. In every script the ten of them stand in a row, from zero on. */
const plainDigits = text => text.replace(/\p{Nd}/gu, digit => { let n = 0; while (/\p{Nd}/u.test(String.fromCodePoint(digit.codePointAt(0) - n - 1))) n++; return n % 10; });
const typedHeight = () => Number(plainDigits($('height-field').value).replace(',', '.'));
// Most people in the United States do not know their height in centimetres.
$('height-feet').hidden = !/-US\b/i.test(tags[0]);
function drawFeet() {
  $('feet').replaceChildren(...Array.from({ length: 6 }, (_, i) => new Option(speech.unit(i + 2, 'foot'), i + 2)));
  $('inches').replaceChildren(...Array.from({ length: 12 }, (_, i) => new Option(speech.unit(i, 'inch'), i)));
  const inches = Math.round((typedHeight() || 168) / 2.54);
  $('feet').value = Math.floor(inches / 12);
  $('inches').value = inches % 12;
}
$('height-field').addEventListener('input', drawFeet);
for (const id of ['feet', 'inches']) $(id).addEventListener('change', () => { $('height-field').value = Math.round((Number($('feet').value) * 12 + Number($('inches').value)) * 2.54); });
$('height').querySelector('form').addEventListener('submit', event => {
  event.preventDefault();
  const value = typedHeight();
  if (!(value >= 70 && value <= 230)) return say($('height-wrong'), t('height.wrong'));
  height = value / 100;
  remember({ height });
  $('height').close('yes');
});
$('height-no').addEventListener('click', () => $('height').close(''));

// ---- recording ---------------------------------------------------------------------------

const recorder = new Recorder({ speech, offline,
  onPhase(phase) {
    if (phase === 'finding') { busy = new AbortController(); progress('calc.joints'); } else if (busy && phase !== 'closed') busy = null;
    settle();
    drawCamera();
  },
  onProgress(now, all, what) {
    if (what === 'joints') return progress('calc.joints', now, all);
    Object.assign($('opening-progress'), { max: all, value: now });
    say($('opening-text'), `${loading(now, all)} ${t('stored.once')}`);
  },
  onTracks(files, notes) {
    busy = null;
    if (recorder.mirror) void calculate(files, true, notes); else keepTrack(files[0]);
  },
  onTrouble(error, over) {
    busy = null;
    if (over && screen === 'camera') go('how', true); else { settle(); drawCamera(); }
    sorry(error);
  },
});

function drawCamera() {
  const { phase, mirror, plan } = recorder;
  if (screen !== 'camera') return;
  $('camera').dataset.phase = phase;
  $('opening').hidden = phase !== 'opening';
  if (phase === 'opening' && !$('opening-progress').hasAttribute('value')) say($('opening-text'), t('live.open'));
  $('controls').hidden = phase !== 'ready';
  $('running').hidden = !['counting', 'recording'].includes(phase);
  for (const id of ['advice', 'chips']) $(id).hidden = phase === 'opening';
  $('chip-mirror').hidden = !mirror;
  for (const id of ['go', 'delay-field', 'tones', 'height-change']) $(id).hidden = !mirror;
  for (const id of ['plan', 'jump']) $(id).hidden = mirror;
  say($('height-change'), t('height.change', { height: speech.unit(Math.round((height ?? 0) * 100), 'centimeter') }));
  say($('running-text'), t(phase === 'recording' ? 'live.now' : 'live.soon'));
  $('planned').hidden = mirror || phase !== 'counting';
  if (plan?.clock) say($('plan-time'), speech.clock(plan.clock));
  recorder.tell();
}
async function film(mirror) {
  if (!await mayLeave()) return;
  // Asked for in front of the mirror, where this phone calculates. Several phones ask only the one that does.
  if (mirror && !await askHeight()) return;
  const choice = mirror ? LENGTHS : TOGETHER, chosen = known.length;
  $('length').replaceChildren(...choice.map(n => new Option(speech.seconds(n, 0), n, false, n === (mirror ? choice.includes(chosen) ? chosen : 6 : choice[0]))));
  $('opening-progress').removeAttribute('value');
  const opening = recorder.open(mirror);
  if (screen !== 'camera') history.pushState({ screen: 'camera' }, '');
  appear('camera');
  await opening;
}
$('film-mirror').addEventListener('click', () => { void film(true); });
$('film-alone').addEventListener('click', () => { void film(false); });
$('delay').addEventListener('change', () => remember({ delay: known.delay = Number($('delay').value) }));
$('length').addEventListener('change', () => { if (recorder.mirror) remember({ length: known.length = Number($('length').value) }); });
$('go').addEventListener('click', () => { hush(); recorder.begin(Number($('delay').value) * 1000, Number($('length').value)); });
/** Several phones begin at the same time of day, because each of them knows it without a network. */
function planAt(clock) {
  hush();
  recorder.begin(clock - Date.now(), Number($('length').value), clock);
}
$('plan').addEventListener('click', () => planAt(nextMinute(Date.now())));
$('later').addEventListener('click', () => planAt(recorder.plan.clock + 60_000));
$('halt').addEventListener('click', () => recorder.halt());
$('height-change').addEventListener('click', () => { void askHeight(true).then(drawCamera); });

/** From the files with joints to the movement. */
async function calculate(files, mirror, notes = []) {
  recorder.close();
  const answer = await work('calc.solve', signal => engine.solve(files, { mirror, stature: height, signal }), () => { if (screen === 'camera') go('how', true); });
  if (!answer) return;
  // Which phone was left out matters: people will look what was the matter with it.
  const { notes: remarks, cameras } = answer.report, unused = mirror ? [] : files.map((_, track) => track).filter(track => !cameras.some(camera => camera.track === track));
  notes = [...unused.map(track => ['note.unused', { n: track + 1 }]), ...notes.map(note => [`note.${note}`]), ...remarks.filter(note => note !== 'size_unknown').map(note => [`reason.${note}`])];
  await present({ movements: [{ bytes: answer.motion, motion: parseMovement(answer.motion) }], marks: [], own: true, kept: false, notes, tracks: files }, true);
}

// ---- several phones -------------------------------------------------------------------------

function keepTrack(file) {
  recorder.close();
  tracks = [file];
  go('track', true);
}
$('track-share').addEventListener('click', async () => { if (await giveTrack(tracks[0]) === 'stored') tell('send.stored'); });
$('track-keep').addEventListener('click', () => go('gather'));
$('track-again').addEventListener('click', () => { void film(false); });
$('to-gather').addEventListener('click', () => { tracks = []; go('gather'); });
$('gather-add').addEventListener('click', () => $('gather-files').click());
$('gather-files').addEventListener('change', async () => {
  const files = await bytesOfFiles($('gather-files'));
  hush();
  try {
    for (const bytes of files) {
      const { track } = readFile(bytes);
      if (!track) throw new Trouble('trackWanted');
      if (tracks.some(other => other.length === track.length && other.every((v, i) => v === track[i]))) throw new Trouble('twice');
      if (tracks.length === MOST_PHONES) throw new Trouble('many');
      secondsOf(track);
      tracks.push(track);
    }
  } catch (error) { sorry(error instanceof Trouble ? error : new Trouble('file', {}, error)); }
  drawGathered();
});
/** Length of the recording of one phone, or an error when the file is damaged. */
function secondsOf(bytes) {
  const track = readTrack(bytes);
  if (track.count < 2 || bytes.length !== 40 + track.count * 104) throw new Trouble('file');
  return track.frame(track.count - 1).time;
}
function drawGathered() {
  $('gather-list').replaceChildren(...tracks.map((track, i) => {
    const drop = make('button', { type: 'button', className: 'bare', title: t('gather.drop', { n: i + 1 }), onclick: () => { tracks.splice(i, 1); drawGathered(); } }, sign('no'));
    drop.setAttribute('aria-label', drop.title);
    return make('li', { className: 'marked' }, make('b', { textContent: t('gather.file', { n: i + 1, seconds: speech.seconds(secondsOf(track)) }) }), drop);
  }));
  $('gather-go').disabled = tracks.length < 2;
  $('gather-add').disabled = tracks.length >= MOST_PHONES;
}
$('gather-go').addEventListener('click', async () => { if (await mayLeave() && await askHeight()) void calculate(tracks, false); });

// ---- opening -----------------------------------------------------------------------------------

async function bytesOfFiles(field) {
  const files = await Promise.all([...field.files].slice(0, MOST_PHONES + 1).map(async file => file.size > 8e6 ? new Uint8Array() : new Uint8Array(await file.arrayBuffer())));
  field.value = ''; // so that the same file can be chosen again
  return files;
}
function openFor(what) {
  purpose = what;
  go('open');
}
$('open-file').addEventListener('click', () => $('open-files').click());
$('open-files').addEventListener('change', async () => {
  const [bytes] = await bytesOfFiles($('open-files'));
  if (bytes) receive(() => readFile(bytes), 'file');
});
$('paste').addEventListener('submit', event => {
  event.preventDefault();
  receive(() => readText($('paste-text').value) ?? (() => { throw new Trouble('link'); })(), 'link');
});
/** Whatever somebody sent, for the purpose it was asked for. */
function receive(read, kind) {
  hush();
  let found;
  try { found = read(); } catch (error) { return sorry(error instanceof Trouble ? error : new Trouble(kind, {}, error)); }
  if (found.track) return sorry(new Trouble('trackHere'));
  $('paste-text').value = '';
  if (purpose === 'view') return void present({ ...found, own: false, kept: true });
  // Of a comparison, the place of the example takes the example and the other the attempt.
  slots[purpose] = purpose === 'example' ? found.movements[0] : found.movements.at(-1);
  history.back();
}

// ---- one movement --------------------------------------------------------------------------------

/** Shows one movement, or compares two. Whoever goes on with a part of what is shown loses nothing: "back" leads to it. */
async function present(what, instead = false) {
  if (!instead && !what.movements.some(one => shown?.movements.includes(one)) && !await mayLeave()) return;
  const before = shown;
  if (!presented.includes(what)) presented.push(what);
  use(what);
  if (what.movements.length === 1) return go('one', instead);
  if (!what.comparison) {
    const [first, second] = what.movements;
    what.comparison = await work('calc.compare', signal => engine.compare(first.bytes, second.bytes, { signal }).catch(error => { if (signal.aborted) throw error; return { refused: error }; }));
    if (!what.comparison) { use(before); return appear(screen); }
  }
  go('pair', instead);
}

const marks = {
  one: new Marks($('one-marks'), speech, marking('one')),
  pair: new Marks($('pair-marks'), speech, marking('pair')),
};
/** Frames of marks are those of the last movement; a player of two counts in steps. */
const stepOf = frame => screen === 'pair' ? Math.max(shown.comparison.matched.findIndex(([, attempt]) => attempt >= frame), 0) : frame;
const frameNow = () => screen === 'pair' ? shown.comparison.matched[player.frame]?.[1] ?? 0 : player.frame;
const rateOf = () => shown.movements.at(-1).motion.frameRate;
function marking(name) {
  const changed = () => { shown.kept = false; marks[name].show(shown.marks, rateOf()); if (name === 'pair') sendWords(); else player?.setMarks(shown.marks.map(mark => mark.frame)); };
  return {
    add({ joint, text }) {
      const mark = { joint, text, frame: frameNow() };
      shown.marks = [...shown.marks, mark].sort((a, b) => a.frame - b.frame);
      marks[name].clear();
      changed();
      marks[name].focus(shown.marks.indexOf(mark));
    },
    remove(mark) { shown.marks = shown.marks.filter(other => other !== mark); changed(); },
    see(mark) {
      if (!player) return;
      if (name === 'pair') choose(null);
      player.pause();
      player.seek(stepOf(mark.frame));
      player.select(mark.joint);
      marks[name].select(mark.joint);
      marks[name].at(mark.frame / rateOf());
      see(name);
    },
    choose(joint) { player?.select(joint); },
  };
}
/** Where the figure does not stay in view by itself, it comes back when it has something to show. */
const see = name => $(`${name}-player`).scrollIntoView({ block: 'nearest' });
function watch(name) {
  player.addEventListener('joint', event => marks[name].select(event.detail.joint));
  player.addEventListener('time', () => marks[name].at(frameNow() / rateOf()));
}

/** The first frame that has nearly as much of the body as any other. */
function firstWhole({ frames, state }) {
  const there = Array.from({ length: frames }, (_, f) => state.subarray(f * JOINTS, (f + 1) * JOINTS).filter(Boolean).length), most = Math.max(...there);
  return there.findIndex(count => count >= most - 1);
}
function drawOne() {
  const [{ motion }] = shown.movements, compare = example && example !== shown.movements[0];
  say($('one-title'), t(shown.own || shown.id ? 'view.own' : 'view.received'));
  $('one-unknown').hidden = !!(shown.own || shown.id);
  for (const node of document.querySelectorAll('.one-history')) node.hidden = location.hash.length < 2;
  $('one-notes').replaceChildren(...(shown.notes ?? []).filter(([key]) => speech.has(key)).map(([key, values]) => make('li', { className: 'card', textContent: t(key, values) })));
  $('one-with').hidden = !compare;
  $('one-try').hidden = !!compare || shown.own;
  $('one-example').hidden = !$('one-try').hidden || example === shown.movements[0];
  // One button on each screen is the usual next step.
  $('one-send').classList.toggle('main', $('one-with').hidden && $('one-try').hidden);
  $('one-again').hidden = !shown.own;
  if (!player) {
    player = new MotionPlayer($('one-player'), { words: speech.player() });
    watch('one');
    // At the very beginning too little may have been measured to show a figure.
    if (player.show(motion) && !player.playing) player.seek(firstWhole(motion));
    player.setMarks(shown.marks.map(mark => mark.frame));
  } else player.setWords(speech.player());
  marks.one.show(shown.marks, motion.frameRate);
  $('one-facts').replaceChildren(...[['facts.seconds', speech.seconds(motion.duration)], ['facts.cameras', speech.number(motion.cameras)], ['facts.error', speech.length(motion.errorMm)], ['facts.measured', speech.percent(motion.measuredPercent)]]
    .flatMap(([key, value]) => [make('dt', { textContent: t(key) }), make('dd', { textContent: value })]));
  say($('one-body'), t(motion.standard ? 'facts.body' : 'facts.ownBody'));
  // What the solver was given, for whoever measures how exact this is (docs/motion-field-test.md).
  $('one-tracks').replaceChildren(...shown.tracks ? [make('button', { type: 'button', textContent: `${shown.tracks.length} × RGK`, onclick: () => keepTracks(shown.tracks) })] : []);
}
$('one-with').addEventListener('click', () => { void present({ movements: [example, shown.movements[0]], marks: shown.marks, own: true, kept: shown.kept }); });
$('one-try').addEventListener('click', () => { [example] = shown.movements; go('how'); });
$('one-example').addEventListener('click', () => { [example] = shown.movements; go('how'); });

// ---- two movements ------------------------------------------------------------------------------------

let looked = [];
/** Repeats the stretch of one difference, or ends that. */
function choose(finding) {
  player?.setFinding(finding);
  pressed(finding);
}
function pressed(finding) {
  for (const { button, about } of looked) button.setAttribute('aria-pressed', String(about === finding));
  $('pair-whole').hidden = !finding;
}
const row = (about, time, ...lines) => {
  const button = make('button', { type: 'button', className: 'found', onclick: () => {
    choose(button.getAttribute('aria-pressed') === 'true' ? null : about);
    see('pair');
  } }, make('small', { textContent: time }), ...lines);
  button.setAttribute('aria-pressed', 'false');
  looked.push({ button, about });
  return make('li', {}, button);
};
function sendWords() { say($('pair-send-text'), t(shown.marks.length ? 'mark.send' : 'view.send')); }

function drawPair() {
  const [first, second] = shown.movements, { refused, matched, turns, findings = [], pace, tempo = [], only = [], limits = [], notes = [] } = shown.comparison, rate = second.motion.frameRate, before = player?.finding;
  for (const id of ['pair-player', 'pair-marks', 'pair-found', 'pair-only', 'pair-tempo', 'pair-send', 'pair-save']) $(id).hidden = !!refused;
  $('pair-refused').hidden = !refused;
  for (const node of document.querySelectorAll('.one-history')) node.hidden = location.hash.length < 2;
  if (refused) {
    $('pair-notes').replaceChildren();
    for (const id of ['pair-hardly', 'pair-unseen']) $(id).hidden = true;
    return say($('pair-why'), speech.sorry(refused));
  }
  looked = [];
  $('pair-list').replaceChildren(...findings.map(finding => row(finding, timeWords(speech, finding, matched, rate), ...finding.differences.map(one => differenceWords(speech, one)).flatMap(({ text, limit }) => [make('b', { textContent: text }), make('small', { textContent: limit })]))));
  $('tempo-list').replaceChildren(...tempo.map(part => row(part, timeWords(speech, part, matched, rate), make('b', { textContent: tempoWords(speech, part) }))));
  $('only-list').replaceChildren(...only.map(part => row(part, timeWords(speech, part, matched, rate), make('b', { textContent: onlyWords(speech, part, [first.motion.frameRate, rate]) }))));
  $('pair-none').hidden = findings.length > 0;
  // To have found nothing says little when little was compared.
  say($('pair-none'), t(notes.includes('little_compared') ? 'reason.little_compared' : only.length || notes.includes('part_only') ? 'pair.noneBoth' : 'pair.none'));
  $('pair-judge').hidden = !findings.length && !tempo.length && !only.length && !pace;
  $('pair-only').hidden = !only.length;
  $('pair-tempo').hidden = !tempo.length && !pace;
  $('pair-pace').hidden = !pace;
  say($('pair-pace'), pace ? paceWords(speech, pace) : '');
  $('pair-parts').hidden = !pace || !tempo.length;
  $('pair-notes').replaceChildren(...notes.filter(note => ['part_only', 'body_unseen'].includes(note)).map(note => `reason.${note}`).filter(key => speech.has(key)).map(key => make('li', { className: 'card', textContent: t(key) })));
  const { hardly, ends } = unseenJoints(speech, limits);
  for (const [id, key, joints] of [['pair-hardly', 'pair.hardly', hardly], ['pair-unseen', 'pair.unseen', ends]]) {
    $(id).hidden = !joints.length;
    say($(id), joints.length ? t(key, { joints: speech.list(joints) }) : '');
  }
  if (!player) {
    player = new PairPlayer($('pair-player'), { words: speech.player(true) });
    watch('pair');
    player.addEventListener('finding', event => pressed(event.detail.finding));
    player.show(first.motion, second.motion, matched, { turns });
    player.setMarks(findings);
  } else player.setWords(speech.player(true));
  pressed(before ?? null);
  marks.pair.show(shown.marks, rate);
  sendWords();
}
$('pair-whole').addEventListener('click', () => choose(null));
for (const [id, k] of [['see-example', 0], ['see-attempt', 1]]) $(id).addEventListener('click', () => { void present({ movements: [shown.movements[k]], marks: [], own: shown.own && k === 1, kept: k === 0 || shown.kept }); });
$('pair-again').addEventListener('click', () => { [example] = shown.movements; go('how'); });

const slotNames = { example: 'pair.example', attempt: 'pair.attempt' };
function drawSlots() {
  void shelf.list().then(rows => {
    const saved = rows.map(opened).filter(Boolean);
    for (const [name, title] of Object.entries(slotNames)) {
      const movement = slots[name], kept = saved.map(({ movements }) => name === 'example' ? movements[0] : movements.at(-1));
      const line = make('div', { className: 'shelf' }, ...kept.map(one => { const button = make('button', { type: 'button', onclick: () => { slots[name] = one; drawSlots(); } }, thumbnail(one.motion)); button.setAttribute('aria-label', `${t(title)}: ${t('saved.one', { seconds: speech.seconds(one.motion.duration) })}`); return button; }));
      $(`slot-${name}`).replaceChildren(make('div', { className: 'slot' }, movement ? thumbnail(movement.motion) : make('span', { className: 'blank' }), make('h2', { textContent: t(title) }), make('p', { textContent: movement ? speech.seconds(movement.motion.duration) : t('pair.empty') }),
        make('div', { className: 'row' }, make('button', { type: 'button', textContent: t('pair.file'), onclick: () => openFor(name) }), ...name === 'attempt' ? [make('button', { type: 'button', textContent: t('pair.record'), onclick: () => { example = slots.example ?? null; go('how'); } })] : [])),
        ...kept.length ? [make('p', { className: 'quiet', textContent: t('pair.saved') }), line] : []);
    }
    $('choose-go').disabled = !slots.example || !slots.attempt;
  });
}
$('choose-go').addEventListener('click', () => { void present({ movements: [slots.example, slots.attempt], marks: [], own: false, kept: true }); });

// ---- sending -----------------------------------------------------------------------------------------------

const sender = new Sender({ speech, engine, onSent: keep });
for (const id of ['one-send', 'pair-send']) $(id).addEventListener('click', () => sender.open(shown.movements.map(({ bytes }) => bytes), shown.marks));
for (const id of ['one-save', 'pair-save']) $(id).addEventListener('click', () => { void save(); });
$('one-again').addEventListener('click', () => go('how'));

// ---- the page as a whole --------------------------------------------------------------------------------------

function translate() {
  Object.assign(document.documentElement, { lang: speech.tag, dir: speech.direction });
  document.title = `rangle — ${t('app.title')}`;
  for (const node of document.querySelectorAll('[data-t]')) say(node, t(node.dataset.t));
  for (const node of document.querySelectorAll('[data-label]')) node.setAttribute('aria-label', t(node.dataset.label));
  $('delay').replaceChildren(...DELAYS.map(n => new Option(speech.seconds(n, 0), n, false, n === (known.delay ?? DELAYS[0]))));
  for (const option of $('length').options) option.textContent = speech.seconds(Number(option.value), 0);
  if ($('working').what) say($('working-text'), t($('working').what));
  if (!$('sorry').hidden) say($('sorry-text'), speech.sorry($('sorry').problem));
}
async function speak(code) {
  await learn(code);
  // Somebody may have chosen another one while this one was loaded.
  if ($('language').value !== code) return;
  speech = new Speech(code, tags);
  for (const one of [recorder, sender, marks.one, marks.pair]) one.speech = speech;
  translate();
  sender.write();
  draw[screen]?.();
}

function begin() {
  $('late').remove();
  $('back').append(sign('back'), make('span', { textContent: '' }));
  $('back').lastChild.dataset.t = 'app.back';
  for (const node of document.querySelectorAll('[data-sign]')) node.prepend(sign(node.dataset.sign));
  for (const [id, name] of [['chip-person', 'person'], ['chip-mirror', 'mirror']]) { $(id).querySelector('.mark').append(sign(name)); $(id).style.setProperty('--body', BODIES[name === 'mirror' ? 'reflection' : name]); }
  $('draw-mirror').append(drawMirror());
  $('draw-phones').append(drawPhones());
  $('language').append(...Object.entries(LANGUAGES).map(([code, name]) => new Option(name, code, false, code === speech.code)));
  $('language').addEventListener('change', () => { remember({ language: $('language').value }); void speak($('language').value); });
  $('back').addEventListener('click', () => history.back());
  $('sorry-close').addEventListener('click', hush);
  $('to-how').addEventListener('click', () => { example = null; go('how'); });
  $('to-open').addEventListener('click', () => openFor('view'));
  $('to-choose').addEventListener('click', () => go('choose'));
  translate();
  $('main').hidden = false;
  history.replaceState({ screen: 'start' }, '');
  if (location.hash.length < 2) return appear('start');
  // What came with the link. "Back" leads to the start from there.
  screen = 'start';
  try {
    const found = readText(location.hash);
    if (!found) throw new Trouble('link');
    void present({ ...found, own: false, kept: true });
  } catch (error) {
    appear('start');
    sorry(error instanceof Trouble ? error : new Trouble('link', {}, error));
  }
}
void learn(speech.code).then(begin);
