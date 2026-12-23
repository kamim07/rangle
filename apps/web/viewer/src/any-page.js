import { BODIES, drawMirror, drawPhones, sign, thumbnail } from './any-draw.js';
import { AnyEngine, stopped, unanswered } from './any-engine.js';
import { differenceWords, onlyWords, paceWords, tempoWords, timeWords, unseenJoints } from './any-findings.js';
import { LANGUAGES, learn } from './any-languages.js';
import { Marks } from './any-marks.js';
import { parseMovement, readFile, readText } from './any-pack.js';
import { nextMinute, Recorder } from './any-record.js';
import { copyLink, giveTrack, keepTracks, Sender } from './any-send.js';
import { languageFor, Speech } from './any-speech.js';
import { forgetAll, onForgotten, recall, remember, Shelf } from './any-store.js';
import { Trouble } from './any-trouble.js';
import { MIRROR } from './any-two.js';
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
 *   shown    { movements: [{ bytes, motion, received }], marks, notes, example, id, saved, stored, comparison }
 *            one movement, or the example and the attempt. received says that a
 *            movement or a mark came with a link or a file, so anybody may have
 *            made it. notes are remarks of the solver, example is what this
 *            attempt was recorded for. id, saved and stored are there when it is
 *            on the shelf of any-store.js, or should be.
 *   example  the movement that the next recording is compared with
 *
 * Whatever somebody records or marks here is written on the device at once and
 * stays in the list on the start screen until somebody deletes it. So no screen
 * has to ask whether something may be lost, apart from the one with the camera.
 */

const LENGTHS = [4, 6, 8, 10], DELAYS = [10, 5]; // seconds, the usual one first; three metres take longer than somebody thinks
const TOGETHER = [10, 15]; // seconds that several phones record: their clocks differ, and what they have in common has to be long enough
const MOST_PHONES = 4;
const PROGRAMS = 60e6; // bytes that a device stores for recording, as long as the exact number is not known

const known = recall(), tags = [...navigator.languages ?? [navigator.language ?? 'en']];
let speech = new Speech(LANGUAGES[known.language] ? known.language : languageFor(tags), tags);
const t = (key, values) => speech.say(key, values);

const shelf = new Shelf(), engine = new AnyEngine();
const offline = Offline.start();
let stays = false; // whether the programs stay on this device
void offline.then(store => { stays = !!store; });
const presented = []; // what the way back through the screens may lead to; null for what was deleted
const handed = new Set(); // what was given to another app or stored as a file, by its id
let shown = null, example = null, player = null, hero = null, track = null, tracks = [], screen = '', here = null, busy = null, purpose = 'view', slots = {};
let height = known.height >= 0.7 && known.height <= 2.3 ? known.height : null;

const fresh = () => ({ id: `${Date.now()}-${Math.random()}`, saved: Date.now() });
const same = (a, b) => a.length === b.length && a.every((v, i) => v === b[i]);
/** One movement as it is written on the device, and as it is shown. An entry that does not say where it came from is not believed to be from here. */
const partOf = ({ bytes, received }) => ({ bytes, received });
const movementOf = ({ bytes, received = true }) => ({ bytes, received, motion: parseMovement(bytes) });
/** What came with a link or a file. Nobody knows who made it, so it always looks received. */
const received = ({ movements, marks }) => ({ movements: movements.map(one => ({ ...one, received: true })), marks: marks.map(mark => ({ ...mark, received: true })) });

// ---- screens -------------------------------------------------------------------------

/** What has to be drawn anew whenever a screen appears or the language changes. */
const draw = {
  start() { void drawSaved(); drawStored(); startHero(); },
  how() {
    $('draw-mirror').replaceChildren(drawMirror(length => speech.metres(length)));
    say($('how-phone'), t('how.mirror.phone', { phone: speech.metres(MIRROR.phone), aside: speech.metres(MIRROR.aside) }));
    say($('how-person'), t('how.mirror.person', { person: speech.metres(MIRROR.person) }));
    // What the recording will be compared with.
    $('how-example').hidden = !example;
    if (example) $('how-example').replaceChildren(thumbnail(example.motion), make('b', { textContent: t('pair.example') }), ` ${speech.seconds(example.motion.duration)}`);
    // Many people pay for every megabyte, so they hear of it before it is loaded.
    aboutPrograms(({ size, complete }) => { $('how-load').hidden = complete; say($('how-load'), t('how.load', { size: speech.megabytes(size) })); });
  },
  camera() { drawCamera(); },
  track() { say($('track-state'), t(shelf.loose.has(track.id) ? 'saved.not' : 'saved.done')); },
  gather: drawGathered,
  choose: drawSlots,
  one: drawOne,
  pair: drawPair,
};
/** Screens that show something which is gone after the page was loaded again. */
const empty = { camera: () => recorder.phase === 'closed', track: () => !track, one: () => shown?.movements.length !== 1, pair: () => !shown?.comparison };

