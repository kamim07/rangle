import { MAX_COMPACT_BYTES, parseCompact } from './motion-codec.js';
import { bytesOf, cleanText, dayOf, LinkWatch, readLink, usableUntil } from './motion-link.js';
import { JOINT_LABELS, MotionPlayer } from './motion-player.js';
import { Offline } from './offline.js';

/**
 * The page a coach, an athlete or a guardian opens from their personal link.
 *
 *   motion.html#v=<token>  asks the server for one take, with notes
 *   motion.html#m=<data>   the movement itself is in the link; no server is asked
 *   motion.html            an artificial sample
 *
 * Both secrets are in the fragment, which browsers never send with a request. They
 * do keep it in their history, and a page cannot take it out of there: replacing
 * the address leaves the old entry. So the page says it, and the name of a take
 * never becomes the title of the page, which the history would keep as well.
 */

const $ = id => document.getElementById(id);
const say = (id, text) => { if ($(id).textContent !== text) $(id).textContent = text; };
const ROLES = { athlete: '選手', guardian: '保護者', coach: '指導者', manager: '責任者', staff: '団体' };
const link = readLink(location.hash), notes = new Map();
let player, motion, watch, unsent = false;

$('late').remove();
// Another link pasted into the same tab changes only the fragment, and browsers do
// not load the page again for that.
addEventListener('hashchange', () => location.reload());

/** What went wrong, in words for the person who is looking. */
class Refusal extends Error {
  constructor(title, text, status = 0) { super(text); Object.assign(this, { title, status }); }
}
const offline = () => new Refusal('つながりませんでした', '通信を確認して、もう一度開いてください。');
const later = status => new Refusal('読み込めませんでした', 'しばらく待ってから、もう一度開いてください。', status);
const damaged = status => new Refusal('このリンクは開けません', '途中で切れているか、余分な文字が入っています。送られてきたリンクを最後までコピーして、もう一度開いてください。', status);
const broken = () => new Refusal('このデータは再生できません', 'データが壊れているか、対応していない形式です。');

/** Reads one answer to its end. If it stops on the way, the connection is to blame and not the data. */
async function get(url, read, options) {
  let response;
  // Safari before 16 has no AbortSignal.timeout, and without a limit one answer that never comes would end the watch.
  const limit = new AbortController(), timer = setTimeout(() => limit.abort(), 15000);
  try {
    response = await fetch(url, { cache: 'no-store', credentials: 'omit', redirect: 'error', signal: limit.signal, ...options });
    if (response.ok) return await read(response);
  } catch (error) { throw error instanceof Refusal ? error : error instanceof SyntaxError ? later() : offline(); } finally { clearTimeout(timer); }
  throw later(response.status);
}
async function ask(path, read, options = {}) {
  try {
    return await get(`/api/v1/motion/view${path}`, read, { ...options, headers: { Authorization: `Bearer ${link.token}`, ...options.headers } });
  } catch (error) {
    if (error.status !== 404) throw error;
    throw link.whole ? new Refusal('このリンクは使えません', '期限が切れたか、共有が停止されました。必要な場合は、リンクを送った団体に連絡してください。', 404) : damaged(404);
  }
}
async function takeOf(response) {
  const view = await response.json();
  if (!view?.take || !view.notes) throw new SyntaxError('not a take');
  return view;
}
async function fileOf(response) {
  const reader = response.body.getReader(), parts = [];
  let size = 0;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    size += value.length;
    if (size > MAX_COMPACT_BYTES) { await reader.cancel(); throw broken(); }
    parts.push(value);
  }
  const bytes = new Uint8Array(size);
  let at = 0;
  for (const part of parts) { bytes.set(part, at); at += part.length; }
  return bytes;
}

const seconds = frame => `${(frame / motion.frameRate).toFixed(2)}秒`;

function facts(rows) {
  $('facts').replaceChildren(...rows.flatMap(([name, value]) => [Object.assign(document.createElement('dt'), { textContent: name }), Object.assign(document.createElement('dd'), { textContent: value })]));
}

// ---- notes -----------------------------------------------------------------------

function rowOf(note) {
  const button = Object.assign(document.createElement('button'), { type: 'button' }), who = document.createElement('b'), name = document.createElement('bdi');
  name.textContent = note.author;
  who.append(`${seconds(note.frame)}${note.joint >= 0 ? ` · ${JOINT_LABELS[note.joint]}` : ''} · `, name, `（${ROLES[note.role] ?? ''}）`);
  button.append(who, note.text);
  button.addEventListener('click', () => {
    player.pause();
    player.seek(note.frame);
    player.select(note.joint);
    // An answer is about the same place unless somebody chooses another one.
    $('joint').value = note.joint;
  });
  const row = document.createElement('li');
  row.append(button);
  return row;
}

