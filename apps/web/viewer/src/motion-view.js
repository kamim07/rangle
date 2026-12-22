import { MAX_COMPACT_BYTES, parseCompact } from './motion-codec.js';
import { JOINT_LABELS, MotionPlayer } from './motion-player.js';

/**
 * The page a coach, an athlete or a guardian opens from their personal link.
 *
 *   motion.html#v=<token>  asks the server for one take, with notes
 *   motion.html#m=<data>   the movement itself is in the link; no server is asked
 *   motion.html            an artificial sample
 *
 * Both secrets are in the fragment, which browsers never send with a request.
 */

const $ = id => document.getElementById(id);
const ROLES = { athlete: '選手', guardian: '保護者', coach: '指導者', manager: '責任者', staff: '団体' };
const fragment = new URLSearchParams(location.hash.slice(1));
const token = fragment.get('v'), carried = fragment.get('m');
let player, notes = [];

class Refusal extends Error { constructor(title, text) { super(text); this.title = title; } }

async function ask(path, options = {}) {
  let response;
  try {
    response = await fetch(`/api/v1/motion/view${path}`, { cache: 'no-store', credentials: 'omit', redirect: 'error', ...options,
      headers: { Authorization: `Bearer ${token}`, ...options.headers }, signal: AbortSignal.timeout(15000) });
  } catch { throw new Refusal('つながりませんでした', '通信を確認して、もう一度開いてください。'); }
  if (response.status === 404) throw new Refusal('このリンクは使えません', '期限が切れたか、共有が停止されました。必要な場合は、リンクを送った団体に連絡してください。');
  if (!response.ok) throw new Refusal('読み込めませんでした', 'しばらく待ってから、もう一度開いてください。');
  return response;
}

async function limited(response) {
  const reader = response.body.getReader(), parts = [];
  let size = 0;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    size += value.length;
    if (size > MAX_COMPACT_BYTES) { await reader.cancel(); throw new Error('too large'); }
    parts.push(value);
  }
  const bytes = new Uint8Array(size);
  let at = 0;
  for (const part of parts) { bytes.set(part, at); at += part.length; }
  return bytes;
}

export function decodeLink(text) {
  if (!/^[A-Za-z0-9_-]+$/.test(text) || text.length > MAX_COMPACT_BYTES * 1.4) throw new Error('not link data');
  return Uint8Array.from(atob(text.replaceAll('-', '+').replaceAll('_', '/')), c => c.charCodeAt(0));
}

const seconds = frame => `${(frame / player.motion.frameRate).toFixed(2)}秒`;
const day = text => new Date(text).toLocaleDateString('ja-JP', { year: 'numeric', month: 'long', day: 'numeric' });

function facts(rows) {
  $('facts').replaceChildren(...rows.flatMap(([name, value]) => [Object.assign(document.createElement('dt'), { textContent: name }), Object.assign(document.createElement('dd'), { textContent: value })]));
}

function showNotes() {
  notes.sort((a, b) => a.frame - b.frame);
  $('empty').hidden = notes.length > 0;
  $('list').replaceChildren(...notes.map(note => {
    const button = Object.assign(document.createElement('button'), { type: 'button' }), who = document.createElement('b');
    who.textContent = `${seconds(note.frame)}${note.joint >= 0 ? ` · ${JOINT_LABELS[note.joint]}` : ''} · ${note.author}（${ROLES[note.role] ?? ''}）`;
    button.append(who, note.text);
    button.addEventListener('click', () => { player.pause(); player.seek(note.frame); player.select(note.joint); });
    const row = document.createElement('li');
    row.append(button);
    return row;
  }));
  player.setMarks(notes.map(note => note.frame));
}

function prepareForm() {
  const choice = $('joint');
  choice.append(new Option('全身', '-1'), ...JOINT_LABELS.map((text, i) => new Option(text, String(i))));
  choice.addEventListener('change', () => player.select(Number(choice.value)));
  player.addEventListener('joint', event => { choice.value = String(event.detail.joint); });
  player.addEventListener('time', event => { $('when').textContent = `時刻 ${seconds(event.detail.frame)} への助言`; });
  $('text').addEventListener('focus', () => player.pause());
  $('form').addEventListener('submit', async event => {
    event.preventDefault();
    const send = $('form').querySelector('button'), text = $('text').value.trim();
    if (!text) return;
    send.disabled = true;
    try {
      const response = await ask('/notes', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ frame: player.frame, joint: Number(choice.value), text }) });
      notes.push((await response.json()).note);
      $('text').value = '';
      $('sent').textContent = '書き込みました。このデータを見られる人全員に表示されます。';
      showNotes();
    } catch (error) { $('sent').textContent = `書き込めませんでした。${error.message}`; } finally { send.disabled = false; }
  });
}

async function open() {
  let bytes, view = null;
  if (token) {
    const [meta, file] = await Promise.all([ask(''), ask('/file')]);
    view = await meta.json();
    bytes = await limited(file);
  } else if (carried) bytes = decodeLink(carried);
  else bytes = await limited(await fetch('./motion-sample.rgm', { credentials: 'omit' }));
  const motion = parseCompact(bytes);
  $('main').hidden = false;
  player = new MotionPlayer($('player'));
  player.show(motion);
  const about = view ? `${day(view.take.created_at)} · ${day(view.take.expires_at)}まで見られます` : carried ? 'リンクの中のデータを再生しています' : '人工の選手による見本です';
  if (view) { $('title').textContent = view.take.label; document.title = `${view.take.label} — rangle`; } else if (!carried) $('title').textContent = '見本';
  $('about').textContent = about;
  facts([['長さ', `${motion.duration.toFixed(1)}秒`], ['大きさ', `${bytes.length.toLocaleString('ja-JP')}バイト（1秒あたり${Math.round(bytes.length / motion.duration).toLocaleString('ja-JP')}バイト）`],
    ['撮影', `端末${motion.cameras}台`], ['位置のずれの目安', `約${Math.max(1, Math.round(motion.errorMm / 10))}cm`], ['2台以上で測れた割合', `${motion.measuredPercent}%`]]);
  $('body').textContent = motion.standard ? '体格は標準の体に置き換えてあります。身長や手足の長さは入っていません。' : '手足の長さは本人のものです。';
  if (view) {
    notes = view.notes;
    $('notes').hidden = $('form').hidden = false;
    $('audience').textContent = `見られる人: ${view.audience.map(a => `${a.name}（${ROLES[a.role] ?? ''}）`).join('、')}と、記録した団体。助言は全員に表示されます。`;
    prepareForm();
    showNotes();
  }
}

open().catch(error => {
  $('main').hidden = true;
  $('problem').hidden = false;
  $('about').textContent = '';
  $('problem-title').textContent = error instanceof Refusal ? error.title : 'このデータは再生できません';
  $('problem-text').textContent = error instanceof Refusal ? error.message : 'データが壊れているか、対応していない形式です。';
});