function appear(name) {
  if (empty[name]?.()) name = 'start';
  if (name !== screen) marks[screen]?.finish();
  if (screen === 'camera' && name !== 'camera') recorder.close();
  if (name !== 'one' && name !== 'pair') { player?.dispose(); player = null; }
  if (name !== 'start') { hero?.dispose(); hero = null; }
  if ($('ask').open) $('ask').close('no');
  screen = name;
  settle();
  $('back').hidden = name === 'start';
  hush();
  say($('said'), '');
  draw[name]?.();
  scrollTo(0, 0);
  $(name).querySelector('[tabindex="-1"]:not([hidden])')?.focus({ preventScroll: true });
}
/** A calculation covers the screen it belongs to. Whoever cannot see it is told by the focus. */
function settle() {
  const covered = !$('working').hidden;
  for (const section of document.querySelectorAll('.screen')) section.hidden = section.id !== (busy ? 'working' : screen);
  if (busy && !covered) $('working-text').focus({ preventScroll: true });
}
/** Goes to a screen. With instead, "back" does not return to the one before. */
function go(name, instead = false) {
  here = { screen: name, item: presented.indexOf(shown) };
  if (screen !== name || name === 'one' || name === 'pair') history[instead ? 'replaceState' : 'pushState'](here, '');
  appear(name);
}
/** Goes back to the screen before, and says something there. */
let there = null;
function leave(act) {
  there = act;
  history.back();
}
addEventListener('popstate', ({ state }) => {
  // A recording or a calculation covers the screen to which this would lead, so it is stopped and nothing else.
  if (busy || losing()) {
    history.pushState(here, '');
    return void stop();
  }
  if (unlinked) history.replaceState(state, '', location.pathname);
  here = state;
  if (['one', 'pair'].includes(state?.screen)) use(presented[state.item] ?? null);
  appear(state?.screen ?? 'start');
  there?.();
  there = null;
});
/** From now on this is what is shown. A mark that somebody has begun still belongs to what was shown before. */
function use(what) {
  if (what !== shown) {
    marks[screen]?.finish();
    for (const one of Object.values(marks)) one.reset();
  }
  shown = what;
  player?.dispose();
  player = null;
}
// Another link pasted into the same tab changes only the part behind "#".
addEventListener('hashchange', () => { if (location.hash.length > 1) location.reload(); });
/** Whether the link was taken out of the address, because what it holds was deleted. */
let unlinked = false;
function unlink() {
  unlinked = true;
  history.replaceState(history.state, '', location.pathname);
}

function hush() { $('sorry').hidden = true; }
/** Says what did not work. again, if given, tries once more. */
function sorry(error, again = null) {
  // Whoever looks for the reason finds it on the console.
  if (error.cause ?? !(error.key || error.reason)) console.error(error.cause ?? error);
  Object.assign($('sorry'), { problem: error, again });
  $('sorry-again').hidden = !again;
  // Browsers inside other apps often have no camera. The link leads to one that has.
  for (const id of ['sorry-elsewhere', 'sorry-copy']) $(id).hidden = !/^camera\.(old|denied|failed)$/.test(error.key);
  $('sorry-link').hidden = true;
  say($('sorry-text'), speech.sorry(error));
  $('sorry').hidden = false;
  $('sorry').scrollIntoView({ block: 'nearest' });
}
let silence;
function tell(key) {
  say($('said'), t(key));
  clearTimeout(silence);
  silence = setTimeout(() => say($('said'), ''), 6000);
}
$('sorry-again').addEventListener('click', () => { const { again } = $('sorry'); hush(); again(); });
$('sorry-copy').addEventListener('click', async () => tell(await copyLink(location.href, $('sorry-link')) ? 'trouble.copied' : 'send.byHand'));

/** Asks before something that cannot be undone. */
function sure(question, yes, no = 'app.cancel') {
  say($('ask-text'), t(question));
  say($('ask-yes'), t(yes));
  say($('ask-no'), t(no));
  $('ask').returnValue = 'no';
  $('ask').showModal();
  // The event of an earlier question can arrive while this one is already open.
  return new Promise(resolve => $('ask').onclose = () => { if (!$('ask').open) resolve($('ask').returnValue === 'yes'); });
}
/** What would be lost with this page: a recording whose joints are not found yet, words that are being written, and what this device could not store. */
addEventListener('beforeunload', event => {
  if (losing() || marks[screen]?.begun || [...shelf.loose.keys()].some(id => !handed.has(id))) event.preventDefault();
});