/** On a narrow page the figure stays at the top and covers what scrolls under it. */
const stays = () => getComputedStyle($('player')).position === 'sticky';

/**
 * Changes the list without moving what somebody is writing or reading: the place in
 * use if it can be seen, otherwise the first thing beside or under the figure that
 * can. Until somebody scrolls into the notes that is their heading, so nothing
 * scrolls and the figure keeps its size.
 */
function calmly(change, held) {
  const side = $('side'), edge = stays() ? $('player').getBoundingClientRect().bottom : Math.max(0, side.getBoundingClientRect().top), active = document.activeElement;
  const seen = part => { const { top, bottom } = part.getBoundingClientRect(); return bottom > edge && top < innerHeight; };
  held ??= side.contains(active) && seen(active) ? active : [...side.querySelectorAll('h2,li,label,p:not(#empty),dl,summary')].find(seen);
  const place = () => held?.getBoundingClientRect().top ?? 0, before = place();
  change();
  side.scrollTop += place() - before;
  scrollBy(0, place() - before);
}

/** Adds the notes that are not there yet, in the order of the movement, and says how many there were. */
function showNotes(list, held) {
  const fresh = list.filter(note => !notes.has(note.id));
  if (fresh.length) calmly(() => {
    for (const note of fresh) notes.set(note.id, { note, row: rowOf(note) });
    const sorted = [...notes.values()].sort((a, b) => a.note.frame - b.note.frame);
    sorted.forEach(({ row }, i) => { if ($('list').children[i] !== row) $('list').insertBefore(row, $('list').children[i] ?? null); });
    player.setMarks(sorted.map(({ note }) => note.frame));
    $('empty').hidden = true;
  }, held);
  return fresh.length;
}

// The server limits the notes of a link, of all links together and of a take. It does not say which limit was met.
const WHY = { 400: '使えない文字が入っているか、長すぎます。文章を直して、もう一度書き込んでください。', 409: '書き込める助言の数が上限に達しています。' };

function prepareForm() {
  const choice = $('joint'), text = $('text'), field = text.parentElement, send = $('send'), near = { block: 'nearest' };
  // Where the figure stays at the top, the text goes right below it, so that both are above the keyboard.
  // Elsewhere the whole form is shown, or at least the text when there is no room for more.
  const settle = () => { if (stays()) return field.scrollIntoView(); $('form').scrollIntoView(near); field.scrollIntoView(near); };
  const tell = words => { say('sent', words); $('sent').scrollIntoView(near); };
  choice.append(new Option('全身', -1), ...JOINT_LABELS.map((name, i) => new Option(name, i)));
  choice.addEventListener('change', () => player.select(Number(choice.value)));
  player.addEventListener('joint', event => { choice.value = event.detail.joint; });
  player.addEventListener('time', event => say('when', `時刻 ${seconds(event.detail.frame)} への助言`));
  text.addEventListener('focus', () => { player.pause(); settle(); });
  addEventListener('resize', () => { if (document.activeElement === text) settle(); });
  $('form').addEventListener('submit', async event => {
    event.preventDefault();
    const words = cleanText(text.value);
    if (!words || send.disabled) return;
    player.pause();
    send.disabled = true;
    unsent = false;
    say('sent', '');
    try {
      // Once the server has said yes the note is kept, even if the rest of the answer gets lost.
      const { note } = await ask('/notes', response => response.json().catch(() => ({})), { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ frame: player.frame, joint: Number(choice.value), text: words }) });
      if (watch.ended) return;
      if (cleanText(text.value) === words) text.value = '';
      if (note) showNotes([note], send); else void watch.look();
      tell('書き込みました。このデータを見られる人全員に表示されます。');
    } catch (error) {
      if (error.status === 404) return refuse(error);
      unsent = true;
      tell(`書き込めませんでした。${WHY[error.status] ?? `${error.status ? 'しばらく待ってから' : '通信を確認して'}、もう一度書き込んでください。`}`);
    } finally { send.disabled = false; }
  });
}

// ---- the page --------------------------------------------------------------------