// ---- work that takes a while ------------------------------------------------------------

/** Runs act(signal) and shows what it is doing. */
async function work(key, act) {
  const control = busy = new AbortController();
  progress(key);
  settle();
  try { return await act(control.signal); } finally { if (busy === control) { busy = null; settle(); } }
}
function progress(key, value, all) {
  say($('working-text'), t(key));
  $('working').what = key;
  if (all) Object.assign($('working-progress'), { max: all, value }); else $('working-progress').removeAttribute('value');
}
/** The pictures of a recording are in memory only. Until the joints are found, it ends with this page. */
const losing = () => ['recording', 'finding'].includes(recorder.phase);
/** What "cancel" does during a calculation, and "back" as well. */
async function stop() {
  if (!losing()) return busy?.abort(stopped());
  if ($('ask').open || !await sure('live.leave', 'saved.yes', 'live.on')) return;
  if (losing()) { busy = null; recorder.close(); }
  history.back();
}
$('working-stop').addEventListener('click', () => { void stop(); });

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

/** One line of the list: what it is, when it was made and where it came from. */
function entry(row) {
  const { id, saved, track: own, files, example: given } = row, date = speech.date(saved);
  let kind, picture = sign('record'), open, facts = [];
  if (own) [kind, open] = [t('saved.track', { seconds: speech.seconds(secondsOf(own)) }), () => { track = row; go('track'); }];
  else if (files) [kind, open] = [t('saved.take', { seconds: speech.seconds(secondsOf(files[0])) }), () => { void calculate(row); }];
  else {
    const what = opened(row), last = what.movements.at(-1), two = what.movements.length > 1;
    kind = two ? t('saved.two') : t('saved.one', { seconds: speech.seconds(last.motion.duration) });
    picture = thumbnail(last.motion);
    open = () => { void present(what); };
    facts = [...last.received ? [t('view.from')] : [], ...given && !two ? [t('saved.with')] : [], ...what.marks.length ? [t('saved.marks', { n: what.marks.length })] : []];
  }
  if (shelf.loose.has(id)) facts.push(t('saved.not'));
  const drop = make('button', { type: 'button', className: 'bare', title: t('saved.delete', { date }), onclick: async () => { if (await sure('saved.sure', 'saved.yes')) await remove(id); void drawSaved(); } }, sign('no'));
  drop.setAttribute('aria-label', drop.title);
  return make('li', { className: 'kept' }, make('button', { type: 'button', onclick: open }, picture, make('span', {}, make('b', { textContent: kind }), make('small', { textContent: [date, ...facts].join(' · ') }))), drop);
}
async function drawSaved() {
  const rows = await shelf.list();
  // One that cannot be read any more must not hide the others.
  $('saved-list').replaceChildren(...rows.flatMap(row => { try { return [entry(row)]; } catch (error) { console.error(error); return []; } }));
  $('saved').hidden = !rows.length;
  $('drop-all').hidden = deleted && !rows.length;
}
/** What is on the shelf, as it is shown. Whoever opens it twice finds the same, with the marks set meanwhile. */
function opened({ id, saved, movements, marks: list, notes, example: given }) {
  return presented.find(one => one?.id === id) ?? { id, saved, stored: !shelf.loose.has(id), movements: movements.map(movementOf), marks: list, notes, example: given && movementOf(given) };
}
/** Puts something on the shelf, or writes there what has changed. Resolves to whether it is on the device now. */
async function store(what) {
  if (!what.id) Object.assign(what, fresh());
  const { id, saved, movements, marks: list, notes, example: given } = what;
  what.stored = await shelf.save({ id, saved, movements: movements.map(partOf), marks: list, notes, example: given && partOf(given) });
  if (what === shown && marks[screen]) drawKept();
  return what.stored;
}
/** Deletes something. "Forward" must not lead to it any more, and neither may loading the page again. */
async function remove(id) {
  try { await shelf.delete(id); } catch (error) { return sorry(error); }
  presented.forEach((one, i) => {
    if (one?.id !== id) return;
    if (one.linked) unlink();
    presented[i] = null;
  });
  if (track?.id === id) { tracks = tracks.filter(one => !same(one, track.track)); track = null; }
}
/** On the screen of a movement: whether it is on this device, and what can be done about it. */
function drawKept() {
  const { id, stored } = shown, open = id && stored !== undefined;
  $(`${screen}-save`).hidden = !!id && stored !== false;
  $(`${screen}-drop`).hidden = $(`${screen}-state`).hidden = !open;
  say($(`${screen}-state`), open ? t(stored ? 'saved.done' : 'saved.not') : '');
}