/** Everything about a take that can change while the page is open. */
function showTake({ take, viewer, audience, notes: list }) {
  // The link may end before the take does.
  const end = Date.parse(viewer?.expires_at ?? take.expires_at);
  say('about', `${dayOf(take.created_at)} · ${usableUntil(end)}まで見られます`);
  say('audience', `見られる人: ${audience.map(a => `${a.name}（${ROLES[a.role] ?? ''}）`).join('、')}と、記録した団体。助言は全員に表示されます。`);
  return { end, fresh: showNotes(list) };
}

/** Takes away what the link gave access to and says why. */
function refuse(error) {
  if (!(error instanceof Refusal)) error = broken();
  watch?.close();
  player?.dispose();
  document.body.classList.remove('open');
  $('main').hidden = true;
  for (const id of ['list', 'audience', 'facts']) $(id).replaceChildren();
  $('text').value = '';
  say('title', '動きの再生');
  say('about', '');
  $('problem').hidden = false;
  say('problem-title', error.title);
  say('problem-text', error.message);
}

/** On a narrow page the figure gives way to the notes while they are scrolled up to it. */
function shrink() {
  const { style } = $('main'), top = $('main').offsetTop;
  style.setProperty('--head', `${top}px`);
  style.setProperty('--gone', `${Math.max(0, scrollY - top)}px`);
}

async function open() {
  if (!link) throw damaged();
  let view = null, bytes;
  if (link.token) [view, bytes] = await Promise.all([ask('', takeOf), ask('/file', fileOf)]);
  else if (link.sample) bytes = await get('./motion-sample.rgm', fileOf, { cache: 'default' });
  try { motion = parseCompact(bytes ??= bytesOf(link.carried)); } catch { throw link.carried ? damaged() : broken(); }
  if (view) say('title', view.take.label); else if (link.sample) say('title', '見本');
  document.body.classList.add('open');
  $('main').hidden = false;
  shrink();
  new ResizeObserver(shrink).observe(document.querySelector('header'));
  addEventListener('scroll', shrink, { passive: true });
  player = new MotionPlayer($('player'), { captive: true });
  player.show(motion);
  facts([...(view ? [['記録', view.take.label]] : []), ['長さ', `${motion.duration.toFixed(1)}秒`], ['大きさ', `${bytes.length.toLocaleString('ja-JP')}バイト（1秒あたり${Math.round(bytes.length / motion.duration).toLocaleString('ja-JP')}バイト）`],
    ['撮影', `端末${motion.cameras}台`], ['位置のずれの目安', `約${Math.max(1, Math.round(motion.errorMm / 10))}cm`], ['2台以上で測れた割合', `${motion.measuredPercent}%`],
    ...(view?.take.report?.warnings ?? []).map(text => ['注意', text])]);
  say('body', motion.standard ? '体格は標準の体に置き換えてあります。身長や手足の長さは入っていません。' : '手足の長さは本人のものです。');
  $('kept').hidden = !!link.sample;
  if (!view) return say('about', link.sample ? '人工の選手による見本です' : 'リンクの中のデータです。誰が作ったかは確認していません');
  $('notes').hidden = false;
  prepareForm();
  let { end } = showTake(view);
  watch = new LinkWatch({ end: () => end, looking: () => !document.hidden, check: async () => {
    try {
      const answer = await ask('', takeOf);
      // Sending a note may have found out in the meantime that the link has ended.
      if (watch.ended) return;
      const now = showTake(answer);
      end = now.end;
      // That a note was not sent is more important, and stays until it is sent again.
      if (now.fresh && !unsent) say('sent', '新しい助言が届きました。');
    } catch (error) { if (error.status === 404) refuse(error); }
  } });
  document.addEventListener('visibilitychange', () => { if (document.hidden) watch.plan(); else void watch.look(); });
  addEventListener('pageshow', event => { if (event.persisted) void watch.look(); });
}

/** Says what this device keeps of the page, and deletes it on request. */
async function showStored(offline) {
  if (!offline) return;
  const groups = Object.values(await offline.status()), size = groups.reduce((sum, { stored }) => sum + stored, 0);
  say('stored-text', `このページのプログラム${(size / 1e6).toFixed(1)}MBを、この端末に保存しています。通信がなくてもページを開けます。${link?.token ? 'リンク先の動きは保存していないため、見るには通信が要ります。' : '動きのデータは保存していません。'}`);
  $('forget').addEventListener('click', async () => {
    $('forget').hidden = true;
    await offline.forget();
    say('stored-text', '保存したものを消しました。次に開くと、もう一度保存します。');
  });
  $('stored').hidden = false;
}

open().catch(refuse);
Offline.start().then(showStored);