/** The programs that a recording needs: the store that keeps them, if there is one, whether they are in it, and their size in bytes. */
async function programs() {
  const all = await offline, groups = all && await all.status().catch(() => null), large = groups ? ['engine', 'pose'].filter(name => groups[name]) : [];
  return { possible: !!groups, size: large.reduce((sum, name) => sum + groups[name].bytes, 0) || MEGABYTES * 1e6, some: large.some(name => groups[name].stored), complete: large.length === 2 && large.every(name => groups[name].complete) };
}
/** Hands that to write. A slow first visit has to load the pages before anything is known, and meanwhile an estimate has to do. */
function aboutPrograms(write) {
  const guess = setTimeout(write, 1000, { possible: true, size: PROGRAMS });
  void programs().then(now => { clearTimeout(guess); write(now); });
}
let dropped = false, deleted = false; // whether the programs were deleted on this page, or everything
function drawStored() {
  $('stored').hidden = false;
  aboutPrograms(({ possible, size, some = false, complete = false }) => {
    // After deleting, the next visit stores the page itself again. Nothing more can be stored before it.
    $('keep').hidden = dropped || !possible || complete;
    $('drop').hidden = dropped || !some;
    $('stored-title').hidden = dropped;
    say($('stored-text'), deleted ? `${t('stored.gone')} ${t('stored.left')}` : dropped ? t('stored.gone') : t(!possible ? 'stored.impossible' : complete ? 'stored.all' : 'stored.none', { size: speech.megabytes(size) }));
  });
}
$('keep').addEventListener('click', async () => {
  $('keep').disabled = true;
  $('stored-progress').hidden = false;
  $('stored-progress').removeAttribute('value');
  try {
    await (await offline)?.keep(['engine', 'pose'], { progress: (now, all) => { Object.assign($('stored-progress'), { max: all, value: now }); say($('stored-text'), loading(now, all)); } });
  } catch (error) { sorry(error); } finally {
    $('keep').disabled = false;
    $('stored-progress').hidden = true;
    drawStored();
  }
});
const loading = (now, all) => t('stored.load', { done: speech.megabytes(now), all: speech.megabytes(all) });
$('drop').addEventListener('click', async () => {
  await (await offline)?.forget();
  dropped = true;
  drawStored();
});
$('drop-all').addEventListener('click', async () => {
  if (!await sure('stored.sure', 'saved.yes')) return;
  // What people have made goes first, because the programs may still be on their way.
  await forgetAll(shelf);
  wipe();
  await (await offline)?.forget().catch(() => {});
  dropped = deleted = true;
  draw.start();
});
/** Everything was deleted, here or in another tab. What this page still holds in memory and in its address goes as well. */
function wipe() {
  for (const one of Object.values(marks)) one.reset();
  presented.length = 0;
  tracks = [];
  slots = {};
  shown = example = track = height = null;
  for (const name of Object.keys(known)) delete known[name];
  for (const id of ['paste-text', 'height-field']) $(id).value = '';
  sender.forget();
  unlink();
  history.replaceState(here = { screen: 'start' }, '');
  appear('start');
}
onForgotten(() => {
  dropped = deleted = true;
  if (!busy && !losing()) wipe();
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
    say($('opening-text'), `${loading(now, all)}${stays ? ` ${t('stored.once')}` : ''}`);
  },
  onTracks(files, notes) {
    busy = null;
    if (!recorder.mirror) return keepTrack(files[0]);
    // Calculating can take minutes, and phones close pages meanwhile. So what the camera saw is on the device first.
    const take = { ...fresh(), files, mirror: true, notes, height, example: example && partOf(example) };
    void shelf.save(take);
    void calculate(take);
  },
  onTrouble(error, over) {
    busy = null;
    if (over && screen === 'camera') return leave(() => sorry(error));
    settle();
    drawCamera();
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
  // The button that was pressed is gone. Whoever works with keys or a screen reader goes on with the one in its place.
  if (!document.activeElement?.offsetParent) $({ opening: 'opening-text', ready: mirror ? 'go' : 'plan', counting: 'halt', recording: 'halt' }[phase])?.focus({ preventScroll: true });
}
async function film(mirror) {
  // Asked for in front of the mirror, where this phone calculates. Several phones ask only the one that does.
  if (mirror && !await askHeight()) return;
  const choice = mirror ? LENGTHS : TOGETHER, chosen = known.length;
  $('length').replaceChildren(...choice.map(n => new Option(speech.seconds(n, 0), n, false, n === (mirror ? choice.includes(chosen) ? chosen : 6 : choice[0]))));
  $('opening-progress').removeAttribute('value');
  const opening = recorder.open(mirror);
  go('camera');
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

/**
 * From the files with joints to the movement. take is { files, mirror, notes,
 * height, example }, and has an id if it is on the shelf: there it waits as
 * "not calculated yet" until a movement takes its place, or the solver has said
 * that none will come out.
 */
async function calculate(take) {
  const { id, saved, files, mirror, height: stature, example: given } = take;
  let answer;
  recorder.close();
  try { answer = await work('calc.solve', signal => engine.solve(files, { mirror, stature, signal })); } catch (error) {
    const open = unanswered(error), cancelled = error.reason === 'engine_stopped';
    if (id && !open) await remove(id);
    const tellWhy = () => { if (!cancelled) sorry(error, open ? () => { void calculate(take); } : null); else if (id) tell('saved.later'); };
    return screen === 'camera' ? leave(tellWhy) : tellWhy();
  }
  // Which phone was left out matters: people will look what was the matter with it.
  const { notes: remarks, cameras } = answer.report, unused = mirror ? [] : files.map((_, track) => track).filter(track => !cameras.some(camera => camera.track === track));
  const notes = [...unused.map(track => ['note.unused', { n: track + 1 }]), ...(take.notes ?? []).map(note => [`note.${note}`]), ...remarks.filter(note => note !== 'size_unknown').map(note => [`reason.${note}`])];
  const what = { ...id ? { id, saved } : fresh(), movements: [movementOf({ bytes: answer.motion, received: false })], marks: [], notes, example: given && movementOf(given), files };
  const written = store(what);
  await present(what, screen === 'camera');
  await written;
}

// ---- several phones -------------------------------------------------------------------------

function keepTrack(file) {
  recorder.close();
  track = { ...fresh(), track: file };
  tracks = [file];
  void shelf.save(track).then(() => { if (screen === 'track') draw.track(); });
  go('track', true);
}
$('track-share').addEventListener('click', async () => {
  const { id } = track, way = await giveTrack(track.track);
  if (way) handed.add(id);
  if (way === 'stored') tell('send.stored');
});
$('track-keep').addEventListener('click', () => {
  if (!tracks.some(one => same(one, track.track))) tracks = [track.track, ...tracks].slice(0, MOST_PHONES);
  go('gather');
});
$('track-again').addEventListener('click', () => { void film(false); });
$('to-gather').addEventListener('click', () => go('gather'));
$('gather-add').addEventListener('click', () => $('gather-files').click());
/** Puts the file of one phone to those that belong together. */
function gather(file) {
  if (tracks.some(other => same(other, file))) throw new Trouble('twice');
  if (tracks.length === MOST_PHONES) throw new Trouble('many');
  secondsOf(file);
  tracks.push(file);
}
$('gather-files').addEventListener('change', async () => {
  const files = await bytesOfFiles($('gather-files'));
  hush();
  try {
    for (const bytes of files) {
      const found = readFile(bytes).track;
      if (!found) throw new Trouble('trackWanted');
      gather(found);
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
  const enough = tracks.length > 1, full = tracks.length >= MOST_PHONES;
  $('gather-go').disabled = !enough;
  $('gather-add').disabled = full;
  $('gather-add').classList.toggle('main', !enough);
  $('gather-go').classList.toggle('main', enough);
  // What this device has recorded itself is here already, also when the page was closed meanwhile.
  void shelf.list().then(rows => {
    const own = rows.filter(row => row.track && !tracks.some(one => same(one, row.track)));
    $('gather-here').hidden = !own.length || full;
    $('gather-own').replaceChildren(...own.map(row => make('button', { type: 'button', textContent: `${speech.date(row.saved)} · ${speech.seconds(secondsOf(row.track))}`, onclick: () => { tracks.push(row.track); drawGathered(); } })));
  });
}
$('gather-go').addEventListener('click', async () => { if (await askHeight()) void calculate({ files: tracks, mirror: false, height, example: example && partOf(example) }); });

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
  $('paste-text').value = '';
  if (found.track) {
    // The file of one of several phones. There is only one place where it is of use.
    try { gather(found.track); } catch (error) { if (error.key !== 'twice') return sorry(error instanceof Trouble ? error : new Trouble('file', {}, error)); }
    return go('gather');
  }
  if (purpose === 'view') return void present(received(found));
  slots[purpose] = placed(purpose, received(found));
  history.back();
}

// ---- one movement --------------------------------------------------------------------------------

/** Shows one movement, or compares two. */
async function present(what, instead = false) {
  if (what.movements.length > 1 && !what.comparison) {
    const [first, second] = what.movements, comparison = await work('calc.compare', signal => engine.compare(first.bytes, second.bytes, { signal })).catch(refused => ({ refused }));
    // Whoever stops it is where they were before.
    if (comparison.refused?.reason === 'engine_stopped' && ['one', 'choose'].includes(screen)) return appear(screen);
    // Without a comparison there is still something to see: the attempt, and what the teacher has marked in it.
    what.comparison = comparison;
  }
  if (!presented.includes(what)) presented.push(what);
  use(what);
  go(what.movements.length > 1 ? 'pair' : 'one', instead);
}

const marks = {
  one: new Marks($('one-marks'), speech, marking('one')),
  pair: new Marks($('pair-marks'), speech, marking('pair')),
};
/** Frames of marks are those of the last movement; a player of two counts in steps. */
const matchedNow = () => screen === 'pair' ? shown.comparison.matched : null;
const stepOf = frame => matchedNow() ? Math.max(matchedNow().findIndex(([, attempt]) => attempt >= frame), 0) : frame;
const frameNow = () => matchedNow() ? matchedNow()[player.frame]?.[1] ?? 0 : player.frame;
const rateOf = () => shown.movements.at(-1).motion.frameRate;
function marking(name) {
  const changed = () => {
    marks[name].show(shown.marks, rateOf());
    if (!matchedNow()) player?.setMarks(shown.marks.map(mark => mark.frame));
    drawFrom();
    drawNext();
    void store(shown);
  };
  return {
    add(mark) {
      shown.marks = [...shown.marks, mark].sort((a, b) => a.frame - b.frame);
      Object.assign(marks[name], { open: false }).clear();
      changed();
      marks[name].focus(shown.marks.indexOf(mark));
    },
    async remove(mark) {
      if (!await sure('mark.sure', 'saved.yes')) return;
      shown.marks = shown.marks.filter(other => other !== mark);
      changed();
      marks[name].rest();
    },
    see(mark) {
      if (!player) return;
      if (matchedNow()) choose(null);
      player.pause();
      player.seek(stepOf(mark.frame));
      player.select(mark.joint);
      marks[name].select(mark.joint);
      marks[name].at(mark.frame);
      see(name);
    },
    choose(joint) { player?.select(joint); },
    form() {
      if (marks[name].open) player?.pause();
      drawNext();
    },
  };
}
/** Where the figure does not stay in view by itself, it comes back when it has something to show. */
const see = name => $(`${name}-player`).scrollIntoView({ block: 'nearest' });
function watch(name) {
  // Whoever taps a joint means the moment at which they saw it.
  player.addEventListener('joint', ({ detail: { joint } }) => { if (joint >= 0) player.pause(); marks[name].select(joint, true); });
  player.addEventListener('time', () => { if (!player.playing) marks[name].at(frameNow()); });
}

/** Says what here came from somebody else, on every screen and each time. Of one movement the heading says it as well. */
function drawFrom() {
  const [first, second] = shown.movements, marked = shown.marks.some(mark => mark.received);
  if (!second) return void ($('one-unknown').hidden = !first.received && !marked);
  const parts = [[first.received, 'pair.example'], [second.received, 'pair.attempt'], [marked, 'mark.title']].flatMap(([is, key]) => is ? [t(key)] : []);
  $('pair-unknown').hidden = !parts.length;
  say($('pair-unknown'), parts.length ? t('pair.received', { parts: speech.list(parts) }) : '');
}
/** What the movement that is shown is compared with, if there is anything. */
const against = () => shown.example ?? (example === shown.movements[0] ? null : example);
/** The usual next step of whoever is in front of the screen is its only orange button, and the first one. */
function drawNext() {
  const { movements, marks: all, comparison } = shown, refused = comparison?.refused, attempt = movements.at(-1), set = all.some(mark => !mark.received);
  let next = null, form = false;
  if (marks[screen].open) form = true;
  else if (screen === 'one') next = against() ? 'one-with' : set || !attempt.received ? 'one-send' : 'one-try';
  else if (refused && unanswered(refused)) next = 'pair-retry';
  else if (set) next = 'pair-send';
  // What a teacher has marked is there to be tried.
  else if (all.length) next = 'pair-again';
  // Somebody sent this, and nothing is marked yet.
  else if (attempt.received) form = true;
  else next = refused ? 'pair-again' : 'pair-send';
  for (const button of $(screen).querySelectorAll('.next>button,#pair-retry')) button.classList.toggle('main', button.id === next);
  marks[screen].lead(form);
  const button = next && $(next), row = button?.closest('.next');
  if (row && row.firstElementChild !== button) row.prepend(button);
  say($(`${screen}-send-text`), t(set && attempt.received ? 'mark.send' : 'view.send'));
}

/** The first frame that has nearly as much of the body as any other. */
function firstWhole({ frames, state }) {
  const there = Array.from({ length: frames }, (_, f) => state.subarray(f * JOINTS, (f + 1) * JOINTS).filter(Boolean).length), most = Math.max(...there);
  return there.findIndex(count => count >= most - 1);
}
/** One figure, with ticks where the marks are. */
function drawFigure(motion) {
  if (player) return player.setWords(speech.player());
  player = new MotionPlayer($(`${screen}-player`), { words: speech.player() });
  watch(screen);
  // At the very beginning too little may have been measured to show a figure.
  if (player.show(motion) && !player.playing) player.seek(firstWhole(motion));
  player.setMarks(shown.marks.map(mark => mark.frame));
}
function drawOne() {
  const [movement] = shown.movements, { motion } = movement;
  say($('one-title'), t(movement.received ? 'view.received' : 'view.own'));
  for (const node of document.querySelectorAll('.one-history')) node.hidden = location.hash.length < 2;
  $('one-notes').replaceChildren(...(shown.notes ?? []).filter(([key]) => speech.has(key)).map(([key, values]) => make('li', { className: 'card', textContent: t(key, values) })));
  $('one-with').hidden = !against();
  $('one-try').hidden = !!against() || !movement.received;
  $('one-example').hidden = !$('one-try').hidden || example === movement;
  $('one-again').hidden = movement.received;
  drawFigure(motion);
  marks.one.show(shown.marks, motion.frameRate);
  drawFrom();
  drawNext();
  drawKept();
  // Whoever made a file can write into it what they like.
  $('one-claimed').hidden = !movement.received;
  $('one-facts').replaceChildren(...[['facts.seconds', speech.seconds(motion.duration)], ['facts.cameras', speech.number(motion.cameras)], ['facts.error', speech.length(motion.errorMm)], ['facts.measured', speech.percent(motion.measuredPercent)]]
    .flatMap(([key, value]) => [make('dt', { textContent: t(key) }), make('dd', { textContent: value })]));
  say($('one-body'), t(motion.standard ? 'facts.body' : 'facts.ownBody'));
  // What the solver was given, for whoever measures how exact this is (docs/motion-field-test.md).
  $('one-tracks').replaceChildren(...shown.files ? [make('button', { type: 'button', textContent: `${shown.files.length} × RGK`, onclick: () => keepTracks(shown.files) })] : []);
}
$('one-with').addEventListener('click', () => {
  marks.one.finish();
  void present({ movements: [against(), shown.movements[0]], marks: shown.marks, notes: shown.notes });
});
for (const id of ['one-try', 'one-example']) $(id).addEventListener('click', () => { [example] = shown.movements; go('how'); });
$('one-again').addEventListener('click', () => { example = shown.example ?? null; go('how'); });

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

function drawPair() {
  const [first, second] = shown.movements, { refused, matched, turns, findings = [], pace, tempo = [], only = [], limits = [], notes = [] } = shown.comparison, rate = second.motion.frameRate, before = player?.finding;
  for (const id of ['pair-found', 'pair-only', 'pair-tempo', 'pair-hardly', 'pair-unseen']) $(id).hidden = !!refused;
  $('pair-refused').hidden = !refused;
  for (const node of document.querySelectorAll('.one-history')) node.hidden = location.hash.length < 2;
  if (refused) {
    $('pair-notes').replaceChildren();
    // If the solver never saw them, nobody knows whether they can be compared.
    say($('pair-heading'), t(unanswered(refused) ? 'pair.notYet' : 'pair.refused'));
    $('pair-retry').hidden = !unanswered(refused);
    say($('pair-why'), speech.sorry(refused));
    drawFigure(second.motion);
    return drawRest();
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
  drawRest();
}
/** What a comparison has in common with two movements that could not be compared. */
function drawRest() {
  marks.pair.show(shown.marks, rateOf());
  drawFrom();
  drawNext();
  drawKept();
}
$('pair-retry').addEventListener('click', () => { delete shown.comparison; void present(shown, true); });
$('pair-whole').addEventListener('click', () => choose(null));
$('see-example').addEventListener('click', () => { void present({ movements: [shown.movements[0]], marks: [] }); });
$('pair-again').addEventListener('click', () => { [example] = shown.movements; go('how'); });

const slotNames = { example: 'pair.example', attempt: 'pair.attempt' };
/** Of a comparison, the place of the example takes the example and the other one the attempt, to which the marks belong. */
const placed = (name, { movements, marks: list, saved }) => name === 'example' ? { movement: movements[0], marks: [], saved } : { movement: movements.at(-1), marks: list, saved };
/** Two recordings of one movement look alike as a picture, so the words tell them apart. */
const placeWords = ({ movement, saved }) => [...saved ? [speech.date(saved)] : [], speech.seconds(movement.motion.duration), ...movement.received ? [t('view.from')] : []].join(' · ');
function drawSlots() {
  void shelf.list().then(rows => {
    const saved = rows.flatMap(row => { try { return row.movements ? [opened(row)] : []; } catch { return []; } });
    for (const [name, title] of Object.entries(slotNames)) {
      const chosen = slots[name], kept = saved.map(what => placed(name, what));
      const line = make('ul', { className: 'shelf' }, ...kept.map(one => make('li', {}, make('button', { type: 'button', onclick: () => { slots[name] = one; drawSlots(); } }, thumbnail(one.movement.motion), make('small', { textContent: placeWords(one) })))));
      $(`slot-${name}`).replaceChildren(make('div', { className: 'slot' }, chosen ? thumbnail(chosen.movement.motion) : make('span', { className: 'blank' }), make('h2', { textContent: t(title) }), make('p', { textContent: chosen ? placeWords(chosen) : t('pair.empty') }),
        make('div', { className: 'row' }, make('button', { type: 'button', textContent: t('pair.file'), onclick: () => openFor(name) }), ...name === 'attempt' ? [make('button', { type: 'button', textContent: t('pair.record'), onclick: () => { example = slots.example?.movement ?? null; go('how'); } })] : [])),
        ...kept.length ? [make('p', { className: 'quiet', textContent: t('pair.saved') }), line] : []);
    }
    $('choose-go').disabled = !slots.example || !slots.attempt;
  });
}
$('choose-go').addEventListener('click', () => { void present({ movements: [slots.example.movement, slots.attempt.movement], marks: slots.attempt.marks }); });

// ---- sending -----------------------------------------------------------------------------------------------

const sender = new Sender({ speech, engine, onSent() { if (shown?.id) handed.add(shown.id); } });
for (const name of ['one', 'pair']) {
  // Words that stand in the form without having been set belong to what is sent and saved.
  $(`${name}-send`).addEventListener('click', () => { marks[name].finish(); sender.open(shown.movements.map(({ bytes }) => bytes), shown.marks); });
  $(`${name}-save`).addEventListener('click', async () => { marks[name].finish(); if (await store(shown)) tell('saved.done'); else sorry(new Trouble('save')); });
  $(`${name}-drop`).addEventListener('click', async () => {
    if (!await sure('saved.sure', 'saved.yes')) return;
    marks[name].reset();
    await remove(shown.id);
    history.back();
  });
}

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
  if (!busy) draw[screen]?.();
}

/** Inside a page of somebody else nobody can tell what lies over the buttons. File servers cannot forbid that, so the page does. */
function framed() {
  try { return top !== self && top.location.origin !== location.origin; } catch { return true; }
}
function begin() {
  $('late').remove();
  if (framed()) {
    Object.assign(document.documentElement, { lang: speech.tag, dir: speech.direction });
    $('language').hidden = true;
    $('main').replaceChildren(make('p', {}, make('a', { href: location.href, target: '_blank', rel: 'noopener', textContent: t('app.alone') })));
    $('main').hidden = false;
    return;
  }
  $('back').append(sign('back'), make('span', { textContent: '' }));
  $('back').lastChild.dataset.t = 'app.back';
  for (const node of document.querySelectorAll('[data-sign]')) node.prepend(sign(node.dataset.sign));
  for (const [id, name] of [['chip-person', 'person'], ['chip-mirror', 'mirror']]) { $(id).querySelector('.mark').append(sign(name)); $(id).style.setProperty('--body', BODIES[name === 'mirror' ? 'reflection' : name]); }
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
  history.replaceState(here = { screen: 'start' }, '');
  if (location.hash.length < 2) return appear('start');
  // What came with the link. "Back" leads to the start from there.
  screen = 'start';
  try {
    const found = readText(location.hash);
    if (!found) throw new Trouble('link');
    void present({ ...received(found), linked: true });
  } catch (error) {
    appear('start');
    sorry(error instanceof Trouble ? error : new Trouble('link', {}, error));
  }
}
void learn(speech.code).then(begin);
